"""Stage only the digest-verified Windows CI artifact for Go embedding."""
import hashlib
from pathlib import Path
import re
import struct
import sys

ROOT = Path(__file__).resolve().parent.parent
PAYLOAD = ROOT / "internal" / "praticademo" / "payload"
LICENSE_SHA = "cfc7749b96f63bd31c3c42b5c471bf756814053e847c10f3eb003417bc523d30"


def checked_read(path, limit):
    with path.open("rb") as f:
        data = f.read(limit + 1)
    if not 0 < len(data) <= limit:
        raise SystemExit(f"Invalid file size: {path.name}")
    return data


def stage(artifact):
    digest = checked_read(artifact / "agent-desktop.sha256", 80).strip()
    helper = checked_read(artifact / "agent-desktop.exe", 16 << 20)
    if not re.fullmatch(rb"[0-9a-f]{64}", digest) or hashlib.sha256(helper).hexdigest().encode() != digest:
        raise SystemExit("Checked helper SHA-256 mismatch")
    if len(helper) < 64 or helper[:2] != b"MZ":
        raise SystemExit("Checked helper is not a PE")
    offset, = struct.unpack_from("<I", helper, 0x3C)
    if offset < 64 or helper[offset:offset+6] != b"PE\x00\x00\x64\x86" or helper[offset+24:offset+26] != b"\x0b\x02":
        raise SystemExit("Checked helper is not Windows AMD64")
    license_bytes = checked_read(artifact / "LICENSE-agent-desktop.txt", 64 << 10).replace(b"\r\n", b"\n")
    if hashlib.sha256(license_bytes).hexdigest() != LICENSE_SHA:
        raise SystemExit("Upstream license SHA-256 mismatch")
    notice_path = artifact / "NOTICE-agent-desktop.txt"
    notice = checked_read(notice_path, 64 << 10) if notice_path.is_file() else b"No upstream NOTICE file at the pinned revision.\n"
    PAYLOAD.mkdir(parents=True, exist_ok=True)
    for name, data in (("agent-desktop.exe", helper), ("LICENSE-agent-desktop.txt", license_bytes), ("NOTICE-agent-desktop.txt", notice)):
        (PAYLOAD / name).write_bytes(data)
    print(digest.decode("ascii"))


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("Usage: python3 scripts/stage-uia.py CHECKED_ARTIFACT_DIRECTORY")
    stage(Path(sys.argv[1]))
