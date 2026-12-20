// node record.mjs <page> <outdir> <width> <height> <frames>: PNG frames of
// every sky, drawn by the theme's renderer in a headless Chromium.
import { createRequire } from "module";
import fs from "fs";
import path from "path";
import { fileURLToPath } from "url";

const here = path.dirname(fileURLToPath(import.meta.url));
const require = createRequire(path.join(here, "../../../../../tests/e2e/package.json"));
const { chromium } = require("playwright");
const [page_, out, W, H, N] = process.argv.slice(2);
const MOODS = ["clear", "cloudy", "fog", "rain", "snow", "storm"];
const PHASES = ["day", "dusk", "night"];

// SwiftShader: the same picture on any machine, with or without a GPU.
const browser = await chromium.launch({ args: ["--use-angle=swiftshader", "--enable-unsafe-swiftshader", "--ignore-gpu-blocklist"] });
const page = await browser.newPage({ viewport: { width: +W, height: +H } });
page.on("pageerror", (e) => console.error("pageerror", e.message));
await page.goto("file://" + path.resolve(page_));
// A night sky per eighth of the moon's month, 0 the new moon, 4 the full.
const JOBS = [];
for (const mood of MOODS) for (const phase of PHASES) {
  if (phase === "night") for (let k = 0; k < 8; k++) JOBS.push([mood, phase, k / 8, `${mood}-night-${k}`, "sky"]);
  else JOBS.push([mood, phase, 0.5, `${mood}-${phase}`, "sky"]);
}
// The rain, the snow and the storm's rain alone, once each for every sky.
for (const mood of ["rain", "snow", "storm"]) JOBS.push([mood, "day", 0.5, `fx-${mood}`, "fx"]);
for (const [mood, phase, moon, name, layer] of JOBS) {
  const dir = path.join(out, name);
  fs.mkdirSync(dir, { recursive: true });
  await page.evaluate(([m, p, w, h, mo, ly]) => window.setup(m, p, w, h, mo, ly), [mood, phase, +W, +H, moon, layer]);
  await page.waitForTimeout(600); // the sun's and the moon's textures
  for (let i = 0; i < +N; i++) {
    const url = await page.evaluate((t) => window.frame(t), i / 20);
    fs.writeFileSync(path.join(dir, `${String(i).padStart(4, "0")}.png`), Buffer.from(url.split(",")[1], "base64"));
  }
  console.log(name);
}
await browser.close();
