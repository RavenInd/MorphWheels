#!/usr/bin/env bash
set -euo pipefail
dir="$(cd -- "$(dirname -- "$0")" && pwd)"
payload=$1
output=$2
archive=$(mktemp)
trap 'rm -f -- "$archive"' EXIT
tar -C "$payload" --sort=name --owner=0 --group=0 --numeric-owner --mtime=@0 --mode='u+rw,go+r,go-w,a+X' -cJf "$archive" \
  package.nix session-keys.sh morphwheels morphvoice examples packs mark.svg LICENSE-GO.txt THIRD_PARTY_NOTICES.txt
hash=$(sha256sum "$archive" | cut -d' ' -f1)
sed "s/@SHA256@/$hash/" "$dir/installer.sh.in" > "$output"
cat "$archive" >> "$output"
chmod +x "$output"
bash "$output" --verify
