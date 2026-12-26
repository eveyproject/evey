import { useEffect, useRef, useState } from "react";
import { eveyFetchRaw } from "@evey/api";
import { useSduiViewer } from "@evey/client";

// The pictures of a native surface on the web.
//
// A picture is a file of the plugin on the Evey server, behind the viewer's
// session: an <img src> cannot carry the Authorization header, and a token
// in the address would end up in the history and the logs. So the file is
// fetched as the viewer and handed to the page as an object URL.
//
// One download per file and revision: the object URL is kept for the life
// of the page, so a document that refreshes with the same video or the same
// image fetches nothing. The store is bounded; the least recently used
// picture that nothing shows any more is let go first.
//
// A picture is kept for the viewer it was fetched as. The files of a plugin
// are the same for everyone today, but they are fetched with one session and
// must never be handed to another: the next profile or account downloads its
// own, and what the one before left is let go as soon as nothing shows it.

const MAX_KEPT = 24;

interface Entry {
  viewer: string;
  url: Promise<string>;
  users: number;
}

const kept = new Map<string, Entry>();
// Whoever asked last: the pictures of anyone else are not kept for later.
let current = "";

const keyOf = (viewer: string, path: string) => `${viewer}\n${path}`;

function drop(key: string, entry: Entry) {
  kept.delete(key);
  void entry.url.then((url) => URL.revokeObjectURL(url)).catch(() => undefined);
}

function evict() {
  for (const [key, entry] of kept) {
    if (entry.users === 0 && entry.viewer !== current) drop(key, entry);
  }
  if (kept.size <= MAX_KEPT) return;
  for (const [key, entry] of kept) {
    if (kept.size <= MAX_KEPT) return;
    if (entry.users > 0) continue;
    drop(key, entry);
  }
}

async function download(path: string): Promise<string> {
  const res = await eveyFetchRaw({ url: path, method: "GET", raw: true });
  if (!res.ok) throw new Error(`asset ${res.status}`);
  return URL.createObjectURL(await res.blob());
}

function acquire(viewer: string, path: string): Entry {
  current = viewer;
  const key = keyOf(viewer, path);
  let entry = kept.get(key);
  if (entry) {
    kept.delete(key); // most recently used goes last
  } else {
    entry = { viewer, url: download(path), users: 0 };
    // A failed download is not kept: the next surface that asks tries again.
    entry.url.catch(() => {
      if (kept.get(key) === entry) kept.delete(key);
    });
  }
  entry.users++;
  kept.set(key, entry);
  evict();
  return entry;
}

// Takes the entry itself: after a failed download, the key may name a newer
// entry that others are using.
function release(entry: Entry) {
  entry.users = Math.max(0, entry.users - 1);
  evict();
}

/**
 * The object URL of a plugin's picture, or null while it is not there (not
 * asked for yet, on its way, or refused). Nothing is fetched while
 * `enabled` is false.
 */
export function useSduiAsset(path: string, enabled: boolean): string | null {
  const viewer = useSduiViewer();
  const [state, setState] = useState<{ viewer: string; path: string; url: string } | null>(null);
  useEffect(() => {
    if (!enabled || path === "") return;
    let live = true;
    const entry = acquire(viewer, path);
    entry.url.then(
      (url) => {
        if (live) setState({ viewer, path, url });
      },
      () => undefined,
    );
    return () => {
      live = false;
      release(entry);
    };
  }, [viewer, path, enabled]);
  // A picture fetched as someone else is not shown while this viewer's own is on its way.
  return state && state.path === path && state.viewer === viewer ? state.url : null;
}

/**
 * Whether the element has been in or near the viewport: a surface below
 * the fold fetches its pictures when it is scrolled to, not before.
 * `visible` follows the viewport; `seen` stays true once it was.
 */
export function useOnScreen<T extends Element>() {
  const ref = useRef<T | null>(null);
  const [visible, setVisible] = useState(false);
  const [seen, setSeen] = useState(false);
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    if (typeof IntersectionObserver === "undefined") {
      setVisible(true);
      setSeen(true);
      return;
    }
    const io = new IntersectionObserver(
      (entries) => {
        const on = entries.some((e) => e.isIntersecting);
        setVisible(on);
        if (on) setSeen(true);
      },
      { rootMargin: "200px" },
    );
    io.observe(el);
    return () => io.disconnect();
  }, []);
  return { ref, visible, seen };
}

/** For tests: forgets every kept picture. */
export function _resetSduiAssets() {
  kept.clear();
  current = "";
}
