import { useEffect, useRef, useState } from "react";
import { eveyFetchRaw } from "@evey/api";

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

const MAX_KEPT = 24;

interface Entry {
  url: Promise<string>;
  users: number;
}

const kept = new Map<string, Entry>();

function evict() {
  if (kept.size <= MAX_KEPT) return;
  for (const [path, entry] of kept) {
    if (kept.size <= MAX_KEPT) return;
    if (entry.users > 0) continue;
    kept.delete(path);
    void entry.url.then((url) => URL.revokeObjectURL(url)).catch(() => undefined);
  }
}

async function download(path: string): Promise<string> {
  const res = await eveyFetchRaw({ url: path, method: "GET", raw: true });
  if (!res.ok) throw new Error(`asset ${res.status}`);
  return URL.createObjectURL(await res.blob());
}

function acquire(path: string): Promise<string> {
  let entry = kept.get(path);
  if (entry) {
    kept.delete(path); // most recently used goes last
  } else {
    entry = { url: download(path), users: 0 };
    // A failed download is not kept: the next surface that asks tries again.
    entry.url.catch(() => {
      if (kept.get(path) === entry) kept.delete(path);
    });
  }
  entry.users++;
  kept.set(path, entry);
  evict();
  return entry.url;
}

function release(path: string) {
  const entry = kept.get(path);
  if (entry) entry.users = Math.max(0, entry.users - 1);
  evict();
}

/**
 * The object URL of a plugin's picture, or null while it is not there (not
 * asked for yet, on its way, or refused). Nothing is fetched while
 * `enabled` is false.
 */
export function useSduiAsset(path: string, enabled: boolean): string | null {
  const [state, setState] = useState<{ path: string; url: string } | null>(null);
  useEffect(() => {
    if (!enabled || path === "") return;
    let live = true;
    acquire(path).then(
      (url) => {
        if (live) setState({ path, url });
      },
      () => undefined,
    );
    return () => {
      live = false;
      release(path);
    };
  }, [path, enabled]);
  return state && state.path === path ? state.url : null;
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
}
