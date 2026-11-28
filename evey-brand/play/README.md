# Google Play - visual assets

| File | Play format | Constraint |
|---|---|---|
| `play-icon-512.png` | App icon | 512x512, PNG, < 1 MB |
| `play-feature-graphic-1024x500.png` | Feature graphic | 1024x500, PNG, < 15 MB |
| `play-tv-banner-1280x720.png` | TV banner (Android TV listing) | 1280x720, PNG, < 15 MB |

The `.svg` files are the source, the `.png` files are their render. After changing an SVG:

```bash
node evey-brand/play/render.mjs
```

The render goes through the Playwright chromium shipped with `tests/e2e` (no
cairosvg/ImageMagick on the machine) and embeds the front-end's Inter woff2 for
the baseline, otherwise it would fall back to a substitute font.

## Layout choices

- **Icon**: full bleed, no rounded corners baked into the image - Play applies
  its own rounded-corner mask. The V fits in a 330 px central square, so it
  survives the mask as well as the 48 px rendering in the app list.
- **Feature graphic**: Play may crop and overlay depending on the surface, so
  all content stays in the center, more than 200 px from the edges.
