#!/usr/bin/env bash
# Download and verify the matching SingUI installer before running it.
set -euo pipefail
umask 077
export PATH=/usr/sbin:/usr/bin:/sbin:/bin

version=v0.0.1alpha
base="https://github.com/iCyrene093/SingUI/releases/download/$version"
file=SingUI-linux-amd64.run
if [[ $(uname -s) != Linux || $(uname -m) != x86_64 ]]; then
  echo '此安装包仅适用于 Linux x86_64。' >&2
  exit 1
fi

tmp=$(mktemp -d /var/tmp/singui-download.XXXXXXXX)
trap 'rm -rf -- "$tmp"' EXIT
cd "$tmp"
download() {
  curl -q -fsSL --proto '=https' --proto-redir '=https' --retry 3 \
    --connect-timeout 15 --max-time 300 "$base/$1" -o "$1"
}

printf '正在下载 SingUI %s…\n' "$version"
download SHA256SUMS
download "$file"
digest=$(awk -v name="$file" '$2 == name {print $1}' SHA256SUMS)
if [[ ! $digest =~ ^[[:xdigit:]]{64}$ ]] ||
   ! printf '%s  %s\n' "$digest" "$file" | sha256sum --check --status -; then
  echo '安装包 SHA-256 校验失败，已停止安装。' >&2
  exit 1
fi
bash "./$file" "$@"
