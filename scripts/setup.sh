#!/usr/bin/env bash
# SingUI Linux/systemd installer. Run from an extracted release, or use the .run file.
set -Eeuo pipefail
umask 077
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
root=$(cd "$(dirname "$0")" && pwd)
fail() { printf 'SingUI 安装失败 · %s\n' "$*" >&2; exit 1; }
usage() {
  echo 'sudo bash install.sh [--domain panel.example.com] [--email admin@example.com]'
  echo "不指定域名时只监听本机。指定域名即同意 Let’s Encrypt 服务条款，需允许公网 TCP 80 和面板随机端口。"
}
domain="" email=""
while (($#)); do
  case "$1" in
    --domain) domain=${2:?缺少域名}; shift 2 ;;
    --email) email=${2:?缺少邮箱}; shift 2 ;;
    -h|--help) usage; exit 0 ;;
    *) usage; exit 2 ;;
  esac
done
[[ $EUID == 0 ]] || fail '请使用 sudo'
[[ $(uname -m) == x86_64 && -d /run/systemd/system ]] || fail '需要 Linux x86_64 和正在运行的 systemd'
[[ -x $root/singui ]] || fail '请将脚本与解压后的 singui 放在同一目录'
[[ -z $email || ( -n $domain && $email =~ ^[A-Za-z0-9_.%+-]+@[A-Za-z0-9.-]+$ ) ]] || fail '请检查邮箱参数和域名'
if [[ -n $domain ]]; then
  domain=${domain,,}
  [[ ${#domain} -le 253 && $domain =~ ^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$ ]] || fail '请提供纯域名，不含协议、端口或路径'
fi
ensure_package() {
  command -v "$1" >/dev/null && return 0
  command -v apt-get >/dev/null || fail "请先安装 $2"
  apt-get update -qq
  DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends "$2"
}
if [[ ! -s /etc/ssl/certs/ca-certificates.crt && ! -s /etc/pki/tls/certs/ca-bundle.crt ]]; then
  ensure_package update-ca-certificates ca-certificates
fi
ensure_package python3 python3
ensure_package curl curl
ensure_package openssl openssl
ensure_package flock util-linux
exec 9>/run/singui-install.lock
flock -n 9 || fail '其他安装正在执行'
tmp=$(mktemp -d /var/tmp/singui.XXXXXXXX)
trap 'rm -rf -- "$tmp"' EXIT
etc=/etc/singui
home=/var/lib/singui
bin=/opt/singui
units=/etc/systemd/system
if [[ -e $etc/install.conf ]]; then
  read -r port prefix previous < "$etc/install.conf"
  [[ $port =~ ^[1-9][0-9]{3,4}$ && $prefix =~ ^/[a-f0-9]{32}$ ]] || fail '安装记录无效'
  [[ -z $domain || $domain == "$previous" ]] || fail '已有安装，不能直接替换域名'
  domain=$previous
  upgrade=1
else
  [[ ! -e $home/singui.db && ! -e $units/singui.service && ! -e $bin/current ]] || fail '检测到非本脚本管理的旧安装，请先备份并迁移'
  port=$(python3 -I - <<'PY'
import socket,secrets
for _ in range(512):
    port=10000+secrets.randbelow(50000)
    with socket.socket() as s:
        try: s.bind(("",port))
        except OSError: continue
        print(port)
        break
else: raise SystemExit("未找到空闲端口")
PY
)
  prefix=/$(openssl rand -hex 16)
  upgrade=0
fi
if [[ -n $domain ]]; then
  [[ $domain =~ ^[a-z0-9.-]+$ ]] || fail '已有域名无效'
  ensure_package certbot certbot
fi
download() { curl -q --fail --silent --show-error --location --retry 3 --connect-timeout 15 --max-time 300 --proto '=https' --proto-redir '=https' "$1" -o "$2"; }
printf '正在获取 sing-box 最新正式版…\n'
download https://api.github.com/repos/SagerNet/sing-box/releases/latest "$tmp/release.json"
python3 -I - "$tmp/release.json" >"$tmp/meta" <<'PY'
import json, re, sys
with open(sys.argv[1]) as f: r=json.load(f)
tag=r['tag_name']
if r['prerelease'] or r['draft'] or not re.fullmatch(r'v[0-9]+\.[0-9]+\.[0-9]+', tag): raise SystemExit('拒绝非正式版')
name='sing-box-'+tag[1:]+'-linux-amd64.tar.gz'
asset=next(a for a in r['assets'] if a['name']==name)
digest=asset.get('digest') or ''
if not re.fullmatch(r'sha256:[a-f0-9]{64}',digest): raise SystemExit('正式版缺少 SHA-256')
print(tag[1:],digest[7:])
PY
read -r version digest <"$tmp/meta"
folder=sing-box-$version-linux-amd64
download "https://github.com/SagerNet/sing-box/releases/download/v$version/$folder.tar.gz" "$tmp/core.tgz"
echo "$digest  $tmp/core.tgz" | sha256sum -c -
tar -xOzf "$tmp/core.tgz" "$folder/sing-box" >"$tmp/sing-box"
chmod 700 "$tmp/sing-box"
actual=$("$tmp/sing-box" version)
[[ ${actual%%$'\n'*} == "sing-box version $version" ]] || fail '内核版本不匹配'
"$root/singui" -help >/dev/null 2>&1 || fail '此系统无法运行面板，请检查 glibc 版本'
if ! id singui >/dev/null 2>&1; then
  useradd --system --user-group --home-dir "$home" --no-create-home --shell /usr/sbin/nologin singui
elif [[ ! -e $etc/install.conf && $(getent passwd singui | cut -d: -f6) != "$home" ]]; then
  fail '已有同名系统账户，请检查'
fi
install -d -m 0755 "$bin" "$bin/releases"
install -d -m 0750 -o root -g singui "$etc"
install -d -m 0700 -o singui -g singui "$home"
tls=
listen=127.0.0.1
scheme=http
host=127.0.0.1
if [[ -n $domain ]]; then
  certname=singui-$domain
  lineage=/etc/letsencrypt/live/$certname
  contact=(--register-unsafely-without-email)
  [[ -z $email ]] || contact=(--email "$email")
  certbot certonly --non-interactive --standalone --agree-tos --keep-until-expiring --cert-name "$certname" -d "$domain" "${contact[@]}"
  printf '%s\n' "$lineage" >"$etc/lineage"
  cat >"$tmp/deploy" <<'HOOK'
#!/bin/bash
set -euo pipefail
umask 077
base=/etc/singui
read -r lineage <"$base/lineage"
[[ ${RENEWED_LINEAGE:-} == "$lineage" ]] || exit 0
next=$(mktemp -d "$base/pair.XXXXXXXX")
chgrp singui "$next"
chmod 750 "$next"
install -m 0640 -o root -g singui "$lineage/fullchain.pem" "$next/cert.pem"
install -m 0640 -o root -g singui "$lineage/privkey.pem" "$next/key.pem"
openssl x509 -in "$next/cert.pem" -pubkey -noout >"$next/pub"
openssl pkey -in "$next/key.pem" -pubout | cmp - "$next/pub"
rm "$next/pub"
old=$(readlink "$base/tls" || true)
ln -s "$next" "$next.link"
mv -Tf "$next.link" "$base/tls"
if [[ $old =~ ^/etc/singui/pair\.[a-zA-Z0-9]{8}$ ]]; then rm -rf -- "$old"; fi
HOOK
  install -D -m 0700 "$tmp/deploy" /etc/letsencrypt/renewal-hooks/deploy/90-singui
  RENEWED_LINEAGE=$lineage /etc/letsencrypt/renewal-hooks/deploy/90-singui
  cat > "$units/singui-renew.service" <<UNIT
[Unit]
Description=Renew SingUI TLS certificate
After=network-online.target
[Service]
Type=oneshot
ExecStart=$(command -v certbot) renew --quiet --cert-name $certname
UNIT
  cat > "$units/singui-renew.timer" <<'UNIT'
[Unit]
Description=Check SingUI certificate twice a day
[Timer]
OnCalendar=*-*-* 03,15:00:00
RandomizedDelaySec=1h
Persistent=true
[Install]
WantedBy=timers.target
UNIT
  tls="-domain $domain -tls-cert $etc/tls/cert.pem -tls-key $etc/tls/key.pem"
  listen=0.0.0.0
  host=$domain
  scheme=https
fi
release=$(mktemp -d "$bin/releases/$version.XXXXXXXX")
chmod 755 "$release"
install -m 0755 "$root/singui" "$release/singui"
install -m 0755 "$tmp/sing-box" "$release/sing-box"
tar -xOzf "$tmp/core.tgz" "$folder/LICENSE" >"$release/LICENSE.sing-box"
if [[ ! -e $home/singui.db && ! -e $etc/bootstrap ]]; then
  printf 'SINGUI_PASSWORD=%s\n' "$(openssl rand -hex 16)" >"$etc/bootstrap"
fi
printf '%s %s %s\n' "$port" "$prefix" "$domain" >"$etc/install.conf"
cat >"$units/singui.service" <<UNIT
[Unit]
Description=SingUI panel
After=network-online.target
Wants=network-online.target
[Service]
User=singui
Group=singui
WorkingDirectory=$home
EnvironmentFile=-$etc/bootstrap
ExecStart=$bin/current/singui -listen $listen:$port -base-path $prefix -core $bin/current/sing-box $tls
Restart=on-failure
RestartSec=5
KillMode=mixed
TimeoutStopSec=25
UMask=0077
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=$home
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
[Install]
WantedBy=multi-user.target
UNIT
chmod 644 "$units/singui.service"
systemctl daemon-reload
if [[ -n $domain ]]; then systemctl enable --now singui-renew.timer; fi
old=$(readlink "$bin/current" || true)
activate() {
  ln -s "$1" "$bin/current.$$"
  mv -Tf "$bin/current.$$" "$bin/current"
}
ready() {
  for _ in {1..40}; do
    if curl -q --fail --silent --noproxy '*' --max-time 2 --resolve "$host:$port:127.0.0.1" "$scheme://$host:$port$prefix/ready" | grep -qx ready; then return 0; fi
    sleep 1
  done
  return 1
}
activate "$release"
if ! systemctl enable singui.service || ! systemctl restart singui.service || ! ready; then
  if [[ -n $old ]]; then
    activate "$old"
    systemctl restart singui.service
    echo '已恢复旧版本链接，请检查服务状态。' >&2
  fi
  fail "请检查 journalctl -u singui，首次安装密码保存在 $etc/bootstrap"
fi
printf '\nSingUI 已启动 · sing-box %s\n%s://%s:%s%s/\n管理员 admin\n' "$version" "$scheme" "$host" "$port" "$prefix"
if [[ -f $etc/bootstrap ]]; then
  printf '初始密码 %s\n' "$(cut -d= -f2- <"$etc/bootstrap")"
  rm "$etc/bootstrap"
elif ((upgrade)); then
  echo '保留现有密码和配置。'
fi
if [[ -z $domain ]]; then
  echo "仅本机访问。远程请使用 ssh -L $port:127.0.0.1:$port user@server"
else
  echo "请在防火墙允许 TCP 80 和 $port，证书每 12 小时检查续期。"
fi
