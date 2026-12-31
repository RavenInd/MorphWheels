#!/usr/bin/env bash
set -eu
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
for f in tests/{signal,live,mixer,roundtrip,labtest,cancel,route,diagnosis,game,discord,restart,restart_events,universal,input_wait}.cpp; do
 g++ -O2 -std=c++17 -I. -pthread -Wall -Wextra -Werror "$f" -o "$tmp/t"
 "$tmp/t"; echo "OK $f"
done
python3 tests/game_flow.py
python3 tests/restart_flow.py
python3 tests/targeted_flow.py
python3 tests/writer.py
python3 tests/profile.py
