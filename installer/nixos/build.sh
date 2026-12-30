#!/usr/bin/env bash
# Linux x86_64 packaging, from a trusted checkout. Go 1.25+, C++20 and PipeWire headers.
set -euo pipefail
dir="$(cd -- "$(dirname -- "$0")" && pwd)"
cd "$dir/../.."
python3 tools/notices.py --check
mkdir -p dist
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
mkdir "$work/bundle"
b=$work/bundle
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -mod=vendor -trimpath -buildvcs=false -ldflags="-s -w" -o "$b/morphwheels" .
read -ra pw <<<"$(pkg-config --cflags --libs libpipewire-0.3)"
"${CXX:-g++}" -O2 -std=gnu++20 -s voice/linux/pipewire.cpp "${pw[@]}" -o "$b/morphvoice"
cp brand/MorphWheels.svg "$b/mark.svg"
cp -r examples packs THIRD_PARTY_NOTICES.txt LICENSE-GO.txt "$dir/package.nix" "$dir/session-keys.sh" "$b/"
"$b/morphwheels" -selftest -data "$b"
"$dir/pack.sh" "$b" dist/MorphWheels-NixOS.run
"$dir/gui.sh" dist/MorphWheels-NixOS.run dist
