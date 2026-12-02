# Evey - Brand Kit

Visual identity system for the Evey project (self-hosted media server).

## Contents

```
evey-brand/
├── svg/                          # Vector - source of truth
│   ├── evey-wordmark.svg                    # Main logo (red V on light background)
│   ├── evey-wordmark-mono.svg               # No red
│   ├── evey-wordmark-inverted.svg           # On black background
│   ├── evey-wordmark-inverted-mono.svg      # On black background, no red
│   ├── evey-wordmark-transparent.svg        # Transparent background (mask)
│   └── evey-wordmark-transparent-white.svg  # Transparent, white letters
├── png/                          # Wordmark as PNG (400 → 4000px)
├── favicon/
│   ├── favicon.svg               # SVG (recommended for modern browsers)
│   ├── favicon.ico               # Multi-size 16/32/48/64/128
│   ├── favicon-{16..512}.png     # All standard sizes
│   ├── apple-touch-icon-180.png  # iOS
│   └── android-chrome-{192,512}.png
├── play/                         # Google Play
│   ├── play-icon-512.png                    # App icon (512×512)
│   └── play-feature-graphic-1024x500.png    # Feature graphic (1024×500)
└── social/
    ├── github-social.png         # 1280×640 (GitHub repo card)
    ├── og-image.png              # 1200×630 (Open Graph / og:image)
    ├── twitter-header.png        # 1500×500
    └── readme-hero.png           # 1600×400
```

## Colors

| Token       | Hex       | Usage                                    |
|-------------|-----------|------------------------------------------|
| `--evey-bg` | `#FFFFFF` | Light background                         |
| `--evey-fg` | `#0A0A0A` | Letters E, Y                             |
| `--evey-v`  | `#DC2626` | Letter V                                 |
| `--evey-bg-dark` | `#0A0A0A` | Dark mode background                |

## Typography

**Archivo Black** (Google Fonts, OFL) - a free alternative to Arial Black.
The SVGs embed the glyphs as `<path>`: no font dependency on the client side.

## Editing

No `.psd` (proprietary Adobe format, not freely reproducible).

To edit the system:

1. **Inkscape** (free, open source) - opens `.svg` files directly
2. **Figma** - File > Import > select the SVG
3. **Affinity Designer** - native SVG support

The SVG is the source. To regenerate the PNGs after a change:
```bash
cairosvg evey-wordmark.svg -o output.png -W 2400
```

## Web integration

### HTML head (full favicon set)
```html
<link rel="icon" type="image/svg+xml" href="/favicon/favicon.svg">
<link rel="icon" type="image/png" sizes="32x32" href="/favicon/favicon-32.png">
<link rel="icon" type="image/png" sizes="16x16" href="/favicon/favicon-16.png">
<link rel="apple-touch-icon" sizes="180x180" href="/favicon/apple-touch-icon-180.png">
<link rel="manifest" href="/favicon/site.webmanifest">
<meta property="og:image" content="/social/og-image.png">
<meta name="twitter:card" content="summary_large_image">
<meta name="twitter:image" content="/social/og-image.png">
```

### GitHub README
```markdown
<p align="center">
  <img src="evey-brand/social/readme-hero.png" alt="Evey" width="800">
</p>
```

### GitHub repo social preview
Settings → Social preview → upload `social/github-social.png`.

## Usage rules

- Minimum clear space around the logo = the height of one letter.
- The horizontal bar is part of the logo - do not remove it.
- The red V is part of the logo - do not make it black except in the explicit mono variant.
- Do not stretch, distort, or add shadows, gradients or glow.
- Do not change the spacing between the letters.

## License

The Evey code is licensed under AGPLv3 (see `LICENSE.md` at the repository root). The Evey name and logo are not covered by that license.
