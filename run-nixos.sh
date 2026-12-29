#!/usr/bin/env bash
set -euo pipefail
root="$(cd -- "$(dirname -- "$0")" && pwd)"
if [[ "$(uname -m)" != x86_64 ]]; then echo 'x86_64 only' >&2; exit 1; fi
if ! command -v nix-build >/dev/null; then
  echo 'NixOS: nix-build and nixpkgs required. Other Linux systems: ./morphwheels' >&2
  exit 1
fi
state="${XDG_STATE_HOME:-$HOME/.local/state}/gachiduo"
mkdir -p "$state"
expr="$root/launcher.nix"
if [[ ! -e "$root/morphwheels" && -f "$root/default.nix" ]]; then
  expr="$root/default.nix"
fi
out=$(nix-build --out-link "$state/current" "$expr")
exec "$out/bin/morphwheels" "$@"

