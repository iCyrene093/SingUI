#!/usr/bin/env bash
set -eu
cd "$(dirname "$0")"
while true; do
 ./singui -demo -listen 0.0.0.0:3000 || echo "SingUI preview exited" >&2
 sleep 2
done
