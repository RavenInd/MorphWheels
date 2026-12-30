#!/usr/bin/env bash
# Run after build_quad_windows.sh. The diagnostic stays outside the installer.
set -euo pipefail
cd "$(dirname "$0")/.."
pins=$(python3 - <<'PY'
from pathlib import Path
import hashlib, re
def names(file):
    text=next(line for line in Path(file).read_text().splitlines() if line.startswith('var assets ='))
    return re.findall(r'"([^"]+)"', text)
files=names('install.go')
assert files==names('cmd/setupcheck/files.go') and len(files)==7
digest=hashlib.sha256()
for name in files:
    path=Path(name) if name.endswith(('.md','.txt')) else Path('dist',name)
    digest.update(hashlib.sha256(path.read_bytes()).digest())
previous=re.search(r'd23Digest\s*=\s*"([a-f0-9]{64})"',Path('preview_upgrade.go').read_text())[1]
print(digest.hexdigest(), previous)
PY
)
read -r current previous <<<"$pins"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -mod=vendor -trimpath -buildvcs=false \
    -ldflags "-s -w -H windowsgui -X main.expected=$current -X main.previous=$previous" \
    -o dist/MorphWheels-D24-SetupCheck.exe ./cmd/setupcheck
