// The guest side of the plugin protocol: the script injected ahead of a
// plugin's bundle, on every surface. It exposes `window.evey` and carries the
// "ready" / "init" lifecycle and the RPC promises. One script, two
// transports, picked at run time:
//   - a React Native WebView delivers guest -> host through
//     window.ReactNativeWebView.postMessage (strings only) and host -> guest
//     through injected `window.postMessage` calls;
//   - the web's sandboxed iframe uses window.parent.postMessage both ways.
// So the same plugin code runs unchanged on web, mobile and TV.
/** One file in a library trash, as `evey.media.trashed` reports it. */
export interface TrashedItem {
  trashedPath: string;
  originalPath: string;
  libraryId: string;
  libraryName: string;
  /** Bytes of the file alone. */
  size: number;
  /** The subtitles and .nfo beside it, restored or deleted with it. */
  companions: number;
  companionsSize: number;
  /** RFC 3339. */
  trashedAt: string;
  /** What Evey recorded of the item when it was trashed; empty or 0 when it did not. */
  title: string;
  year: number;
  itemType: "movie" | "episode" | "";
  /** For an episode: its series, season and number. */
  seriesTitle: string;
  season: number;
  episode: number;
  /** Why it is in the trash: a TrashReason, or "" when nobody said. */
  reason: string;
  /** Where the copy that was kept instead is, when the trash call named one. */
  keptPath: string;
  /** Who trashed it, and through which plugin ("" when not through one). */
  trashedBy: string;
  pluginId: string;
  /** Whether `evey.media.trashedPoster(trashedPath)` has a poster to give. */
  hasPoster: boolean;
  /** Public catalog ids, 0 or "" when unknown. */
  tmdbId: number;
  imdbId: string;
}

/** Why a plugin asks for files to go to the trash, recorded with each one. */
export type TrashReason = "duplicate" | "duplicate_episode" | "manual";

export interface TrashOptions {
  reason?: TrashReason;
  /** For each trashed media id, the media id of the copy that was kept instead. */
  kept?: Record<string, string>;
}

export interface TrashedList {
  items: TrashedItem[];
  /** Bytes of everything listed, companions included. */
  totalSize: number;
}

export interface PurgeOutcome {
  purged: string[];
  freedBytes: number;
  failed: { trashedPath: string; message: string }[];
}

/** One film asked with `evey.media.request`. Films only: a series is refused. */
export interface RequestItem {
  type: "movie";
  /** The film's TMDB id, as `evey.media.gaps` reports it. */
  tmdbId: number;
}

/** Why Evey left a film out of a request call. */
/** `lookup_failed`: the catalog source did not answer, asking again may work. */
export type RequestSkipReason = "already_requested" | "in_library" | "unknown" | "lookup_failed";

export interface RequestOutcome {
  /** requestId may be an earlier request of the administrator that Evey reopened. */
  requested: { type: "movie"; tmdbId: number; requestId: string }[];
  skipped: { type: "movie"; tmdbId: number; reason: RequestSkipReason }[];
  failed: { type: "movie"; tmdbId: number; message: string }[];
  /** Enabled automations that receive an approved film request. 0: nothing forwards them. */
  automations: number;
}

/** The two entries of one series `evey.media.mergeSeries` brings together. */
export interface MergeSeriesTarget {
  /** The series entry that is emptied. */
  from: string;
  /** The series entry that receives its episodes. */
  into: string;
}

/** Why an episode stayed in the emptied entry's folder. */
export type MergeSkipState = "conflict_episode" | "conflict_path" | "no_file" | "outside_library" | "unreadable_name" | "missing_file";

export interface MergeOutcome {
  moved: { episodeId: string; season: number; episode: number; fromPath: string; toPath: string }[];
  /** state is a MergeSkipState; a newer server may send one this list does not have. */
  skipped: { episodeId: string; season: number; episode: number; fromPath: string; state: string }[];
  failed: { episodeId: string; fromPath: string; message: string }[];
  /** True when the emptied entry held nothing more and left the library. */
  sourceRemoved: boolean;
  /** True when the administrator started a library scan from the dialog instead of merging. */
  rescan?: boolean;
}

export interface EveyBridge {
  navigate(path: string): void;
  // Opens a public catalog page (https TMDB or IMDb) in a new tab, on a
  // click; any other address is ignored by the host.
  openExternal(url: string): void;
  toast(level: "success" | "error" | "info", message: string): void;
  resize(height: number): void;
  onInit(callback: (data: { context: Record<string, unknown>; locale: string; theme: string }) => void): void;
  // Server-backed APIs, gated by the granted plugin permissions (`prefs` /
  // `public`). The host proxies these with a scoped plugin token, so a plugin
  // only reaches what it was granted; a missing scope rejects the promise.
  prefs: {
    get(key: string): Promise<{ value: string; found: boolean }>;
    set(key: string, value: string): Promise<void>;
    delete(key: string): Promise<void>;
    list(): Promise<{ key: string; value: string }[]>;
  };
  media: {
    get(id: string): Promise<unknown>;
    // One page of items: `{ items, total }`. A page is 500 items at most;
    // `type` is a MediaItemType name such as "MEDIA_ITEM_TYPE_MOVIE". With
    // the `media.files` permission, on an administrator's session, each item
    // also carries `filePath` and `fileSize`. Every item carries its public
    // `tmdbId` and `imdbId` (0 / "" when unknown).
    list(opts?: { libraryId?: string; type?: string; page?: number; pageSize?: number }): Promise<unknown>;
    // The media's poster as a data: URL, usable directly as a WebGL/img
    // source - the sandbox CSP forbids external CDN images and its opaque
    // origin taints cross-origin textures, so a plugin cannot load library
    // posters any other way.
    poster(id: string): Promise<string>;
    // What the libraries miss, worked out by the server from what it stored
    // of TMDB: { series: [{ seriesId, title, year, fromCatalog, tmdbId, imdbId,
    // seasons: [{ season, whole, episodes: [{ episode, title, airDate }] }] }],
    // sagas: [{ collectionId, name, owned, tmdbId, missing: [{ title,
    // releaseDate, posterUrl, tmdbId, requestStatus }] }] }. An unknown id is
    // 0 or "". requestStatus is "none", "pending" or "approved": whether an
    // open media request asks for the film.
    // Permission media.gaps, on an administrator's session only.
    gaps(): Promise<unknown>;
    // Asks the host to move these media files to their library's trash. The
    // host shows its own confirmation, built from the server's record of each
    // item; the promise resolves to { trashed: [{ id, trashedPath, pending }], failed:
    // [{ id, message }] } once the administrator answered, and is rejected
    // with "cancelled" on no. pending: the trash folder is on another disk,
    // the file is being copied there in the background; the item leaves the
    // list once the copy is whole and the administrators get a notification.
    // Only on an admin.nav page of a plugin granted media.trash; anywhere
    // else it is rejected. options says why, for the trash listing: a reason,
    // and for each id the id of the copy that was kept instead. It changes
    // nothing of what the confirmation shows.
    trash(ids: string[], options?: TrashOptions): Promise<unknown>;
    // Undoes trash: moves the files (the trashedPath values it returned) back
    // where they were; the library is scanned and the titles come back as new
    // entries. Resolves to { restored: [{ trashedPath, restoredPath }],
    // failed: [{ trashedPath, message }] }. Same rule as trash.
    restore(paths: string[]): Promise<unknown>;
    // What the library trash folders hold now, largest first: { items:
    // [{ trashedPath, originalPath, libraryId, libraryName, size, companions,
    // companionsSize, trashedAt }], totalSize }. size is the file alone,
    // companions the subtitles and .nfo beside it. Same rule as trash.
    trashed(): Promise<TrashedList>;
    // The poster of a trashed file as a data: URL, for an item whose
    // hasPoster is true. Rejected with "no poster" when Evey kept none.
    // Same rule as trash.
    trashedPoster(trashedPath: string): Promise<string>;
    // The poster of a film that is not in the library, as a data: URL: the
    // posterUrl of a missing film of gaps(), which the frame cannot load
    // itself. Only https://image.tmdb.org/t/p/<size>/<file> is accepted, and
    // the host always fetches the 342 px size. Rejected with "no poster"
    // when there is none. Only on an admin.nav page of a plugin granted
    // media.gaps.
    catalogPoster(url: string): Promise<string>;
    // Asks the host to delete trashed files from the disk for good: up to
    // 500 trashedPath values, or { all: true } for everything trashed()
    // lists. The host shows its own confirmation, built from the server's
    // list read at that moment; paths the server no longer lists are left
    // out. Resolves to { purged, freedBytes, failed: [{ trashedPath,
    // message }] }, is rejected with "cancelled" on no. Same rule as trash.
    purge(target: string[] | { all: true }): Promise<PurgeOutcome>;
    // Asks the host to request films the libraries miss: 1 to 50 items
    // { type: "movie", tmdbId }. The host shows its own confirmation, built
    // from the server's resolution of each id (title, year, poster, and the
    // films it will leave out); on yes Evey creates one media request per
    // film, already approved in the administrator's name, which the
    // automations on approved requests forward. Resolves to { requested:
    // [{ type, tmdbId, requestId }], skipped: [{ type, tmdbId, reason }],
    // failed: [{ type, tmdbId, message }], automations }, is rejected with
    // "cancelled" on no. A series (type "tv") is refused: not supported yet.
    // Only on an admin.nav page of a plugin granted media.request.
    request(items: RequestItem[]): Promise<RequestOutcome>;
    // Asks the host to merge two entries of one series, in the same library:
    // the episode files of `from` move into the folder of `into` with their
    // subtitles and .nfo, and `from` leaves the library once it is empty. The
    // host shows its own confirmation, built from the server's preview of the
    // two entries and of every move. Resolves to { moved: [{ episodeId,
    // season, episode, fromPath, toPath }], skipped: [{ episodeId, season,
    // episode, fromPath, state }], failed: [{ episodeId, fromPath, message }],
    // sourceRemoved }, plus rescan: true and nothing moved when the
    // administrator started a library scan from the dialog instead (offered
    // when a file the catalog lists is gone from the disk). Is rejected with
    // "cancelled" on no, and with
    // "media.mergeSeries refused: <state>" when the server says the two
    // entries cannot be merged. Only on an admin.nav page of a plugin granted
    // media.merge.
    mergeSeries(target: MergeSeriesTarget): Promise<MergeOutcome>;
  };
  // Reads one of the plugin's OWN web_root assets (by relative path) and
  // returns it as a data: URL. The host fetches it with the scoped plugin
  // token, so a runtime-written asset (e.g. an image the plugin backend just
  // downloaded) becomes usable as a WebGL texture inside the sandbox without
  // any CORS/taint concern. Scoped to the plugin's own assets only - not an
  // arbitrary-URL fetch.
  assets: {
    read(path: string): Promise<string>;
  };
  // Writes the plugin's OWN server config (the admin's config_schema values):
  // the given keys are merged into the stored config, the server validates
  // them against the schema. Only answered in the admin.plugin.config slot,
  // which only an admin sees; anywhere else the promise is rejected.
  config: {
    save(values: Record<string, string>): Promise<{ values: Record<string, string> }>;
  };
}

export const BRIDGE_SCRIPT = `
(function() {
  var rn = (window.ReactNativeWebView && window.ReactNativeWebView.postMessage) ? window.ReactNativeWebView : null;
  var initCallbacks = [];
  var initData = null; // captured init payload, replayed to late onInit subscribers
  var rpcSeq = 0;
  var rpcPending = {};
  function send(msg) {
    if (rn) rn.postMessage(JSON.stringify(msg));
    else window.parent.postMessage(msg, "*");
  }
  function rpc(method, args) {
    return new Promise(function(resolve, reject) {
      var id = ++rpcSeq;
      rpcPending[id] = { resolve: resolve, reject: reject };
      send({ type: "rpc", id: id, method: method, args: args || {} });
    });
  }
  window.evey = {
    navigate: function(path) { send({ type: "navigate", path: path }); },
    openExternal: function(url) { send({ type: "external", url: String(url) }); },
    toast: function(level, message) { send({ type: "toast", level: level, message: message }); },
    resize: function(height) { send({ type: "resize", height: height }); },
    prefs: {
      get: function(key) { return rpc("prefs.get", { key: key }); },
      set: function(key, value) { return rpc("prefs.set", { key: key, value: value }); },
      delete: function(key) { return rpc("prefs.delete", { key: key }); },
      list: function() { return rpc("prefs.list", {}); }
    },
    media: {
      get: function(id) { return rpc("media.get", { id: id }); },
      list: function(opts) { return rpc("media.list", opts || {}); },
      poster: function(id) { return rpc("media.poster", { id: id }); },
      gaps: function() { return rpc("media.gaps", {}); },
      trash: function(ids, options) {
        var args = { ids: ids || [] };
        if (options !== undefined && options !== null) args.options = options;
        return rpc("media.trash", args);
      },
      restore: function(paths) { return rpc("media.restore", { paths: paths || [] }); },
      trashed: function() { return rpc("media.trashed", {}); },
      trashedPoster: function(trashedPath) { return rpc("media.trashedPoster", { path: trashedPath }); },
      catalogPoster: function(url) { return rpc("media.catalogPoster", { url: url }); },
      purge: function(target) {
        return rpc("media.purge", Array.isArray(target) ? { paths: target } : { all: !!(target && target.all === true) });
      },
      request: function(items) { return rpc("media.request", { items: items || [] }); },
      mergeSeries: function(target) {
        return rpc("media.mergeSeries", { from: target && target.from, into: target && target.into });
      }
    },
    assets: {
      read: function(path) { return rpc("assets.read", { path: path }); }
    },
    config: {
      save: function(values) { return rpc("config.save", { values: values || {} }); }
    },
    onInit: function(cb) {
      initCallbacks.push(cb);
      // Replay if init has already been received (the bundle loads after the
      // bridge runs and posts "ready", so the host's init reply may have
      // already arrived by the time the module registers its handler).
      if (initData) {
        try { cb(initData); } catch(err) { console.error("[evey-front]", err); }
      }
    }
  };
  window.addEventListener("message", function(e) {
    // In the iframe, only the direct embedder may speak: the sandbox (no
    // allow-same-origin) gives an opaque "null" origin, so e.origin is not a
    // reliable check and e.source === window.parent is the guard. A WebView
    // has no parent; the host injects its messages as window.postMessage.
    if (!rn && e.source !== window.parent) return;
    var data = e.data;
    if (!data) return;
    if (typeof data === "string") {
      try { data = JSON.parse(data); } catch(_) { return; }
    }
    if (data && data.type === "init") {
      initData = data;
      for (var i = 0; i < initCallbacks.length; i++) {
        try { initCallbacks[i](data); } catch(err) { console.error("[evey-front]", err); }
      }
    } else if (data && data.type === "rpc-result") {
      var p = rpcPending[data.id];
      if (p) {
        delete rpcPending[data.id];
        if (data.ok) p.resolve(data.data);
        else p.reject(new Error(data.error || "rpc error"));
      }
    }
  });
  // Defer the "ready" signal until after the body's <script> tags have
  // executed, so onInit callbacks they register don't miss the init reply.
  if (document.readyState === "complete" || document.readyState === "interactive") {
    queueMicrotask(function() { send({ type: "ready" }); });
  } else {
    window.addEventListener("DOMContentLoaded", function() { send({ type: "ready" }); });
  }
  // Android WebView often computes a 0-width viewport on first layout when
  // the bundle inlines a heavy framework - three.js / react-three-fiber
  // measure their parent on mount and never re-measure on a non-bounding-
  // box change. Dispatch a "resize" once after the plugin had a tick to
  // mount so R3F recomputes against the now-real WebView width.
  if (rn) {
    var nudgeResize = function() {
      try { window.dispatchEvent(new Event("resize")); } catch (_) {}
    };
    setTimeout(nudgeResize, 60);
    setTimeout(nudgeResize, 240);
  }
})();
`;
