"""Build unsigned desktop preview archives from the checkout root."""
import hashlib
import os
from pathlib import Path
import subprocess
import zipfile


def package(system: str, arch: str) -> str:
    target = Path("bin/desktop") / f"keyfold-desktop-{system}-{arch}"
    target.mkdir(parents=True, exist_ok=True)
    binary = target / ("keyfold-desktop.exe" if system == "windows" else "keyfold-desktop")
    subprocess.run(
        ["go", "build", "-trimpath", "-o", str(binary), "./apps/desktop"],
        check=True,
        env={**os.environ, "GOOS": system, "GOARCH": arch, "CGO_ENABLED": "0"},
    )
    archive = target.with_suffix(".zip")
    with zipfile.ZipFile(archive, "w", compression=zipfile.ZIP_DEFLATED) as output:
        output.write(binary, binary.name)
        output.write("docs/desktop.md", "desktop.md")
        output.write("LICENSE", "LICENSE")
    with archive.open("rb") as source:
        digest = hashlib.file_digest(source, "sha256").hexdigest()
    return f"{digest}  {archive.name}\n"


if __name__ == "__main__":
    lines = [package(system, arch) for system in ("linux", "windows", "darwin") for arch in ("amd64", "arm64")]
    Path("bin/desktop/SHA256SUMS").write_text("".join(lines), encoding="ascii")
