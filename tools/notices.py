"""Rebuild or audit the notice file using tracked inputs, without a network."""
import argparse
from pathlib import Path
import re

ROOT = Path(__file__).resolve().parents[1]
OUTPUT = ROOT / "THIRD_PARTY_NOTICES.txt"


def read(name):
    return (ROOT / name).read_text(encoding="utf-8").strip()


def render():
    deps = [line[2:] for line in read("vendor/modules.txt").splitlines() if line.startswith("# ")]
    for dep in deps:
        name, version = dep.split()
        if not re.search(r"^\s*(?:require )?" + re.escape(dep) + r"(?:\s|$)", read("go.mod"), re.M):
            raise ValueError(f"check go.mod and vendor for {name} {version}")
    notices = sorted(p.relative_to(ROOT).as_posix() for p in (ROOT / "vendor").rglob("*")
                     if p.is_file() and p.name.upper().split(".")[0] in
                     {"LICENSE", "LICENCE", "NOTICE", "COPYING", "PATENTS", "AUTHORS"})
    for dep in deps:
        name = dep.split()[0]
        if not any(path.startswith("vendor/" + name + "/LICENSE") for path in notices):
            raise ValueError(f"missing license for {name}")
    entries = [
        "MorphWheels 0.22.0 / third-party notices",
        "Go runtime and Go fonts (golang.org/x/image). UI font: Manrope.\n"
        "Go modules in the vendored source tree (platforms use different subsets):\n" + "\n".join(deps),
        "The three Russian starter packs contain original text and synthetic speech generated "
        "with Sound for MorphWheels. The application includes the edited WAV recordings only. "
        "The two optional English Master packs reuse original text and synthetic speech "
        "from the GachiDuo project archives. "
        "No speaker profiles, voice models or generation state are distributed.",
        "Windows: NSIS installer, MinGW-w64 and GCC runtime notices. MorphAudio diagnostics "
        "and MorphSession share the MIT text below. Linux: morphvoice uses PipeWire headers "
        "and dynamically links the system library. The PipeWire notice describes the Debian "
        "development headers used to build the packaged helper. Nix supplies runtime libraries.",
    ]
    texts = {}
    for name in ["LICENSE-GO.txt", "web/OFL.txt", *notices, "installer/NSIS-NOTICES.txt",
                 "voice/session/NOTICE-Mingw.txt", "voice/session/NOTICE-Gcc.txt",
                 "voice/MorphAudio-LICENSE.txt", "voice/diagnostics/LICENSE",
                 "voice/session/LICENSE", "voice/linux/NOTICE-PipeWire.txt"]:
        text = read(name)
        if not text:
            raise ValueError(f"empty notice: {name}")
        texts.setdefault(text, []).append(name)
    for text, names in texts.items():
        entries.append("========== " + ", ".join(names) + " ==========\n" + text)
    return "\n\n".join(entries) + "\n"


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true")
    args = parser.parse_args()
    data = render().encode("utf-8")
    if args.check:
        if not OUTPUT.exists() or OUTPUT.read_bytes() != data:
            raise SystemExit("Third-party notices differ. Run python3 tools/notices.py")
    else:
        OUTPUT.write_bytes(data)
    print("Verified third-party notices", len(data), "bytes")
