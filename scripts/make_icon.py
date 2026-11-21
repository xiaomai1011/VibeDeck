from PIL import Image, ImageDraw, ImageFilter
import math

S = 2048
img = Image.new("RGBA", (S, S), (8, 20, 17, 255))
px = img.load()

# radial gradient background
cx, cy = S * 0.46, S * 0.42
maxd = math.hypot(S, S) * 0.72
for y in range(S):
    for x in range(0, S, 2):
        d = math.hypot(x - cx, y - cy) / maxd
        t = max(0.0, min(1.0, d))
        r = int(26 * (1 - t) + 7 * t)
        g = int(62 * (1 - t) + 19 * t)
        b = int(51 * (1 - t) + 15 * t)
        px[x, y] = (r, g, b, 255)
        if x + 1 < S:
            px[x + 1, y] = (r, g, b, 255)

draw = ImageDraw.Draw(img, "RGBA")

# soft glow behind the cards
glow = Image.new("RGBA", (S, S), (0, 0, 0, 0))
gd = ImageDraw.Draw(glow)
gd.ellipse((S * 0.18, S * 0.18, S * 0.86, S * 0.86), fill=(216, 243, 122, 26))
glow = glow.filter(ImageFilter.GaussianBlur(120))
img.alpha_composite(glow)

card_w, card_h = 860, 600
front = Image.new("RGBA", (card_w, card_h), (0, 0, 0, 0))
fd = ImageDraw.Draw(front)
fd.rounded_rectangle((0, 0, card_w, card_h), radius=74, fill=(244, 240, 230, 255))
# top bar: little window dots
fd.rounded_rectangle((54, 52, 108, 106), radius=18, fill=(19, 45, 37, 255))
fd.rounded_rectangle((126, 52, 180, 106), radius=18, fill=(216, 243, 122, 255))
fd.rounded_rectangle((198, 52, 252, 106), radius=18, fill=(242, 191, 94, 255))
# big V
try:
    from PIL import ImageFont
    font = ImageFont.truetype("C:/Windows/Fonts/segoeuib.ttf", 300)
    fd.text((58, 135), "V", font=font, fill=(15, 48, 38, 255))
except Exception:
    fd.polygon([(100, 190), (210, 190), (300, 450), (390, 190), (500, 190), (350, 520), (250, 520)], fill=(15, 48, 38, 255))
# activity bars along the bottom
bars = [18, 34, 26, 46, 38, 60, 52]
x = 60
for i, h in enumerate(bars):
    color = (216, 243, 122, 255) if i >= 5 else (19, 45, 37, 235)
    fd.rounded_rectangle((x, 548 - h, x + 46, 548), radius=16, fill=color)
    x += 62
# caption line to the right of the bars
fd.rounded_rectangle((520, 514, 700, 528), radius=7, fill=(19, 45, 37, 110))
fd.rounded_rectangle((520, 542, 610, 556), radius=7, fill=(19, 45, 37, 70))

# shadow behind front card
shadow = Image.new("RGBA", (S, S), (0, 0, 0, 0))
sd = ImageDraw.Draw(shadow)
sd.rounded_rectangle((S / 2 - card_w / 2 + 12, S / 2 - card_h / 2 + 36, S / 2 + card_w / 2 + 12, S / 2 + card_h / 2 + 36), radius=74, fill=(0, 0, 0, 150))
shadow = shadow.filter(ImageFilter.GaussianBlur(36))
img.alpha_composite(shadow)

# side cards, fanned
def side_card(angle, fill):
    layer = Image.new("RGBA", (card_w + 80, card_h + 80), (0, 0, 0, 0))
    d = ImageDraw.Draw(layer)
    d.rounded_rectangle((40, 40, card_w + 40, card_h + 40), radius=74, fill=fill)
    layer = layer.rotate(angle, resample=Image.BICUBIC, expand=True)
    return layer

left = side_card(14, (216, 243, 122, 255))
right = side_card(-11, (242, 191, 94, 255))
img.alpha_composite(left, (int(S * 0.16), int(S * 0.24)))
img.alpha_composite(right, (int(S * 0.39), int(S * 0.21)))
img.alpha_composite(front, (int((S - card_w) / 2), int((S - card_h) / 2) + 30))

# sparkle top right
def sparkle(d, cx, cy, r, fill):
    pts = []
    for i in range(16):
        a = math.pi * 2 * i / 16 - math.pi / 2
        rr = r if i % 4 == 0 else (r * 0.32 if i % 2 == 0 else r * 0.13)
        pts.append((cx + math.cos(a) * rr, cy + math.sin(a) * rr))
    d.polygon(pts, fill=fill)

sparkle(draw, S * 0.83, S * 0.18, 106, (242, 191, 94, 255))
sparkle(draw, S * 0.16, S * 0.83, 48, (244, 240, 230, 220))

img = img.resize((1024, 1024), Image.LANCZOS)
img.save(r"D:\Documents\deepseek-harness\default-workspace\vibedeck\resources\icon.png")
print("icon written")
