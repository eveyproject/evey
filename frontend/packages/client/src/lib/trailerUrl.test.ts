import { describe, it, expect } from "vitest";
import type { V1Trailer } from "@evey/api";
import { trailerUrl, sortTrailers, trailerTarget, safeHttpsUrl } from "./trailerUrl";

describe("trailerUrl", () => {
  it("builds the watch links the other clients build", () => {
    expect(trailerUrl({ site: "YouTube", key: "abc123" })).toBe("https://www.youtube.com/watch?v=abc123");
    expect(trailerUrl({ site: "Vimeo", key: "987" })).toBe("https://vimeo.com/987");
  });

  it("is case-insensitive about the site, which the metadata provider is not", () => {
    expect(trailerUrl({ site: "youtube", key: "x" })).toBe("https://www.youtube.com/watch?v=x");
    expect(trailerUrl({ site: "YOUTUBE", key: "x" })).toBe("https://www.youtube.com/watch?v=x");
  });

  // A button that leads nowhere is worse on a remote than an absent one: the
  // D-pad lands on it, the viewer presses OK, and nothing happens.
  it("returns null for anything it cannot build a link for", () => {
    expect(trailerUrl({ site: "Dailymotion", key: "x" })).toBeNull();
    expect(trailerUrl({ site: "YouTube" })).toBeNull();
    expect(trailerUrl({ key: "abc" })).toBeNull();
    expect(trailerUrl({})).toBeNull();
  });

  it("falls back to the trailer's direct link when no known site describes it", () => {
    expect(trailerUrl({ site: "AlloCine", key: "x", url: "https://videos.example.org/t.mp4" })).toBe("https://videos.example.org/t.mp4");
    expect(trailerUrl({ url: "https://example.org/trailer/42" })).toBe("https://example.org/trailer/42");
  });

  it("never hands out a link that is not https", () => {
    expect(trailerUrl({ url: "javascript:alert(1)" })).toBeNull();
    expect(trailerUrl({ url: "http://example.org/t.mp4" })).toBeNull();
    expect(trailerUrl({ url: "data:text/html,x" })).toBeNull();
    expect(safeHttpsUrl("https://user:pw@example.org/t.mp4")).toBeNull();
    expect(safeHttpsUrl("not a url")).toBeNull();
  });
});

describe("trailerTarget", () => {
  it("embeds the known sites with the caller's parameters", () => {
    expect(trailerTarget({ site: "YouTube", key: "abc" }, new URLSearchParams({ autoplay: "1" }))).toEqual({
      kind: "embed",
      src: "https://www.youtube.com/embed/abc?autoplay=1",
    });
    expect(trailerTarget({ site: "Vimeo", key: "987" })).toEqual({ kind: "embed", src: "https://player.vimeo.com/video/987" });
  });

  it("plays a video file or an HLS stream in our own player", () => {
    expect(trailerTarget({ url: "https://cdn.example.org/t/42.mp4?sig=1" })).toEqual({ kind: "video", src: "https://cdn.example.org/t/42.mp4?sig=1", hls: false });
    expect(trailerTarget({ url: "https://cdn.example.org/t/42/master.m3u8" })).toEqual({ kind: "video", src: "https://cdn.example.org/t/42/master.m3u8", hls: true });
  });

  it("opens any other page in a new tab", () => {
    expect(trailerTarget({ site: "AlloCine", key: "x", url: "https://www.example.org/video/42" })).toEqual({ kind: "link", href: "https://www.example.org/video/42" });
  });

  it("has nothing for an unknown site without a safe link", () => {
    expect(trailerTarget({ site: "Dailymotion", key: "x" })).toBeNull();
    expect(trailerTarget({ url: "javascript:alert(1)" })).toBeNull();
  });
});

describe("sortTrailers", () => {
  it("puts the official trailer first, then anything typed Trailer, then the rest", () => {
    const teaser: V1Trailer = { site: "YouTube", key: "teaser", type: "Teaser" };
    const unofficial: V1Trailer = { site: "YouTube", key: "unofficial", type: "Trailer" };
    const official: V1Trailer = { site: "YouTube", key: "official", type: "Trailer", official: true };

    expect(sortTrailers([teaser, unofficial, official]).map((t) => t.key)).toEqual([
      "official",
      "unofficial",
      "teaser",
    ]);
  });

  it("does not mutate the caller's array", () => {
    const list: V1Trailer[] = [
      { site: "YouTube", key: "a", type: "Teaser" },
      { site: "YouTube", key: "b", official: true, type: "Trailer" },
    ];
    sortTrailers(list);
    expect(list.map((t) => t.key)).toEqual(["a", "b"]);
  });
});
