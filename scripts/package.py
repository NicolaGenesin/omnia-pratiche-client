"""Package one Windows amd64 exe; verify ZIP, PE machine, and checksum."""
import hashlib
import pathlib
import re
import struct
import sys
import zipfile


def main(version: str, helper_sha: str | None = None) -> None:
    if not re.fullmatch(r"(?:v[0-9]+\.[0-9]+\.[0-9]+|dev)", version):
        raise SystemExit("Invalid package version")
    dist = pathlib.Path(__file__).resolve().parent.parent / "dist"
    exe = dist / "omnia-step2.exe"
    image = exe.read_bytes()
    header, = struct.unpack_from("<I", image, 0x3C)
    if image[:2] != b"MZ" or image[header : header + 6] != b"PE\x00\x00\x64\x86":
        raise SystemExit("Expected PE Windows amd64 companion")
    if helper_sha is None and version != "dev":
        raise SystemExit("Tagged releases require a verified embedded UIA component")
    if helper_sha is not None:
        payload = dist.parent / "internal" / "praticademo" / "payload"
        helper = (payload / "agent-desktop.exe").read_bytes()
        license_bytes = (payload / "LICENSE-agent-desktop.txt").read_bytes()
        if (hashlib.sha256(helper).hexdigest() != helper_sha or helper not in image
                or helper_sha.encode("ascii") not in image or license_bytes not in image):
            raise SystemExit("Expected the exact verified UIA component, digest and license inside omnia-step2.exe")
    archive = dist / f"omnia-step2-{version}-windows-amd64.zip"
    with zipfile.ZipFile(archive, "w", compression=zipfile.ZIP_DEFLATED, compresslevel=9) as package:
        item = zipfile.ZipInfo(exe.name)
        item.compress_type = zipfile.ZIP_DEFLATED
        package.writestr(item, image)
    with zipfile.ZipFile(archive) as package:
        if package.namelist() != [exe.name] or package.testzip() is not None or package.read(exe.name) != image:
            raise SystemExit("Companion ZIP verification failed")
    digest = hashlib.sha256(archive.read_bytes()).hexdigest()
    archive.with_suffix(".zip.sha256").write_text(f"{digest}  {archive.name}\n", encoding="ascii")
    print(f"{archive}: {digest}")


if __name__ == "__main__":
    if len(sys.argv) not in (2, 3):
        raise SystemExit("Usage: python3 scripts/package.py VERSION [HELPER_SHA256]")
    main(*sys.argv[1:])
