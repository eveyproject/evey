// Server-driven UI: the schema of a plugin's native surface, and its sanitizer.
//
// A plugin describes UI as DATA (this schema), never as HTML, JS or CSS. Every
// client renders it with its own components: the web, the phone, the
// television, and third-party clients written against the same contract. The
// server normalizes a plugin's answer with the Go twin of this file
// (internal/domain/sdui) before it reaches a client; a client still runs the
// sanitizer, because it may be older than the server it talks to.
//
// The two implementations are held to the same answers by the vectors of
// conformance.json, which both test suites replay.
//
// What the sanitizer guarantees, whatever it is given:
//   1. a node `type` outside the closed list is replaced by its `fallback`
//      when it carries one, dropped otherwise;
//   2. every visible value is a plain string, bounded in length;
//   3. `tone` and `layout` are enums: a plugin cannot inject a colour or CSS;
//   4. a navigation target is an internal app route under the prefixes a
//      plugin may send the user to, never a URL, never a traversal;
//   5. node count, nesting depth and collection sizes are capped;
//   6. a picture (`image`, `video`) is a file of the plugin served by the
//      Evey server, named by a relative path: never a URL, so a document
//      cannot make a client contact another host.
// It never throws.

import { isAllowedNavPath } from "../plugins/hostProtocol";

/** The schema version this client renders. A document of another version is not rendered. */
export const SDUI_VERSION = 1;

export type SduiTone = "default" | "accent" | "ok" | "warn" | "muted";
const TONES: readonly SduiTone[] = ["default", "accent", "ok", "warn", "muted"];

export type SduiTextSize = "sm" | "md" | "lg" | "xl";
const TEXT_SIZES: readonly SduiTextSize[] = ["md", "sm", "lg", "xl"];
export type SduiTextWeight = "regular" | "bold";
const TEXT_WEIGHTS: readonly SduiTextWeight[] = ["regular", "bold"];

export type SduiImageFit = "contain" | "cover";
const IMAGE_FITS: readonly SduiImageFit[] = ["contain", "cover"];

export type SduiImageSize = "auto" | "sm" | "md" | "lg" | "fill";
const IMAGE_SIZES: readonly SduiImageSize[] = ["auto", "sm", "md", "lg", "fill"];

/** Where a layer sits in its `layers` node; `fill` covers it. */
export type SduiAnchor = "fill" | "top-start" | "top" | "top-end" | "start" | "center" | "end" | "bottom-start" | "bottom" | "bottom-end";
export const SDUI_ANCHORS: readonly SduiAnchor[] = ["fill", "top-start", "top", "top-end", "start", "center", "end", "bottom-start", "bottom", "bottom-end"];

/** The shape of a `layers` node, width to height. */
export type SduiRatio = "16:9" | "21:9" | "32:9" | "4:3" | "3:1" | "1:1";
export const SDUI_RATIOS: readonly SduiRatio[] = ["16:9", "21:9", "32:9", "4:3", "3:1", "1:1"];

export interface SduiStat { label: string; value: number; max: number }
export interface SduiRow { cells: string[]; tone: SduiTone; to: string }
export interface SduiPair { k: string; v: string; tone: SduiTone }

/** What a button does. `null` on a node means the action was not understood: the control is drawn disabled. */
export type SduiAction =
  | { type: "navigate"; to: string }
  | { type: "refresh" }
  | { type: "invoke"; name: string; params: Record<string, string> };

type SduiInvoke = Extract<SduiAction, { type: "invoke" }>;

/** A muted, looping picture without controls: an H.264 MP4 of the plugin, `poster` shown until it plays. */
/**
 * A muted loop drawn in "screen" over the layers under it, rain or snow over
 * a sky: its black vanishes and its light adds to the picture. Drawn only as
 * a layer of a "layers" node.
 */
export interface SduiOverlayNode { type: "overlay"; src: string; blend: SduiBlend; rev: string }
export type SduiBlend = "screen";
const BLENDS: readonly SduiBlend[] = ["screen"];
export interface SduiVideoNode { type: "video"; src: string; poster: string; alt: string; rev: string }
export interface SduiImageNode { type: "image"; src: string; alt: string; fit: SduiImageFit; size: SduiImageSize; rev: string }
export interface SduiTextNode { type: "text"; value: string; tone: SduiTone; size: SduiTextSize; weight: SduiTextWeight }
export interface SduiLayer { anchor: SduiAnchor; child: SduiNode }
/**
 * The layers of a "layers" node by where they sit: those sharing an anchor
 * stand one under the other, in their order, at the first one's place. A
 * "fill" layer stays on its own.
 */
export function groupLayers(layers: readonly SduiLayer[]): { anchor: SduiAnchor; children: SduiNode[] }[] {
  const groups: { anchor: SduiAnchor; children: SduiNode[] }[] = [];
  for (const l of layers) {
    const same = l.anchor === "fill" ? undefined : groups.find((g) => g.anchor === l.anchor);
    if (same) same.children.push(l.child);
    else groups.push({ anchor: l.anchor, children: [l.child] });
  }
  return groups;
}
export interface SduiOption { label: string; detail: string; selected: boolean; action: SduiAction | null }

export type SduiNode =
  | { type: "panel"; title: string; subtitle: string; children: SduiNode[] }
  | SduiImageNode
  | SduiVideoNode
  | SduiOverlayNode
  | { type: "layers"; ratio: SduiRatio; layers: SduiLayer[] }
  // The typed value is sent as the parameter `name` of `action`, with the action's own params.
  | { type: "input"; name: string; label: string; placeholder: string; value: string; submit: string; action: SduiInvoke | null }
  | { type: "options"; label: string; items: SduiOption[] }
  | { type: "statBar"; items: SduiStat[] }
  | { type: "table"; columns: string[]; rows: SduiRow[] }
  | { type: "kv"; pairs: SduiPair[] }
  | SduiTextNode
  | { type: "link"; label: string; to: string; tone: SduiTone }
  | { type: "button"; label: string; tone: SduiTone; action: SduiAction | null };

export type SduiNodeType = SduiNode["type"];

/** Every node type of schema version 1, in the order the reference lists them. */
export const SDUI_NODE_TYPES: readonly SduiNodeType[] = ["panel", "text", "kv", "table", "statBar", "link", "button", "image", "video", "overlay", "layers", "input", "options"];

// What one layer may hold: what reads over a picture. Containers and
// controls that take text do not.
const LAYER_TYPES: readonly SduiNodeType[] = ["text", "image", "video", "overlay", "kv", "statBar", "link", "button"];

export interface SduiDocument {
  version: 1;
  layout: "grid" | "stack";
  /** Seconds between two automatic reloads while the surface is on screen; 0 for none. */
  refresh: number;
  nodes: SduiNode[];
}

export const SDUI_LIMITS = {
  maxNodes: 250, // nodes across the tree
  maxDepth: 5, // panel nesting
  maxString: 500, // Unicode code points per string (truncated)
  maxArray: 100, // items, rows, pairs, children per collection
  maxCells: 12, // columns of a table, cells of a row
  maxParams: 16, // parameters of an invoke action
  maxName: 64, // characters of an action or parameter name
  minRefresh: 10, // seconds
  maxRefresh: 3600, // seconds
  maxLayers: 12, // layers of a "layers" node
  maxAssetPath: 200, // characters of an image's or a video's "src"
  maxInput: 100, // Unicode code points of an input's value
  maxVideos: 1, // "video" nodes per document: the one of the current state
  maxOverlays: 1, // "overlay" nodes per document: rain or snow over that video
  maxVideoBytes: 3 * 1024 * 1024, // the file behind a "video"; the server measures it
  maxImageBytes: 2 * 1024 * 1024, // the file behind an "image"; the server measures it
} as const;

type Obj = Record<string, unknown>;

function obj(v: unknown): Obj {
  return v !== null && typeof v === "object" && !Array.isArray(v) ? (v as Obj) : {};
}

// A number is written the way both implementations agree on: plain decimal
// digits. Outside that range JavaScript switches to an exponent the server
// would not write the same way, so the value is dropped instead.
function numberText(v: number): string {
  if (!Number.isFinite(v)) return "";
  if (v === 0) return "0";
  const abs = Math.abs(v);
  return abs >= 1e-6 && abs < 1e21 ? String(v) : "";
}

function str(v: unknown): string {
  if (typeof v === "number") return numberText(v);
  if (typeof v !== "string") return "";
  // Counted in code points, so a truncation never splits a surrogate pair.
  if (v.length <= SDUI_LIMITS.maxString) return v;
  const points = Array.from(v);
  return points.length > SDUI_LIMITS.maxString ? points.slice(0, SDUI_LIMITS.maxString).join("") : v;
}

function cut(v: string, max: number): string {
  if (v.length <= max) return v;
  const points = Array.from(v);
  return points.length > max ? points.slice(0, max).join("") : v;
}

function oneOf<T extends string>(v: unknown, values: readonly T[], def: T): T {
  return typeof v === "string" && (values as readonly string[]).includes(v) ? (v as T) : def;
}

function num(v: unknown): number {
  return typeof v === "number" && Number.isFinite(v) ? v : 0;
}

function tone(v: unknown): SduiTone {
  return typeof v === "string" && (TONES as readonly string[]).includes(v) ? (v as SduiTone) : "default";
}

function arr(v: unknown, max: number = SDUI_LIMITS.maxArray): unknown[] {
  return Array.isArray(v) ? v.slice(0, max) : [];
}

const PATH_RE = /^\/[A-Za-z0-9/._~-]*$/;
// A leading letter keeps names such as "__proto__" out of a parameter map.
const NAME_RE = /^[A-Za-z][A-Za-z0-9._-]{0,63}$/;

/**
 * The trust boundary of SDUI navigation: an internal absolute app path (one
 * leading slash, no scheme, no `//`, no `..`, no query, a restricted charset)
 * under a prefix a plugin may send the user to. Anything else is "", which a
 * renderer draws as a target that goes nowhere.
 */
export function sduiSafePath(v: unknown): string {
  if (typeof v !== "string" || v.length === 0 || v.length > SDUI_LIMITS.maxString) return "";
  if (v[0] !== "/" || v[1] === "/") return "";
  if (v.includes("..")) return "";
  if (!PATH_RE.test(v)) return "";
  return isAllowedNavPath(v) ? v : "";
}

// One or more path segments, each starting with a letter or a digit: no
// leading dot, no "..", no scheme, no query.
const ASSET_RE = /^[A-Za-z0-9][A-Za-z0-9._-]*(\/[A-Za-z0-9][A-Za-z0-9._-]*)*$/;
const REV_RE = /^[A-Za-z0-9._-]{1,32}$/;
const IMAGE_EXTS = [".png", ".jpg", ".jpeg", ".webp"];
const VIDEO_EXTS = [".mp4"];

/**
 * The trust boundary of a picture: a path relative to the plugin's web_root,
 * served by the Evey server's plugin asset route, with an extension of its
 * kind. Never a URL. Anything else is "".
 */
export function sduiSafeAsset(v: unknown, kind: "image" | "video"): string {
  if (typeof v !== "string" || v.length === 0 || v.length > SDUI_LIMITS.maxAssetPath) return "";
  if (v.includes("..") || !ASSET_RE.test(v)) return "";
  const lower = v.toLowerCase();
  return (kind === "video" ? VIDEO_EXTS : IMAGE_EXTS).some((ext) => lower.endsWith(ext)) ? v : "";
}

function rev(v: unknown): string {
  return typeof v === "string" && REV_RE.test(v) ? v : "";
}

function action(v: unknown): SduiAction | null {
  const a = obj(v);
  switch (a.type) {
    case "navigate": {
      const to = sduiSafePath(a.to);
      return to ? { type: "navigate", to } : null;
    }
    case "refresh":
      return { type: "refresh" };
    case "invoke": {
      if (typeof a.name !== "string" || !NAME_RE.test(a.name)) return null;
      const params: Record<string, string> = {};
      let kept = 0;
      for (const key of Object.keys(obj(a.params)).sort()) {
        if (kept >= SDUI_LIMITS.maxParams) break;
        if (!NAME_RE.test(key)) continue;
        const raw = obj(a.params)[key];
        if (typeof raw !== "string" && typeof raw !== "number") continue;
        params[key] = str(raw);
        kept++;
      }
      return { type: "invoke", name: a.name, params };
    }
    default:
      return null;
  }
}

interface Budget { nodes: number; videos: number; overlays: number }

// Gives up on a node this renderer cannot draw (an unknown type, a picture
// that is refused): its node budget is reclaimed, and the fallback the
// author gave takes its place.
function replace(n: Obj, depth: number, budget: Budget): SduiNode | null {
  budget.nodes--;
  if (depth < SDUI_LIMITS.maxDepth && n.fallback !== undefined) return sanitizeNode(n.fallback, depth + 1, budget);
  return null;
}

function sanitizeNode(input: unknown, depth: number, budget: Budget): SduiNode | null {
  if (budget.nodes >= SDUI_LIMITS.maxNodes) return null;
  if (input === null || typeof input !== "object" || Array.isArray(input)) return null;
  const n = input as Obj;
  budget.nodes++;
  switch (n.type) {
    case "panel": {
      const children: SduiNode[] = [];
      if (depth < SDUI_LIMITS.maxDepth) {
        for (const c of arr(n.children)) {
          const sc = sanitizeNode(c, depth + 1, budget);
          if (sc) children.push(sc);
        }
      }
      return { type: "panel", title: str(n.title), subtitle: str(n.subtitle), children };
    }
    case "image": {
      const src = sduiSafeAsset(n.src, "image");
      if (src === "") return replace(n, depth, budget);
      return { type: "image", src, alt: str(n.alt), fit: oneOf(n.fit, IMAGE_FITS, "contain"), size: oneOf(n.size, IMAGE_SIZES, "auto"), rev: rev(n.rev) };
    }
    case "video": {
      const src = budget.videos < SDUI_LIMITS.maxVideos ? sduiSafeAsset(n.src, "video") : "";
      if (src === "") return replace(n, depth, budget);
      budget.videos++;
      return { type: "video", src, poster: sduiSafeAsset(n.poster, "image"), alt: str(n.alt), rev: rev(n.rev) };
    }
    case "overlay": {
      const src = budget.overlays < SDUI_LIMITS.maxOverlays ? sduiSafeAsset(n.src, "video") : "";
      if (src === "") return replace(n, depth, budget);
      budget.overlays++;
      return { type: "overlay", src, blend: oneOf(n.blend, BLENDS, "screen"), rev: rev(n.rev) };
    }
    case "layers": {
      const layers: SduiLayer[] = [];
      if (depth < SDUI_LIMITS.maxDepth) {
        for (const l of arr(n.layers, SDUI_LIMITS.maxLayers)) {
          const o = obj(l);
          const child = sanitizeNode(o.child, depth + 1, budget);
          if (!child || !LAYER_TYPES.includes(child.type)) continue;
          layers.push({ anchor: oneOf(o.anchor, SDUI_ANCHORS, "center"), child });
        }
      }
      return { type: "layers", ratio: oneOf(n.ratio, SDUI_RATIOS, "16:9"), layers };
    }
    case "input": {
      const act = action(n.action);
      // Without a name to send the value under, or an action to send it
      // with, the field is drawn disabled.
      const usable = typeof n.name === "string" && NAME_RE.test(n.name) && act !== null && act.type === "invoke";
      return {
        type: "input",
        name: usable ? (n.name as string) : "",
        label: str(n.label),
        placeholder: str(n.placeholder),
        value: cut(str(n.value), SDUI_LIMITS.maxInput),
        submit: str(n.submit),
        action: usable ? (act as SduiInvoke) : null,
      };
    }
    case "options":
      return {
        type: "options",
        label: str(n.label),
        items: arr(n.items).map((it) => {
          const o = obj(it);
          return { label: str(o.label), detail: str(o.detail), selected: o.selected === true, action: action(o.action) };
        }),
      };
    case "statBar":
      return {
        type: "statBar",
        items: arr(n.items).map((it) => {
          const o = obj(it);
          return { label: str(o.label), value: num(o.value), max: Math.max(1, num(o.max)) };
        }),
      };
    case "table":
      return {
        type: "table",
        columns: arr(n.columns, SDUI_LIMITS.maxCells).map(str),
        rows: arr(n.rows).map((r) => {
          const o = obj(r);
          return { cells: arr(o.cells, SDUI_LIMITS.maxCells).map(str), tone: tone(o.tone), to: sduiSafePath(o.to) };
        }),
      };
    case "kv":
      return {
        type: "kv",
        pairs: arr(n.pairs).map((p) => {
          const o = obj(p);
          return { k: str(o.k), v: str(o.v), tone: tone(o.tone) };
        }),
      };
    case "text":
      return { type: "text", value: str(n.value), tone: tone(n.tone), size: oneOf(n.size, TEXT_SIZES, "md"), weight: oneOf(n.weight, TEXT_WEIGHTS, "regular") };
    case "link":
      return { type: "link", label: str(n.label), to: sduiSafePath(n.to), tone: tone(n.tone) };
    case "button":
      return { type: "button", label: str(n.label), tone: tone(n.tone), action: action(n.action) };
    default:
      // A type this version does not know.
      return replace(n, depth, budget);
  }
}

function refresh(v: unknown): number {
  const n = Math.floor(num(v));
  if (n <= 0) return 0;
  return Math.min(SDUI_LIMITS.maxRefresh, Math.max(SDUI_LIMITS.minRefresh, n));
}

/** Whether a document declares a version this client renders; a document without one counts as version 1. */
export function isSupportedSduiVersion(input: unknown): boolean {
  const v = obj(input).version;
  return v === undefined || v === SDUI_VERSION;
}

/**
 * The trust boundary. Takes arbitrary untrusted input and returns a document
 * that is safe to render. A document of an unknown version comes back empty:
 * nothing is drawn. Never throws.
 */
export function sanitizeSduiDocument(input: unknown): SduiDocument {
  const root = obj(input);
  if (!isSupportedSduiVersion(root)) return { version: 1, layout: "stack", refresh: 0, nodes: [] };
  const doc: SduiDocument = { version: 1, layout: root.layout === "grid" ? "grid" : "stack", refresh: refresh(root.refresh), nodes: [] };
  const budget: Budget = { nodes: 0, videos: 0, overlays: 0 };
  for (const node of arr(root.nodes)) {
    const sn = sanitizeNode(node, 0, budget);
    if (sn) doc.nodes.push(sn);
  }
  return doc;
}

/** Whether anything in the tree can be pressed: a television only gives the surface focus when it is. */
export function sduiHasInteractiveNode(nodes: readonly SduiNode[]): boolean {
  return nodes.some((n) => {
    switch (n.type) {
      case "panel":
        return sduiHasInteractiveNode(n.children);
      case "table":
        return n.rows.some((r) => r.to !== "");
      case "link":
        return n.to !== "";
      case "button":
        return n.action !== null;
      case "layers":
        return sduiHasInteractiveNode(n.layers.map((l) => l.child));
      case "input":
        return n.action !== null;
      case "options":
        return n.items.some((it) => it.action !== null);
      default:
        return false;
    }
  });
}

/** The video of a document, if it has one: a client that must free its decoder looks for it. */
export function sduiFindVideo(nodes: readonly SduiNode[]): SduiVideoNode | null {
  for (const n of nodes) {
    if (n.type === "video") return n;
    const inner = n.type === "panel" ? sduiFindVideo(n.children) : n.type === "layers" ? sduiFindVideo(n.layers.map((l) => l.child)) : null;
    if (inner) return inner;
  }
  return null;
}

/**
 * The address of a plugin's picture on the Evey server, relative to the
 * server's root. `rev` is carried in the query so a file the plugin rewrote
 * in place is fetched again, and one that did not change is not.
 */
export function sduiAssetPath(pluginId: string, src: string, rev: string): string {
  const path = src.split("/").map(encodeURIComponent).join("/");
  return `/api/v1/plugins/${encodeURIComponent(pluginId)}/assets/${path}${rev ? `?v=${encodeURIComponent(rev)}` : ""}`;
}
