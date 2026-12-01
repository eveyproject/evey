import { adminPluginServiceIssuePluginToken } from "@evey/api";
import type { MergeSeriesTarget, RequestItem, TrashOptions, TrashReason } from "./bridgeScript";

// The RPC half of the plugin protocol: `evey.prefs`, `evey.media` and
// `evey.assets` calls from the plugin frontend, answered by the host with a
// scoped plugin token the plugin never sees. The server enforces the plugin's
// granted scopes on that token (deny-by-default); this module only decides
// WHICH endpoint a method maps to, and that only this allowlist is reachable.
//
// `evey.config.save` is the one call that runs on the viewer's own session:
// it writes the plugin's server config, an admin endpoint. A host enables it
// only for the admin.plugin.config slot, which only the admin plugin screens
// mount; everywhere else it is refused like an unknown method.

/** The slot a plugin draws its own server config panel in, inside the admin plugin card. */
export const ADMIN_CONFIG_SLOT = "admin.plugin.config";

export interface PluginRequest {
  /** API path, relative to the server (`/api/v1/...`). */
  path: string;
  method: "GET" | "PUT" | "DELETE";
  headers?: Record<string, string>;
  body?: string;
  /**
   * The plugin token for the call, or undefined for the user's own session
   * (media.poster: the artwork handler applies this user's library ACL and
   * parental filter, so a plugin only reaches posters the user can see).
   */
  authToken?: string;
  /**
   * Cookies for the call. The poster is sent without them: its Bearer is
   * enough, and an artwork redirected to the provider's CDN (local copy
   * missing) is refused by the browser when cookies ride along.
   */
  credentials?: RequestCredentials;
}

export interface PluginRpcTransport {
  /** Sends one request. Each host has its own way to reach the server. */
  request(req: PluginRequest): Promise<Response>;
  /** Issues a scoped token for this plugin. Defaults to the API's endpoint. */
  issueToken?: (pluginId: string) => Promise<string | null>;
  /**
   * Turns a poster into something the plugin can draw. The web downscales
   * through a canvas (a full poster is ~1.3 MB, a wall of them would freeze
   * the UI); a WebView has no canvas on the host side and hands it over as
   * is. Defaults to a data: URL of the blob.
   */
  posterToDataUrl?: (blob: Blob) => Promise<string>;
}

/** Width a plugin poster is asked at: one of the server's resize steps. */
export const PLUGIN_POSTER_WIDTH = 342;

/** The slot a plugin draws a whole admin page in. */
export const ADMIN_NAV_SLOT = "admin.nav";

/** The host permission that lets an admin.nav page ask for media files to go to the trash. */
export const MEDIA_TRASH_PERMISSION = "media.trash";

/** At most this many items in one trash or restore request: one confirmation, a list that still scrolls. */
export const MAX_TRASH_IDS = 200;

/** At most this many trashed paths in one purge request: the server's own cap. */
export const MAX_PURGE_PATHS = 500;

/** The host permission that lets an admin.nav page ask for missing films to be requested. */
export const MEDIA_REQUEST_PERMISSION = "media.request";

/** At most this many films in one request call: the server's own cap. */
export const MAX_REQUEST_ITEMS = 50;

/** The token permission whose holder may also ask the host for catalog posters, on an admin.nav page. */
export const MEDIA_GAPS_PERMISSION = "media.gaps";

/** A catalog poster larger than this is refused: a 342 px poster is far smaller. */
export const MAX_CATALOG_POSTER_BYTES = 2 * 1024 * 1024;

const TRASH_REASONS: TrashReason[] = ["duplicate", "duplicate_episode", "manual"];

// The one shape of catalog poster URL the host fetches for a plugin: the
// catalog provider's image CDN, a size, one file name. Nothing else of a URL.
const CATALOG_POSTER = /^https:\/\/image\.tmdb\.org\/t\/p\/(?:original|w[0-9]{1,4})\/([A-Za-z0-9_-]{1,128}\.(?:jpg|jpeg|png|webp))$/;

/**
 * The URL the host fetches for `media.catalogPoster`, or a usage error. The
 * plugin's string is only read: the URL is built again here, at the size the
 * host chose, so a plugin cannot make the administrator's browser fetch
 * anything but a poster file of that one host.
 */
export function catalogPosterUrl(raw: unknown): string {
  const usage = "media.catalogPoster needs a https://image.tmdb.org/t/p/<size>/<file> poster URL";
  if (typeof raw !== "string" || raw.length > 512) throw new Error(usage);
  const file = CATALOG_POSTER.exec(raw)?.[1];
  if (!file) throw new Error(usage);
  // The same string as a browser reads it: what the pattern let through must
  // still be that host and nothing more.
  let url: URL;
  try {
    url = new URL(raw);
  } catch {
    throw new Error(usage);
  }
  if (url.protocol !== "https:" || url.hostname !== "image.tmdb.org" || url.port !== "" || url.username !== "" || url.password !== "" || url.search !== "" || url.hash !== "" || !url.pathname.endsWith(`/${file}`)) {
    throw new Error(usage);
  }
  return `https://image.tmdb.org/t/p/w${PLUGIN_POSTER_WIDTH}/${file}`;
}

/**
 * Fetches a catalog poster for a plugin from the host page: no cookie, no
 * referrer, no redirect followed, an image only, and a bounded size. `url`
 * is one `catalogPosterUrl` built.
 */
export async function fetchCatalogPoster(url: string): Promise<Blob> {
  const res = await fetch(url, { method: "GET", mode: "cors", credentials: "omit", referrerPolicy: "no-referrer", redirect: "error" });
  if (res.status === 404) throw new Error("no poster");
  if (!res.ok) throw new Error(`catalog poster unavailable: ${res.status}`);
  const type = res.headers.get("content-type") ?? "";
  if (!type.toLowerCase().startsWith("image/")) throw new Error("catalog poster is not an image");
  if (Number(res.headers.get("content-length")) > MAX_CATALOG_POSTER_BYTES) throw new Error("catalog poster is too large");
  const blob = await res.blob();
  if (blob.size > MAX_CATALOG_POSTER_BYTES) throw new Error("catalog poster is too large");
  return blob;
}

/** The options of a `media.trash` call, checked against its ids. */
function trashOptions(raw: unknown, ids: string[]): TrashOptions {
  const usage = 'media.trash options are { reason?: "duplicate" | "duplicate_episode" | "manual", kept?: { [trashedId]: keptId } }';
  if (raw === undefined || raw === null) return {};
  if (typeof raw !== "object" || Array.isArray(raw)) throw new Error(usage);
  const { reason, kept } = raw as { reason?: unknown; kept?: unknown };
  const out: TrashOptions = {};
  if (reason !== undefined) {
    const known = TRASH_REASONS.find((r) => r === reason);
    if (!known) throw new Error(usage);
    out.reason = known;
  }
  if (kept !== undefined) {
    if (!kept || typeof kept !== "object" || Array.isArray(kept)) throw new Error(usage);
    const asked = new Set(ids);
    const pairs: Record<string, string> = {};
    for (const [id, keptId] of Object.entries(kept as Record<string, unknown>)) {
      if (!asked.has(id) || typeof keptId !== "string" || keptId.length === 0 || keptId.length > MAX_MEDIA_ID_LENGTH || keptId === id) throw new Error(usage);
      pairs[id] = keptId;
    }
    if (Object.keys(pairs).length > 0) out.kept = pairs;
  }
  return out;
}

/** The host permission that lets an admin.nav page ask for two entries of one series to be merged. */
export const MEDIA_MERGE_PERMISSION = "media.merge";

/** A media id is never longer than this. */
const MAX_MEDIA_ID_LENGTH = 64;

/** What `media.purge` deletes: these trashed paths, or everything the trash holds. */
export type PurgeTarget = string[] | { all: true };

export interface PluginRpcOptions {
  /** Allows `config.save`: true only in the admin.plugin.config slot. */
  configWrite?: boolean;
  /** Called after `config.save` went through, so the host refreshes what shows the config. */
  onConfigSaved?: () => void;
  /**
   * Answers `media.trash`: the host shows ITS OWN confirmation (from the
   * server's record of each item, never from what the plugin says) and, on
   * yes, calls the admin trash endpoint on the viewer's session. Absent, the
   * call is refused like an unknown method. A host sets it only on an
   * admin.nav page of a plugin granted media.trash.
   */
  trash?: (ids: string[], options: TrashOptions) => Promise<unknown>;
  /**
   * Answers `media.restore`: moves files the trash call returned back where
   * they were. Set together with `trash`, never without it.
   */
  restore?: (paths: string[]) => Promise<unknown>;
  /** Answers `media.trashed`: what the library trash folders hold. Set together with `trash`. */
  trashed?: () => Promise<unknown>;
  /** Answers `media.trashedPoster` with the image of one trashed file, on the viewer's session. Set together with `trash`. */
  trashedPoster?: (trashedPath: string) => Promise<Blob>;
  /**
   * Answers `media.catalogPoster` with the image at a URL `catalogPosterUrl`
   * built. A host sets it only on an admin.nav page of a plugin granted
   * media.gaps; `fetchCatalogPoster` is the browser's way to do it.
   */
  catalogPoster?: (url: string) => Promise<Blob>;
  /**
   * Answers `media.purge`: the host shows ITS OWN confirmation, from the
   * server's list of the trash, and on yes deletes the files from disk on
   * the viewer's session. Set together with `trash`.
   */
  purge?: (target: PurgeTarget) => Promise<unknown>;
  /**
   * Answers `media.request`: the host shows ITS OWN confirmation, from the
   * server's resolution of each film, and on yes creates the approved
   * requests on the viewer's session. Absent, the call is refused like an
   * unknown method. A host sets it only on an admin.nav page of a plugin
   * granted media.request.
   */
  request?: (items: RequestItem[]) => Promise<unknown>;
  /**
   * Answers `media.mergeSeries`: the host shows ITS OWN confirmation, from
   * the server's preview of the two entries, and on yes moves the episode
   * files on the viewer's session. Absent, the call is refused like an
   * unknown method. A host sets it only on an admin.nav page of a plugin
   * granted media.merge.
   */
  mergeSeries?: (target: MergeSeriesTarget) => Promise<unknown>;
}

/** The two entries of a `media.mergeSeries` call, checked: two different ids and nothing else. */
function mergeTarget(args: Record<string, unknown>): MergeSeriesTarget {
  const { from, into } = args;
  const id = (x: unknown): x is string => typeof x === "string" && x.length > 0 && x.length <= MAX_MEDIA_ID_LENGTH;
  if (!id(from) || !id(into) || from === into) throw new Error("media.mergeSeries needs { from, into }: two different series ids");
  return { from, into };
}

/**
 * The films of a `media.request` call, checked and without repeats. Films
 * only: a series is named in the refusal, since the request model has no
 * seasons yet.
 */
function requestItems(raw: unknown): RequestItem[] {
  const usage = `media.request needs 1 to ${MAX_REQUEST_ITEMS} items { type: "movie", tmdbId }`;
  if (!Array.isArray(raw) || raw.length === 0 || raw.length > MAX_REQUEST_ITEMS) throw new Error(usage);
  const seen = new Set<number>();
  const items: RequestItem[] = [];
  for (const it of raw as unknown[]) {
    if (!it || typeof it !== "object" || Array.isArray(it)) throw new Error(usage);
    const { type, tmdbId } = it as { type?: unknown; tmdbId?: unknown };
    if (type === "tv") throw new Error("media.request: series are not supported yet, only movies");
    if (type !== "movie" || typeof tmdbId !== "number" || !Number.isInteger(tmdbId) || tmdbId <= 0 || tmdbId > 0x7fffffff) throw new Error(usage);
    if (seen.has(tmdbId)) continue;
    seen.add(tmdbId);
    items.push({ type: "movie", tmdbId });
  }
  return items;
}

// Strict path guard for a plugin's OWN web_root assets (the server also
// rejects traversal, this is defense in depth).
export function isValidAssetPath(p: string): boolean {
  return !!p && p.length <= 256 && !p.includes("..") && !p.startsWith("/") && !p.includes("\\") && /^[a-zA-Z0-9._/-]+$/.test(p);
}

/**
 * The query of `media.list`: a library, a type (`MEDIA_ITEM_TYPE_MOVIE`...) and
 * a page (`page` from 1, `pageSize` up to the server's 500). A server page is
 * 500 items when none is asked, so a plugin that needs a whole library pages
 * through it with `total`. Anything malformed is dropped, not forwarded.
 */
function mediaListQuery(args: Record<string, unknown>): string {
  const q = new URLSearchParams();
  if (args.libraryId) q.set("libraryId", String(args.libraryId));
  if (typeof args.type === "string" && /^MEDIA_ITEM_TYPE_[A-Z_]+$/.test(args.type)) q.set("type", args.type);
  const int = (v: unknown) => (typeof v === "number" && Number.isInteger(v) && v > 0 ? v : 0);
  if (int(args.page)) q.set("pagination.page", String(int(args.page)));
  if (int(args.pageSize)) q.set("pagination.pageSize", String(Math.min(int(args.pageSize), 500)));
  const s = q.toString();
  return s ? `?${s}` : "";
}

/** Maps a bridge method to its request. Null for a method outside the allowlist. */
export function pluginRequestFor(pluginId: string, method: string, args: Record<string, unknown>, token: string): PluginRequest | null {
  const enc = encodeURIComponent;
  switch (method) {
    case "prefs.get":
      return { path: `/api/v1/plugin-prefs/${enc(String(args.key ?? ""))}`, method: "GET", authToken: token };
    case "prefs.set":
      return {
        path: `/api/v1/plugin-prefs/${enc(String(args.key ?? ""))}`,
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ value: String(args.value ?? "") }),
        authToken: token,
      };
    case "prefs.delete":
      return { path: `/api/v1/plugin-prefs/${enc(String(args.key ?? ""))}`, method: "DELETE", authToken: token };
    case "prefs.list":
      return { path: `/api/v1/plugin-prefs`, method: "GET", authToken: token };
    case "media.get":
      return { path: `/api/v1/public/media/${enc(String(args.id ?? ""))}`, method: "GET", authToken: token };
    case "media.list":
      return { path: `/api/v1/public/media${mediaListQuery(args)}`, method: "GET", authToken: token };
    case "media.gaps":
      return { path: "/api/v1/public/catalog-gaps", method: "GET", authToken: token };
    case "media.poster":
      // A small WebP the server resizes and caches once, instead of the
      // full-size original (about 1.3 MB) a wall of posters would multiply.
      return {
        path: `/api/v1/media/${enc(String(args.id ?? ""))}/artwork/poster?w=${PLUGIN_POSTER_WIDTH}`,
        method: "GET",
        headers: { Accept: "image/webp,image/*;q=0.8" },
        credentials: "omit",
      };
    case "assets.read": {
      const p = String(args.path ?? "");
      if (!isValidAssetPath(p)) return null;
      const encPath = p.split("/").map(enc).join("/");
      // The cache-buster predates the server's no-cache+ETag policy; kept as
      // belt-and-braces for intermediaries that ignore revalidation.
      return { path: `/api/v1/plugins/${enc(pluginId)}/assets/${encPath}?_=${Date.now()}`, method: "GET", authToken: token };
    }
    default:
      return null;
  }
}

function blobToDataUrl(blob: Blob): Promise<string> {
  return new Promise<string>((resolve, reject) => {
    const fr = new FileReader();
    fr.onload = () => resolve(String(fr.result));
    fr.onerror = () => reject(new Error("asset read failed"));
    fr.readAsDataURL(blob);
  });
}

/**
 * One RPC endpoint per mounted plugin. Holds the scoped token (lazily issued,
 * re-issued once on a 401) and answers `call(method, args)` with what the
 * plugin's promise resolves to.
 */
export function createPluginRpc(pluginId: string, transport: PluginRpcTransport, options: PluginRpcOptions = {}) {
  let token: string | null = null;
  // The issue in flight: a widget fires several calls at boot and each one
  // issued its own token. The first issue is shared by every caller that finds it.
  let issuing: Promise<string | null> | null = null;
  const issue = transport.issueToken ?? (async (id: string) => (await adminPluginServiceIssuePluginToken(id, {})).token ?? null);

  function ensureToken(): Promise<string | null> {
    if (token) return Promise.resolve(token);
    if (!issuing) {
      issuing = issue(pluginId)
        .catch(() => null)
        .then((t) => {
          token = t;
          issuing = null;
          return t;
        });
    }
    return issuing;
  }

  async function send(method: string, args: Record<string, unknown>, tok: string): Promise<Response> {
    const req = pluginRequestFor(pluginId, method, args, tok);
    if (!req) {
      throw new Error(method === "assets.read" ? "invalid asset path" : `method not permitted: ${method}`);
    }
    return transport.request(req);
  }

  async function errorMessage(res: Response): Promise<string> {
    try {
      const b = (await res.clone().json()) as { message?: string };
      if (b.message) return b.message;
    } catch {
      /* no JSON body */
    }
    return String(res.status);
  }

  // Merges the plugin's values into the stored config and writes it back: the
  // admin endpoint replaces the whole config, and a panel that edits a few keys
  // must not drop the others. Secret fields come back masked and the server
  // keeps the stored value for a mask. The server validates against the schema.
  async function saveConfig(args: Record<string, unknown>): Promise<{ values: Record<string, string> }> {
    if (!options.configWrite) throw new Error("method not permitted: config.save");
    const raw = args.values;
    if (!raw || typeof raw !== "object" || Array.isArray(raw)) throw new Error("config.save needs an object of values");
    const path = `/api/v1/admin/plugins/${encodeURIComponent(pluginId)}/config`;
    const current = await transport.request({ path, method: "GET" });
    if (!current.ok) throw new Error(await errorMessage(current));
    const stored = ((await current.json()) as { values?: Record<string, string> }).values ?? {};
    const values: Record<string, string> = { ...stored };
    for (const [k, v] of Object.entries(raw as Record<string, unknown>)) {
      values[k] = v == null ? "" : String(v);
    }
    const res = await transport.request({
      path,
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ values }),
    });
    if (!res.ok) throw new Error(await errorMessage(res));
    const saved = ((await res.json()) as { values?: Record<string, string> }).values ?? {};
    options.onConfigSaved?.();
    return { values: saved };
  }

  async function call(method: string, args: Record<string, unknown>): Promise<unknown> {
    if (method === "config.save") return saveConfig(args);
    if (method === "media.trash") {
      if (!options.trash) throw new Error("method not permitted: media.trash");
      const ids = args.ids;
      if (!Array.isArray(ids) || ids.length === 0 || ids.length > MAX_TRASH_IDS || !ids.every((x) => typeof x === "string" && x.length > 0 && x.length <= 64)) {
        throw new Error(`media.trash needs 1 to ${MAX_TRASH_IDS} media ids`);
      }
      const asked = [...new Set(ids as string[])];
      return options.trash(asked, trashOptions(args.options, asked));
    }
    if (method === "media.restore") {
      if (!options.restore) throw new Error("method not permitted: media.restore");
      const paths = args.paths;
      if (!Array.isArray(paths) || paths.length === 0 || paths.length > MAX_TRASH_IDS || !paths.every((x) => typeof x === "string" && x.length > 0 && x.length <= 4096)) {
        throw new Error(`media.restore needs 1 to ${MAX_TRASH_IDS} trashed paths`);
      }
      return options.restore([...new Set(paths as string[])]);
    }
    if (method === "media.trashed") {
      if (!options.trashed) throw new Error("method not permitted: media.trashed");
      return options.trashed();
    }
    if (method === "media.trashedPoster") {
      if (!options.trashedPoster) throw new Error("method not permitted: media.trashedPoster");
      const path = args.path;
      if (typeof path !== "string" || path.length === 0 || path.length > 4096) throw new Error("media.trashedPoster needs one trashed path");
      return (transport.posterToDataUrl ?? blobToDataUrl)(await options.trashedPoster(path));
    }
    if (method === "media.catalogPoster") {
      if (!options.catalogPoster) throw new Error("method not permitted: media.catalogPoster");
      return (transport.posterToDataUrl ?? blobToDataUrl)(await options.catalogPoster(catalogPosterUrl(args.url)));
    }
    if (method === "media.purge") {
      if (!options.purge) throw new Error("method not permitted: media.purge");
      const paths = args.paths;
      // Everything or a list, never both: an ambiguous request deletes nothing.
      if (args.all === true && paths === undefined) return options.purge({ all: true });
      if (args.all === true || !Array.isArray(paths) || paths.length === 0 || paths.length > MAX_PURGE_PATHS || !paths.every((x) => typeof x === "string" && x.length > 0 && x.length <= 4096)) {
        throw new Error(`media.purge needs 1 to ${MAX_PURGE_PATHS} trashed paths, or { all: true }`);
      }
      return options.purge([...new Set(paths as string[])]);
    }
    if (method === "media.request") {
      if (!options.request) throw new Error("method not permitted: media.request");
      return options.request(requestItems(args.items));
    }
    if (method === "media.mergeSeries") {
      if (!options.mergeSeries) throw new Error("method not permitted: media.mergeSeries");
      return options.mergeSeries(mergeTarget(args));
    }
    let tok = await ensureToken();
    if (!tok) throw new Error("plugin token unavailable");
    let res = await send(method, args, tok);
    if (res.status === 401) {
      token = null; // expired - re-issue once
      tok = await ensureToken();
      if (tok) res = await send(method, args, tok);
    }
    if (!res.ok) throw new Error(await errorMessage(res));
    // assets.read returns binary; a data: URL is same-origin inside the
    // sandbox and safe as a WebGL texture.
    if (method === "assets.read") return blobToDataUrl(await res.blob());
    if (method === "media.poster") return (transport.posterToDataUrl ?? blobToDataUrl)(await res.blob());
    const text = await res.text();
    return text ? JSON.parse(text) : {};
  }

  return { call };
}
