#!/bin/sh
set -eu
umask 077
export PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
root=$(CDPATH='' cd -- "$(dirname "$0")" && pwd)
case "${1:-}" in
  --help|-h)
    echo 'sh install.sh [client-only] [--domain DOMAIN | --ip IP | --local] [--email EMAIL] [--tls-cert FULLCHAIN --tls-key KEY] [--rotate-key] [--core PATH | --core-version VERSION] [--config FILE_OR_DIR] [--takeover]'
    echo '域名留空使用 IP HTTPS，自动签发和续期。client-only 安装子节点，使用 --rotate-key 更换管理密钥。'
    echo '卸载请运行 /usr/local/sbin/singui-uninstall [--restore | --keep]'
    exit 0 ;;
esac
[ "$(id -u)" = 0 ] || { echo '请以 root 用户运行。' >&2; exit 1; }
[ -x "$root/singui" ] || { echo '缺少面板程序，请下载完整发行包。' >&2; exit 1; }
"$root/singui" -help >/dev/null 2>&1 || { echo '系统无法运行面板，请检查架构或临时目录的执行权限。' >&2; exit 1; }
if ! command -v python3 >/dev/null; then
  if command -v apt-get >/dev/null; then apt-get update -qq && apt-get install -y python3
  elif command -v dnf >/dev/null; then dnf install -y python3
  elif command -v yum >/dev/null; then yum install -y python3
  elif command -v apk >/dev/null; then apk add --no-cache python3
  elif command -v pacman >/dev/null; then pacman -S --needed --noconfirm python
  elif command -v zypper >/dev/null; then zypper -n install python3
  elif command -v xbps-install >/dev/null; then xbps-install -Sy python3
  elif command -v emerge >/dev/null; then emerge --noreplace dev-lang/python
  else echo '请先安装 Python 3.6 或以上版本。' >&2; exit 1; fi
fi
exec python3 -I "$root/scripts/installer.py" install "$@"
