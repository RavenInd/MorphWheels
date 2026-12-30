#!/usr/bin/env bash
# Assemble a static Wayland executable and preserve its permissions in transit.
set -euo pipefail
dir=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d "$dir/.gui.XXXXXXXX")
trap 'rm -rf -- "$work"' EXIT
bash "$1" --verify
cp -r "$dir/ui" "$work/"
cp "$1" "$work/ui/resources/setup.run"
cp "$dir"/../../web/Manrope_{400Regular,700Bold}.ttf "$work/ui/resources/"
cp "$dir"/../../brand/MorphWheels-{64,128}.png "$work/ui/resources/"
dest=$(realpath -m "$2")
mkdir -p "$dest"
cd "$work/ui"
export CGO_ENABLED=0 GOOS=linux GOARCH=amd64
go test -mod=vendor -buildvcs=false .
go build -mod=vendor -trimpath -buildvcs=false -ldflags='-s -w' -o "$dest/MorphWheels-Setup" main_linux.go paint_linux.go wayland_linux.go
chmod 0755 "$dest/MorphWheels-Setup"
tar -C "$dest" --owner=0 --group=0 --numeric-owner --mtime=@0 -czf "$dest/MorphWheels-Setup-NixOS.tar.gz" MorphWheels-Setup
