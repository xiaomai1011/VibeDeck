"""Generate the VibeDeck (Maisei Planetarium / MyGO!!!!! Edition) application icon.

Visual motif: Sculptural flat-print Planetarium Astrolabe emblem ("迷星星盘").
Matte midnight sky plate (#070B14) with a crisp 1px rim (#24314A), subtle outer
celestial orbit ring, dashed warm-amber telescope reticle (#E09858), razor-sharp
4-point geometric Polaris star (#EEF2FA), and two orbiting companion stars
(amber focus beacon + Tomori sky star). Zero glossy gradients or plastic bevels;
engineered for instant legibility from 16x16 Windows tray up to 256x256 Desktop.
"""

from io import BytesIO
import math
import os
from pathlib import Path
import shutil
import struct

from PIL import Image, ImageDraw

ROOT = Path(__file__).resolve().parents[1]
S = 1024

SKY_BG = (7, 11, 20, 255)          # #070B14 matte planetarium midnight
RIM_COL = (36, 49, 74, 255)        # #24314A crisp architectural rim
OUTER_ORBIT = (238, 242, 250, 62)  # faint chalk-white outer orbit
AMBER_RETICLE = (224, 152, 88, 220)  # #E09858 night-vision amber reticle
STAR_CHALK = (238, 242, 250, 255)  # #EEF2FA geometric Polaris star
STAR_TOMORI = (119, 187, 221, 255) # #77BBDD Tomori sky companion star
STAR_AMBER = (224, 152, 88, 255)   # #E09858 locked focus star


def draw_dashed_circle(
    draw: ImageDraw.ImageDraw,
    cx: int,
    cy: int,
    radius: int,
    color: tuple[int, int, int, int],
    width: int,
    segments: int = 12,
    duty: float = 0.56,
) -> None:
    bbox = (cx - radius, cy - radius, cx + radius, cy + radius)
    step = 360.0 / segments
    arc_span = step * duty
    for i in range(segments):
        start = i * step + 12.0
        draw.arc(bbox, start=start, end=start + arc_span, fill=color, width=width)


def make_icon() -> Image.Image:
    # 2x supersampling for crisp anti-aliased geometry.
    scale = 2
    size = S * scale
    img = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    draw = ImageDraw.Draw(img)

    pad = 24 * scale
    radius = 220 * scale
    draw.rounded_rectangle(
        (pad, pad, size - pad, size - pad),
        radius=radius,
        fill=SKY_BG,
        outline=RIM_COL,
        width=20 * scale,
    )

    cx = size // 2
    cy = size // 2

    # Outer celestial orbit circle
    outer_r = 324 * scale
    draw.ellipse(
        (cx - outer_r, cy - outer_r, cx + outer_r, cy + outer_r),
        outline=OUTER_ORBIT,
        width=18 * scale,
    )

    # Inner dashed night-vision amber reticle ring
    inner_r = 186 * scale
    draw_dashed_circle(draw, cx, cy, inner_r, AMBER_RETICLE, width=20 * scale, segments=8, duty=0.55)

    # Razor-sharp 4-point Polaris geometric star (no glossy facets)
    tip = 304 * scale
    waist = 44 * scale
    star_pts = [
        (cx, cy - tip),
        (cx + waist, cy - waist),
        (cx + tip, cy),
        (cx + waist, cy + waist),
        (cx, cy + tip),
        (cx - waist, cy + waist),
        (cx - tip, cy),
        (cx - waist, cy - waist),
    ]
    draw.polygon(star_pts, fill=STAR_CHALK)

    # Subtle matte midnight pinhole at very center for precision instrument look
    pin_r = 22 * scale
    draw.ellipse((cx - pin_r, cy - pin_r, cx + pin_r, cy + pin_r), fill=SKY_BG)

    # Top-right orbiting amber focus beacon on outer orbit (-45 deg)
    ax = int(cx + math.cos(-math.pi / 4) * outer_r)
    ay = int(cy + math.sin(-math.pi / 4) * outer_r)
    ar = 56 * scale
    draw.ellipse((ax - ar - 14 * scale, ay - ar - 14 * scale, ax + ar + 14 * scale, ay + ar + 14 * scale), fill=SKY_BG)
    draw.ellipse((ax - ar, ay - ar, ax + ar, ay + ar), fill=STAR_AMBER)

    # Bottom-left Tomori sky companion star on outer orbit (+135 deg)
    tx = int(cx + math.cos(3 * math.pi / 4) * outer_r)
    ty = int(cy + math.sin(3 * math.pi / 4) * outer_r)
    tr = 38 * scale
    draw.ellipse((tx - tr - 10 * scale, ty - tr - 10 * scale, tx + tr + 10 * scale, ty + tr + 10 * scale), fill=SKY_BG)
    draw.ellipse((tx - tr, ty - tr, tx + tr, ty + tr), fill=STAR_TOMORI)

    return img.resize((S, S), Image.Resampling.LANCZOS)


def encode_ico_bmp_entry(img: Image.Image) -> bytes:
    """Encode a <=128px RGBA frame as a standard 32-bit BGRA BMP/DIB ICO entry."""
    rgba = img.convert("RGBA")
    w, h = rgba.size
    pixels = rgba.tobytes()

    xor_rows = bytearray()
    row_stride = w * 4
    for y in range(h - 1, -1, -1):
        start = y * row_stride
        row = pixels[start : start + row_stride]
        for x in range(0, row_stride, 4):
            r, g, b, a = row[x], row[x + 1], row[x + 2], row[x + 3]
            xor_rows.extend((b, g, r, a))

    and_row_bytes = ((w + 31) // 32) * 4
    and_mask = bytearray()
    for y in range(h - 1, -1, -1):
        row_bits = bytearray(and_row_bytes)
        start = y * row_stride
        for x in range(w):
            a = pixels[start + x * 4 + 3]
            if a < 16:
                row_bits[x // 8] |= 1 << (7 - (x % 8))
        and_mask.extend(row_bits)

    header = struct.pack(
        "<IiiHHIIiiII",
        40,
        w,
        h * 2,
        1,
        32,
        0,
        len(xor_rows) + len(and_mask),
        0,
        0,
        0,
        0,
    )
    return header + xor_rows + and_mask


def save_windows_ico(master: Image.Image, target: Path) -> None:
    sizes = [16, 24, 32, 48, 64, 128, 256]
    entries: list[tuple[int, bytes]] = []
    for sz in sizes:
        frame = master.resize((sz, sz), Image.Resampling.LANCZOS)
        if sz >= 256:
            buf = BytesIO()
            frame.save(buf, format="PNG")
            entries.append((sz, buf.getvalue()))
        else:
            entries.append((sz, encode_ico_bmp_entry(frame)))

    out = bytearray()
    out.extend(struct.pack("<HHH", 0, 1, len(entries)))
    offset = 6 + 16 * len(entries)
    for sz, blob in entries:
        dim = 0 if sz >= 256 else sz
        out.extend(struct.pack("<BBBBHHII", dim, dim, 0, 0, 1, 32, len(blob), offset))
        offset += len(blob)
    for _, blob in entries:
        out.extend(blob)
    target.write_bytes(bytes(out))


def main() -> None:
    image = make_icon()
    resources = ROOT / "resources"
    resources.mkdir(exist_ok=True)
    icon_png = resources / "icon.png"
    icon_ico = resources / "VibeDeck.ico"
    image.save(icon_png)
    save_windows_ico(image, icon_ico)

    assets = ROOT / "src" / "assets"
    assets.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(icon_png, assets / "icon.png")

    public_dir = ROOT / "public"
    public_dir.mkdir(exist_ok=True)
    image.resize((64, 64), Image.Resampling.LANCZOS).save(public_dir / "favicon.png")
    shutil.copyfile(icon_ico, public_dir / "favicon.ico")

    local_app = os.environ.get("LOCALAPPDATA")
    if local_app:
        local_dir = Path(local_app) / "VibeDeck"
        local_dir.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(icon_ico, local_dir / "VibeDeck.ico")

    print("wrote sculptural Planetarium ICO to resources/VibeDeck.ico, public/favicon.ico, and %LOCALAPPDATA%\\VibeDeck\\VibeDeck.ico")


if __name__ == "__main__":
    main()
