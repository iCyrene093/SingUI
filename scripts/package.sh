#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
out=${1:-release}
mkdir -p "$out"
arch=${2:-$(go env GOARCH)}
file=SingUI-linux-$arch
tar czf "$out/$file.tar.gz" --transform='s|^scripts/setup.sh$|install.sh|' \
  singui scripts/{setup.sh,installer.py,renew.sh,uninstall.sh} LICENSE LICENSE.sing-box THIRD_PARTY.txt README.md docs
digest=$(sha256sum "$out/$file.tar.gz" | cut -d' ' -f1)
cat >"$out/$file.run" <<'HEADER'
#!/bin/sh
set -eu
umask 077
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
dir=$(mktemp -d /tmp/singui-run.XXXXXXXX)
trap 'rm -rf -- "$dir"' EXIT
line=$(awk '/^__SINGUI_PAYLOAD__$/ {print NR+1; exit}' "$0")
[ -n "$line" ]
tail -n +"$line" "$0" > "$dir/release.tgz"
echo "DIGEST  $dir/release.tgz" | sha256sum -c - >/dev/null
tar -xzf "$dir/release.tgz" -C "$dir"
sh "$dir/install.sh" "$@"
exit 0
__SINGUI_PAYLOAD__
HEADER
sed -i "s/DIGEST/$digest/" "$out/$file.run"
cat "$out/$file.tar.gz" >>"$out/$file.run"
chmod 755 "$out/$file.run"
if [[ -z ${2:-} ]]; then
  rm -f "$out/SingUI-source.zip"
  zip -q -r "$out/SingUI-source.zip" .gitignore .github/workflows/release.yml ./*.go go.mod go.sum package*.json \
    tsconfig.json index.html vite.config.ts src internal public docs Makefile README.md \
    THIRD_PARTY.txt LICENSE LICENSE.sing-box install.sh preview.sh \
    scripts/{package.sh,setup.sh,preview.mjs,installer.py,renew.sh,uninstall.sh} -x '*_test.go' '*.test.*' '*.spec.*'
  node scripts/preview.mjs "$out/SingUI-preview.html"
fi
(cd "$out" && sha256sum SingUI-* >SHA256SUMS)
