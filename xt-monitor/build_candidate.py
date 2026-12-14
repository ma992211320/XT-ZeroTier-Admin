"""Build the Windows test ZIP and the manual router IPK from an exact stable base."""
import argparse
import hashlib
import io
from pathlib import Path
import tarfile
import time
from zipfile import ZIP_DEFLATED, ZipFile

ROOT = Path(__file__).resolve().parent
SITE = ROOT.parent
BASE_VERSION = "1.1.11"
BASE_SHA256 = "c7aea9168a9a7bce5640cab165020ba7ba8ef585c0e4f73cee6ee94031bd43d6"
ROUTER_VERSION = "1.1.14"


def router_package(base, target):
    raw = base.read_bytes()
    if hashlib.sha256(raw).hexdigest() != BASE_SHA256:
        raise ValueError("路由器 1.1.11 基线校验失败")
    scanner = (ROOT / "onvif_discovery.py").read_bytes()
    snippet = (ROOT / "router-discovery.snippet").read_bytes()
    compile(scanner, "onvif_discovery.py", "exec")
    release_mtime = int(time.time())
    with tarfile.open(fileobj=io.BytesIO(raw)) as ipk, tarfile.open(target, "w:gz") as output:
        for part in ("debian-binary", "control.tar.gz", "data.tar.gz"):
            original = ipk.extractfile("./" + part).read()
            if part.endswith(".tar.gz"):
                stream = io.BytesIO()
                with tarfile.open(fileobj=io.BytesIO(original)) as source, tarfile.open(fileobj=stream, mode="w:gz") as tar:
                    for info in source.getmembers():
                        if not info.isfile() and not info.isdir():
                            raise ValueError("路由器基线包含未预期的文件类型")
                        name = info.name.removeprefix("./")
                        original_data = source.extractfile(info).read() if info.isfile() else None
                        data = original_data
                        if name in ("control", "usr/lib/kjrouter/device_status.py", "usr/lib/lua/luci/view/kjrouter/legacy.htm",
                                    "www/luci-static/resources/view/kjrouter/main.js"):
                            data = data.replace(BASE_VERSION.encode(), ROUTER_VERSION.encode())
                        if name == "control":
                            data = data.split(b"Description:", 1)[0] + b"Description: XT router ONVIF discovery\n"
                        if name == "usr/lib/kjrouter/agent.py":
                            marker = b"def relay(request):\n"
                            if data.count(marker) != 1:
                                raise ValueError("找不到路由器任务入口")
                            data = data.replace(marker, marker + snippet)
                            compile(data, "agent.py", "exec")
                        if name == "etc/kjrouter/device.json" and data.strip() != b"{}":
                            raise ValueError("路由器基线含有设备配置")
                        if data != original_data:
                            # Python's timestamp cache uses whole seconds and source size.
                            info.mtime = max(release_mtime, int(info.mtime) + 1)
                        info.uid = info.gid = 0
                        info.uname = info.gname = "root"
                        if data is None:
                            tar.addfile(info)
                        else:
                            info.size = len(data)
                            tar.addfile(info, io.BytesIO(data))
                    if part == "data.tar.gz":
                        info = tarfile.TarInfo("./usr/lib/kjrouter/onvif_discovery.py")
                        info.mode = 0o644
                        info.mtime = release_mtime
                        info.size = len(scanner)
                        tar.addfile(info, io.BytesIO(scanner))
                original = stream.getvalue()
            info = tarfile.TarInfo("./" + part)
            info.size = len(original)
            output.addfile(info, io.BytesIO(original))


def desktop_package(target):
    entries = ["start.cmd", "launch.py", "monitor.py", "onvif.py", "onvif_discovery.py", "recorder.py",
               "README.md", "web/index.html", "web/style.css", "web/ui.js"]
    with ZipFile(target, "w", ZIP_DEFLATED) as archive:
        for name in entries:
            data = (ROOT / name).read_bytes()
            if name.endswith(".cmd"):
                data = data.replace(b"\r\n", b"\n").replace(b"\n", b"\r\n")
            archive.writestr(f"XT-Monitor/{name}", data)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    package = "luci-app-kjrouter_{}_all.ipk"
    parser.add_argument("--base", type=Path, default=SITE / "downloads/router" / package.format(BASE_VERSION))
    parser.add_argument("--output-dir", type=Path, required=True)
    args = parser.parse_args()
    args.output_dir.mkdir(parents=True, exist_ok=True)
    router = args.output_dir / package.format(ROUTER_VERSION)
    desktop = args.output_dir / "xt-monitor-0.1.0-windows-x64.zip"
    router_package(args.base, router)
    desktop_package(desktop)
    (args.output_dir / "SHA256SUMS").write_text("".join(
        f"{hashlib.sha256(path.read_bytes()).hexdigest()}  {path.name}\n" for path in (desktop, router)), encoding="ascii")


if __name__ == "__main__":
    main()
