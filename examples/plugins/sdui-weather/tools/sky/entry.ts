// The weather theme's own sky, frame by frame, for the sdui-weather videos:
// bundled against a checkout of evey-plugin-weather by record.sh.
import { GlRenderer } from "@weather/adapters/render/GlRenderer";
import { conditionToScene } from "@weather/domain/services/conditionToScene";
import { computeDayCycle } from "@weather/domain/services/dayCycle";
import { mixPalette } from "@weather/domain/services/paletteMixer";
import { stepThunder } from "@weather/domain/services/thunder";

// Touches to the theme's shader for a band at the top of a page. The
// shadowed side of the moon lets the sky through, as a real crescent does,
// instead of a grey disc, and the sun and the moon are drawn the same size
// on screen. At night the clouds are darker and lit by the
// moon behind them: their edges silvered and their thin parts glowing near
// it, the moon showing through the gaps. And a cloudy sky reaches the
// bottom edge: the theme thins its clouds there toward a horizon the band
// does not have. The glows are dithered, so their gradients do not break
// into rings in eight bits.
const MOONLIT = `
  if (uMoonI > 0.004) {
    vec2 dmc = vec2((uv.x - uMoonPos.x) * aspect, uv.y - uMoonPos.y);
    moonNear = exp(-dot(dmc, dmc) * 2.9);
    col *= mix(1.0, 0.6, uMoonI);
    col += vec3(0.80, 0.86, 1.0) * uMoonI * moonNear * (rim * 1.2 * smoothstep(0.12, 0.35, length(dmc)) + (1.0 - core) * 0.30);
  }`;
const TOUCHES: [string, string][] = [
  ["float MR = 0.40;", "float MR = 0.31;"],
  ["float SR = 0.29;", "float SR = 0.313;"],
  ["float rim = clamp((raw - rawLit) * 3.5, 0.0, 1.0);", "vec2 lp = uSunI >= uMoonI ? uSunPos : uMoonPos; float rim = clamp((raw - rawLit) * 3.5, 0.0, 1.0) * smoothstep(0.04, 0.22, length(vec2((uv.x - lp.x) * aspect, uv.y - lp.y)));"],
  ["exp(-rm * rm * 7.0) * 0.26 * uMoonI", "exp(-rm * rm * 10.0) * 0.30 * uMoonI"],
  ["acc = ovr(acc, lifted * lit, discAA * uMoonI);", "acc = ovr(acc, lifted, discAA * uMoonI * (1.0 - shadowMask));"],
  ["col += uSunlight * rim * coverage * (0.35 + 0.40 * uGolden);", "col += uSunlight * rim * coverage * (0.35 + 0.40 * uGolden);\n  float moonNear = 0.0;" + MOONLIT],
  ["gl_FragColor = acc;", "if (acc.a > 0.004 && acc.a < 0.996) acc.a = clamp(acc.a + (hash21(gl_FragCoord.xy) - 0.5) * 3.0 / 255.0, 0.0, 1.0);\n  gl_FragColor = acc;"],
  ["float vm = smoothstep(0.02, bandLo, uv.y);", "float vm = mix(smoothstep(0.02, bandLo, uv.y), 1.0, uCover);"],
];
const shaderSource = WebGLRenderingContext.prototype.shaderSource;
WebGLRenderingContext.prototype.shaderSource = function (this: WebGLRenderingContext, sh: WebGLShader, src: string) {
  if (src.includes("uMoonTex")) {
    for (const [from, to] of TOUCHES) {
      if (!src.includes(from)) throw new Error(`the theme's shader changed: ${from}`);
      src = src.replace(from, to);
    }
  }
  shaderSource.call(this, sh, src);
};

const CODES: Record<string, number> = { clear: 0, cloudy: 3, fog: 45, rain: 63, snow: 73, storm: 95 };
const H = 3600e3;

function times(phase: string, now: number) {
  // A third of the way along its arc, clear of the temperature in the top
  // corner, as the theme shows it in the evening.
  if (phase === "day") return { sunrises: [now - 3.6 * H], sunsets: [now + 8.4 * H] };
  if (phase === "dusk") return { sunrises: [now - 11.6 * H], sunsets: [now + 0.4 * H] };
  return { sunrises: [now - 15.6 * H, now + 8.4 * H], sunsets: [now - 3.6 * H] };
}

(window as any).setup = (mood: string, phase: string, w: number, h: number, moon: number, layer: string) => {
  document.body.innerHTML = "";
  document.body.style.margin = "0";
  const host = document.createElement("div");
  host.style.cssText = `position:relative;width:${w}px;height:${h}px;`;
  document.body.appendChild(host);
  const r: any = new GlRenderer();
  r.quality = { scale: 1, fps: 20, maxDpr: 1 };
  r.reducedMotion = false;
  r.mount(host);
  r.running = false;
  cancelAnimationFrame(r.raf);
  const now = Date.UTC(2026, 5, 15, 12);
  const params = conditionToScene({
    conditionCode: CODES[mood], precipitationType: mood === "rain" || mood === "storm" ? "rain" : mood === "snow" ? "snow" : "none",
    precipIntensity: mood === "rain" || mood === "snow" || mood === "storm" ? 0.6 : 0, hasThunder: mood === "storm",
    temperatureDisplay: 10, windKph: 12, isDay: phase !== "night", units: "metric", cityName: "",
  } as any);
  const cycle = computeDayCycle(now, times(phase, now), phase !== "night");
  r.setTarget({ params, cycle, palette: mixPalette(params.mood, cycle), moonPhase: moon, sunModelId: "", auroraIntensity: 0 });
  // "sky": the clouds, the sun and the moon, without rain or snow, which the
  // plugin lays over it. "fx": the rain or the snow alone, on black.
  if (layer === "sky") { r.target.rain = 0; r.target.snow = 0; }
  if (layer === "fx") {
    r.target.cover = 0; r.target.density = 0; r.target.fog = 0;
    r.target.sunI = 0; r.target.moonI = 0; r.target.aurora = 0; r.thunderRate = 0;
  }
  // The sun and the moon a little left of the middle, where every client's
  // frame still shows them: a television's and a narrow window's frame crop
  // the wide band to its middle, a phone's to the middle of its own. At dusk
  // the sun sits low in the band rather than past its right end.
  r.target.sunX = r.target.moonX = 0.4;
  if (phase === "dusk") r.target.sunY = 0.32;
  Object.assign(r.current, r.target);
  r.resize();
  (window as any).r = r;
  return { cover: params.cloudCover, golden: cycle.golden, night: cycle.night, speed: r.cloudSpeed };
};

(window as any).frame = (t: number) => {
  const r = (window as any).r;
  const step = 1 / 20;
  r.time = t;
  r.windDrift = (r.windDrift + step * r.cloudSpeed * 0.15) % 512;
  stepThunder(r.thunder, step, r.thunderRate, Math.random);
  r.draw();
  return r.canvas.toDataURL("image/png");
};
