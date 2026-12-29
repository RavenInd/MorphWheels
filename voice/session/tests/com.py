"""Run production apo.cpp in the offline lab with simple Linux test doubles.
The Windows release is compiled separately using the Windows SDK.
"""
from pathlib import Path
import subprocess, sys, tempfile
root=Path(__file__).resolve().parents[1]
source=Path(sys.argv[1]).resolve() if len(sys.argv)>1 else root
with tempfile.TemporaryDirectory() as path:
    tmp=Path(path)
    (tmp/'wrl').mkdir()
    for header in ['windows.h','mmdeviceapi.h','audioenginebaseapo.h','propsys.h','wrl/client.h']:
        (tmp/header).write_text('#include "com_stub.hpp"\n')
    binary=tmp/'com'
    subprocess.run(['g++','-std=c++17','-O1','-g','-pthread','-Wall','-Wextra','-Werror',
        '-fno-omit-frame-pointer','-fsanitize=address,undefined','-fno-sanitize-recover=all','-no-pie',
        '-DMA_DRY_LAB','-I'+str(tmp),'-I'+str(root/'tests'),'-I'+str(source),
        str(root/'tests/com.cpp'),'-o',str(binary)],check=True)
    sys.exit(subprocess.run([str(binary)]).returncode)
