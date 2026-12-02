import type { V1Trailer } from "@evey/api";

// A trailer is a site + key (YouTube, Vimeo), or a direct link for a video no
// known site describes (a provider hosting its own file). Every client builds
// its target from here, so a trailer one client can open is not silently
// missing on another.

// safeHttpsUrl re-checks the server's rule on the client: the link goes into a
// <video> source, a new tab or the device's app handler, so a javascript:,
// data: or plain http link never gets that far.
export function safeHttpsUrl(raw: string | undefined): string | null {
  if (!raw) return null;
  try {
    const u = new URL(raw.trim());
    if (u.protocol !== "https:" || !u.hostname || u.username || u.password) return null;
    return u.toString();
  } catch {
    return null;
  }
}

// What the web player does with a trailer:
// - embed: the site's player in an iframe (its origin is in the CSP frame-src);
// - video: a video file or HLS stream played in our own <video>;
// - link:  any other page, opened in a new tab, where no CSP applies.
export type TrailerTarget =
  | { kind: "embed"; src: string }
  | { kind: "video"; src: string; hls: boolean }
  | { kind: "link"; href: string };

const VIDEO_EXT = /\.(mp4|m4v|webm|mov)$/i;
const HLS_EXT = /\.m3u8$/i;

export function trailerTarget(trailer: V1Trailer, embedParams?: URLSearchParams): TrailerTarget | null {
  if (trailer.key && trailer.site) {
    const qs = embedParams ? `?${embedParams}` : "";
    switch (trailer.site.toLowerCase()) {
      case "youtube":
        return { kind: "embed", src: `https://www.youtube.com/embed/${encodeURIComponent(trailer.key)}${qs}` };
      case "vimeo":
        return { kind: "embed", src: `https://player.vimeo.com/video/${encodeURIComponent(trailer.key)}${qs}` };
    }
  }
  const url = safeHttpsUrl(trailer.url);
  if (!url) return null;
  const path = new URL(url).pathname;
  if (HLS_EXT.test(path)) return { kind: "video", src: url, hls: true };
  if (VIDEO_EXT.test(path)) return { kind: "video", src: url, hls: false };
  return { kind: "link", href: url };
}

// The link a client hands to a new tab or the device's app handler.
//
// Returns null for anything we cannot build a link for: a button that leads
// nowhere is worse on a remote than an absent one, where the D-pad would land
// on a control that does nothing.
export function trailerUrl(trailer: V1Trailer): string | null {
  if (trailer.key && trailer.site) {
    switch (trailer.site.toLowerCase()) {
      case "youtube":
        return `https://www.youtube.com/watch?v=${encodeURIComponent(trailer.key)}`;
      case "vimeo":
        return `https://vimeo.com/${encodeURIComponent(trailer.key)}`;
    }
  }
  return safeHttpsUrl(trailer.url);
}

// Trailers ordered the way the viewer expects to find them: the official one
// first, then anything explicitly typed "Trailer", then the rest.
export function sortTrailers(trailers: V1Trailer[]): V1Trailer[] {
  const rank = (tr: V1Trailer) => (tr.official ? 0 : 1) + (tr.type === "Trailer" ? 0 : 1);
  return [...trailers].sort((a, b) => rank(a) - rank(b));
}
