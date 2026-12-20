import { existsSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { sanitizeSduiDocument } from "@evey/client";

// An in-memory stand-in for the server and the three reference plugins of
// examples/plugins: it answers the calls a client makes (the plugin list, a
// surface's document, a pressed button) by running the plugins' own
// document builders, then the validation the server applies.
const load = createRequire(import.meta.url);
const STATS = "../../../../../examples/plugins/sdui-library-stats/surface.js";
const NOTES = "../../../../../examples/plugins/sdui-watch-notes/surface.js";
const WEATHER = "../../../../../examples/plugins/sdui-weather/backend.js";

// The examples live above frontend/. A run that sees frontend/ alone (the dev
// container mounts only that directory) has nothing to load: its suites skip,
// and a run from a full checkout covers them.
export const EXAMPLES_ON_DISK = existsSync(resolve(dirname(fileURLToPath(import.meta.url)), STATS));
const stats = EXAMPLES_ON_DISK ? load(STATS) : null;
const notes = EXAMPLES_ON_DISK ? load(NOTES) : null;
const weather = EXAMPLES_ON_DISK ? load(WEATHER) : null;

export const EXAMPLE_PLUGINS = [
  { id: "plg-stats", name: "sdui-library-stats", version: "1.0.0", sdui: [{ slot: "home.section" }, { slot: "library.sidebar" }] },
  { id: "plg-notes", name: "sdui-watch-notes", version: "1.0.0", sdui: [{ slot: "media.detail.sidebar" }] },
];

// The weather plugin fills the home too. It joins the list only when a test
// asks for it, so the home of the other two stays theirs.
export const WEATHER_PLUGIN = {
  id: "plg-weather",
  name: "sdui-weather",
  version: "2.0.0",
  sdui: [{ slot: "home.section" }, { slot: "settings.user.appearance" }, { slot: "admin.plugin.config" }],
};

// What the weather plugin's two sources answer: a clear sky at noon, and
// two cities of one name.
const FORECAST = {
  current: { time: "2131-03-03T12:00", temperature_2m: 7.4, apparent_temperature: 4.6, relative_humidity_2m: 81, cloud_cover: 10, wind_speed_10m: 12.3, weather_code: 0, is_day: 1 },
  daily: {
    time: ["2131-03-03", "2131-03-04"],
    weather_code: [0, 3],
    temperature_2m_min: [3.1, 2.2],
    temperature_2m_max: [8.9, 9.4],
    sunrise: ["2131-03-03T07:28", "2131-03-04T07:26"],
    sunset: ["2131-03-03T18:34", "2131-03-04T18:36"],
  },
};
const CITIES = {
  results: [
    { name: "Springfield", admin1: "Missouri", country: "United States", latitude: 37.21533, longitude: -93.29824 },
    { name: "Springfield", admin1: "Illinois", country: "United States", latitude: 39.80172, longitude: -89.64371 },
  ],
};

interface Call {
  url: string;
  method?: string;
  params?: Record<string, unknown>;
  data?: { name?: string; params?: Record<string, string> };
}

export function exampleServer(counts = { movie: 30, series: 10, episode: 60 }, options: { weather?: boolean } = {}) {
  const store = new Map<string, string>();
  const calls: Call[] = [];
  const plugins = options.weather ? [...EXAMPLE_PLUGINS, WEATHER_PLUGIN] : EXAMPLE_PLUGINS;
  // The weather plugin's settings and store, and the addresses it read.
  const config = new Map<string, string>([["city", "Paris"], ["lat", "48.85341"], ["lon", "2.3488"], ["units", "celsius"]]);
  const fetched: string[] = [];
  const weatherBackend = weather?.createBackend({
    getConfig: async (key: string) => config.get(key) ?? "",
    setConfig: async (key: string, value: string) => void config.set(key, value),
    // The viewer's prefs, reached through the request's grant.
    getData: async (key: string, viewer: string) => store.get(`${viewer}/${key}`) ?? "",
    setData: async (key: string, viewer: string, value: string) => void store.set(`${viewer}/${key}`, value),
    deleteData: async (key: string, viewer: string) => void store.delete(`${viewer}/${key}`),
    fetchJson: async (url: string) => {
      fetched.push(url);
      return url.includes("geocoding-api") ? CITIES : FORECAST;
    },
    now: () => Date.UTC(2131, 2, 3, 12),
    sunPhoto: () => ({ src: "sun-photo.jpg", rev: "bundled" }),
    log: () => undefined,
  });
  const handle = async (call: Call): Promise<unknown> => {
    calls.push(call);
    if (call.url === "/api/v1/plugins") return { plugins };
    const match = /^\/api\/v1\/plugins\/([^/]+)\/sdui\/([^/]+)(\/actions)?$/.exec(call.url);
    if (!match) throw new Error(`unexpected call ${call.url}`);
    const [, pluginId, slot, isAction] = match;
    const plugin = plugins.find((p) => p.id === pluginId);
    if (!plugin || !plugin.sdui.some((s) => s.slot === slot)) throw new Error("404");
    const request = {
      slot,
      schema_version: 1,
      surface: String(call.params?.surface ?? "other"),
      locale: "en",
      context: { media_id: String(call.params?.mediaId ?? ""), library_id: String(call.params?.libraryId ?? "") },
      user: { id: "user-1", profile_id: "profile-1" },
      viewer: "grant-1",
      ...(isAction ? { action: { name: call.data?.name, params: call.data?.params ?? {} } } : {}),
    };
    if (pluginId === WEATHER_PLUGIN.id) return sanitizeSduiDocument(await weatherBackend.answer(isAction ? "sdui.action" : "sdui.render", request));
    if (pluginId === "plg-stats") return sanitizeSduiDocument(stats.buildDocument(request, counts));
    const key = notes.noteKey(request);
    let note = store.has(key) ? notes.parseNote(store.get(key)) : notes.emptyNote();
    if (isAction) {
      const next = notes.applyAction(note, request.action);
      if (next) {
        store.set(key, JSON.stringify(next));
        note = next;
      }
    }
    return sanitizeSduiDocument(notes.buildDocument(request, note));
  };
  return { handle, calls, store, config, fetched };
}
