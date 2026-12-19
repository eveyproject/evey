import { existsSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import { SDUI_NODE_TYPES, sanitizeSduiDocument, type SduiNode } from "./schema";

// The three reference plugins of examples/plugins build their documents in a
// dependency-free CommonJS file, so they are run here as a plugin author
// wrote them.
const load = createRequire(import.meta.url);
const STATS = "../../../../../examples/plugins/sdui-library-stats/surface.js";
const NOTES = "../../../../../examples/plugins/sdui-watch-notes/surface.js";
const WEATHER = "../../../../../examples/plugins/sdui-weather/surface.js";

// The examples live above frontend/. A run that sees frontend/ alone (the dev
// container mounts only that directory) has nothing to load: the suites skip,
// and a run from a full checkout covers them.
const EXAMPLES_ON_DISK = existsSync(resolve(dirname(fileURLToPath(import.meta.url)), STATS));
const stats = EXAMPLES_ON_DISK ? load(STATS) : null;
const notes = EXAMPLES_ON_DISK ? load(NOTES) : null;
const weather = EXAMPLES_ON_DISK ? load(WEATHER) : null;

const viewer = { id: "user-1", profile_id: "profile-1" };
const statsRequest = (libraryId = "", locale = "en") => ({ slot: "home.section", schema_version: 1, surface: "web", locale, context: { media_id: "", library_id: libraryId } });
const notesRequest = (locale = "en") => ({ slot: "media.detail.sidebar", schema_version: 1, surface: "tv", locale, context: { media_id: "media-1", library_id: "" }, user: viewer });

// fallbacksOf adds the types of the fallbacks a document carries: what a
// client from before a node draws in its place.
function fallbacksOf(raw: unknown, into: Set<string>): Set<string> {
  if (Array.isArray(raw)) for (const v of raw) fallbacksOf(v, into);
  else if (raw && typeof raw === "object") {
    for (const [k, v] of Object.entries(raw)) {
      if (k === "fallback" && v && typeof v === "object" && typeof (v as { type?: unknown }).type === "string") into.add((v as { type: string }).type);
      fallbacksOf(v, into);
    }
  }
  return into;
}

function typesOf(nodes: SduiNode[], into = new Set<string>()): Set<string> {
  for (const node of nodes) {
    into.add(node.type);
    if (node.type === "panel") typesOf(node.children, into);
    if (node.type === "layers") typesOf(node.layers.map((l) => l.child), into);
  }
  return into;
}

// What the plugin wrote, node type by node type, fallbacks aside.
function rawTypes(nodes: any[], into: string[] = []): string[] {
  for (const node of nodes) {
    into.push(node.type);
    if (Array.isArray(node.children)) rawTypes(node.children, into);
  }
  return into;
}

describe.skipIf(!EXAMPLES_ON_DISK)("the example plugins' documents", () => {
  // A skipped suite still runs this body to collect its tests.
  const statsDoc = stats?.buildDocument(statsRequest("lib-1"), { movie: 30, series: 10, episode: 60 });
  const notesDoc = notes?.buildDocument(notesRequest(), { verdict: "like", changes: 2 });

  const place = { name: "Paris", admin1: "Île-de-France", country: "France", lat: 48.85, lon: 2.35 };
  const skyDoc = weather?.buildDocument(
    { slot: "home.section", surface: "web", locale: "en" },
    { place, units: "celsius", nowMs: 0, sunPhoto: null, weather: { time: "T12:00", temperature: 7, feelsLike: 5, windKph: 12, humidity: 80, cloudCover: 10, code: 63, isDay: true, sunrise: "", sunset: "", days: [] } },
  );
  const cityDoc = weather?.buildDocument(
    { slot: "settings.user.appearance", surface: "web", locale: "en" },
    { scope: "profile", place, placeOwn: false, units: "celsius", unitsOwn: false, serverUnits: "celsius", search: { query: "Paris", results: [place], failed: false } },
  );

  it("cover, together, every node type of the schema, a fallback's included", () => {
    const seen = typesOf(sanitizeSduiDocument(statsDoc).nodes);
    typesOf(sanitizeSduiDocument(notesDoc).nodes, seen);
    typesOf(sanitizeSduiDocument(skyDoc).nodes, seen);
    typesOf(sanitizeSduiDocument(cityDoc).nodes, seen);
    for (const doc of [statsDoc, notesDoc, skyDoc, cityDoc]) fallbacksOf(doc, seen);
    expect([...seen].sort()).toEqual([...SDUI_NODE_TYPES].sort());
  });

  it("cover the three actions of a button", () => {
    const panel = sanitizeSduiDocument(notesDoc).nodes[0];
    const actions = panel.type === "panel" ? panel.children.flatMap((n) => (n.type === "button" && n.action ? [n.action.type] : [])) : [];
    expect(new Set(actions)).toEqual(new Set(["invoke", "refresh", "navigate"]));
  });

  it("pass validation whole: nothing dropped, cut or defused", () => {
    const sanitizedStats = sanitizeSduiDocument(statsDoc);
    expect(sanitizedStats.layout).toBe("grid");
    expect(sanitizedStats.refresh).toBe(300);
    expect([...typesOf(sanitizedStats.nodes)].sort()).toEqual([...new Set(rawTypes(statsDoc.nodes))].sort());
    expect(JSON.stringify(sanitizedStats)).toContain('"to":"/library/lib-1"');
    expect(JSON.stringify(sanitizedStats)).not.toContain('"to":""');

    const panel = sanitizeSduiDocument(notesDoc).nodes[0];
    if (panel.type !== "panel") throw new Error("expected a panel");
    // Every node the plugin wrote is there, the unknown one as its fallback.
    expect(panel.children).toHaveLength(notesDoc.nodes[0].children.length);
    expect(panel.children.every((n) => n.type !== "button" || n.action !== null)).toBe(true);
  });

  it("show a client that does not know a node its fallback", () => {
    const raw = notesDoc.nodes[0].children.find((n: any) => n.type === "gauge");
    expect(SDUI_NODE_TYPES).not.toContain(raw.type);
    const panel = sanitizeSduiDocument(notesDoc).nodes[0];
    if (panel.type !== "panel") throw new Error("expected a panel");
    expect(panel.children).toContainEqual({ type: "text", value: "Score: 2 / 2", tone: "muted", size: "md", weight: "regular" });
  });

  it("the stats panel follows the request's library and locale", () => {
    const everywhere = sanitizeSduiDocument(stats.buildDocument(statsRequest(), { movie: 1, series: 1, episode: 2 }));
    expect(JSON.stringify(everywhere)).toContain('"to":"/search"');
    expect(JSON.stringify(everywhere)).toContain("All libraries");

    const french = sanitizeSduiDocument(stats.buildDocument(statsRequest("lib-1", "fr-CA"), { movie: 1, series: 1, episode: 2 }));
    expect(JSON.stringify(french)).toContain("Cette bibliothèque");
  });

  it("the stats panel says so when the library is empty", () => {
    const empty = sanitizeSduiDocument(stats.buildDocument(statsRequest(), { movie: 0, series: 0, episode: 0 }));
    expect([...typesOf(empty.nodes)]).toEqual(["panel", "text"]);
    expect(empty.refresh).toBe(0);
  });

  it("the notes panel asks for the viewer, and for a title", () => {
    const anonymous = sanitizeSduiDocument(notes.buildDocument({ ...notesRequest(), user: undefined }, notes.emptyNote()));
    expect(JSON.stringify(anonymous)).toContain("api.user");
    expect(typesOf(anonymous.nodes).has("button")).toBe(false);

    const noTitle = sanitizeSduiDocument(notes.buildDocument({ ...notesRequest(), context: { media_id: "" } }, notes.emptyNote()));
    expect(typesOf(noTitle.nodes).has("button")).toBe(false);
  });
});

describe.skipIf(!EXAMPLES_ON_DISK)("the notes example's action", () => {
  it("applies a verdict, counts a change once, and clears", () => {
    let note = notes.emptyNote();
    note = notes.applyAction(note, { name: "verdict", params: { value: "like" } });
    expect(note).toEqual({ verdict: "like", changes: 1 });
    expect(notes.applyAction(note, { name: "verdict", params: { value: "like" } })).toBe(note);
    note = notes.applyAction(note, { name: "verdict", params: { value: "dislike" } });
    expect(note).toEqual({ verdict: "dislike", changes: 2 });
    note = notes.applyAction(note, { name: "clear" });
    expect(note).toEqual({ verdict: "", changes: 3 });
  });

  it("refuses what it did not offer", () => {
    const note = notes.emptyNote();
    expect(notes.applyAction(note, { name: "verdict", params: { value: "love" } })).toBeNull();
    expect(notes.applyAction(note, { name: "delete-everything" })).toBeNull();
    expect(notes.applyAction(note, undefined)).toBeNull();
  });

  it("keeps one note per viewer, profile and title", () => {
    const key = notes.noteKey(notesRequest());
    expect(key).toBe("note:user-1:profile-1:media-1");
    expect(notes.noteKey({ ...notesRequest(), user: { id: "user-1", profile_id: "profile-2" } })).not.toBe(key);
    expect(notes.noteKey({ ...notesRequest(), user: undefined })).toBe("");
    expect(notes.noteKey({ ...notesRequest(), context: {} })).toBe("");
  });

  it("reads a stored note back, and an unreadable one as empty", () => {
    expect(notes.parseNote(JSON.stringify({ verdict: "like", changes: 4 }))).toEqual({ verdict: "like", changes: 4 });
    expect(notes.parseNote("not json")).toEqual(notes.emptyNote());
    expect(notes.parseNote(JSON.stringify({ verdict: "love", changes: -1 }))).toEqual(notes.emptyNote());
  });
});
