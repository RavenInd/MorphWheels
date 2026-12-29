#!/usr/bin/env bash
set -eu
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
for f in tests/{signal,live,mixer,roundtrip,labtest,cancel,route,diagnosis,game,discord}.cpp; do
 g++ -O2 -std=c++17 -I. -pthread -Wall -Wextra -Werror "$f" -o "$tmp/t"
 "$tmp/t"; echo "OK $f"
done
