"""Build the demo ZIP alongside, not in place of, the import-only ZIP."""
import hashlib
import io
from pathlib import Path
import re
import struct
import sys
import tarfile
from urllib.request import urlopen
import zipfile

ROOT = Path(__file__).resolve().parent.parent
DIST = ROOT / "dist"
UPSTREAM = "https://github.com/vercel-labs/agent-desktop/releases/download/v1.3.1/agent-desktop-v1.3.1-x86_64-pc-windows-msvc.tar.gz"
LICENSE_URL = "https://raw.githubusercontent.com/vercel-labs/agent-desktop/b0b7277bea09b770ef9d1fb45aad667bc432cd57/LICENSE"
ARCHIVE_SHA = "6ee4b1e078f4e78792e79f16e32e4a78b9919464aa3c55629b7e27ed53a08c13"
HELPER_SHA = "a7ef5e539fb97287a35eb9ed49d3803b4d6bd705bc4106eb28617229f9be679e"
LICENSE_SHA = "cfc7749b96f63bd31c3c42b5c471bf756814053e847c10f3eb003417bc523d30"


def verify(data, want):
    if hashlib.sha256(data).hexdigest() != want:
        raise SystemExit("Unexpected agent-desktop artifact digest")
    return data


def fetch(url, limit, want):
    with urlopen(url, timeout=30) as response:
        return verify(response.read(limit + 1), want)


def check_pe(data, name, gui=False):
    if len(data) < 64 or data[:2] != b"MZ":
        raise SystemExit(f"Not a Windows executable: {name}")
    offset, = struct.unpack_from("<I", data, 60)
    if (len(data) < offset + 94 or data[offset:offset+6] != b"PE\x00\x00\x64\x86"
            or data[offset+24:offset+26] != b"\x0b\x02"
            or (gui and struct.unpack_from("<H", data, offset + 92)[0] != 2)):
        raise SystemExit(f"Wrong Windows executable architecture or subsystem: {name}")


def main(version):
    if not re.fullmatch(r"(?:v[0-9]+\.[0-9]+\.[0-9]+|dev)", version):
        raise SystemExit("Invalid package version")
    raw = fetch(UPSTREAM, 4 << 20, ARCHIVE_SHA)
    with tarfile.open(fileobj=io.BytesIO(raw), mode="r:gz") as tar:
        entries = tar.getmembers()
        if len(entries) != 1 or entries[0].name != "agent-desktop.exe" or not entries[0].isfile() or entries[0].size > 16 << 20:
            raise SystemExit("Unexpected agent-desktop archive contents")
        with tar.extractfile(entries[0]) as executable:
            helper = verify(executable.read(), HELPER_SHA)
    files = {
        "omnia-step2.exe": (DIST / "omnia-step2.exe").read_bytes(),
        "Verifica-Standby.exe": (DIST / "Verifica-Standby.exe").read_bytes(),
        "Prova-Richiesta-5.exe": (DIST / "Prova-Richiesta-5.exe").read_bytes(),
        "agent-desktop.exe": helper,
        "LICENSE-agent-desktop.txt": fetch(LICENSE_URL, 64 << 10, LICENSE_SHA),
        "LEGGIMI.txt": (ROOT / "cmd/verifica-standby/LEGGIMI.txt").read_bytes(),
    }
    for name in ("omnia-step2.exe", "Verifica-Standby.exe", "agent-desktop.exe", "Prova-Richiesta-5.exe"):
        check_pe(files[name], name, gui=name in {"Verifica-Standby.exe", "Prova-Richiesta-5.exe"})
    archive = DIST / f"omnia-step2-{version}-windows-amd64-demo.zip"
    with zipfile.ZipFile(archive, "w", compression=zipfile.ZIP_DEFLATED) as package:
        for name, data in sorted(files.items()):
            package.writestr(zipfile.ZipInfo(name), data, compress_type=zipfile.ZIP_DEFLATED, compresslevel=9)
    with zipfile.ZipFile(archive) as package:
        if package.namelist() != sorted(files) or package.testzip() is not None or any(package.read(name) != data for name, data in files.items()):
            raise SystemExit("Demo ZIP verification failed")
    print(f"{archive}: {hashlib.sha256(archive.read_bytes()).hexdigest()}")


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("Usage: python3 scripts/package-demo.py VERSION")
    main(sys.argv[1])