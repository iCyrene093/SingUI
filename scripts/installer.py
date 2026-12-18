"""Install or remove SingUI. This program runs from a verified release as root."""

import argparse
import contextlib
import fcntl
import hashlib
import ipaddress
import json
import os
import platform
import pwd
import re
import secrets
import shlex
import shutil
import signal
import socket
import stat
import subprocess
import sys
import tarfile
import tempfile
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
BASE = Path("/opt/singui")
CURRENT = BASE / "current"
DATA = Path("/var/lib/singui")
ETC = Path("/etc/singui")
RECORD = ETC / "install.conf"
META = ETC / "install.json"
BACKUPS = Path("/var/backups/singui")
CLI = Path("/usr/local/bin/singui")
LEGACY_COMMAND = """#!/bin/sh
set -eu
export PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
exec python3 -I /opt/singui/current/installer.py {} "$@"
"""
NODE_KEY = ETC / "node-key.json"
UPDATER = "singui-update"
UPDATE_SOCKET = Path("/run/singui-update.sock")
LIVE = Path("/etc/letsencrypt/live")
TLS_SOURCE = ETC / "tls-source.json"
HOOK = Path("/etc/letsencrypt/renewal-hooks/deploy/90-singui")
SYSTEMD = Path("/etc/systemd/system")
ORIGINAL = "sing-box"
STANDALONE = "sing-box-standalone"
KEEP = Path("/opt/sing-box-standalone")
DOMAIN = re.compile(r"(?=.{1,253}$)(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$")
DEVNULL = subprocess.DEVNULL


def fail(message):
    raise RuntimeError(message)


def run(*args, **kw):
    return subprocess.run([str(x) for x in args], check=kw.pop("check", True), **kw)


def output(*args):
    return run(*args, stdout=subprocess.PIPE, stderr=DEVNULL, check=False).stdout.decode().strip()


def ask(question):
    try:
        return input(question).strip()
    except EOFError:
        fail("未收到输入，操作已取消。")


def atomic(path, data, mode=0o600, group=None):
    path.parent.mkdir(exist_ok=True, parents=True)
    fd, tmp = tempfile.mkstemp(dir=str(path.parent))
    try:
        with os.fdopen(fd, "wb") as f:
            f.write(data if isinstance(data, bytes) else data.encode())
            f.flush()
            os.fsync(f.fileno())
        if group is not None:
            os.chown(tmp, 0, group)
        os.chmod(tmp, mode)
        os.replace(tmp, str(path))
    finally:
        if os.path.exists(tmp):
            os.unlink(tmp)


def digest(path):
    h = hashlib.sha256()
    with path.open("rb") as f:
        for part in iter(lambda: f.read(1024 * 1024), b""):
            h.update(part)
    return h.hexdigest()


def ensure(program, package=None):
    if shutil.which(program):
        return
    pkg = package or program
    for mgr, flags in [
        ("apt-get", "install -y"),
        ("dnf", "install -y"),
        ("yum", "install -y"),
        ("apk", "add --no-cache"),
        ("pacman", "-S --needed --noconfirm"),
        ("zypper", "-n install"),
        ("xbps-install", "-Sy"),
    ]:
        if shutil.which(mgr):
            if mgr == "apt-get":
                run(mgr, "update", "-qq")
            if mgr == "apk" and program == "useradd":
                pkg = "shadow"
            run(mgr, *flags.split(), pkg)
            if shutil.which(program):
                return
            break
    fail("请先安装 " + program)


def architecture():
    machine = platform.machine()
    if re.match("i.86$", machine):
        return "386"
    name = {
        "x86_64": "amd64",
        "amd64": "amd64",
        "aarch64": "arm64",
        "arm64": "arm64",
        "armv7l": "armv7",
        "armv8l": "armv7",
        "riscv64": "riscv64",
    }.get(machine)
    if not name:
        fail("未知架构，使用 --core 指定本机 sing-box。")
    return name


def download(url, target):
    run(
        "curl",
        "-q",
        "-fsSL",
        "--proto",
        "=https",
        "--proto-redir",
        "=https",
        "--retry",
        "3",
        "--connect-timeout",
        "15",
        "--max-time",
        "300",
        url,
        "-o",
        target,
    )


def get_core(dst, tmp, requested=None):
    route = "latest" if not requested or requested == "latest" else "tags/v" + requested
    print("正在下载 sing-box", requested or "最新正式版", "…")
    download("https://api.github.com/repos/SagerNet/sing-box/releases/" + route, tmp / "release.json")
    r = json.loads((tmp / "release.json").read_text())
    tag = r["tag_name"]
    if requested not in (None, "latest") and tag != "v" + requested:
        fail("内核版本不匹配")
    if r["draft"] or r["prerelease"] or not re.fullmatch(r"v\d+\.\d+\.\d+", tag):
        fail("拒绝非正式版内核")
    name = "sing-box-" + tag[1:] + "-linux-" + architecture()
    # Recent generic archives can require the glibc loader. Prefer the
    # upstream musl build on Alpine and other musl hosts if available.
    assets = {item["name"]: item for item in r["assets"]}
    musl = Path("/etc/alpine-release").exists() or (
        platform.libc_ver()[0] != "glibc" and any(Path("/lib").glob("ld-musl-*.so.1"))
    )
    base = name
    if musl and name + "-musl.tar.gz" in assets:
        name += "-musl"
    asset = assets.get(name + ".tar.gz", {})
    checksum = asset.get("digest") or ""
    if not re.fullmatch("sha256:[a-f0-9]{64}", checksum):
        fail("缺少对应内核或 SHA-256 摘要")
    archive = tmp / "core.tgz"
    download(
        "https://github.com/SagerNet/sing-box/releases/download/" + tag + "/" + name + ".tar.gz", archive
    )
    if "sha256:" + digest(archive) != checksum:
        fail("内核 SHA-256 校验失败")
    with tarfile.open(str(archive), "r:gz") as tar:
        for entry, target in [("sing-box", dst / "sing-box"), ("LICENSE", dst / "LICENSE.sing-box")]:
            prefix = name if name + "/" + entry in tar.getnames() else base
            member = tar.getmember(prefix + "/" + entry)
            if not member.isfile():
                fail("发布包内容无效")
            with tar.extractfile(member) as src, target.open("wb") as f:
                shutil.copyfileobj(src, f)
    (dst / "sing-box").chmod(0o755)
    return tag[1:]


def init_type():
    if Path("/run/systemd/system").is_dir() and shutil.which("systemctl"):
        return "systemd"
    if shutil.which("rc-service") and shutil.which("rc-update"):
        return "openrc"
    if shutil.which("sv") and Path("/var/service").is_dir() and shutil.which("chpst"):
        return "runit"
    if shutil.which("service") and shutil.which("update-rc.d") and shutil.which("start-stop-daemon"):
        return "sysv"
    fail("未检测到 systemd、OpenRC、runit 或支持 update-rc.d 的 SysVinit，未修改原服务。")


def service_path(name):
    if INIT == "systemd":
        return SYSTEMD / (name + ".service")
    if INIT == "runit":
        return Path("/etc/sv") / name / "run"
    return Path("/etc/init.d") / name


def service(name, action, strict=True):
    if INIT == "systemd":
        cmd = ["systemctl", action, name + ".service"]
    elif INIT == "openrc":
        if action in ("enable", "disable"):
            cmd = ["rc-update", "add" if action == "enable" else "del", name, "default"]
        else:
            cmd = ["rc-service", name, action]
    elif INIT == "runit":
        link = Path("/var/service") / name
        if action == "enable":
            if not link.is_symlink():
                link.symlink_to(service_path(name).parent)
            # runsvdir discovers new links asynchronously.
            for _ in range(60):
                if (link / "supervise/ok").exists():
                    break
                time.sleep(0.2)
            return
        if action == "disable":
            if link.is_symlink():
                link.unlink()
            return
        cmd = ["sv", "-w", "25", action, link]
    elif action in ("enable", "disable"):
        cmd = (
            ["update-rc.d", name, "defaults"]
            if action == "enable"
            else ["update-rc.d", "-f", name, "remove"]
        )
    else:
        cmd = ["service", name, action]
    return run(*cmd, check=strict, stdout=DEVNULL, stderr=None if strict else DEVNULL)


def status(name):
    if INIT == "systemd":
        active = output("systemctl", "is-active", name + ".service")
        enabled = output("systemctl", "is-enabled", name + ".service")
        return active in ("active", "activating", "reloading"), enabled in ("enabled", "enabled-runtime")
    if INIT == "runit":
        link = Path("/var/service") / name
        return link.exists() and output("sv", "status", link).startswith("run:"), link.exists()
    active = service_path(name).exists() and service(name, "status", False).returncode == 0
    enabled = (
        (Path("/etc/runlevels/default") / name).exists()
        if INIT == "openrc"
        else any(Path("/etc").glob("rc*.d/S*" + name))
    )
    return active, enabled


def reload_services():
    if INIT == "systemd":
        run("systemctl", "daemon-reload")


def write_service(name, command, work, bootstrap=False):
    path = service_path(name)
    updater = name == UPDATER
    identity = "root" if updater else "singui"
    if INIT == "systemd" and updater:
        atomic(path, """[Unit]
Description=SingUI local update service
After=network.target
[Service]
ExecStart=/opt/singui/current/singui -update-service
Restart=on-failure
RestartSec=5
UMask=0077
[Install]
WantedBy=multi-user.target
""", 0o644)
        return
    if INIT == "systemd":
        env = "EnvironmentFile=-/etc/singui/bootstrap" if bootstrap else ""
        data = f"""[Unit]
Description={name}
After=network-online.target
Wants=network-online.target
[Service]
User=singui
Group=singui
WorkingDirectory={work}
{env}
ExecStart={" ".join(map(str, command))}
Restart=on-failure
RestartSec=5
KillMode=mixed
TimeoutStopSec=30
UMask=0077
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths={work}
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
[Install]
WantedBy=multi-user.target
"""
        atomic(path, data, 0o644)
        return
    cmd = " ".join(shlex.quote(str(x)) for x in command)
    env = (
        'if [ -r /etc/singui/bootstrap ]; then read -r envline < /etc/singui/bootstrap; export "$envline"; fi'
        if bootstrap
        else ""
    )
    if INIT == "openrc":
        data = f"""#!/sbin/openrc-run
command="{command[0]}"
command_args="{" ".join(map(str, command[1:]))}"
command_user="{identity}:{identity}"
directory="{work}"
command_background=true
pidfile="/run/{name}.pid"
{env}
depend() {{ need net; }}
"""
    elif INIT == "runit":
        data = f"""#!/bin/sh
set -e
cd {work}
{env}
exec chpst -u {identity}:{identity} {cmd}
"""
    else:
        data = f"""#!/bin/sh
### BEGIN INIT INFO
# Provides: {name}
# Required-Start: $network $local_fs
# Required-Stop: $network $local_fs
# Default-Start: 2 3 4 5
# Default-Stop: 0 1 6
# Short-Description: {name}
### END INIT INFO
set -e
pid=/run/{name}.pid
{env}
case "$1" in
 start) start-stop-daemon --start --oknodo --background --make-pidfile --pidfile "$pid" --chuid {identity}:{identity} --chdir {work} --startas {command[0]} -- {" ".join(map(str, command[1:]))} ;;
 stop) start-stop-daemon --stop --oknodo --retry TERM/25/KILL/5 --remove-pidfile --pidfile "$pid" --user {identity} ;;
 restart) "$0" stop; "$0" start ;;
 status) start-stop-daemon --status --pidfile "$pid" --user {identity} ;;
 *) exit 2 ;;
esac
"""
    path.parent.mkdir(mode=0o755, parents=True, exist_ok=True)
    atomic(path, data, 0o755)


def ip_literal(text):
    if not text or "%" in text:
        return None
    try:
        return ipaddress.ip_address(text)
    except ValueError:
        return None


def public_ip(addr):
    return (addr is not None and addr.is_global and not addr.is_multicast
            and not addr.is_unspecified and not addr.is_loopback
            and not getattr(addr, "ipv4_mapped", None))


def detect_ip():
    # Prefer a local public source address. Hosts behind NAT need their
    # public address, not the private source selected by the routing table.
    for family, destination in [(socket.AF_INET, "192.0.2.1"), (socket.AF_INET6, "2001:db8::1")]:
        with contextlib.suppress(OSError), socket.socket(family, socket.SOCK_DGRAM) as sock:
            sock.connect((destination, 80))
            addr = ip_literal(sock.getsockname()[0])
            if public_ip(addr):
                return str(addr)
    candidate = output("curl", "-q", "-fsS", "--noproxy", "*", "--max-time", "8",
                       "--max-filesize", "128", "https://api64.ipify.org")
    if public_ip(ip_literal(candidate)):
        return candidate
    return ""


def access(args, previous):
    if previous is not None:
        if args.domain is not None or args.local or args.ip is not None or args.accept_http_risk:
            fail("升级将保留已有访问方式，请直接运行安装命令。")
        if previous.startswith("ip:"):
            return "ip", str(ipaddress.ip_address(previous[3:]))
        if not previous:
            return "local", "127.0.0.1"
        args.domain = previous
    if args.accept_http_risk and not args.ip:
        fail("仅可对显式指定的 --ip 使用 --accept-http-risk。")
    if args.local:
        return "local", "127.0.0.1"
    domain = args.domain
    if domain is None and args.ip is None:
        domain = ask("请输入面板域名（留空使用公网 IP，自动申请并续期 HTTPS 证书）\n> ")
    if domain:
        domain = domain.lower()
        if ip_literal(domain) is not None:
            args.ip = domain
        elif DOMAIN.fullmatch(domain):
            return "https", domain
        else:
            fail("请输入有效域名或 IP，不含协议、路径或端口。")
    ip = args.ip
    if not ip:
        guess = detect_ip()
        ip = ask("请确认服务器公网 IP（NAT 环境请核对端口转发） [" + guess + "]：") or guess
    addr = ip_literal(ip)
    if not addr or addr.is_unspecified or addr.is_multicast or getattr(addr, "ipv4_mapped", None):
        fail("无法确定服务器 IP，请使用 --ip 指定 IPv4 或 IPv6 地址。")
    if args.accept_http_risk:
        print("不推荐 IP 明文访问，密码、会话和配置可能被截获或篡改。")
        return "ip", str(addr)
    return "https", str(addr)


def new_port(ipv6, reserved=()):
    for _ in range(512):
        port = 10000 + secrets.randbelow(50000)
        if port in reserved:
            continue
        with socket.socket(socket.AF_INET6 if ipv6 else socket.AF_INET) as s:
            try:
                s.bind(("::" if ipv6 else "", port))
                return port
            except OSError:
                continue
    fail("未找到空闲端口")


def discover(args, active):
    # Read argv as data. Never execute service definitions or source shell config.
    argv = []
    work = None
    pid = ""
    if INIT == "systemd":
        pid = output("systemctl", "show", "-p", "MainPID", "--value", ORIGINAL + ".service")
        if active and pid.isdigit() and int(pid) > 1 and Path("/proc", pid, "cmdline").exists():
            argv = Path("/proc", pid, "cmdline").read_bytes().decode().strip("\0").split("\0")
            work = Path("/proc", pid, "cwd").resolve()
        else:
            value = output("systemctl", "show", "-p", "ExecStart", "--value", ORIGINAL + ".service")
            match = re.search(r"argv\[\]=(.*?)\s*;", value)
            if match:
                argv = shlex.split(match.group(1))
            wd = output("systemctl", "show", "-p", "WorkingDirectory", "--value", ORIGINAL + ".service")
            if wd.startswith("/"):
                work = Path(wd)
    if not argv or not active:
        matches = []
        for proc in Path("/proc").glob("[0-9]*"):
            with contextlib.suppress(OSError, UnicodeError):
                if (proc / "comm").read_text().strip() == "sing-box" and (proc / "cmdline").read_bytes():
                    matches.append(proc)
        if matches and not active:
            fail("检测到未由目标服务管理的运行中 sing-box，请先停止该实例并指定 --config。")
        if len(matches) > 1:
            fail("检测到多个活跃内核，无法安全自动接管。")
        if len(matches) == 1:
            proc = matches[0]
            argv = (proc / "cmdline").read_bytes().decode().strip("\0").split("\0")
            work = (proc / "cwd").resolve()
    candidates = [
        shutil.which("sing-box"),
        "/usr/local/bin/sing-box",
        "/usr/bin/sing-box",
        "/usr/local/sbin/sing-box",
        "/opt/sing-box/sing-box",
        "/usr/local/sing-box/sing-box",
        "/opt/sing-box/bin/sing-box",
        "/usr/local/lib/sing-box/sing-box",
    ]
    if ORIGINAL == STANDALONE:
        candidates.insert(0, str(KEEP / "sing-box"))
        work = KEEP / "data"
    if argv and Path(argv[0]).name == "sing-box":
        preferred = shutil.which(argv[0]) or argv[0]
        if not args.core and not Path(preferred).is_file():
            fail("原服务的可执行文件不可用，请用 --core 指定正确路径。")
        candidates.insert(0, preferred)
    if args.core:
        if not args.core.is_absolute():
            fail("--core 必须使用绝对路径")
        candidates = [args.core]
    core = next((Path(x).resolve() for x in candidates if x and Path(x).is_file()), None)
    if (args.core or active) and not core:
        fail("无法定位原内核，请用 --core 指定绝对路径，不会下载替换。")
    paths = []
    opts = iter(argv[1:])
    for token in opts:
        flag, sep, value = token.partition("=")
        if flag not in ("-D", "--directory", "-c", "--config", "-C", "--config-directory"):
            continue
        if not sep:
            value = next(opts, "")
        if flag in ("-D", "--directory"):
            if Path(value).is_absolute():
                work = Path(value)
        else:
            paths.append(value)
    if args.config:
        if not all(path.is_absolute() for path in args.config):
            fail("--config 必须使用绝对路径")
        paths = args.config
    if not paths and ORIGINAL == STANDALONE:
        paths = [KEEP / "config.json"]
    if not paths and core and (core.parent / "config.json").is_file() and core.parent.name == "sing-box":
        paths = [core.parent / "config.json"]
    if not paths and (work and (work / "config.json").is_file()):
        paths = [work / "config.json"]
    if not paths:
        for x in (
            "/etc/sing-box",
            "/usr/local/etc/sing-box",
            "/usr/local/sing-box/etc/sing-box",
            "/opt/sing-box/config.json",
            "/usr/local/sing-box/config.json",
            "/etc/sing-box.json",
        ):
            p = Path(x)
            if p.is_file() or p.is_dir() and any(p.glob("*.json")):
                paths = [p]
                break
    files = []
    for path in paths:
        p = Path(path)
        if not p.is_absolute():
            p = (work or Path.cwd()) / p
        found = sorted(p.glob("*.json")) if p.is_dir() else [p]
        if not found or not all(f.is_file() for f in found):
            fail("找不到配置文件 " + str(p) + "，请使用 --config 指定。")
        files.extend(found)
    if active and not files:
        fail("未定位到原服务配置，请指定 --config，未停止原服务。")
    if not work:
        work = files[0].parent if files else DATA
    return core, sorted(set(files)), work


def snapshot(core, files, active, enabled):
    BACKUPS.mkdir(mode=0o700, parents=True, exist_ok=True)
    folder = Path(tempfile.mkdtemp(prefix="before-", dir=str(BACKUPS)))
    records = []
    for i, src in enumerate(([core] if core else []) + files):
        actual = src.resolve()
        info = actual.stat()
        dest = folder / f"{i:08d}"
        shutil.copyfile(str(actual), str(dest))
        records.append(
            {
                "path": str(actual),
                "file": dest.name,
                "sha256": digest(dest),
                "uid": info.st_uid,
                "gid": info.st_gid,
                "mode": stat.S_IMODE(info.st_mode),
            }
        )
    manifest = {
        "files": records,
        "active": active,
        "enabled": enabled,
        "core": str(core or ""),
        "init": INIT,
        "service": ORIGINAL,
    }
    atomic(folder / "manifest.json", json.dumps(manifest, indent=2))
    print("已备份安装前的内核、配置和服务状态到", folder)
    return str(folder)


def load_backup(meta):
    folder = Path(meta["backup"])
    if folder.parent != BACKUPS or folder.is_symlink() or not folder.name.startswith("before-"):
        fail("原始备份位置无效")
    if meta.get("manifest_sha256") != digest(folder / "manifest.json"):
        fail("安装前的备份清单校验失败，未修改任何服务。")
    manifest = json.loads((folder / "manifest.json").read_text())
    for item in manifest["files"]:
        if digest(folder / item["file"]) != item["sha256"]:
            fail("原始备份损坏，已取消卸载")
    return folder, manifest


def restore_files(folder, manifest):
    for item in manifest["files"]:
        path = Path(item["path"])
        if path.is_file() and digest(path) == item["sha256"]:
            continue
        if path.is_symlink():
            fail("原路径已变成符号链接，拒绝覆盖 " + str(path))
        atomic(path, (folder / item["file"]).read_bytes(), item["mode"] & 0o777)
        os.chown(str(path), item["uid"], item["gid"])


def account():
    try:
        user = pwd.getpwnam("singui")
        if user.pw_uid == 0 or user.pw_dir != str(DATA):
            fail("已有同名系统用户，请先核对 singui 账户。")
    except KeyError:
        if shutil.which("apk") and not shutil.which("useradd"):
            run("addgroup", "-S", "singui")
            run("adduser", "-S", "-D", "-H", "-G", "singui", "-h", DATA, "-s", "/sbin/nologin", "singui")
        else:
            ensure("useradd", "shadow-utils")
            run(
                "useradd",
                "--system",
                "--user-group",
                "--home-dir",
                DATA,
                "--no-create-home",
                "--shell",
                shutil.which("nologin") or "/bin/false",
                "singui",
            )
        user = pwd.getpwnam("singui")
    for folder, mode, uid, gid in [
        (BASE, 0o755, 0, 0),
        (BASE / "releases", 0o755, 0, 0),
        (ETC, 0o750, 0, user.pw_gid),
        (DATA, 0o700, user.pw_uid, user.pw_gid),
    ]:
        if folder.is_symlink():
            fail("安装目录不可为符号链接：" + str(folder))
        folder.mkdir(parents=True, exist_ok=True)
        os.chown(str(folder), uid, gid)
        folder.chmod(mode)
    return user


def as_user(*cmd, **kw):
    user = pwd.getpwnam("singui")

    def drop():
        os.setgroups([])
        os.setgid(user.pw_gid)
        os.setuid(user.pw_uid)

    return run(
        *cmd,
        cwd=str(DATA),
        preexec_fn=drop,
        env={"HOME": str(DATA), "PATH": "/usr/bin:/bin:/usr/sbin:/sbin"},
        **kw,
    )


def tls_candidates():
    # Keep the live paths, not their current symlink targets. Certbot may name a
    # lineage after another SAN, a wildcard's parent, or an arbitrary cert-name.
    for root in (LIVE, Path("/root/cert"), Path("/etc/nginx/ssl"), Path("/www/server/panel/vhost/cert")):
        for folder in [root, *sorted(root.glob("*"))]:
            if folder.is_dir():
                yield folder / "fullchain.pem", folder / "privkey.pem"
                yield folder / "fullchain.pem", folder / "private.key"
    for root in (Path("/root/.acme.sh"), Path("/etc/acme.sh")):
        for cert in sorted(root.glob("*/fullchain.cer")):
            name = re.sub("_ecc$", "", cert.parent.name)
            yield cert, cert.parent / (name + ".key")
    for root in (Path("/etc/nginx/ssl"), Path("/etc/ssl/certs")):
        for cert in sorted(root.glob("*.crt")):
            key_dir = Path("/etc/ssl/private") if root.name == "certs" else root
            yield cert, key_dir / (cert.stem + ".key")


def safe_tls_path(path):
    # A root timer must never follow a path controlled by the panel or another user.
    if not path.is_absolute() or ".." in path.parts or not path.is_file():
        return False
    resolved = path.resolve(strict=True)
    if resolved.stat().st_size > 1024 * 1024:
        return False
    for item in {path, *path.parents, resolved, *resolved.parents}:
        st = item.stat()
        if st.st_uid != 0 or st.st_mode & 0o022:
            return False
    return True


def tls_score(binary, domain, cert, key):
    # Exact SAN before wildcard, then the latest expiration.
    result = run(
        binary, "-check-tls", "-domain", domain, "-tls-cert", cert, "-tls-key", key,
        stdout=subprocess.PIPE, stderr=DEVNULL, check=False, timeout=15,
    )
    if result.returncode == 0:
        exact, expires = result.stdout.split()
        return int(exact), int(expires)


def valid_certificates(binary, domain, candidates):
    for cert, key in candidates:
        try:
            if not safe_tls_path(cert) or not safe_tls_path(key):
                continue
        except (OSError, RuntimeError):
            continue
        score = tls_score(binary, domain, cert, key)
        if score:
            yield score, (cert, key)


def find_certificate(binary, domain, requested, preferred=None):
    best = None
    candidates = [requested] if requested else tls_candidates()
    for score, pair in valid_certificates(binary, domain, candidates):
        if pair[0] == preferred:
            return pair
        if not best or score > best[0]:
            best = score, pair
    if best:
        return best[1]
    if requested:
        fail("指定或已复用的证书不可用，请检查路径权限、域名、有效期、完整信任链及私钥。未重新签发。")


def stage_certificate(source, binary, skip_unchanged=False):
    # Do not touch live TLS until the complete snapshot has been checked.
    cert, key = Path(source["cert"]), Path(source["key"])
    if not safe_tls_path(cert) or not safe_tls_path(key):
        fail("证书或私钥路径不安全或不可读，保留现有证书。")
    chain, private = cert.read_bytes(), key.read_bytes()
    if skip_unchanged:
        tls = ETC / "tls"
        if (tls / "cert.pem").is_file() and (tls / "key.pem").is_file():
            if chain == (tls / "cert.pem").read_bytes() and private == (tls / "key.pem").read_bytes():
                return None
    # Validate the snapshot itself: the issuer may rotate the two files separately.
    folder = Path(tempfile.mkdtemp(prefix="pair.", dir=str(ETC)))
    try:
        gid = pwd.getpwnam("singui").pw_gid
        atomic(folder / "cert.pem", chain, 0o640, gid)
        atomic(folder / "key.pem", private, 0o640, gid)
        if not tls_score(binary, source["domain"], folder / "cert.pem", folder / "key.pem"):
            fail("证书未通过校验，保留现有证书。")
        os.chown(str(folder), 0, gid)
        folder.chmod(0o750)
        return folder
    except BaseException:
        shutil.rmtree(str(folder), ignore_errors=True)
        raise


def active_pair():
    tls = ETC / "tls"
    return Path(os.readlink(str(tls))) if tls.is_symlink() else None


def switch_pair(folder):
    tls = ETC / "tls"
    if not folder:
        unlink(tls)
        return
    link = ETC / ("tls-" + secrets.token_hex(8))
    try:
        link.symlink_to(folder)
        link.replace(tls)
    finally:
        unlink(link)


def discard_pair(folder):
    if folder and folder.parent == ETC and re.fullmatch(r"pair\.[a-zA-Z0-9_-]+", folder.name) and folder != active_pair():
        shutil.rmtree(str(folder), ignore_errors=True)


def deploy_certificate(staged):
    old = active_pair()
    if not staged:
        return
    try:
        switch_pair(staged)
    except BaseException:
        discard_pair(staged)
        raise
    discard_pair(old)


def ip_source(host, email):
    return {"domain": host, "cert": str(ETC / "tls/cert.pem"), "key": str(ETC / "tls/key.pem"),
            "managed": True, "issuer": "ip-acme", "email": email or ""}


@contextlib.contextmanager
def issue_ip(source, binary):
    host = source["domain"]
    if not public_ip(ip_literal(host)):
        fail("自动申请证书需要可从公网访问的 IP。私网可使用 --tls-cert 和 --tls-key 指定受信任的 IP 证书。")
    print("正在申请短期 IP 证书，请保持公网 TCP 80 可达且空闲。", flush=True)
    with tempfile.TemporaryDirectory(prefix="ip-order.", dir=str(ETC)) as tmp:
        cert, key = Path(tmp) / "chain.pem", Path(tmp) / "key.pem"
        result = run(binary, "-issue-ip-cert", ETC / "ip-account.pem", "-domain", host,
                     "-tls-cert", cert, "-tls-key", key, "-acme-email", source.get("email", ""),
                     check=False, timeout=270)
        if result.returncode:
            fail("IP 证书签发失败，请检查公网 IP、TCP 80 和系统时间。未切换到明文访问。")
        yield dict(source, cert=str(cert), key=str(key))


def stage_ip_certificate(source, binary):
    score = tls_score(binary, source["domain"], source["cert"], source["key"])
    if score and score[1] > time.time() + 48 * 3600:
        return
    with issue_ip(source, binary) as issued:
        return stage_certificate(issued, binary)


def issue_domain(domain, email):
    ensure("certbot")
    name = "singui-" + domain
    contact = ["--email", email] if email else ["--register-unsafely-without-email"]
    run(
        "certbot", "certonly", "--non-interactive", "--standalone", "--agree-tos",
        "--keep-until-expiring", "--cert-name", name, "-d", domain, *contact,
    )
    return LIVE / name / "fullchain.pem", LIVE / name / "privkey.pem"


def certificate(domain, args, binary):
    name = "singui-" + domain
    own = LIVE / name
    previous = json.loads(TLS_SOURCE.read_text()) if TLS_SOURCE.exists() else None
    is_ip = ip_literal(domain) is not None
    if previous and previous.get("issuer") == "ip-acme" and not args.tls_cert:
        if previous["domain"] != domain or not is_ip:
            fail("证书与安装记录地址不一致。")
        return previous, stage_ip_certificate(previous, binary)
    legacy = ETC / "lineage"
    managed = previous["managed"] if previous else (
        legacy.is_file() and legacy.read_text().strip() == str(own)
    )
    requested = None
    if args.tls_cert:
        requested = args.tls_cert, args.tls_key
    elif previous and not managed:
        requested = Path(previous["cert"]), Path(previous["key"])
    pair = find_certificate(binary, domain, requested, own / "fullchain.pem" if managed else None)
    if pair:
        cert, key = pair
        check_certificate_source(cert, key)
        managed = managed and cert == own / "fullchain.pem" and key == own / "privkey.pem"
        print("复用本机证书", cert)
    elif is_ip:
        source = ip_source(domain, args.email)
        return source, stage_ip_certificate(source, binary)
    else:
        print("未检测到可用的本机证书，将使用 Certbot 签发。")
        cert, key = issue_domain(domain, args.email)
        managed = True
    source = {"domain": domain, "cert": str(cert), "key": str(key), "managed": managed}
    return source, stage_certificate(source, binary, skip_unchanged=True)


def renewal_directories():
    return [Path("/etc") / part for part in ("periodic/daily", "periodic/15min", "periodic/hourly", "cron.d")]


def configure_renewal(source):
    managed = source["managed"]
    cert = Path(source["cert"])
    lineage = ETC / "lineage"
    old = json.loads(TLS_SOURCE.read_text()) if TLS_SOURCE.exists() else {}
    ip_managed = source.get("issuer") == "ip-acme"
    if managed and not ip_managed:
        ensure("certbot")
    # Leave unrelated deploy hooks untouched. The timer also covers missed hooks,
    # external ACME clients, or a Certbot installation outside the usual layout.
    if cert.parent.parent == LIVE:
        if (not HOOK.exists() and not HOOK.is_symlink()) or owns_hook(old):
            atomic(lineage, str(cert.parent) + "\n")
            atomic(HOOK, (CURRENT / "renew.sh").read_bytes(), 0o700)
            source["hook_sha256"] = digest(HOOK)
    else:
        if owns_hook(old):
            unlink(HOOK)
        unlink(lineage)
    atomic(TLS_SOURCE, json.dumps(source))
    cmd = f"{sys.executable} -I /opt/singui/current/installer.py sync-tls --scheduled"
    interval = "hourly" if ip_managed else ("daily" if managed else "15min")
    if INIT == "systemd":
        atomic(
            SYSTEMD / "singui-renew.service",
            f"""[Unit]
Description=Update SingUI certificate
After=network-online.target
[Service]
Type=oneshot
ExecStart={cmd}
""",
            0o644,
        )
        schedule = "OnCalendar=*-*-* 03,15:00:00\nRandomizedDelaySec=1h" if managed else "OnCalendar=*:0/15"
        if ip_managed:
            schedule = "OnCalendar=hourly\nRandomizedDelaySec=10m"
        atomic(
            SYSTEMD / "singui-renew.timer",
            f"""[Unit]
Description=Check SingUI certificate
[Timer]
{schedule}
Persistent=true
[Install]
WantedBy=timers.target
""",
            0o644,
        )
        reload_services()
        run("systemctl", "enable", "singui-renew.timer")
        run("systemctl", "restart", "singui-renew.timer")
        return

    periodic = Path("/etc/periodic") / interval
    if periodic.is_dir():
        atomic(periodic / "singui-renew", "#!/bin/sh\nexec " + cmd + "\n", 0o755)
        if INIT == "openrc" and shutil.which("apk") and not service_path("crond").exists():
            ensure("/etc/init.d/crond", "busybox-openrc")
    else:
        if not (shutil.which("cron") or shutil.which("crond")):
            if shutil.which("apt-get"):
                ensure("cron")
            else:
                ensure("crond", "cronie")
        schedule = "37 *" if ip_managed else ("37 3,15" if managed else "*/15 *")
        atomic(Path("/etc/cron.d/singui-renew"), f"{schedule} * * * root {cmd}\n", 0o644)
    # Some systems only provide a subset of the periodic directories.
    # Remove the previous schedule even when changing to cron.d.
    active_dir = periodic if periodic.is_dir() else Path("/etc/cron.d")
    for directory in renewal_directories():
        if directory != active_dir:
            unlink(directory / "singui-renew")
    for scheduler in ("cron", "crond", "cronie"):
        if service_path(scheduler).exists():
            active, enabled = status(scheduler)
            if not enabled:
                service(scheduler, "enable")
            if not active:
                service(scheduler, "start")
            break
    else:
        print("已安装证书同步计划，请确保系统 cron 服务运行。")


def owns_hook(source):
    if not HOOK.is_file() or HOOK.is_symlink():
        return False
    if source:
        return source.get("hook_sha256") == digest(HOOK)
    # Before v0.0.4alpha the deploy hook was recorded only by its lineage.
    return (ETC / "lineage").is_file() and b"base=/etc/singui\n" in HOOK.read_bytes()


def sync_certificate(scheduled):
    os.environ["PATH"] = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
    if not TLS_SOURCE.is_file():
        fail("未配置 HTTPS 证书，请先运行 singui domain。")
    source = json.loads(TLS_SOURCE.read_text())
    if source.get("issuer") == "ip-acme":
        deploy_certificate(stage_ip_certificate(source, CURRENT / "singui"))
        return
    if scheduled and source["managed"]:
        renewed = run("certbot", "renew", "--quiet", "--cert-name", "singui-" + source["domain"], check=False)
        # Another Certbot instance may have rotated the files despite a lock conflict.
        deploy_certificate(stage_certificate(source, CURRENT / "singui", skip_unchanged=True))
        renewed.check_returncode()
        return
    deploy_certificate(stage_certificate(source, CURRENT / "singui", skip_unchanged=True))


def activate(folder):
    link = BASE / ("current-" + secrets.token_hex(8))
    link.symlink_to(folder)
    link.replace(CURRENT)


def ready(host, port, prefix, mode):
    if mode == "https":
        display = "[" + host + "]" if ":" in host else host
        loop = "[::1]" if ":" in host else "127.0.0.1"
        url = f"https://{display}:{port}{prefix}/ready"
        opts = ["--connect-to", f"{display}:{port}:{loop}:{port}"]
    else:
        loop = "[::1]" if ":" in host else "127.0.0.1"
        url = f"http://{loop}:{port}{prefix}/ready"
        opts = []
    for _ in range(35):
        if output("curl", "-q", "-fsS", "--noproxy", "*", "--max-time", "2", *opts, url) == "ready":
            return
        time.sleep(1)
    fail("面板或内核未通过启动检查，请检查服务日志。")


def save_service(name):
    path = service_path(name)
    return path.read_bytes() if path.exists() else None


def unlink(path):
    with contextlib.suppress(FileNotFoundError):
        path.unlink()


def original_state(manifest):
    if manifest["enabled"]:
        service(ORIGINAL, "enable")
    if manifest["active"]:
        service(ORIGINAL, "start")
        time.sleep(1)
        if not status(ORIGINAL)[0]:
            fail("原服务未能正常启动，请检查原服务日志。")


def save_node_key(key):
    digest_hex = hashlib.sha256(key.encode()).hexdigest() if key else ""
    atomic(NODE_KEY, json.dumps({"Digest": digest_hex}), 0o640, pwd.getpwnam("singui").pw_gid)


def manage_node_key(action):
    if not META.is_file() or not json.loads(META.read_text()).get("client_only"):
        fail("此命令仅适用于 client-only 子节点。")
    if action == "remove":
        save_node_key("")
        print("API Key 已撤销。远程管理已停用，入站和订阅继续运行。")
        return
    port, prefix, host = RECORD.read_text().split()
    display = "[" + host + "]" if ":" in host else host
    key = "sui_" + secrets.token_urlsafe(32)
    save_node_key(key)
    print(f"https://{display}:{port}{prefix}/")
    print("API Key", key)
    print("原密钥已失效。新密钥长期有效，仅显示一次，请及时更新管理端。")


def read_access():
    parts = RECORD.read_text().strip().split()
    if (
        len(parts) not in (2, 3)
        or not re.fullmatch("/[a-f0-9]{32}", parts[1])
        or not 1024 <= int(parts[0]) <= 65535
    ):
        fail("安装记录无效")
    port, prefix = int(parts[0]), parts[1]
    previous = parts[2] if len(parts) == 3 else ""
    return port, prefix, previous


def panel_command(mode, host, port, prefix, client):
    listen = "127.0.0.1" if mode == "local" else ("[::]" if ":" in host else "0.0.0.0")
    tls = ["-tls-cert", ETC / "tls/cert.pem", "-tls-key", ETC / "tls/key.pem"] if mode == "https" else []
    cmd = [
        CURRENT / "singui",
        "-listen",
        f"{listen}:{port}",
        "-base-path",
        prefix,
        "-core",
        CURRENT / "sing-box",
        "-domain",
        host,
        *tls,
    ]
    if client:
        cmd.extend(["-client-only", NODE_KEY])
    return cmd


def check_certificate_source(cert, key):
    # A deployed copy is replaced on rotation. It cannot be its own source.
    for path in (cert, key):
        resolved = path.resolve()
        if (ETC / "tls" in path.parents or
                (resolved.parent.parent == ETC and resolved.parent.name.startswith("pair."))):
            fail("请选择原始证书和私钥，不能使用 SingUI 部署后的副本作为续期来源。")


def select_existing(host, previous, binary):
    candidates = list(tls_candidates())
    if previous and previous.get("issuer") != "ip-acme":
        candidates.append((Path(previous["cert"]), Path(previous["key"])))
    matches = sorted(valid_certificates(binary, host, dict.fromkeys(candidates)), reverse=True)
    if matches:
        for number, ((_, expiry), (cert, key)) in enumerate(matches, 1):
            date = time.strftime("%Y-%m-%d", time.gmtime(expiry))
            print(f"{number}. {cert} · 到期 {date} UTC\n   {key}")
        selection = ask("选择证书编号（默认 1），或输入 M 指定文件路径：").lower() or "1"
        if selection != "m":
            if not selection.isdecimal() or not 1 <= int(selection) <= len(matches):
                fail("证书编号无效。")
            return matches[int(selection) - 1][1]
    else:
        print("未检测到匹配证书，请手动指定文件路径。")
    cert = Path(ask("完整 PEM 证书链的绝对路径："))
    key = Path(ask("未加密私钥的绝对路径："))
    return find_certificate(binary, host, (cert, key))


def prepare_access_tls(host):
    binary = CURRENT / "singui"
    previous = json.loads(TLS_SOURCE.read_text()) if TLS_SOURCE.is_file() else {}
    if ip_literal(host) is not None:
        if not public_ip(ip_literal(host)):
            fail("自动签发需要可从公网访问的 IPv4 或 IPv6 地址。")
        source = ip_source(host, previous.get("email"))
        if previous.get("issuer") == "ip-acme" and previous["domain"] == host:
            score = tls_score(binary, host, source["cert"], source["key"])
            if score and score[1] > time.time() + 48 * 3600:
                return source, stage_certificate(source, binary)
        with issue_ip(source, binary) as issued:
            return source, stage_certificate(issued, binary)

    choice = ask("1. 选择已有证书或指定文件路径\n2. 通过 Certbot 自动申请并续期\n请选择 1 或 2：")
    if choice == "1":
        cert, key = select_existing(host, previous, binary)
        check_certificate_source(cert, key)
        managed = (previous.get("managed", False) and previous.get("domain") == host
                   and cert == LIVE / ("singui-" + host) / "fullchain.pem"
                   and key == cert.parent / "privkey.pem")
    elif choice == "2":
        cert, key = issue_domain(host, None)
        managed = True
    else:
        fail("未选择证书，已取消。")
    source = {"domain": host, "cert": str(cert), "key": str(key), "managed": managed}
    return source, stage_certificate(source, binary)


def save_access_files():
    # Only files SingUI can replace. Leave third-party Certbot hooks alone.
    files = [RECORD, service_path("singui"), TLS_SOURCE, ETC / "lineage"]
    source = json.loads(TLS_SOURCE.read_text()) if TLS_SOURCE.is_file() else {}
    if owns_hook(source) or not (HOOK.exists() or HOOK.is_symlink()):
        files.append(HOOK)
    if INIT == "systemd":
        files.extend([SYSTEMD / "singui-renew.service", SYSTEMD / "singui-renew.timer"])
    else:
        files.extend(directory / "singui-renew" for directory in renewal_directories())
    saved = {}
    for path in files:
        if path.is_symlink():
            fail("无法安全更新符号链接 " + str(path))
        saved[path] = (path.read_bytes(), stat.S_IMODE(path.stat().st_mode)) if path.exists() else None
    return saved


def renewal_timer_state():
    if INIT == "systemd":
        timer = "singui-renew.timer"
        return (output("systemctl", "is-active", timer) == "active",
                output("systemctl", "is-enabled", timer) == "enabled")


def restore_access_files(saved, timer_state):
    timer = "singui-renew.timer"
    if timer_state and not timer_state[1]:
        run("systemctl", "disable", "--now", timer, check=False, stderr=DEVNULL)
    for path, snapshot in saved.items():
        if snapshot is None:
            unlink(path)
        elif not path.is_file() or path.read_bytes() != snapshot[0]:
            atomic(path, *snapshot)
    reload_services()


def restore_renewal_timer(timer_state):
    # The previous panel must already be restored if the scheduler fails again.
    if not timer_state:
        return
    timer = "singui-renew.timer"
    try:
        if timer_state[1]:
            run("systemctl", "enable", timer)
        if timer_state[0]:
            run("systemctl", "restart", timer)
        elif timer_state[1]:
            run("systemctl", "stop", timer)
    except (OSError, subprocess.SubprocessError) as exc:
        print("恢复自动续期任务失败，请检查定时器。", exc, file=sys.stderr)


def apply_access(host, port, prefix, client, source, staged):
    saved = save_access_files()
    old = active_pair()
    if not old and (ETC / "tls").exists():
        fail("证书目录不是 SingUI 管理的链接，未修改现有服务。")
    running = status("singui")[0]
    timer_state = renewal_timer_state()
    # Treat terminal disconnects like Ctrl+C, including during service restart.
    for sig in (signal.SIGHUP, signal.SIGTERM):
        signal.signal(sig, signal.default_int_handler)
    changed = False
    try:
        # The install lock prevents hooks and timers from consuming the
        # new source before the service and its access record are committed.
        configure_renewal(source)
        changed = True
        if running:
            service("singui", "stop")
        switch_pair(staged)
        write_service("singui", panel_command("https", host, port, prefix, client), DATA, True)
        reload_services()
        service("singui", "start")
        ready(host, port, prefix, "https")
        atomic(RECORD, f"{port} {prefix} {host}\n")
    except BaseException:
        for sig in (signal.SIGINT, signal.SIGHUP, signal.SIGTERM):
            signal.signal(sig, signal.SIG_IGN)
        print("切换未完成，正在恢复原访问配置。", file=sys.stderr)
        if changed:
            service("singui", "stop", False)
            switch_pair(old)
        restore_access_files(saved, timer_state)
        if changed and running:
            service("singui", "start")
        restore_renewal_timer(timer_state)
        raise
    discard_pair(old)


def change_domain():
    if not (RECORD.is_file() and META.is_file() and service_path("singui").is_file()
            and (CURRENT / "singui").is_file() and (DATA / "singui.db").is_file()):
        fail("未找到完整的 SingUI 安装，已取消。")
    port, prefix, previous = read_access()
    client = bool(json.loads(META.read_text()).get("client_only"))
    if client and not NODE_KEY.is_file():
        fail("子节点密钥文件缺失，请先修复安装。")
    print("当前面板地址", previous or "仅限本机", "· 端口", port)
    if not previous:
        print("切换后将对外监听 HTTPS，请检查防火墙。")
    print("切换会短暂重启面板和内核。共用面板证书的入站也会使用新证书，请核对原域名和 SNI。")
    print("自动签发需同意 Let's Encrypt 服务条款，确保公网 TCP 80 可达且空闲。")
    args = argparse.Namespace(domain=None, ip=None, local=False, accept_http_risk=False)
    _, host = access(args, None)
    source, staged = prepare_access_tls(host)
    try:
        apply_access(host, port, prefix, client, source, staged)
    finally:
        discard_pair(staged)
    display = "[" + host + "]" if ":" in host else host
    print(f"已通过本机 HTTPS 检查。新访问地址\nhttps://{display}:{port}{prefix}/")
    if source["managed"]:
        print("已配置自动续期，请保持 TCP 80 可用。")
    else:
        print("请保持原证书的续期任务运行，SingUI 会自动同步。")
    if client:
        print("请在管理端更新子节点地址并重新填写现有 API Key。")
    print("原端口、子目录和用户配置已保留。请核对订阅地址及关联入站。")


def owns_cli(meta):
    return (CLI.is_file() and not CLI.is_symlink() and meta.get("cli_sha256")
            and digest(CLI) == meta["cli_sha256"])


def remove_legacy_commands(client):
    for action in (("uninstall", "apikey") if client else ("uninstall",)):
        path = Path("/usr/local/sbin/singui-" + action)
        if path.is_file() and not path.is_symlink() and path.read_bytes() == LEGACY_COMMAND.format(action).encode():
            unlink(path)


def install(args):
    global ORIGINAL, STANDALONE, KEEP
    upgrade = RECORD.is_file()
    target = os.environ.get("SINGUI_UPDATE_TARGET", "")
    if target:
        if (not upgrade or not META.is_file()
                or output(CURRENT / "singui", "-panel-version") != os.environ.get("SINGUI_UPDATE_FROM")
                or output(ROOT / "singui", "-panel-version") != target):
            fail("更新版本或安装记录不匹配，已取消。")
    previous = None
    meta = {}
    if upgrade:
        port, prefix, previous = read_access()
        if META.exists():
            meta = json.loads(META.read_text())
            load_backup(meta)
        if args.config or args.core:
            fail("升级只复用现有版本和数据库，不能覆盖导入。")
    elif any(p.exists() for p in [DATA / "singui.db", CURRENT, service_path("singui"), META]):
        fail("发现其他 SingUI 安装，拒绝覆盖。")
    if CLI.is_symlink() or (CLI.exists() and not owns_cli(meta)):
        fail("命令路径已被其他程序占用或已被修改，未覆盖 " + str(CLI))
    previous_cli = CLI.read_bytes() if CLI.is_file() else None
    previous_meta = META.read_bytes() if META.is_file() else None
    previous_updater = save_service(UPDATER)
    if previous_updater is not None and not meta.get("updater"):
        fail("更新服务名称已被其他服务占用。")
    ensure("curl")
    client = args.client_only or args.role == "client-only"
    if upgrade:
        if NODE_KEY.exists() and not meta.get("client_only"):
            fail("子节点密钥与安装记录不匹配，已停止升级。")
        if client and not meta.get("client_only"):
            fail("本机已安装完整面板，不能通过升级切换到子节点模式。")
        client = bool(meta.get("client_only"))
    if args.rotate_key and not (client and upgrade):
        fail("--rotate-key 仅适用于已安装的子节点。")
    if client and (args.local or args.accept_http_risk):
        fail("子节点必须使用域名或 IP 的 HTTPS 证书。")
    mode, host = access(args, previous)
    if client and mode != "https":
        fail("子节点仅支持 HTTPS。")
    key_file = NODE_KEY
    if client and upgrade and not args.rotate_key and not key_file.is_file():
        fail("子节点密钥文件缺失，请使用 client-only --rotate-key 生成新密钥。")
    if args.email and (mode != "https" or not re.fullmatch(r"[\w.+-]+@[\w.-]+\.[a-zA-Z]+", args.email)):
        fail("请检查 HTTPS 地址及邮箱参数")
    if bool(args.tls_cert) != bool(args.tls_key) or (args.tls_cert and mode != "https"):
        fail("请在 HTTPS 模式下同时指定 --tls-cert 和 --tls-key。")
    active, enabled = False, False
    if upgrade:
        core = (CURRENT / "sing-box").resolve()
        files, work = [], DATA
        if not core.is_file():
            fail("已安装的 SingUI 内核丢失，请从备份恢复，未替换现有版本。")
    else:
        if any(status("sing-box-retained")) and (Path("/opt/sing-box-retained/config.json")).is_file():
            STANDALONE = "sing-box-retained"
            KEEP = Path("/opt") / STANDALONE
        if service_path(STANDALONE).exists() and (KEEP / "config.json").is_file():
            if any(status(ORIGINAL)):
                fail("检测到多套独立服务，请先确认需要接管的实例。")
            ORIGINAL = STANDALONE
        active, enabled = status(ORIGINAL)
        core, files, work = discover(args, active)
        if core and not args.core_version:
            print("将复用本地内核", core)
        for f in files:
            print("将导入配置", f)
        if active or enabled:
            print("检测到独立 sing-box 服务。接管将停止原服务、取消原自启动并短暂中断连接。卸载可恢复。")
            if not args.takeover and ask("确认接管请输入 YES（默认取消）：") != "YES":
                fail("已取消，原服务未改变。")
        prefix = "/" + secrets.token_hex(16)
    if core:
        st = core.stat()
        if st.st_uid != 0 or st.st_mode & 0o022 or not os.access(str(core), os.X_OK):
            fail("本地内核须由 root 持有、不可由其他用户写入且可执行，未下载替换。")
    user = account()
    release = Path(tempfile.mkdtemp(prefix="panel-", dir=str(BASE / "releases")))
    release.chmod(0o755)
    for source in (ROOT / "singui", ROOT / "scripts/installer.py", ROOT / "scripts/renew.sh"):
        shutil.copyfile(str(source), str(release / source.name))
        (release / source.name).chmod(0o755 if source.name == "singui" else 0o644)
    expected = ""
    if not meta:
        # A 0.0.1alpha installation has no pre-panel inventory. Preserve its core and database.
        backup = (
            snapshot(core, files, active, enabled) if not upgrade else snapshot(None, [], False, False)
        )
        meta = {
            "backup": backup,
            "legacy": upgrade,
            "manifest_sha256": digest(Path(backup) / "manifest.json"),
        }
    meta["client_only"] = client
    meta["updater"] = True
    if core and not args.core_version:
        # Use the verified snapshot where possible, even if a package upgrade races installation.
        source = Path(meta["backup"]) / "00000000" if not upgrade else core
        shutil.copyfile(str(source), str(release / "sing-box"))
        (release / "sing-box").chmod(0o755)
        if (core.parent / "LICENSE.sing-box").is_file():
            shutil.copyfile(str(core.parent / "LICENSE.sing-box"), str(release / "LICENSE.sing-box"))
    else:
        with tempfile.TemporaryDirectory() as tmp:
            expected = get_core(release, Path(tmp), args.core_version)
    first = (
        as_user(release / "sing-box", "version", stdout=subprocess.PIPE, timeout=10)
        .stdout.decode()
        .partition("\n")[0]
    )
    match = re.fullmatch(r"sing-box version (\d+\.\d+\.\d+)", first.strip())
    if not match or expected and match[1] != expected:
        fail("检测到非正式版或版本不匹配，未替换本地内核。")
    version = match[1]
    print("使用 sing-box", version)
    if tuple(map(int, version.split("."))) < (1, 14, 0):
        print("兼容模式：此版本不提供计量 API，不支持流量配额和连接统计。")
    seed = []
    reserved = set()
    if files:
        offset = 1 if core else 0
        sources = [Path(meta["backup"]) / f"{i:08d}" for i in range(offset, offset + len(files))]
        converted = run(
            release / "singui",
            "-import-config",
            "-domain",
            host,
            "-core-directory",
            work,
            "--",
            *sources,
            stdout=subprocess.PIPE,
        ).stdout
        if len(converted) > 4 * 1024 * 1024:
            fail("原配置超出面板编辑上限，请先精简配置。")
        config = json.loads(converted)
        reserved.update(i["Port"] for i in config["Inbounds"])
        native = config.get("Native") or {}
        reserved.update(i.get("listen_port") for i in native.get("Inbounds") or [])
        atomic(release / "import.json", converted, 0o640, user.pw_gid)
        seed = ["-seed", release / "import.json"]
    if not upgrade:
        port = new_port(":" in host, reserved)
    # Check as the service identity before touching the existing service.
    as_user(release / "singui", "-check-core", "-core", release / "sing-box", *seed, timeout=30)
    bootstrap = ETC / "bootstrap"
    if not (DATA / "singui.db").exists() and not bootstrap.exists():
        atomic(bootstrap, "SINGUI_PASSWORD=" + secrets.token_hex(16) + "\n", 0o640, user.pw_gid)
    old = CURRENT.resolve() if CURRENT.exists() else None
    old_service = save_service("singui")
    old_active, old_enabled = status("singui")
    cmd = panel_command(mode, host, port, prefix, client)
    api_key = ""
    old_key = None
    if client:
        if not upgrade or args.rotate_key:
            api_key = "sui_" + secrets.token_urlsafe(32)
            if upgrade and key_file.is_file():
                old_key = key_file.read_bytes()
    if seed:
        cmd.extend(["-seed", CURRENT / "import.json"])
    updater_changed = False
    takeover = False
    switched = False
    staged = old_pair = saved_access = None
    renewal_changed = False
    if mode == "https":
        old_pair = active_pair()
        if upgrade:
            saved_access = save_access_files()
            timer_state = renewal_timer_state()
        tls_source, staged = certificate(host, args, release / "singui")
    try:
        if active:
            service(ORIGINAL, "stop")
            takeover = True
        if enabled:
            service(ORIGINAL, "disable")
            takeover = True
        switched = True
        if staged:
            switch_pair(staged)
        if api_key:
            save_node_key(api_key)
        write_service("singui", cmd, DATA, True)
        activate(release)
        reload_services()
        service("singui", "enable")
        service("singui", "restart" if old_active else "start")
        ready(host, port, prefix, mode)
        # An in-panel upgrade runs inside the update service. It will exec
        # the new binary itself after the installer exits.
        if not target:
            active_updater = status(UPDATER)[0] if previous_updater else False
            updater_changed = True
            write_service(UPDATER, [CURRENT / "singui", "-update-service"], "/")
            reload_services()
            service(UPDATER, "enable")
            service(UPDATER, "restart" if active_updater else "start")
            for _ in range(50):
                if UPDATE_SOCKET.is_socket():
                    with contextlib.suppress(OSError), socket.socket(socket.AF_UNIX) as test:
                        test.settimeout(1)
                        test.connect(str(UPDATE_SOCKET))
                        break
                time.sleep(.1)
            else:
                fail("更新服务未能启动。")
        if seed:
            # Once imported, future restarts rely exclusively on the database.
            write_service("singui", cmd[:-2], DATA, True)
            reload_services()
        if mode == "https":
            renewal_changed = True
            configure_renewal(tls_source)
        if not CLI.parent.is_dir():
            CLI.parent.mkdir(parents=True)
            CLI.parent.chmod(0o755)
        cli = (ROOT / "scripts/cli.sh").read_bytes()
        meta["cli_sha256"] = hashlib.sha256(cli).hexdigest()
        atomic(CLI, cli, 0o755)
        atomic(META, json.dumps(meta))
        address = host if mode == "https" else ("ip:" + host if mode == "ip" else "")
        atomic(RECORD, f"{port} {prefix} {address}\n")
    except BaseException:
        if updater_changed:
            service(UPDATER, "stop", False)
            unlink(UPDATE_SOCKET)
            if previous_updater:
                atomic(service_path(UPDATER), previous_updater, 0o644 if INIT == "systemd" else 0o755)
            else:
                service(UPDATER, "disable", False)
                unlink(service_path(UPDATER))
        if switched:
            service("singui", "stop", False)
            if staged and active_pair() == staged:
                switch_pair(old_pair)
            if api_key:
                if old_key is not None:
                    atomic(key_file, old_key, 0o640, user.pw_gid)
                else:
                    unlink(key_file)
            if not old_enabled:
                service("singui", "disable", False)
            if old:
                activate(old)
            else:
                unlink(CURRENT)
            if old_service:
                atomic(service_path("singui"), old_service, 0o644 if INIT == "systemd" else 0o755)
            else:
                unlink(service_path("singui"))
            if saved_access and renewal_changed:
                restore_access_files(saved_access, timer_state)
            else:
                reload_services()
            if old_active:
                service("singui", "start", False)
            if updater_changed and previous_updater and active_updater:
                service(UPDATER, "start", False)
        if takeover:
            original_state({"active": active, "enabled": enabled})
        if not upgrade and DATA.exists():
            if mode == "https" and TLS_SOURCE.exists():
                disable_renewal()
            failed = Path(tempfile.mkdtemp(prefix="failed-", dir=str(BACKUPS)))
            for path in (DATA, ETC):
                if path.exists():
                    shutil.move(str(path), str(failed / path.name if path == DATA else failed / "etc"))
            print("安装未完成，保留现场于", failed)
        if upgrade and META.is_file() and META.read_bytes() != previous_meta:
            if previous_meta is None:
                unlink(META)
            else:
                atomic(META, previous_meta)
        if previous_cli is not None:
            atomic(CLI, previous_cli, 0o755)
        elif owns_cli(meta):
            unlink(CLI)
        if saved_access and renewal_changed:
            restore_renewal_timer(timer_state)
        raise
    finally:
        discard_pair(staged)
    # Only retire the previous TLS snapshot after the upgrade has committed.
    discard_pair(old_pair)
    if upgrade:
        remove_legacy_commands(client)
    if seed:
        # The database now holds the imported configuration. The seed is only read on first use.
        unlink(release / "import.json")
    scheme = "https" if mode == "https" else "http"
    display = "[" + host + "]" if ":" in host else host
    print(f"\nSingUI 已启动 · sing-box {version}\n{scheme}://{display}:{port}{prefix}/")
    if client:
        unlink(bootstrap)
        if api_key:
            print("API Key", api_key)
            print("请将上方 HTTPS 地址和 API Key 保存到管理端的「节点管理」。密钥具有配置权限，长期有效，仅显示一次。")
        else:
            print("保留子节点地址和密钥状态。")
        print("撤销密钥可运行 sudo singui apikey remove，生成新密钥可运行 sudo singui apikey regenerate。")
    elif bootstrap.exists():
        print("管理员 admin")
        print("初始密码", bootstrap.read_text().strip().partition("=")[2])
        bootstrap.unlink()
    else:
        print("保留现有管理员用户名、密码、访问方式和配置。")
    if mode == "local":
        print(f"仅限本机。远程请使用 ssh -L {port}:127.0.0.1:{port} user@server")
    elif mode == "ip":
        print("不推荐 IP 明文访问，账号、会话和配置可能被截获。请将防火墙限制到可信来源。")
    else:
        if tls_source["managed"]:
            print(f"请放行 TCP 80 和 {port}，已配置证书自动续期。")
        else:
            print(f"请放行 TCP {port}。证书由原工具续期，请保持其续期任务运行。SingUI 会自动同步，无需重启。")
    print("运行 singui 查看所有命令，更换访问域名请运行 sudo singui domain。")


def disable_renewal():
    if INIT == "systemd" and (SYSTEMD / "singui-renew.timer").exists():
        run("systemctl", "disable", "--now", "singui-renew.timer")
        unlink(SYSTEMD / "singui-renew.timer")
        unlink(SYSTEMD / "singui-renew.service")
    source = json.loads(TLS_SOURCE.read_text()) if TLS_SOURCE.exists() else {}
    if owns_hook(source):
        unlink(HOOK)
    for directory in renewal_directories():
        unlink(directory / "singui-renew")


def standalone_tls(raw):
    # Only copy the two known panel files. Never read arbitrary paths supplied
    # by the exported configuration with the installer's root privileges.
    files = {}
    if str(ETC / "tls").encode() not in raw:
        return raw, files
    config = json.loads(raw)
    for inbound in config.get("inbounds") or []:
        tls = inbound.get("tls")
        if not isinstance(tls, dict):
            continue
        for field, name in (("certificate_path", "cert.pem"), ("key_path", "key.pem")):
            path = ETC / "tls" / name
            if tls.get(field) == str(path):
                if not safe_tls_path(path):
                    fail("面板证书文件不可用，已取消卸载。")
                dest = KEEP / name
                files[dest] = path.read_bytes()
                tls[field] = str(dest)
    return json.dumps(config, ensure_ascii=False).encode(), files


def uninstall(args):
    global ORIGINAL, STANDALONE, KEEP
    if not (RECORD.exists() and META.exists() and CURRENT.is_dir()):
        fail("未找到完整安装记录，已取消。")
    meta = json.loads(META.read_text())
    folder, manifest = load_backup(meta)
    ORIGINAL = manifest.get("service", "sing-box")
    if ORIGINAL not in ("sing-box", "sing-box-standalone", "sing-box-retained"):
        fail("备份中的服务名称无效。")
    if ORIGINAL == STANDALONE:
        STANDALONE = "sing-box-retained"
        KEEP = Path("/opt") / STANDALONE
    if not args.restore and not args.keep:
        print("1. 恢复安装前的 sing-box 版本、配置和服务状态（原来没有则移除面板内核）")
        print("2. 保留当前版本和生效配置，改用独立服务。卸载后不再执行配额或到期检查。")
        mode = ask("请选择 1 或 2，其他输入取消：")
        if mode not in ("1", "2"):
            fail("已取消卸载")
        args.restore = mode == "1"
    if args.restore and meta["legacy"]:
        fail("旧版安装前未创建备份，不能还原到未知状态。可选择保留当前版本。")
    if args.restore and manifest["init"] != INIT:
        fail("服务管理器已改变，请手动核对原服务。")
    if not args.restore and (KEEP.exists() or KEEP.is_symlink() or service_path(STANDALONE).exists()):
        fail("独立服务路径已存在，未覆盖。")
    if status(ORIGINAL)[0]:
        fail("检测到另一个 sing-box 服务已运行，请先核对，避免覆盖。")
    panel_active, panel_enabled = status("singui")
    archive = Path(tempfile.mkdtemp(prefix="removed-", dir=str(BACKUPS)))
    new_service = False
    restored = False
    if panel_active:
        service("singui", "stop")
    try:
        if args.restore:
            restore_files(folder, manifest)
            restored = True
            original_state(manifest)
        else:
            # Export after a clean stop, so that the quota snapshot is current.
            result = as_user(
                CURRENT / "singui",
                "-export-config",
                "-core",
                CURRENT / "sing-box",
                "-db",
                DATA / "singui.db",
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
            )
            if result.stderr.strip() not in (b"stopped", b"running"):
                fail("无法确认当前内核运行状态")
            config, tls_files = standalone_tls(result.stdout)
            if any(str(path).encode() + b"/" in config for path in (DATA, ETC, BASE)):
                fail(
                    "当前配置引用 SingUI 目录中的资源。请先将这些资源移至独立目录并更新路径，防止卸载后丢失。"
                )
            running = result.stderr.strip() == b"running"
            user = pwd.getpwnam("singui")
            KEEP.mkdir(mode=0o755)
            new_service = True
            KEEP.chmod(0o755)
            shutil.copyfile(str(CURRENT / "sing-box"), str(KEEP / "sing-box"))
            (KEEP / "sing-box").chmod(0o755)
            if (CURRENT / "LICENSE.sing-box").exists():
                shutil.copyfile(str(CURRENT / "LICENSE.sing-box"), str(KEEP / "LICENSE.sing-box"))
            for dest, content in tls_files.items():
                atomic(dest, content, 0o640, user.pw_gid)
            atomic(KEEP / "config.json", config, 0o640, user.pw_gid)
            work = KEEP / "data"
            work.mkdir()
            os.chown(str(work), user.pw_uid, user.pw_gid)
            as_user(KEEP / "sing-box", "check", "-c", KEEP / "config.json", timeout=20)
            write_service(STANDALONE, [KEEP / "sing-box", "run", "-c", KEEP / "config.json"], work)
            reload_services()
            if running:
                service(STANDALONE, "enable")
                service(STANDALONE, "start")
                time.sleep(2)
                if not status(STANDALONE)[0]:
                    fail("独立服务启动失败")
        if panel_enabled:
            service("singui", "disable")
        if meta.get("updater"):
            service(UPDATER, "stop", False)
            service(UPDATER, "disable")
        if TLS_SOURCE.is_file() or (ETC / "lineage").is_file():
            disable_renewal()
    except BaseException:
        if new_service:
            if service_path(STANDALONE).exists():
                service(STANDALONE, "stop", False)
                service(STANDALONE, "disable", False)
                unlink(service_path(STANDALONE))
            shutil.move(str(KEEP), str(archive / "failed-standalone"))
            reload_services()
        if restored:
            if manifest["active"]:
                service(ORIGINAL, "stop", False)
            if manifest["enabled"]:
                service(ORIGINAL, "disable", False)
        if panel_enabled:
            service("singui", "enable", False)
        if panel_active:
            service("singui", "start", False)
        if meta.get("updater"):
            service(UPDATER, "enable", False)
            service(UPDATER, "start", False)
        raise
    unlink(service_path("singui"))
    if meta.get("updater"):
        unlink(service_path(UPDATER))
        unlink(UPDATE_SOCKET)
    reload_services()
    if owns_cli(meta):
        unlink(CLI)
    # Preserve private data for recovery. Never recursively delete an existing installation.
    for name, path in [("data", DATA), ("etc", ETC), ("program", BASE)]:
        shutil.move(str(path), str(archive / name))
    print("SingUI 已卸载，面板数据已归档到", archive)
    if args.restore:
        print("已还原安装前的内核、配置和服务状态。")
    else:
        print("已保留当前内核和有效配置：", KEEP / "config.json")
        if tls_files:
            print("入站使用的面板证书已复制到", KEEP, "，请自行配置证书续期和同步。")
        print("独立服务", STANDALONE, "已启动" if running else "保持停止")
        print("面板配额、到期检查及订阅入口不再运行。")


def main():
    global INIT
    os.umask(0o077)
    if len(sys.argv) < 2 or sys.argv[1] not in ("install", "uninstall", "apikey", "sync-tls", "renew", "domain"):
        fail("请执行 singui 查看命令列表。")
    parser = argparse.ArgumentParser(prog="singui " + sys.argv[1], allow_abbrev=False)
    if sys.argv[1] == "install":
        group = parser.add_mutually_exclusive_group()
        parser.add_argument("role", nargs="?", choices=["client-only"])
        parser.add_argument("--client-only", action="store_true")
        parser.add_argument("--rotate-key", action="store_true")
        group.add_argument("--domain")
        group.add_argument("--ip")
        group.add_argument("--local", action="store_true")
        parser.add_argument("--email")
        parser.add_argument("--tls-cert", type=Path)
        parser.add_argument("--tls-key", type=Path)
        parser.add_argument("--core", type=Path)
        parser.add_argument("--core-version")
        parser.add_argument("--config", action="append", type=Path)
        parser.add_argument("--accept-http-risk", action="store_true")
        parser.add_argument("--takeover", action="store_true")
    elif sys.argv[1] == "domain":
        parser.description = "交互式更换面板 HTTPS 域名或 IP 证书，保留端口和子目录。"
    elif sys.argv[1] == "apikey":
        parser.add_argument("action", choices=["remove", "regenerate"])
    elif sys.argv[1] == "sync-tls":
        parser.description = "从已配置的来源同步面板证书。"
        parser.add_argument("--scheduled", action="store_true", help=argparse.SUPPRESS)
    elif sys.argv[1] == "renew":
        parser.description = "检查托管证书并按需续期，外部证书仅同步。"
    elif sys.argv[1] == "uninstall":
        group = parser.add_mutually_exclusive_group()
        group.add_argument("--restore", action="store_true")
        group.add_argument("--keep", action="store_true")
    args = parser.parse_args(sys.argv[2:])
    if sys.argv[1] == "install" and args.core_version is not None:
        if args.core or not re.fullmatch(r"latest|[0-9]+\.[0-9]+\.[0-9]+", args.core_version):
            fail("请指定正式版内核版本号或 latest，不能同时指定 --core。")
    if os.geteuid() != 0:
        fail("请使用 sudo 或 root 运行。")
    if sys.argv[1] not in ("sync-tls", "renew", "apikey"):
        INIT = init_type()
    with open("/run/singui-install.lock", "a") as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            if sys.argv[1] == "sync-tls":
                # The Certbot deploy hook runs inside the renewal lock.
                if args.scheduled or os.environ.get("RENEWED_LINEAGE"):
                    return
            fail("安装、更新或证书操作正在运行，请稍后重试。")
        if sys.argv[1] == "install":
            install(args)
        elif sys.argv[1] == "domain":
            change_domain()
        elif sys.argv[1] == "apikey":
            manage_node_key(args.action)
        elif sys.argv[1] in ("sync-tls", "renew"):
            manual_renewal = sys.argv[1] == "renew"
            sync_certificate(manual_renewal or args.scheduled)
            if manual_renewal or not args.scheduled:
                print("证书检查与同步完成。")
        elif sys.argv[1] == "uninstall":
            uninstall(args)


if __name__ == "__main__":
    try:
        main()
    except KeyboardInterrupt:
        sys.exit("操作已取消。")
    except (
        OSError,
        ValueError,
        KeyError,
        RuntimeError,
        subprocess.SubprocessError,
        tarfile.TarError,
    ) as exc:
        sys.exit("SingUI 操作失败：" + str(exc))
