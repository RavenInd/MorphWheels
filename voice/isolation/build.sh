#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p ../../dist
out=../../dist/MorphWheels-Isolation-0.22.0-A3.3.exe
temp=$(mktemp -d)
trap 'rm -rf -- "$temp"' EXIT
x86_64-w64-mingw32-windres --preprocessor=x86_64-w64-mingw32-cpp-posix -I../session resource.rc -O coff -o "$temp/isolation.res"
"${CXX:-x86_64-w64-mingw32-g++-posix}" -std=c++17 -O2 -s -static -municode -mwindows -DUNICODE -D_UNICODE \
 -Wl,--no-insert-timestamp,--dynamicbase,--nxcompat,--high-entropy-va,--gc-sections \
 -Wall -Wextra -Werror -Wno-unknown-pragmas -ffunction-sections -fdata-sections \
 main.cpp "$temp/isolation.res" -o "$out" -lole32 -luuid -ladvapi32 -lwinmm -lshell32 -lcomctl32 -lgdi32
sha256sum "$out"
