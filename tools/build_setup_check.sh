#!/usr/bin/env bash
# Run after build_quad_windows.sh. The diagnostic stays outside the installer.
set -euo pipefail
cd "$(dirname "$0")/.."
pins=$(GOOS=$(go env GOHOSTOS) GOARCH=$(go env GOHOSTARCH) go run -mod=vendor tools/bundle_digest.go)
read -r current previous <<<"$pins"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -mod=vendor -trimpath -buildvcs=false \
    -ldflags "-s -w -H windowsgui -X main.expected=$current -X main.previous=$previous" \
    -o dist/MorphWheels-Build30-SetupCheck.exe ./cmd/setupcheck
