import { existsSync, readdirSync, statSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import { SDUI_LIMITS, sanitizeSduiDocument, sduiFindVideo, type SduiDocument, type SduiNode } from "./schema";

// The sdui-weather example of examples/plugins keeps its documents
// (surface.js) and what it does with a request (backend.js) in
// dependency-free CommonJS files, run here as a plugin author wrote them.
const load = createRequire(import.meta.url);
const HERE = dirname(fileURLToPath(import.meta.url));
const PLUGIN = "../../../../../examples/plugins/sdui-weather";

// The examples live above frontend/. A run that sees frontend/ alone (the dev
// container mounts only that directory) has nothing to load: the suite skips,
// and a run from a full checkout covers it.
const EXAMPLES_ON_DISK = existsSync(resolve(HERE, PLUGIN, "surface.js"));
const surface = EXAMPLES_ON_DISK ? load(`${PLUGIN}/surface.js`) : null;
const { createBackend } = EXAMPLES_ON_DISK ? load(`${PLUGIN}/backend.js`) : { createBackend: null };
const ASSETS = resolve(HERE, PLUGIN, "assets");

// An answer of the forecast source, cut down to what the plugin asks for.
function forecast(code: number, time: string, isDay = 1) {
  return {
    current: { time: `2131-03-03T${time}`, temperature_2m: 7.4, apparent_temperature: 4.6, relative_humidity_2m: 81, cloud_cover: 100, wind_speed_10m: 12.3, weather_code: code, is_day: isDay },
    daily: {
      time: ["2131-03-03", "2131-03-04", "2131-03-05", "2131-03-06"],
      weather_code: [61, 3, 0, 95],
      temperature_2m_min: [3.1, 2.2, -0.6, 5],
      temperature_2m_max: [8.9, 9.4, 11.5, 13],
      sunrise: ["2131-03-03T07:28", "2131-03-04T07:26", "2131-03-05T07:24", "2131-03-06T07:22"],
      sunset: ["2131-03-03T18:34", "2131-03-04T18:36", "2131-03-05T18:37", "2131-03-06T18:39"],
    },
  };
}

const CITIES = {
  results: [
    { name: "Springfield", admin1: "Missouri", country: "United States", latitude: 37.21533, longitude: -93.29824 },
    { name: "Springfield", admin1: "Illinois", country: "United States", latitude: 39.80172, longitude: -89.64371 },
    { name: "Nowhere", latitude: 400, longitude: 0 },
  ],
};

const PARIS = { name: "Paris", admin1: "Île-de-France", country: "France", lat: 48.85341, lon: 2.3488 };
const FULL_MOON_MS = Date.UTC(2000, 0, 6, 18, 14, 0) + 14.765 * 24 * 3600 * 1000;

type Slot = "home.section" | "settings.user.appearance" | "admin.plugin.config";
const request = (slot: Slot, extra: Record<string, unknown> = {}) => ({ slot, schema_version: 1, surface: "tv", locale: "en", context: { media_id: "", library_id: "" }, viewer: "grant-profile-1", ...extra });

function flat(nodes: SduiNode[], into: SduiNode[] = []): SduiNode[] {
  for (const node of nodes) {
    into.push(node);
    if (node.type === "panel") flat(node.children, into);
    if (node.type === "layers") flat(node.layers.map((l) => l.child), into);
  }
  return into;
}
const find = <T extends SduiNode["type"]>(doc: SduiDocument, type: T) => flat(doc.nodes).filter((n): n is Extract<SduiNode, { type: T }> => n.type === type);

function home(code: number, time: string, isDay = 1, extra: Record<string, unknown> = {}, state: Record<string, unknown> = {}) {
  const weather = surface.parseForecast(forecast(code, time, isDay));
  return sanitizeSduiDocument(surface.buildDocument(request("home.section", extra), { place: PARIS, units: "celsius", weather, nowMs: FULL_MOON_MS, sunPhoto: { src: "live/sun.jpg", rev: "t42" }, ...state }));
}

// A host for backend.js: the settings, the viewers' prefs and the two
// sources it reads, in memory. A grant "grant-<profile>" reaches the prefs
// of that profile, stored here as "<profile>/<key>".
function host(code = 0, time = "12:00") {
  const config = new Map<string, string>([["city", "Paris"], ["lat", "48.85341"], ["lon", "2.3488"], ["units", "celsius"]]);
  const data = new Map<string, string>();
  const fetched: string[] = [];
  let failSearch = false;
  const backend = createBackend({
    getConfig: async (key: string) => config.get(key) ?? "",
    setConfig: async (key: string, value: string) => void config.set(key, value),
    getData: async (key: string, viewer: string) => data.get(`${viewer.replace("grant-", "")}/${key}`) ?? "",
    setData: async (key: string, viewer: string, value: string) => void data.set(`${viewer.replace("grant-", "")}/${key}`, value),
    deleteData: async (key: string, viewer: string) => void data.delete(`${viewer.replace("grant-", "")}/${key}`),
    fetchJson: async (url: string) => {
      fetched.push(url);
      if (url.includes("geocoding-api")) {
        if (failSearch) throw new Error("HTTP 503");
        return CITIES;
      }
      return forecast(code, time);
    },
    now: () => FULL_MOON_MS,
    sunPhoto: () => ({ src: "sun-photo.jpg", rev: "bundled" }),
    log: () => undefined,
  });
  const ask = async (event: "sdui.render" | "sdui.action", req: unknown) => sanitizeSduiDocument(await backend.answer(event, req));
  return { ask, config, data, fetched, failSearch: (v: boolean) => (failSearch = v) };
}
const act = (slot: Slot, name: string, params: Record<string, string> = {}, extra: Record<string, unknown> = {}) => request(slot, { action: { name, params }, ...extra });

describe.skipIf(!EXAMPLES_ON_DISK)("the sdui-weather example - home", () => {
  it("draws the weather theme's banner: the sky as one video, the temperature with the city under it", () => {
    const doc = home(0, "12:00", 1, { surface: "web" });
    const [frame] = find(doc, "layers");
    expect(frame.ratio).toBe("32:9");
    expect(frame.layers[0]).toEqual({ anchor: "fill", child: { type: "video", src: "sky/clear-day.mp4", poster: "sky/clear-day.jpg", alt: "Clear", rev: "" } });
    expect(frame.layers.map((l) => l.anchor)).toEqual(["fill", "top-end", "top-end"]);
    expect(frame.layers.slice(1).map((l) => (l.child.type === "text" ? [l.child.value, l.child.size, l.child.weight] : null))).toEqual([
      ["7°C", "xl", "bold"],
      ["PARIS · CLEAR", "sm", "bold"],
    ]);
    expect(sduiFindVideo(doc.nodes)?.src).toBe("sky/clear-day.mp4");
    expect(doc.refresh).toBe(120);
  });

  it("names one video only, the one of the sky right now, and one overlay at most", () => {
    for (const [code, time, isDay, overlays] of [[0, "12:00", 1, 0], [63, "07:40", 1, 1], [73, "23:10", 0, 1], [95, "15:00", 1, 1]] as const) {
      const doc = home(code, time, isDay);
      expect(find(doc, "video")).toHaveLength(1);
      expect(find(doc, "overlay")).toHaveLength(overlays);
      expect(JSON.stringify(doc).match(/\.mp4/g)).toHaveLength(1 + overlays);
    }
  });

  it.each([
    [0, "12:00", 1, "clear-day"],
    [2, "07:10", 1, "clear-dusk"], // within three quarters of an hour of sunrise
    [1, "18:20", 1, "clear-dusk"], // and of sunset
    [1, "18:50", 0, "clear-night-4"], // once it has set, the night's, the full moon in it
    [0, "23:10", 0, "clear-night-4"],
    [3, "12:00", 1, "cloudy-day"],
    [45, "12:00", 1, "fog-day"],
    [63, "12:00", 1, "rain-day"],
    [81, "23:10", 0, "rain-night-4"],
    [73, "12:00", 1, "snow-day"],
    [57, "12:00", 1, "snow-day"],
    [96, "12:00", 1, "storm-day"],
    [12345, "12:00", 1, "cloudy-day"],
  ])("code %i at %s is the %s sky", (code, time, isDay, sky) => {
    expect(sduiFindVideo(home(code, time, isDay).nodes)?.src).toBe(`sky/${sky}.mp4`);
  });

  it("draws the sun and the moon into the sky, behind its clouds, and names the moon", () => {
    const night = home(63, "23:10", 0);
    expect(find(night, "image").filter((i) => i.src.endsWith(".png"))).toHaveLength(0);
    expect(find(night, "video")[0]).toMatchObject({ src: "sky/rain-night-4.mp4", alt: "Rain · Full moon" });
    expect(find(home(0, "12:00"), "video")[0].alt).toBe("Clear");
  });

  it("lays the rain or the snow over the sky in screen, and nothing over a dry one", () => {
    const over = (code: number, extra?: Record<string, unknown>) => find(home(code, "12:00", 1, extra), "layers")[0].layers.filter((l) => l.child.type === "overlay");
    expect(over(63)).toEqual([{ anchor: "fill", child: { type: "overlay", src: "fx/rain.mp4", blend: "screen", rev: "" } }]);
    expect(over(73)[0].child).toMatchObject({ src: "fx/snow.mp4" });
    expect(over(95)[0].child).toMatchObject({ src: "fx/storm.mp4" });
    expect(over(63, { surface: "mobile" })[0].child).toMatchObject({ src: "fx/phone/rain.mp4" });
    for (const dry of [0, 3, 45]) expect(over(dry)).toHaveLength(0);
    // The sky under it is the dry one: the same clouds, without rain.
    expect(sduiFindVideo(home(63, "12:00").nodes)?.src).toBe("sky/rain-day.mp4");
  });

  it("gives a phone the skies of its own frame's shape", () => {
    expect(sduiFindVideo(home(0, "12:00", 1, { surface: "mobile" }).nodes)?.src).toBe("sky/phone/clear-day.mp4");
    expect(sduiFindVideo(home(3, "23:10", 0, { surface: "mobile" }).nodes)?.src).toBe("sky/phone/cloudy-night-4.mp4");
    expect(sduiFindVideo(home(3, "23:10", 0, { surface: "tv" }).nodes)?.src).toBe("sky/cloudy-night-4.mp4");
  });

  it("follows the moon through its eight night skies", () => {
    const day = 24 * 3600 * 1000;
    const newMoon = Date.UTC(2000, 0, 6, 18, 14, 0);
    expect(surface.moonStep(surface.moonPhase(newMoon))).toBe(0);
    expect(surface.moonStep(surface.moonPhase(newMoon + 7.4 * day))).toBe(2);
    expect(surface.moonStep(surface.moonPhase(newMoon + 14.765 * day))).toBe(4);
    expect(surface.moonStep(surface.moonPhase(newMoon + 29.4 * day))).toBe(0);
    expect(surface.moonStep(surface.moonPhase(newMoon - 7.4 * day))).toBe(6);
  });

  it("draws the banner alone, as the weather theme does: no panel, table or photo under it", () => {
    for (const surfaceName of ["web", "mobile", "tv"]) {
      const doc = home(0, "12:00", 1, { surface: surfaceName });
      expect(doc.nodes.map((n) => n.type)).toEqual(["layers"]);
      for (const type of ["panel", "kv", "statBar", "table"] as const) expect(find(doc, type)).toHaveLength(0);
      expect(find(doc, "image").some((i) => i.src === "live/sun.jpg")).toBe(false);
    }
  });

  it("draws no control in the banner, on any client: the document refreshes itself", () => {
    for (const surface of ["web", "mobile", "tv"]) {
      expect(find(home(0, "12:00", 1, { surface }), "button")).toHaveLength(0);
      expect(find(home(0, "12:00", 1, { surface }, { weather: null }), "button")).toHaveLength(0);
    }
  });

  it("frames the sky taller on a phone", () => {
    expect(find(home(0, "12:00", 1, { surface: "mobile" }), "layers")[0].ratio).toBe("4:3");
  });

  it("gives a client from before the new nodes something to draw", () => {
    const raw = surface.buildDocument(request("home.section"), { place: PARIS, units: "celsius", weather: surface.parseForecast(forecast(0, "12:00")), nowMs: FULL_MOON_MS, sunPhoto: null });
    expect(raw.nodes[0].fallback).toMatchObject({ type: "panel", children: [{ type: "text", value: "7°C - Clear" }] });
    expect(raw.nodes[0].layers[0].child.fallback).toMatchObject({ type: "image", src: "sky/clear-day.jpg", fit: "cover" });
  });

  it("speaks the viewer's language, English otherwise", () => {
    expect(JSON.stringify(home(0, "12:00", 1, { locale: "fr-CA" }))).toContain("PARIS · CIEL DÉGAGÉ");
    expect(JSON.stringify(home(0, "12:00", 1, { locale: "de" }))).toContain("PARIS · KLAR");
    expect(JSON.stringify(home(0, "12:00", 1, { locale: "es" }))).toContain("PARIS · DESPEJADO");
    expect(JSON.stringify(home(0, "12:00", 1, { locale: "ja" }))).toContain("PARIS · CLEAR");
  });

  it("says so when the forecast could not be read, and asks again sooner", () => {
    const doc = home(0, "12:00", 1, {}, { weather: null });
    expect(find(doc, "layers")).toHaveLength(0);
    expect(find(doc, "text")[0].tone).toBe("warn");
    expect(doc.refresh).toBe(60);
  });

  it("passes validation whole", () => {
    const raw = surface.buildDocument(request("home.section"), { place: PARIS, units: "celsius", weather: surface.parseForecast(forecast(0, "12:00")), nowMs: FULL_MOON_MS, sunPhoto: { src: "live/sun.jpg", rev: "t42" } });
    const doc = sanitizeSduiDocument(raw);
    expect(doc.nodes).toHaveLength(raw.nodes.length);
    expect(find(doc, "layers")[0].layers).toHaveLength(raw.nodes[0].layers.length);
    expect(find(doc, "button").every((b) => b.action !== null)).toBe(true);
  });
});

describe.skipIf(!EXAMPLES_ON_DISK)("the sdui-weather example - its pictures", () => {
  const MOODS = ["clear", "cloudy", "fog", "rain", "snow", "storm"];

  const SKIES = MOODS.flatMap((mood) => [`${mood}-day`, `${mood}-dusk`, ...Array.from({ length: 8 }, (_, k) => `${mood}-night-${k}`)]);

  it("ships every sky a document can name, wide and in a phone's shape, each under the limit of a video", () => {
    for (const dir of ["sky", "sky/phone"]) {
      for (const sky of SKIES) {
        const video = resolve(ASSETS, dir, `${sky}.mp4`);
        expect(existsSync(video), video).toBe(true);
        expect(statSync(video).size).toBeLessThanOrEqual(SDUI_LIMITS.maxVideoBytes);
        // Light on purpose: a loop is a background, not a film, and the
        // rain and the snow are laid over it apart.
        expect(statSync(video).size, video).toBeLessThan(320 * 1024);
        expect(statSync(resolve(ASSETS, dir, `${sky}.jpg`)).size).toBeLessThanOrEqual(SDUI_LIMITS.maxImageBytes);
      }
    }
    expect(readdirSync(resolve(ASSETS, "sky")).filter((f) => f !== "phone")).toHaveLength(SKIES.length * 2);
    expect(readdirSync(resolve(ASSETS, "sky/phone"))).toHaveLength(SKIES.length * 2);
  });

  it("ships the rain, the snow and the storm's rain, wide and in a phone's shape, each under the limit of a video", () => {
    for (const dir of ["fx", "fx/phone"]) {
      for (const fx of ["rain", "snow", "storm"]) {
        const video = resolve(ASSETS, dir, `${fx}.mp4`);
        expect(existsSync(video), video).toBe(true);
        expect(statSync(video).size, video).toBeLessThan(1024 * 1024);
      }
    }
  });

  it("ships the photo of the sun under the limit of an image", () => {
    expect(statSync(resolve(ASSETS, "sun-photo.jpg")).size).toBeLessThanOrEqual(SDUI_LIMITS.maxImageBytes);
  });
});

describe.skipIf(!EXAMPLES_ON_DISK)("the sdui-weather example - choosing a city", () => {
  it("offers a profile a text field, and the unit with the server's default first", async () => {
    const h = host();
    const doc = await h.ask("sdui.render", request("settings.user.appearance"));
    const [input] = find(doc, "input");
    expect(input).toMatchObject({ name: "q", label: "Change city", submit: "Search", value: "", action: { type: "invoke", name: "search", params: {} } });
    expect(find(doc, "kv")[0].pairs).toEqual([
      { k: "Your city", v: "Paris", tone: "accent" },
      { k: "Chosen by", v: "The server's default", tone: "muted" },
    ]);
    const [units] = find(doc, "options");
    expect(units.items.map((i) => [i.label, i.detail, i.selected])).toEqual([
      ["Server default", "Celsius (°C)", true],
      ["Celsius (°C)", "", false],
      ["Fahrenheit (°F)", "", false],
    ]);
  });

  it("searches what was typed and tells two cities of one name apart", async () => {
    const h = host();
    const doc = await h.ask("sdui.action", act("settings.user.appearance", "search", { q: "  Springfield " }));
    expect(h.fetched.at(-1)).toBe("https://geocoding-api.open-meteo.com/v1/search?count=8&language=en&name=Springfield");
    const [results] = find(doc, "options");
    expect(results.label).toBe("Choose a city");
    // The place that cannot be forecast is left out.
    expect(results.items.map((i) => [i.label, i.detail, i.selected])).toEqual([
      ["Springfield", "Missouri, United States", false],
      ["Springfield", "Illinois, United States", false],
    ]);
    expect(results.items[1].action).toEqual({ type: "invoke", name: "city", params: { name: "Springfield", admin1: "Illinois", country: "United States", lat: "39.80172", lon: "-89.64371" } });
    expect(find(doc, "input")[0].value).toBe("Springfield");
    // The results are still there when the document is asked again.
    expect(find(await h.ask("sdui.render", request("settings.user.appearance")), "options")).toHaveLength(2);
  });

  it("keeps the city a profile picks, for that profile only, and shows its weather", async () => {
    const h = host();
    const searched = await h.ask("sdui.action", act("settings.user.appearance", "search", { q: "Springfield" }));
    const pick = find(searched, "options")[0].items[1].action;
    if (pick?.type !== "invoke") throw new Error("expected an invoke action");
    const doc = await h.ask("sdui.action", act("settings.user.appearance", pick.name, pick.params));

    expect(find(doc, "kv")[0].pairs).toEqual([{ k: "Your city", v: "Springfield - Illinois, United States", tone: "accent" }]);
    // Under the keys the weather plugin's web module reads.
    expect(Object.fromEntries([...h.data].filter(([k]) => k.startsWith("profile-1/residence.")))).toEqual({
      "profile-1/residence.city": "Springfield",
      "profile-1/residence.region": "Illinois",
      "profile-1/residence.country": "United States",
      "profile-1/residence.lat": "39.80172",
      "profile-1/residence.lon": "-89.64371",
    });
    expect(h.config.get("city")).toBe("Paris");
    // The search is over, and the way back to the server's city is offered.
    expect(find(doc, "options")).toHaveLength(1);
    expect(find(doc, "button").map((b) => b.label)).toEqual(["Use the server's default city"]);

    const mine = await h.ask("sdui.render", request("home.section"));
    expect(JSON.stringify(mine)).toContain("SPRINGFIELD · CLEAR");
    expect(h.fetched.at(-1)).toContain("latitude=39.80172&longitude=-89.64371");
    const other = await h.ask("sdui.render", request("home.section", { viewer: "grant-profile-2" }));
    expect(JSON.stringify(other)).toContain("PARIS · CLEAR");

    const back = await h.ask("sdui.action", act("settings.user.appearance", "city-reset"));
    expect(find(back, "kv")[0].pairs[0].v).toBe("Paris");
  });

  it("keeps a profile's unit, and gives it back to the server's default", async () => {
    const h = host();
    let doc = await h.ask("sdui.action", act("settings.user.appearance", "units", { value: "fahrenheit" }));
    expect(find(doc, "options")[0].items.map((i) => i.selected)).toEqual([false, false, true]);
    expect(h.data.get("profile-1/residence.units")).toBe("fahrenheit");
    await h.ask("sdui.render", request("home.section"));
    expect(h.fetched.at(-1)).toContain("temperature_unit=fahrenheit");

    doc = await h.ask("sdui.action", act("settings.user.appearance", "units", { value: "default" }));
    expect(find(doc, "options")[0].items.map((i) => i.selected)).toEqual([true, false, false]);
    expect(h.data.get("profile-1/residence.units")).toBe("");
  });

  it("says so when no city answers, and when the search is down", async () => {
    const h = host();
    h.failSearch(true);
    let doc = await h.ask("sdui.action", act("settings.user.appearance", "search", { q: "Springfield" }));
    expect(find(doc, "text").map((t) => t.value)).toContain("The city search is unavailable right now.");
    h.failSearch(false);
    doc = sanitizeSduiDocument(surface.buildDocument(request("settings.user.appearance"), { scope: "profile", place: PARIS, units: "celsius", serverUnits: "celsius", search: { query: "Xyzzy", results: [], failed: false } }));
    expect(find(doc, "text").map((t) => t.value)).toContain("No city by that name.");
  });
});

describe.skipIf(!EXAMPLES_ON_DISK)("the sdui-weather example - whose choice it is", () => {
  it("writes the server's default from the admin surface", async () => {
    const h = host();
    const doc = await h.ask("sdui.action", act("admin.plugin.config", "city", { name: "Lyon", admin1: "Auvergne-Rhône-Alpes", country: "France", lat: "45.7485", lon: "4.8467" }));
    expect(Object.fromEntries(h.config)).toMatchObject({ city: "Lyon", region: "Auvergne-Rhône-Alpes", country: "France", lat: "45.7485", lon: "4.8467" });
    expect(find(doc, "kv")[0].pairs).toEqual([{ k: "Default city", v: "Lyon - Auvergne-Rhône-Alpes, France", tone: "accent" }]);
    expect(h.data.size).toBe(0);

    const units = await h.ask("sdui.action", act("admin.plugin.config", "units", { value: "fahrenheit" }));
    expect(h.config.get("units")).toBe("fahrenheit");
    // The server has no "server default" entry of its own.
    expect(find(units, "options").at(-1)?.items.map((i) => [i.label, i.selected])).toEqual([["Celsius (°C)", false], ["Fahrenheit (°F)", true]]);
  });

  it("never writes the server's default from a profile's surface or the home screen", async () => {
    const h = host();
    const before = JSON.stringify([...h.config]);
    await h.ask("sdui.action", act("settings.user.appearance", "city", { name: "Lyon", lat: "45.7485", lon: "4.8467" }));
    await h.ask("sdui.action", act("home.section", "city", { name: "Lyon", lat: "45.7485", lon: "4.8467" }));
    await h.ask("sdui.action", act("home.section", "units", { value: "fahrenheit" }));
    expect(JSON.stringify([...h.config])).toBe(before);
    // The home screen takes no choice at all.
    expect([...new Set([...h.data.keys()].map((k) => k.split("/")[0]))]).toEqual(["profile-1"]);
    expect(h.data.has("profile-1/residence.units")).toBe(false);
  });

  it("keeps nothing without a grant on the viewer's prefs", async () => {
    const h = host();
    await h.ask("sdui.action", act("settings.user.appearance", "units", { value: "fahrenheit" }, { viewer: undefined }));
    await h.ask("sdui.action", act("settings.user.appearance", "city", { name: "Lyon", lat: "45.7485", lon: "4.8467" }, { viewer: undefined }));
    expect(h.data.size).toBe(0);
  });

  it("reads the city the web module saved: a name, and coordinates or none", async () => {
    const h = host();
    h.data.set("profile-1/residence.city", "Springfield");
    h.data.set("profile-1/residence.lat", "39.80172");
    h.data.set("profile-1/residence.lon", "-89.64371");
    h.data.set("profile-1/residence.units", "fahrenheit");
    expect(JSON.stringify(await h.ask("sdui.render", request("home.section")))).toContain("SPRINGFIELD · CLEAR");
    expect(h.fetched.at(-1)).toContain("latitude=39.80172&longitude=-89.64371");
    expect(h.fetched.at(-1)).toContain("temperature_unit=fahrenheit");

    // A name typed by hand, with no coordinates: looked up.
    h.data.set("profile-2/residence.city", "Springfield");
    const doc = await h.ask("sdui.render", request("home.section", { viewer: "grant-profile-2" }));
    expect(h.fetched.some((u) => u.includes("geocoding-api") && u.includes("Springfield"))).toBe(true);
    expect(JSON.stringify(doc)).toContain("SPRINGFIELD · CLEAR");
  });

  it("refuses what it did not offer", () => {
    const read = (slot: Slot, name: string, params: Record<string, string> = {}) => surface.readAction(act(slot, name, params));
    expect(read("settings.user.appearance", "units", { value: "kelvin" })).toBeNull();
    expect(read("settings.user.appearance", "city", { name: "Nowhere", lat: "400", lon: "0" })).toBeNull();
    expect(read("settings.user.appearance", "city", { name: "", lat: "1", lon: "1" })).toBeNull();
    expect(read("settings.user.appearance", "city", { name: "No coordinates" })).toBeNull();
    expect(read("settings.user.appearance", "delete-everything")).toBeNull();
    // The server has nothing to fall back to.
    expect(read("admin.plugin.config", "city-reset")).toBeNull();
    expect(read("admin.plugin.config", "units", { value: "default" })).toBeNull();
    expect(read("home.section", "search", { q: "Lyon" })).toBeNull();
    expect(surface.readAction(request("settings.user.appearance"))).toBeNull();
  });
});

describe.skipIf(!EXAMPLES_ON_DISK)("the sdui-weather example - reading its sources", () => {
  it("reads a forecast, today's range aside from the days to come", () => {
    const weather = surface.parseForecast(forecast(61, "12:00"));
    expect(weather).toMatchObject({ time: "2131-03-03T12:00", temperature: 7.4, feelsLike: 4.6, code: 61, isDay: true, sunrise: "2131-03-03T07:28", todayMin: 3.1, todayMax: 8.9 });
    expect(weather.days.map((d: { date: string }) => d.date)).toEqual(["2131-03-04", "2131-03-05", "2131-03-06"]);
    expect(surface.parseForecast({})).toBeNull();
    expect(surface.parseForecast({ current: { temperature_2m: "warm", weather_code: 0 } })).toBeNull();
  });

  it("asks the forecast in the viewer's unit and the city's own time", () => {
    expect(surface.forecastUrl(48.85, 2.35, "celsius")).not.toContain("temperature_unit");
    expect(surface.forecastUrl(48.85, 2.35, "fahrenheit")).toContain("&temperature_unit=fahrenheit");
    expect(surface.forecastUrl(48.85, 2.35, "celsius")).toContain("timezone=auto");
  });

  it("looks a city up by name when the settings carry no coordinates", async () => {
    const h = host();
    h.config.delete("lat");
    h.config.delete("lon");
    h.config.set("city", "Springfield");
    const doc = await h.ask("sdui.render", request("home.section"));
    expect(h.fetched[0]).toContain("geocoding-api.open-meteo.com");
    expect(h.fetched[1]).toContain("latitude=37.21533");
    expect(JSON.stringify(doc)).toContain("SPRINGFIELD · CLEAR");
    // Once: the next render reads the forecast it kept.
    await h.ask("sdui.render", request("home.section"));
    expect(h.fetched).toHaveLength(2);
  });
});

describe.skipIf(!EXAMPLES_ON_DISK)("the sdui-weather example - the kept city search", () => {
  it("keeps a search in the viewer's prefs, removes it once a city is picked", async () => {
    const h = host();
    await h.ask("sdui.action", act("settings.user.appearance", "search", { q: "Springfield" }));
    expect(h.data.has("profile-1/search.profile")).toBe(true);
    await h.ask("sdui.action", act("settings.user.appearance", "city", { name: "Springfield", admin1: "Illinois", country: "United States", lat: "39.80172", lon: "-89.64371" }));
    expect(h.data.has("profile-1/search.profile")).toBe(false);
  });

  it("removes a search left unfinished once it has lapsed", async () => {
    const h = host();
    h.data.set("profile-1/search.profile", JSON.stringify({ at: FULL_MOON_MS - 10 * 60 * 1000, search: { query: "Springfield", results: [], failed: false } }));
    await h.ask("sdui.render", request("settings.user.appearance"));
    expect(h.data.has("profile-1/search.profile")).toBe(false);
  });
});
