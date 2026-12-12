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
//   5. node count, nesting depth and collection sizes are capped.
// It never throws.

import { isAllowedNavPath } from "../plugins/hostProtocol";

/** The schema version this client renders. A document of another version is not rendered. */
export const SDUI_VERSION = 1;

export type SduiTone = "default" | "accent" | "ok" | "warn" | "muted";
const TONES: readonly SduiTone[] = ["default", "accent", "ok", "warn", "muted"];

export interface SduiStat { label: string; value: number; max: number }
export interface SduiRow { cells: string[]; tone: SduiTone; to: string }
export interface SduiPair { k: string; v: string; tone: SduiTone }

/** What a button does. `null` on a node means the action was not understood: the control is drawn disabled. */
export type SduiAction =
  | { type: "navigate"; to: string }
  | { type: "refresh" }
  | { type: "invoke"; name: string; params: Record<string, string> };

export type SduiNode =
  | { type: "panel"; title: string; subtitle: string; children: SduiNode[] }
  | { type: "statBar"; items: SduiStat[] }
  | { type: "table"; columns: string[]; rows: SduiRow[] }
  | { type: "kv"; pairs: SduiPair[] }
  | { type: "text"; value: string; tone: SduiTone }
  | { type: "link"; label: string; to: string; tone: SduiTone }
  | { type: "button"; label: string; tone: SduiTone; action: SduiAction | null };

export type SduiNodeType = SduiNode["type"];

/** Every node type of schema version 1, in the order the reference lists them. */
export const SDUI_NODE_TYPES: readonly SduiNodeType[] = ["panel", "text", "kv", "table", "statBar", "link", "button"];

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

interface Budget { nodes: number }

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
      return { type: "text", value: str(n.value), tone: tone(n.tone) };
    case "link":
      return { type: "link", label: str(n.label), to: sduiSafePath(n.to), tone: tone(n.tone) };
    case "button":
      return { type: "button", label: str(n.label), tone: tone(n.tone), action: action(n.action) };
    default:
      // A type this version does not know: its node budget is reclaimed, and
      // the fallback the author gave for older renderers takes its place.
      budget.nodes--;
      if (depth < SDUI_LIMITS.maxDepth && n.fallback !== undefined) return sanitizeNode(n.fallback, depth + 1, budget);
      return null;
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
  const budget: Budget = { nodes: 0 };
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
      default:
        return false;
    }
  });
}
