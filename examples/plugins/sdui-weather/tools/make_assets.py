#!/usr/bin/env python3
"""Builds the pictures of the sdui-weather example into ../assets.

  sky/<mood>-<phase>.mp4   a short sky loop (H.264, muted, seamless)
  sky/<mood>-<phase>.jpg   its first frame, the poster
  sun.png                  the sun's disc with its glow, on transparency
  sun-photo.jpg            the bundled photo of the sun, until a live one is read
  moon/<0..15>.png         the moon in sixteen phases, on transparency

Run it again after changing a look: python3 tools/make_assets.py
Needs numpy, Pillow and ffmpeg (libx264). The result is committed, so
installing the plugin needs none of them.

Every loop is drawn from textures that tile, scrolled by a whole number of
tiles over the loop: its last frame runs into its first. They stay small on
purpose (Evey refuses a video over 3 MiB): low resolution, soft shapes, a
few seconds.
"""
import os
import subprocess
import sys

import numpy as np
from PIL import Image, ImageFilter

HERE = os.path.dirname(os.path.abspath(__file__))
OUT = os.path.join(HERE, "..", "assets")
W, H, FPS, SECONDS = 640, 360, 20, 6
FRAMES = FPS * SECONDS

MOODS = ["clear", "cloudy", "fog", "rain", "snow", "storm"]
PHASES = ["day", "dusk", "night"]

# Top and horizon colours of the sky, per phase, then pulled toward grey by
# the mood.
SKY = {
    "day": ((38, 110, 200), (150, 200, 240)),
    "dusk": ((40, 50, 110), (240, 150, 90)),
    "night": ((4, 8, 24), (20, 32, 66)),
}
# mood: (grey pull, cloud cover, cloud darkness, fog)
LOOK = {
    "clear": (0.00, 0.22, 0.00, 0.00),
    "cloudy": (0.45, 0.80, 0.15, 0.05),
    "fog": (0.60, 0.60, 0.05, 0.75),
    "rain": (0.60, 0.88, 0.35, 0.10),
    "snow": (0.50, 0.82, 0.10, 0.20),
    "storm": (0.75, 0.96, 0.60, 0.05),
}


def tile_noise(rng, w, h, falloff):
    """Fractal noise that tiles both ways: filtered white noise."""
    spec = np.fft.fft2(rng.standard_normal((h, w)))
    fy = np.fft.fftfreq(h)[:, None] * h
    fx = np.fft.fftfreq(w)[None, :] * w
    radius = np.sqrt(fx * fx + fy * fy)
    radius[0, 0] = 1
    out = np.real(np.fft.ifft2(spec / radius**falloff))
    out -= out.min()
    return out / out.max()


def smooth(edge0, edge1, x):
    t = np.clip((x - edge0) / (edge1 - edge0), 0, 1)
    return t * t * (3 - 2 * t)


def streaks(rng, count, length, slant):
    """A tile of falling streaks (rain) or dots (snow, length 1)."""
    tile = np.zeros((H, W), np.float32)
    xs = rng.integers(0, W, count)
    ys = rng.integers(0, H, count)
    gain = rng.uniform(0.35, 1.0, count)
    for x, y, g in zip(xs, ys, gain):
        for i in range(length):
            tile[(y + i) % H, (x + int(i * slant)) % W] = max(tile[(y + i) % H, (x + int(i * slant)) % W], g * (i + 1) / length)
    return tile


def frames(mood, phase):
    rng = np.random.default_rng(MOODS.index(mood) * 10 + PHASES.index(phase))
    grey, cover, dark, fog = LOOK[mood]
    top, horizon = (np.array(c, np.float32) for c in SKY[phase])
    ramp = (np.linspace(0, 1, H, dtype=np.float32) ** 1.4)[:, None, None]
    sky = top * (1 - ramp) + horizon * ramp
    lum = sky.mean(axis=2, keepdims=True)
    night = phase == "night"
    sky = sky * (1 - grey) + (lum * (0.75 if night else 0.95)) * grey
    sky = np.broadcast_to(sky, (H, W, 3)).copy()

    far = tile_noise(rng, W, H, 1.9)
    near = tile_noise(rng, W, H, 1.6)
    haze = tile_noise(rng, W, H, 2.6)
    cloud_light = np.array({"day": (250, 250, 252), "dusk": (250, 190, 160), "night": (60, 70, 100)}[phase], np.float32)
    cloud_light = cloud_light * (1 - dark) + cloud_light.mean() * 0.35 * dark
    fog_light = np.array({"day": (215, 220, 226), "dusk": (200, 170, 160), "night": (46, 52, 70)}[phase], np.float32)

    stars = None
    if night and cover < 0.5:
        stars = np.zeros((H, W), np.float32)
        n = 260
        sx, sy = rng.integers(0, W, n), (rng.random(n) ** 1.6 * H * 0.8).astype(int)
        stars[sy, sx] = rng.uniform(0.4, 1.0, n)
        twinkle_phase = np.zeros((H, W), np.float32)
        twinkle_phase[sy, sx] = rng.uniform(0, 2 * np.pi, n)
        twinkle_rate = np.zeros((H, W), np.float32)
        twinkle_rate[sy, sx] = rng.integers(1, 4, n)

    rain = streaks(rng, 520 if mood == "storm" else 380, 16, 0.25) if mood in ("rain", "storm") else None
    snow_near = streaks(rng, 150, 1, 0) if mood == "snow" else None
    snow_far = streaks(rng, 260, 1, 0) if mood == "snow" else None
    # Two flashes a loop, away from the seam.
    flashes = [(0.22, 0.05), (0.26, 0.03), (0.71, 0.06)] if mood == "storm" else []
    yy = np.arange(H)[:, None]
    dim = 1.0 if night else 1 - 0.5 * grey

    for f in range(FRAMES):
        t = f / FRAMES
        img = sky.copy()
        if stars is not None:
            img += (stars * (0.65 + 0.35 * np.sin(2 * np.pi * t * twinkle_rate + twinkle_phase)))[:, :, None] * 255
        a = np.roll(far, int(round(t * W)), axis=1)
        b = np.roll(near, int(round(t * 2 * W)), axis=1)
        field = 0.6 * a + 0.4 * b
        # Clouds thin out toward the horizon on a clear day, fill the frame otherwise.
        height = 1 - smooth(0.35, 0.95, yy / H) * (1 - cover)
        alpha = smooth(1 - cover - 0.08, 1 - cover + 0.22, field * height + cover * 0.25) * (0.55 + 0.45 * cover)
        shade = 1 - dark * 0.5 * smooth(0.3, 0.9, b)
        img = img * (1 - alpha[:, :, None]) + (cloud_light * shade[:, :, None]) * alpha[:, :, None]
        if fog > 0:
            drift = np.roll(haze, int(round(t * W)), axis=1)
            veil = fog * (0.55 + 0.45 * drift) * (0.5 + 0.5 * smooth(0.0, 0.9, yy / H))
            img = img * (1 - veil[:, :, None]) + fog_light * veil[:, :, None]
        if rain is not None:
            fall = np.roll(np.roll(rain, int(round(t * 3 * H)), axis=0), int(round(t * W)), axis=1)
            img += fall[:, :, None] * (70 if not night else 45)
        if snow_near is not None:
            sway = int(round(6 * np.sin(2 * np.pi * t)))
            far_fall = np.roll(np.roll(snow_far, int(round(t * H)), axis=0), -sway, axis=1)
            near_fall = np.roll(np.roll(snow_near, int(round(t * 2 * H)), axis=0), sway * 2, axis=1)
            flakes = np.maximum(far_fall * 0.6, near_fall)
            img += flakes[:, :, None] * (200 if not night else 150)
        for at, width in flashes:
            d = abs(t - at)
            if d < width:
                img += (1 - d / width) * 95
        # A grey sky is drawn darker than it looks outside: the figures over
        # it are white.
        yield np.clip(img * dim, 0, 255).astype(np.uint8)


def encode(mood, phase):
    name = f"{mood}-{phase}"
    path = os.path.join(OUT, "sky", name + ".mp4")
    # Snow keeps its flakes only with a finer quantiser.
    crf = "27" if mood in ("rain", "snow", "storm") else "30"
    ff = subprocess.Popen(
        ["ffmpeg", "-loglevel", "error", "-y", "-f", "rawvideo", "-pix_fmt", "rgb24", "-s", f"{W}x{H}", "-r", str(FPS), "-i", "-",
         "-an", "-c:v", "libx264", "-profile:v", "main", "-level", "3.1", "-pix_fmt", "yuv420p", "-preset", "veryslow", "-crf", crf,
         "-g", str(FRAMES), "-movflags", "+faststart", path],
        stdin=subprocess.PIPE,
    )
    first = None
    for frame in frames(mood, phase):
        if first is None:
            first = frame
        ff.stdin.write(frame.tobytes())
    ff.stdin.close()
    if ff.wait() != 0:
        sys.exit(f"ffmpeg failed on {name}")
    Image.fromarray(first).save(os.path.join(OUT, "sky", name + ".jpg"), quality=72, optimize=True)
    return os.path.getsize(path)


def disc_mask(size, soft=1.5):
    y, x = np.mgrid[0:size, 0:size].astype(np.float32)
    c = (size - 1) / 2
    r = np.sqrt((x - c) ** 2 + (y - c) ** 2)
    return np.clip((size / 2 - 1 - r) / soft, 0, 1), (x - c) / (size / 2 - 1), (y - c) / (size / 2 - 1)


def moon():
    size = 192
    photo = np.asarray(Image.open(os.path.join(HERE, "src", "moon.jpg")).convert("RGB").resize((size, size), Image.LANCZOS), np.float32)
    mask, nx, ny = disc_mask(size)
    limb = np.sqrt(np.clip(1 - ny * ny, 0, 1))
    for step in range(16):
        phase = step / 16  # 0 new, 0.5 full
        # The terminator is an ellipse across the disc; the lit side is the
        # right one while the moon waxes (northern hemisphere).
        k = np.cos(2 * np.pi * phase)
        edge = k * limb
        lit = smooth(-0.04, 0.04, (nx - edge) if phase <= 0.5 else (-edge - nx))
        shade = 0.07 + 0.93 * lit  # earthshine keeps the dark side just visible
        rgb = np.clip(photo * shade[:, :, None] * 1.08, 0, 255)
        alpha = mask * (0.35 + 0.65 * lit) * 255
        out = np.dstack([rgb, alpha]).astype(np.uint8)
        Image.fromarray(out, "RGBA").save(os.path.join(OUT, "moon", f"{step}.png"), optimize=True)


def sun():
    size = 256
    y, x = np.mgrid[0:size, 0:size].astype(np.float32)
    c = (size - 1) / 2
    r = np.sqrt((x - c) ** 2 + (y - c) ** 2) / (size / 2)
    core = smooth(0.40, 0.36, r)
    glow = np.clip(1 - r, 0, 1) ** 2.2
    alpha = np.clip(core + glow * 0.85, 0, 1)
    rgb = np.zeros((size, size, 3), np.float32)
    rgb[:] = (255, 214, 120)
    rgb = rgb * (1 - core[:, :, None]) + np.array((255, 248, 226), np.float32) * core[:, :, None]
    Image.fromarray(np.dstack([rgb, alpha * 255]).astype(np.uint8), "RGBA").save(os.path.join(OUT, "sun.png"), optimize=True)
    Image.open(os.path.join(HERE, "src", "sun_aia171.jpg")).convert("RGB").save(os.path.join(OUT, "sun-photo.jpg"), quality=82, optimize=True)


def main():
    for d in ("sky", "moon"):
        os.makedirs(os.path.join(OUT, d), exist_ok=True)
    sun()
    moon()
    total = 0
    for mood in MOODS:
        for phase in PHASES:
            size = encode(mood, phase)
            total += size
            print(f"{mood}-{phase}.mp4 {size // 1024} kB")
    print(f"videos: {total // 1024} kB")


if __name__ == "__main__":
    main()
