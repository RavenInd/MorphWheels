#!/usr/bin/env bash
# Compare clean builds of this commit. Run from a Git checkout on the
# Windows cross-build host with SDK_APO set to an absolute directory.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
commit=$(git rev-parse --verify HEAD)
scratch=$(mktemp -d)
trap 'rm -rf -- "$scratch"' EXIT
for name in first independent-second-build; do
  out="$scratch/$name"
  mkdir "$out"
  git archive "$commit" | tar -xf - -C "$out"
  (
    cd "$out"
    bash tools/build_quad_windows.sh
    sha256sum --check dist/SHA256SUMS
  )
done
diff -u "$scratch/first/dist/SHA256SUMS" "$scratch/independent-second-build/dist/SHA256SUMS"
echo "Identical Windows payload and installer for $commit"
