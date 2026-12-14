"""Use an installed FFmpeg or provision a verified Windows x64 binary per user."""
import hashlib
import os
from pathlib import Path
import platform
import shutil
import sys
import tempfile
from urllib.request import urlopen
from zipfile import ZipFile

BASE = Path(__file__).resolve().parent
WHEEL = ("https://files.pythonhosted.org/packages/2c/c6/"
         "fa760e12a2483469e2bf5058c5faff664acf66cadb4df2ad6205b016a73d/"
         "imageio_ffmpeg-0.6.0-py3-none-win_amd64.whl")
SHA256 = "02fa47c83703c37df6bfe4896aab339013f62bf02c5ebf2dce6da56af04ffc0a"


def ffmpeg():
    explicit = os.environ.get("XT_MONITOR_FFMPEG")
    if explicit:
        return explicit
    bundled = (Path(sys.executable).resolve().parent if getattr(sys, "frozen", False) else BASE) / "ffmpeg.exe"
    if bundled.is_file():
        return str(bundled)
    installed = shutil.which("ffmpeg")
    if installed:
        return installed
    if platform.machine().lower() not in ("amd64", "x86_64"):
        raise ValueError("请自行安装适合本机架构的 FFmpeg，并把 bin 加入 PATH。")
    target = Path(os.environ["LOCALAPPDATA"]) / "XTMonitor" / "ffmpeg-0.6.0.exe"
    if target.is_file():
        return str(target)
    target.parent.mkdir(parents=True, exist_ok=True)
    print("首次启动，正在下载并校验 FFmpeg（约 31 MB）…", flush=True)
    with tempfile.TemporaryDirectory(dir=target.parent) as scratch:
        wheel = Path(scratch) / "ffmpeg.whl"
        with urlopen(WHEEL, timeout=60) as response, wheel.open("wb") as output:
            digest = hashlib.sha256()
            size = 0
            while block := response.read(65536):
                size += len(block)
                if size > 35 * 1024 * 1024:
                    raise ValueError("FFmpeg 下载大小超过预期")
                digest.update(block)
                output.write(block)
        if digest.hexdigest() != SHA256:
            raise ValueError("FFmpeg 下载校验失败，请重试")
        binary = Path(scratch) / "ffmpeg.exe"
        with ZipFile(wheel) as bundle, binary.open("wb") as output:
            name, = [name for name in bundle.namelist() if name.startswith("imageio_ffmpeg/binaries/ffmpeg-")
                     and name.endswith(".exe")]
            with bundle.open(name) as source:
                shutil.copyfileobj(source, output)
        binary.replace(target)
    return str(target)


if __name__ == "__main__":
    if sys.version_info < (3, 10):
        sys.exit("请使用 Python 3.10 或更新版本。")
    try:
        os.environ["XT_MONITOR_FFMPEG"] = ffmpeg()
    except (OSError, ValueError) as exc:
        sys.exit(f"FFmpeg 准备失败。可将可用的 ffmpeg.exe 放到 start.cmd 同目录后重试。\n{exc}")
    from monitor import main

    main()
