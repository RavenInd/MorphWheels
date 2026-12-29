#!/usr/bin/env bash
# Characterization probes for 0.21.1 (tree 292aa6e). Run on Linux without real audio or Steam.
set -euo pipefail
cd "$(dirname "$0")/../.."
review=reviews/0.22.0
python3 "$review/installer_cases.py"
python3 "$review/graphs.py"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
python3 - "$tmp/check.json" "$review" <<'PY'
import json
from pathlib import Path
import sys
target = Path("mw_review_test.go").absolute()
assert not target.exists()
src = Path(sys.argv[2], "controls_test.go.txt").absolute()
Path(sys.argv[1]).write_text(json.dumps({"Replace": {str(target): str(src)}}))
PY
go test -mod=vendor -race -count=1 -v -overlay="$tmp/check.json" -run '^TestReview' .
