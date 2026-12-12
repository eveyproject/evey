import { existsSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { sanitizeSduiDocument } from "@evey/client";

// An in-memory stand-in for the server and the two reference plugins of
// examples/plugins: it answers the calls a client makes (the plugin list, a
// surface's document, a pressed button) by running the plugins' own
// document builders, then the validation the server applies.
const load = createRequire(import.meta.url);
const STATS = "../../../../../examples/plugins/sdui-library-stats/surface.js";
const NOTES = "../../../../../examples/plugins/sdui-watch-notes/surface.js";

// The examples live above frontend/. A run that sees frontend/ alone (the dev
// container mounts only that directory) has nothing to load: its suites skip,
// and a run from a full checkout covers them.
export const EXAMPLES_ON_DISK = existsSync(resolve(dirname(fileURLToPath(import.meta.url)), STATS));
const stats = EXAMPLES_ON_DISK ? load(STATS) : null;
const notes = EXAMPLES_ON_DISK ? load(NOTES) : null;

export const EXAMPLE_PLUGINS = [
  { id: "plg-stats", name: "sdui-library-stats", version: "1.0.0", sdui: [{ slot: "home.section" }, { slot: "library.sidebar" }] },
  { id: "plg-notes", name: "sdui-watch-notes", version: "1.0.0", sdui: [{ slot: "media.detail.sidebar" }] },
];

interface Call {
  url: string;
  method?: string;
  params?: Record<string, unknown>;
  data?: { name?: string; params?: Record<string, string> };
}

export function exampleServer(counts = { movie: 30, series: 10, episode: 60 }) {
  const store = new Map<string, string>();
  const calls: Call[] = [];
  const handle = async (call: Call): Promise<unknown> => {
    calls.push(call);
    if (call.url === "/api/v1/plugins") return { plugins: EXAMPLE_PLUGINS };
    const match = /^\/api\/v1\/plugins\/([^/]+)\/sdui\/([^/]+)(\/actions)?$/.exec(call.url);
    if (!match) throw new Error(`unexpected call ${call.url}`);
    const [, pluginId, slot, isAction] = match;
    const plugin = EXAMPLE_PLUGINS.find((p) => p.id === pluginId);
    if (!plugin || !plugin.sdui.some((s) => s.slot === slot)) throw new Error("404");
    const request = {
      slot,
      schema_version: 1,
      surface: String(call.params?.surface ?? "other"),
      locale: "en",
      context: { media_id: String(call.params?.mediaId ?? ""), library_id: String(call.params?.libraryId ?? "") },
      user: { id: "user-1", profile_id: "profile-1" },
      ...(isAction ? { action: { name: call.data?.name, params: call.data?.params ?? {} } } : {}),
    };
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
  return { handle, calls, store };
}
