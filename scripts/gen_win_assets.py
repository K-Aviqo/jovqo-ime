#!/usr/bin/env python3
"""
Generate multi-resolution Windows .ico icon ( Deep Pine Green + Gold JOVQO emblem),
Windows DPI-Aware Manifest, and RC file for embedding into JOVQO-IME.exe via windres.
Brand: JOVQO | Author: JOVQO
"""

import math
import os
from PIL import Image, ImageDraw, ImageFilter

ASSETS_DIR = "/home/antigravity/jovqo-ime/assets"
CMD_DIR = "/home/antigravity/jovqo-ime/cmd/jovqo-ime"
os.makedirs(ASSETS_DIR, exist_ok=True)


def render_jovqo_icon(size: int = 512) -> Image.Image:
    img = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    px = img.load()
    cx = cy = (size - 1) / 2.0
    pad = size * 0.06
    half = size / 2.0 - pad
    rad = size * 0.22
    hx = half - rad
    hy = half - rad

    for y in range(size):
        for x in range(size):
            dx = abs(x - cx) - hx
            dy = abs(y - cy) - hy
            d = math.hypot(max(dx, 0.0), max(dy, 0.0)) + min(max(dx, dy), 0.0) - rad
            if d > 1.2:
                continue
            cov = 1.0 if d < -1.2 else max(0.0, min(1.0, 0.5 - d / 2.4))

            tx = x / size
            ty = y / size
            # Deep Pine Green liquid glass gradient
            r = 8.0 + 14.0 * (1.0 - ty) + 8.0 * (1.0 - abs(tx - 0.35))
            g = 28.0 + 46.0 * (1.0 - ty) + 14.0 * (1.0 - abs(tx - 0.35))
            b = 21.0 + 34.0 * (1.0 - ty) + 10.0 * (1.0 - abs(tx - 0.35))

            # Liquid top specular glaze
            if ty < 0.42:
                sheen = ((0.42 - ty) / 0.42) ** 1.6 * 42.0
                r += sheen * 0.95
                g += sheen * 1.15
                b += sheen * 0.95

            # Metallic Champagne Gold outer bezel
            border_w = size * 0.042
            if d > -border_w:
                mix = max(0.0, min(1.0, (d + border_w) / (border_w * 0.55)))
                gold_wave = 0.5 + 0.5 * math.sin((tx + ty) * math.pi * 1.5)
                gr = 196.0 + 54.0 * gold_wave
                gg = 152.0 + 70.0 * gold_wave
                gb = 44.0 + 96.0 * gold_wave
                r = r * (1 - mix) + gr * mix
                g = g * (1 - mix) + gg * mix
                b = b * (1 - mix) + gb * mix

            px[x, y] = (
                int(max(0, min(255, r))),
                int(max(0, min(255, g))),
                int(max(0, min(255, b))),
                int(max(0, min(255, cov * 255))),
            )

    # Draw glowing golden "J" monogram + pine diamond accent using seamless stroke geometry
    glow = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    gd = ImageDraw.Draw(glow)
    s = size / 512.0

    # Top serif bar of J
    gd.rounded_rectangle([168 * s, 124 * s, 358 * s, 166 * s], radius=20 * s, fill=(246, 222, 138, 255))
    # Vertical stem of J
    gd.rounded_rectangle([262 * s, 146 * s, 314 * s, 304 * s], radius=22 * s, fill=(238, 206, 108, 255))
    # Smooth curved hook of J via dense circle sweep along circular arc (zero segment gaps)
    cx_h, cy_h, rad_h = 228 * s, 294 * s, 60 * s
    r_cap = 26 * s
    for step in range(0, 310):
        th = math.radians(step * 0.5)
        px_h = cx_h + rad_h * math.cos(th)
        py_h = cy_h + rad_h * math.sin(th)
        gd.ellipse([px_h - r_cap, py_h - r_cap, px_h + r_cap, py_h + r_cap], fill=(238, 206, 108, 255))

    # Inner decorative golden diamond spark
    gd.polygon([(192 * s, 224 * s), (212 * s, 204 * s), (232 * s, 224 * s), (212 * s, 244 * s)], fill=(252, 236, 172, 255))

    blurred = glow.filter(ImageFilter.GaussianBlur(radius=9 * s))
    img = Image.alpha_composite(img, blurred)
    img = Image.alpha_composite(img, glow)
    return img


def main():
    icon_512 = render_jovqo_icon(512)
    png_path = os.path.join(ASSETS_DIR, "jovqo-icon.png")
    ico_path = os.path.join(ASSETS_DIR, "jovqo.ico")
    icon_512.save(png_path, format="PNG")
    icon_512.save(
        ico_path,
        format="ICO",
        sizes=[(256, 256), (128, 128), (64, 64), (48, 48), (32, 32), (16, 16)],
    )
    print(f"Generated {png_path} and {ico_path}")

    manifest = """<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <assemblyIdentity version="1.0.0.0" processorArchitecture="amd64" name="JOVQO.ChineseIME" type="win32"/>
  <description>JOVQO 中文输入法 · JOVQO</description>
  <application xmlns="urn:schemas-microsoft-com:asm.v3">
    <windowsSettings>
      <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2, PerMonitor</dpiAwareness>
      <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware>
    </windowsSettings>
  </application>
  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v2">
    <security>
      <requestedPrivileges>
        <requestedExecutionLevel level="asInvoker" uiAccess="false"/>
      </requestedPrivileges>
    </security>
  </trustInfo>
</assembly>
"""
    manifest_path = os.path.join(CMD_DIR, "jovqo.manifest")
    with open(manifest_path, "w", encoding="utf-8") as f:
        f.write(manifest)

    rc = """1 ICON "../../assets/jovqo.ico"
1 24 "jovqo.manifest"

1 VERSIONINFO
FILEVERSION     1,1,4,0
PRODUCTVERSION  1,1,4,0
FILEOS          0x00040004
FILETYPE        0x00000001
BEGIN
  BLOCK "StringFileInfo"
  BEGIN
    BLOCK "080404B0"
    BEGIN
      VALUE "CompanyName",      "JOVQO"
      VALUE "FileDescription",  "JOVQO Chinese IME Engine & TSF Studio ( Pine Green + Gold) - Author K"
      VALUE "FileVersion",      "1.1.4.0"
      VALUE "InternalName",     "JOVQO-IME"
      VALUE "LegalCopyright",   "Copyright (C) 2026 JOVQO / Author K (GPL-3.0-or-later)"
      VALUE "OriginalFilename", "JOVQO-IME.exe"
      VALUE "ProductName",      "JOVQO Chinese IME (TSF)"
      VALUE "ProductVersion",   "1.1.4.0"
    END
  END
  BLOCK "VarFileInfo"
  BEGIN
    VALUE "Translation", 0x0804, 1200
  END
END
"""
    rc_path = os.path.join(CMD_DIR, "jovqo.rc")
    with open(rc_path, "w", encoding="utf-8") as f:
        f.write(rc)
    print(f"Generated {manifest_path} and {rc_path}")


if __name__ == "__main__":
    main()
