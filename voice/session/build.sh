#!/usr/bin/env bash
set -euo pipefail
: "${SDK_APO:?Specify the folder containing the Windows SDK audioenginebaseapo headers}"
CXX=${CXX:-x86_64-w64-mingw32-g++-posix}
flags=(-std=c++17 -I. -DUNICODE -D_UNICODE -Wall -Wextra -Werror -Wno-unknown-pragmas -s -O2 -static -Wl,--no-insert-timestamp,--dynamicbase,--nxcompat,--high-entropy-va)
if [ "${1:-all}" != gui ]; then
 "$CXX" "${flags[@]}" -I"$SDK_APO" -fno-rtti -fno-exceptions -shared apo.cpp capture.def -lole32 -ladvapi32 -luuid -o MorphWheelsCheck.dll
fi
x86_64-w64-mingw32-windres --preprocessor=x86_64-w64-mingw32-cpp-posix resource.rc -O coff -o ui.res
"$CXX" "${flags[@]}" -municode -mwindows session.cpp ui.res -lole32 -luuid -ladvapi32 -lcfgmgr32 -lwinmm -lshell32 -lshlwapi -lwevtapi -lgdi32 -lcomctl32 -lcrypt32 -o MorphSession.exe
