#!/bin/sh
set -eu
export PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
base=/opt/singui/current
usage() {
  cat <<'HELP'
SingUI · 用法  singui <命令> [选项]

  domain                  更换面板 HTTPS 域名或 IP 证书
  sync-tls                从当前证书来源立即同步
  renew                   检查托管证书并按需续期，外部证书仅同步
  apikey regenerate       生成新的子节点 API Key，原密钥失效
  apikey remove           撤销子节点 API Key
  uninstall               交互式卸载，选择还原或保留当前内核
  uninstall --restore     卸载并还原到安装前的状态
  uninstall --keep        卸载并保留当前内核和生效配置
  version                 显示面板版本
  help                    显示命令列表

管理操作请用 sudo 或 root 执行，apikey 仅适用于 client-only 子节点。
HELP
}
case "${1:-}" in
  ''|help|-h|--help) usage ;;
  version|--version) exec "$base/singui" -panel-version ;;
  domain|sync-tls|renew|apikey|uninstall) exec python3 -I "$base/installer.py" "$@" ;;
  *) usage >&2; exit 2 ;;
esac
