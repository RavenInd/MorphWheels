#!/usr/bin/env bash
# Run from the project root on a Linux x64 cross-build host.
set -euo pipefail
: "${SDK_APO:?Set the absolute path to Windows SDK audio headers}"
python3 tools/notices.py --check
export CXX=${CXX:-x86_64-w64-mingw32-g++-posix}
mkdir -p dist
# MinGW derives the default DLL image base from the output path.
# Use the same relative path regardless of the checkout location.
d="../../dist"
(
 cd voice/diagnostics
 flags=(-std=c++17 -O2 -static -s -DUNICODE -D_UNICODE -Iinclude -I"$SDK_APO" -Wall -Wextra -Wno-unknown-pragmas -Wl,--no-insert-timestamp)
 for i in Capture Send;do
  x86_64-w64-mingw32-windres --preprocessor=x86_64-w64-mingw32-cpp-posix -DRC_INVOKED -DMA_${i} src/version.rc -O coff -o "$d/$i.res"
 done
 "$CXX" "${flags[@]}" -shared src/apo.cpp src/capture.def "$d/Capture.res" -lole32 -ladvapi32 -luuid -o "$d/MorphAudioCapture.dll"
 "$CXX" "${flags[@]}" -municode -mwindows src/send.cpp "$d/Send.res" -lole32 -luuid -o "$d/MorphAudioSend.exe"
)
(cd voice/session && bash build.sh)
cp voice/session/MorphSession.exe dist/
pin=$(sha256sum dist/MorphSession.exe | cut -d ' ' -f 1)
export GOOS=windows GOARCH=amd64 CGO_ENABLED=0
go build -mod=vendor -trimpath -buildvcs=false -ldflags "-s -w -H windowsgui -X main.quadHash=$pin" -o dist/MorphWheels.exe .
go build -mod=vendor -trimpath -buildvcs=false -ldflags '-s -w -H windowsgui' -o dist/MorphWheelsClient.exe ./cmd/client
# Companion sampler for a Windows A/B run. Never installed with the app.
go build -mod=vendor -trimpath -buildvcs=false -ldflags '-s -w -H windowsgui' -o dist/MorphWheels-D21-Perf.exe ./cmd/perf
makensis -INPUTCHARSET UTF8 installer/setup.nsi
python3 tools/check_setup.py dist/MorphWheels-0.22.0-Setup.exe
bash tools/build_setup_check.sh
sha256sum dist/MorphWheels-Build30-SetupCheck.exe dist/MorphWheels-D21-Perf.exe dist/MorphWheels{,Client}.exe dist/MorphSession.exe dist/MorphAudio{Send.exe,Capture.dll} voice/session/MorphWheelsCheck.dll dist/MorphWheels-0.22.0-Setup.exe > dist/SHA256SUMS
