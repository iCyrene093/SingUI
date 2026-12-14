#!/bin/sh
set -eu
umask 077
export PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
base=/etc/singui
[ -f "$base/lineage" ] || exit 0
read -r lineage < "$base/lineage"
[ "${RENEWED_LINEAGE:-}" = "$lineage" ] || exit 0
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
python3 -I -c 'import os,sys;os.replace(sys.argv[1],sys.argv[2])' "$next.link" "$base/tls"
case "$old" in "$base"/pair.????????) rm -rf -- "$old" ;; esac
