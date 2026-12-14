"""Inspect a MyGo bundle with host tools only. Never run nested code here."""
from pathlib import Path
import os
import subprocess
import sys


def require(ok, message):
    if not ok:
        sys.exit(f"verify-music: {message}")


def output(*args):
    result = subprocess.run(args, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
    require(not result.returncode, f"{args}: {result.stdout}")
    return result.stdout


def verify_image(path, team, static):
    output("lipo", path, "-verify_arch", "arm64")
    output("codesign", "--verify", "--strict", path)
    info = output("codesign", "-dvv", path)
    if team is None:
        require("Signature=adhoc" in info.splitlines(), f"expected ad hoc: {path}")
    else:
        require("Authority=Developer ID Application:" in info and
                f"TeamIdentifier={team}" in info.splitlines() and
                any("flags=" in line and "runtime" in line for line in info.splitlines()) and
                "\nTimestamp=" in info, f"expected timestamped, hardened Developer ID ({team}): {path}")
    # The CLIs include ggml and Metal. Flash only uses system frameworks
    # and relative install names, never a library from the build host.
    for line in output("otool", "-L", path).splitlines()[1:]:
        dep = line.strip()
        if not static and dep.startswith(("@rpath/", "@loader_path/", "@executable_path/")):
            continue
        require(dep.startswith(("/usr/lib/", "/System/Library/")), f"{path} links {dep}")


def files(root):
    require(root.is_dir() and not root.is_symlink(), f"missing directory or link: {root}")
    result = set()
    for path in root.rglob("*"):
        require(not path.is_symlink(), f"unexpected symlink: {path}")
        if not path.is_dir():
            require(path.is_file(), f"not a regular file: {path}")
            result.add(path.relative_to(root))
    return result


app = Path(sys.argv[1])
scripts = Path(__file__).resolve().parent
resources = app / "Contents/Resources"
music = resources / "music"
flash = resources / "flash-runtime"
info = dict(line.split("=", 1) for line in output("codesign", "-dvv", app).splitlines() if "=" in line)
team = None
if info.get("Signature") != "adhoc":
    team = info.get("TeamIdentifier")
    require(team and team != "not set", "missing application team ID")

for directory in (music, flash):
    # Catch partial copies, including omitted extension modules and notices.
    staged = scripts.parent / "resources/darwin-arm64" / directory.name
    expected, packaged = files(staged), files(directory)
    for relative in expected:
        require(relative in packaged, f"{directory}: missing {relative}")

executables = [music / "ace-lm", music / "ace-synth", flash / "bin/python3.12"]
required = executables + [music / "NOTICES.txt", flash / "NOTICES.txt",
    flash / "ACE-Music-LICENSE.txt", flash / "python-licenses/LICENSE.openssl-3.txt",
    flash / "worker.py", flash / "lib/python3.12/LICENSE.txt", flash / "lib/libpython3.12.dylib",
    flash / "packages/acemusic/lm/flash_loop.py", flash / "packages/mlx/core.cpython-312-darwin.so",
    flash / "packages/mlx/lib/libmlx.dylib", flash / "packages/mlx/lib/mlx.metallib"]
for line in (scripts / "build-flash.lock").read_text().splitlines():
    if line.endswith(".whl"):
        name, version, _ = Path(line.split()[1]).name.split("-", 2)
        required.append(flash / f"packages/{name}-{version}.dist-info/METADATA")
for path in required:
    require(path.is_file() and path.stat().st_size, f"missing or empty: {path}")
for path in executables:
    require(os.access(path, os.X_OK), f"not executable: {path}")

images = executables + list(flash.rglob("*.so")) + list(flash.rglob("*.dylib"))
for path in images:
    verify_image(path, team, path.parent == music)
print(f"verify-music: {len(images)} signed arm64 images ({team or 'ad hoc'}), resources and notices present")
