#!/bin/sh
set -eu
umask 077
export PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
base=/etc/singui
[ -f "$base/lineage" ] || exit 0
read -r lineage < "$base/lineage"
[ "${RENEWED_LINEAGE:-}" = "$lineage" ] || exit 0
exec python3 -I /opt/singui/current/installer.py sync-tls
