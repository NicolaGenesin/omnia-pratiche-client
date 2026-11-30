"""Build the demo ZIP alongside, not in place of, the import-only ZIP."""
import hashlib

from pathlib import Path
import re
import struct
import sys

import zipfile

ROOT = Path(__file__).resolve().parent.parent
DIST = ROOT / "dist"
LICENSE_SHA = "cfc7749b96f63bd31c3c42b5c471bf756814053e847c10f3eb003417bc523d30"


def verify(data, want):
    if hashlib.sha256(data).hexdigest() != want:
        raise SystemExit("Unexpected agent-desktop artifact digest")
    return data


def read(path, limit):
    with path.open("rb") as f:
        data = f.read(limit + 1)
    if not data or len(data) > limit:
        raise SystemExit(f"Invalid artifact size: {path.name}")
    return data


def check_pe(data, name, gui=False):
    if len(data) < 64 or data[:2] != b"MZ":
        raise SystemExit(f"Not a Windows executable: {name}")
    offset, = struct.unpack_from("<I", data, 60)
    if (len(data) < offset + 94 or data[offset:offset+6] != b"PE\x00\x00\x64\x86"
            or data[offset+24:offset+26] != b"\x0b\x02"
            or (gui and struct.unpack_from("<H", data, offset + 92)[0] != 2)):
        raise SystemExit(f"Wrong Windows executable architecture or subsystem: {name}")


def main(version, artifact):
    if not re.fullmatch(r"(?:v[0-9]+\.[0-9]+\.[0-9]+|dev)", version):
        raise SystemExit("Invalid package version")
    helper_sha = read(artifact / "agent-desktop.sha256", 80).strip()
    if not re.fullmatch(rb"[0-9a-f]{64}", helper_sha):
        raise SystemExit("Invalid helper manifest")
    helper = verify(read(artifact / "agent-desktop.exe", 16 << 20), helper_sha.decode("ascii"))
    files = {
        "omnia-step2.exe": (DIST / "omnia-step2.exe").read_bytes(),
        "Verifica-Standby.exe": (DIST / "Verifica-Standby.exe").read_bytes(),
        "Prova-Richiesta-5.exe": (DIST / "Prova-Richiesta-5.exe").read_bytes(),
        "agent-desktop.exe": helper,
        "LICENSE-agent-desktop.txt": verify(read(artifact / "LICENSE-agent-desktop.txt", 64 << 10).replace(b"\r\n", b"\n"), LICENSE_SHA),
        "LEGGIMI.txt": (ROOT / "cmd/verifica-standby/LEGGIMI.txt").read_bytes(),
    }
    notice = artifact / "NOTICE-agent-desktop.txt"
    if notice.is_file():
        files[notice.name] = read(notice, 64 << 10)
    wrappers = {"Verifica-Standby.exe", "Prova-Richiesta-5.exe"}
    for name in wrappers | {"omnia-step2.exe", "agent-desktop.exe"}:
        check_pe(files[name], name, gui=name in wrappers)
        if name in wrappers and helper_sha not in files[name]:
            raise SystemExit(f"Helper digest missing from {name}")
    archive = DIST / f"omnia-step2-{version}-windows-amd64-demo.zip"
    with zipfile.ZipFile(archive, "w", compression=zipfile.ZIP_DEFLATED) as package:
        for name, data in sorted(files.items()):
            package.writestr(zipfile.ZipInfo(name), data, compress_type=zipfile.ZIP_DEFLATED, compresslevel=9)
    with zipfile.ZipFile(archive) as package:
        if package.namelist() != sorted(files) or package.testzip() is not None or any(package.read(name) != data for name, data in files.items()):
            raise SystemExit("Demo ZIP verification failed")
    print(f"{archive}: {hashlib.sha256(archive.read_bytes()).hexdigest()}")


if __name__ == "__main__":
    if len(sys.argv) != 3:
        raise SystemExit("Usage: python3 scripts/package-demo.py VERSION CHECKED_HELPER_DIRECTORY")
    main(sys.argv[1], Path(sys.argv[2]))