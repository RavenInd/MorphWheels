#!/usr/bin/env bash
# Linux x64 host, Go 1.25+ with cgo, g++ and Python 3. No sound device needed.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export MW_STRESS_ROUNDS=${MW_STRESS_ROUNDS:-1000}
export MW_SIM_PEER="$tmp/peer"
gotest=(go test -mod=vendor -buildvcs=false -race -timeout 5m)
tests=$("${gotest[@]}" -list '^Test(StressMicPTT|StressLateResults|QuadProcess)$' .)
for test in TestStressMicPTT TestStressLateResults TestQuadProcess; do
    grep -qx "$test" <<<"$tests" || { echo "Missing $test. Use Linux and Go 1.25+." >&2; exit 1; }
done
flags=(-std=c++17 -Wall -Wextra -Werror -pthread)
g++ "${flags[@]}" -O2 voice/session/tests/sim_peer.cpp -o "$MW_SIM_PEER"
"${gotest[@]}" -v -count=1 -run '^Test(StressMicPTT|StressLateResults|QuadRejectsBeforePTT)$' .
"${gotest[@]}" -v -count=5 -run '^TestQuadProcess$' .
cd voice/session
g++ "${flags[@]}" -I. -O1 -g -fsanitize=address,undefined -fno-sanitize-recover=all \
    -fno-omit-frame-pointer -no-pie tests/stress.cpp -o "$tmp/stress"
timeout 120s "$tmp/stress"
python3 tests/com.py
python3 tests/targeted_flow.py
