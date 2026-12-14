#!/bin/sh
# Resolve the published panel once so the installer and checksums use the same tag.
set -eu
umask 077
export PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
releases=https://github.com/iCyrene093/SingUI/releases

fetch() {
  curl -q -fsSL --proto '=https' --proto-redir '=https' --retry 3 \
    --connect-timeout 15 --max-time 300 "$1" -o "$2"
}
latest_release() {
  # GitHub's /releases/latest excludes prereleases, including our alpha builds.
  if command -v python3 >/dev/null && \
     fetch 'https://api.github.com/repos/iCyrene093/SingUI/releases?per_page=100' releases.json; then
    python3 -I -c '
import json
with open("releases.json", encoding="utf-8") as f:
    releases = json.load(f)
published = (r for r in releases if not r["draft"] and r.get("published_at"))
print(max(published, key=lambda r: (r["published_at"], r["id"]), default={}).get("tag_name", ""))
'
  else
    # Minimal systems can bootstrap Python later. The public feed also works
    # when the unauthenticated API quota is exhausted.
    fetch "$releases.atom" releases.atom || return 1
    sed -n 's|^[[:space:]]*<link [^>]*href="https://github\.com/iCyrene093/SingUI/releases/tag/\([^"/]*\)".*|\1|p' releases.atom | sed -n '1p'
  fi
}
main() {
  [ "$(uname -s)" = Linux ] || { echo '需要 Linux' >&2; exit 1; }
  case "$(uname -m)" in
    x86_64|amd64) arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    armv7*|armv8l) arch=armv7 ;;
    i?86) arch=386 ;;
    riscv64) arch=riscv64 ;;
    *) echo '暂无此架构的预编译包，请参阅源码构建说明。' >&2; exit 1 ;;
  esac
  file="SingUI-linux-$arch.run"
  tmp=$(mktemp -d /tmp/singui-download.XXXXXXXX)
  trap 'rm -rf -- "$tmp"' EXIT
  cd "$tmp"
  if ! version=$(latest_release) || ! printf '%s\n' "$version" | awk '
    NR == 1 && /^v[0-9]+\.[0-9]+\.[0-9]+[a-zA-Z0-9.+_-]*$/ { valid = 1 }
    END { exit !(valid && NR == 1) }'; then
    echo '无法确定 SingUI 最新公开版本，已停止安装。' >&2
    exit 1
  fi
  base="$releases/download/$version"
  printf '正在下载 SingUI %s (%s)…\n' "$version" "$arch"
  fetch "$base/SHA256SUMS" SHA256SUMS
  fetch "$base/$file" "$file"
  digest=$(awk -v name="$file" '$2 == name {print $1}' SHA256SUMS)
  if [ "${#digest}" != 64 ] || ! printf '%s  %s\n' "$digest" "$file" | sha256sum -c - >/dev/null; then
    echo '安装包 SHA-256 校验失败，已停止安装。' >&2
    exit 1
  fi
  elevate=
  if [ "$(id -u)" != 0 ] && [ "${1:-}" != --help ] && [ "${1:-}" != -h ]; then
    if command -v sudo >/dev/null; then elevate=sudo
    elif command -v doas >/dev/null; then elevate=doas
    else echo '请以 root 用户运行。' >&2; exit 1; fi
  fi
  if [ -t 0 ] || [ "$#" -gt 0 ]; then
    $elevate sh "./$file" "$@"
  elif ( : </dev/tty ) 2>/dev/null; then
    $elevate sh "./$file" </dev/tty
  else
    echo '交互安装需要终端。自动部署请下载脚本并指定 --local 或 --domain。' >&2
    exit 1
  fi
}
main "$@"
