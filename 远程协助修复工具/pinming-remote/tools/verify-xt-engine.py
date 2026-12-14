"""Check every file in the reviewed engine artifact before it enters the installer."""
import hashlib
import json
import sys
from pathlib import Path

root, manifest = map(Path, sys.argv[1:])
expected = json.loads(manifest.read_text(encoding="utf-8"))
required = {"XTRemoteEngine.exe", "librustdesk.dll", "flutter_windows.dll", "LICENCE"}
if not isinstance(expected, dict) or not required.issubset(expected) or not root.is_dir() or root.is_symlink():
    sys.exit("Missing reviewed XT engine files")
actual = {}
for path in root.rglob("*"):
    if path.is_symlink() or not (path.is_dir() or path.is_file()):
        sys.exit("Unexpected XT engine file type")
    if path.is_file():
        with path.open("rb") as stream:
            digest = hashlib.sha256()
            for chunk in iter(lambda: stream.read(1024 * 1024), b""):
                digest.update(chunk)
            actual[path.relative_to(root).as_posix()] = digest.hexdigest()
if actual != expected:
    sys.exit("XT engine contents do not match the reviewed manifest")
print(actual["XTRemoteEngine.exe"])
