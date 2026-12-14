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
  # The GitHub release flag determines eligibility, not the spelling of a tag.
  if command -v python3 >/dev/null && \
     fetch 'https://api.github.com/repos/iCyrene093/SingUI/releases/latest' release.json; then
    python3 -I -c '
import json
with open("release.json", encoding="utf-8") as f:
    release = json.load(f)
if release.get("draft") is not False or release.get("prerelease") is not False or not release.get("published_at"):
    raise SystemExit(1)
print(release["tag_name"])
'
  else
    # Without Python or API quota, only accept GitHub's official Latest redirect.
    target=$(curl -q -fsS --proto '=https' --retry 3 --connect-timeout 15 \
      --max-time 30 -o /dev/null -w '%{redirect_url}' "$releases/latest") || return 1
    case "$target" in
      "$releases"/tag/*) printf '%s\n' "${target#"$releases/tag/"}" ;;
      *) return 1 ;;
    esac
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
  if [ "${1:-}" = --version ]; then
    [ "$#" -ge 2 ] || { echo '请在 --version 后指定完整的发行标签。' >&2; exit 1; }
    version=$2
    shift 2
  elif ! version=$(latest_release); then
    echo '无法确定 SingUI 最新正式发行版，已停止安装。' >&2
    exit 1
  fi
  if ! printf '%s\n' "$version" | awk '
    NR == 1 && /^v[0-9]+\.[0-9]+\.[0-9]+[a-zA-Z0-9.+_-]*$/ { valid = 1 }
    END { exit !(valid && NR == 1) }'; then
    echo 'SingUI 发行标签无效，已停止安装。' >&2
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
  if [ -t 0 ]; then
    $elevate sh "./$file" "$@"
  elif ( : </dev/tty ) 2>/dev/null; then
    $elevate sh "./$file" "$@" </dev/tty
  elif [ "$#" -gt 0 ]; then
    $elevate sh "./$file" "$@"
  else
    echo '交互安装需要终端。自动部署请下载脚本并指定 --local、--ip 或 --domain。' >&2
    exit 1
  fi
}
main "$@"
