#!/usr/bin/env python3
"""生成 XT 项目管理图标：翠绿圆角方块 + 白色 XT。

只写本目录 icon.png / icon.ico，与协助诊断工具的蓝底「诊」标分开。
用 ImageMagick 原生绘图（不用 SVG 文字，MSVG 会把字距撑飞）。
"""
from __future__ import annotations

import subprocess
import tempfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
PNG_OUT = HERE / "icon.png"
ICO_OUT = HERE / "icon.ico"

C1 = "#059669"
C2 = "#047857"
FONT = "Liberation-Sans-Bold"

# 各尺寸单独调字号、字距、垂直微调，避免标题栏 16px 糊掉
# size, pointsize, kerning, y_nudge, pad
SIZES = (
    (16, 9, 0.0, 0, 1),
    (24, 13, 0.2, 0, 1),
    (32, 17, 0.4, 1, 2),
    (48, 26, 0.8, 1, 2),
    (256, 118, 4.0, 6, 8),
)


def convert(*args: str) -> None:
    subprocess.run(["convert", *args], check=True)


def render(size: int, pointsize: float, kerning: float, y_nudge: int, pad: int, dest: Path) -> None:
    inner = size - 2 * pad
    # 圆角约为边长 19%，小尺寸略收，避免把字切掉
    rad = max(2, int(inner * (0.16 if size <= 24 else 0.19)))
    x1, y1 = pad, pad
    x2, y2 = size - pad - 1, size - pad - 1
    convert(
        "-size", f"{size}x{size}",
        f"gradient:{C1}-{C2}",
        "(",
        "+clone",
        "-alpha", "extract",
        "-fill", "black",
        "-colorize", "100",
        "-fill", "white",
        "-draw", f"roundrectangle {x1},{y1} {x2},{y2} {rad},{rad}",
        ")",
        "-alpha", "off",
        "-compose", "CopyOpacity",
        "-composite",
        "-font", FONT,
        "-fill", "white",
        "-pointsize", str(pointsize),
        "-kerning", str(kerning),
        "-gravity", "center",
        "-annotate", f"+0+{y_nudge}",
        "XT",
        "-depth", "8",
        f"PNG32:{dest}",
    )


def main() -> None:
    with tempfile.TemporaryDirectory(prefix="xt-icon-") as tmp:
        tmp_path = Path(tmp)
        pngs: list[Path] = []
        for size, pointsize, kerning, y_nudge, pad in SIZES:
            png = tmp_path / f"icon-{size}.png"
            render(size, pointsize, kerning, y_nudge, pad, png)
            pngs.append(png)
        convert(str(pngs[-1]), "-depth", "8", f"PNG32:{PNG_OUT}")
        convert(*[str(p) for p in pngs], str(ICO_OUT))
    print(f"saved: {PNG_OUT}")
    print(f"saved: {ICO_OUT}")


if __name__ == "__main__":
    main()
