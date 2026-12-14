# 生成应用图标：蓝色圆角方块 + 白色「诊」字，输出 icon.png（256x256）
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Drawing

$size = 256
$bmp = New-Object System.Drawing.Bitmap($size, $size)
$gfx = [System.Drawing.Graphics]::FromImage($bmp)
$gfx.SmoothingMode = [System.Drawing.Drawing2D.SmoothingMode]::AntiAlias
$gfx.TextRenderingHint = [System.Drawing.Text.TextRenderingHint]::AntiAlias
$gfx.Clear([System.Drawing.Color]::Transparent)

$pad = 8
$side = $size - 2 * $pad
$rect = New-Object System.Drawing.Rectangle($pad, $pad, $side, $side)
$rad = 48
$gp = New-Object System.Drawing.Drawing2D.GraphicsPath
$gp.AddArc($rect.X, $rect.Y, $rad, $rad, 180, 90)
$gp.AddArc($rect.Right - $rad, $rect.Y, $rad, $rad, 270, 90)
$gp.AddArc($rect.Right - $rad, $rect.Bottom - $rad, $rad, $rad, 0, 90)
$gp.AddArc($rect.X, $rect.Bottom - $rad, $rad, $rad, 90, 90)
$gp.CloseFigure()

$c1 = [System.Drawing.Color]::FromArgb(37, 99, 235)
$c2 = [System.Drawing.Color]::FromArgb(29, 78, 216)
$brush = New-Object System.Drawing.Drawing2D.LinearGradientBrush($rect, $c1, $c2, [single]90)
$gfx.FillPath($brush, $gp)

$fontPx = [single]($size * 0.42)
$font = New-Object System.Drawing.Font('Microsoft YaHei', $fontPx, [System.Drawing.FontStyle]::Bold, [System.Drawing.GraphicsUnit]::Pixel)
$fmt = New-Object System.Drawing.StringFormat
$fmt.Alignment = [System.Drawing.StringAlignment]::Center
$fmt.LineAlignment = [System.Drawing.StringAlignment]::Center
$layout = New-Object System.Drawing.RectangleF(0, 0, $size, $size)
$glyph = [string][char]0x8BCA   #「诊」，用码点写避免脚本编码问题
$gfx.DrawString($glyph, $font, [System.Drawing.Brushes]::White, $layout, $fmt)

$gfx.Dispose()
$out = Join-Path $PSScriptRoot 'icon.png'
$bmp.Save($out, [System.Drawing.Imaging.ImageFormat]::Png)
$bmp.Dispose()
Write-Host "saved: $out"
