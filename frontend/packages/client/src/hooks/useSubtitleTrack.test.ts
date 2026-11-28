// A film on a LG television, 2026-10-05: the player fetched /subtitle,
// a read of the whole film paced behind its own playback, three times over;
// the packager served the same tracks segment by segment in 0.3 s each and
// was never asked. These tests pin that a player passing its position reads
// the segments around it and never /subtitle when a rendition exists.
import { describe, it, expect, vi, beforeEach } from "vitest";
import { renderHook, waitFor } from "@testing-library/react";

const requested: string[] = [];
let routes: Record<string, string> = {};
// URLs the server refuses for good (410), as a segment of a playlist cut on
// another grid than the plan's.
let gone = new Set<string>();

vi.mock("@evey/api", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@evey/api")>();
  return {
    ...actual,
    eveyFetchRaw: vi.fn(async ({ url }: { url: string }) => {
      requested.push(url);
      // As the real fetcher does with a refusal: it throws, the status on the error.
      if (gone.has(url)) throw Object.assign(new Error("gone"), { httpStatus: 410 });
      const body = routes[url];
      if (body === undefined) return new Response("not found", { status: 404 });
      return new Response(body, { status: 200 });
    }),
  };
});

import { useSubtitleTrack } from "./useSubtitleTrack";

function master(tracks: number[]): string {
  return [
    "#EXTM3U",
    ...tracks.map((t) => `#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID="subs",NAME="t${t}",X-EVEY-TRACK="${t}",URI="od_sub${t + 1}.m3u8?v=1"`),
    "#EXT-X-STREAM-INF:BANDWIDTH=1",
    "od_playlist.m3u8?v=1",
  ].join("\n");
}

// Ten 6 s segments; segment i carries one cue in its middle.
function rendition(base: string, track: number, label: string) {
  const lines = ["#EXTM3U", "#EXT-X-TARGETDURATION:6"];
  for (let i = 0; i < 10; i++) {
    const uri = `od_sub${track + 1}_${i}.vtt?v=1`;
    lines.push("#EXTINF:6,", uri);
    const s = i * 6 + 2;
    routes[base + uri] = `WEBVTT\n\n00:00:${String(s).padStart(2, "0")}.000 --> 00:00:${String(s + 2).padStart(2, "0")}.000\n${label} ${i}\n`;
  }
  routes[`${base}od_sub${track + 1}.m3u8?v=1`] = lines.join("\n");
}

beforeEach(() => {
  requested.length = 0;
  routes = {};
  gone = new Set();
});

// A rendition of `count` segments of `segSec` seconds under the stamp `v`, one
// cue per 6 s of film whatever the grid ("cue <n>" opens at 6n + 2 s).
function gridRendition(base: string, v: string, segSec: number, count: number): string[] {
  const ts = (x: number) => `00:${String(Math.floor(x / 60)).padStart(2, "0")}:${String(x % 60).padStart(2, "0")}.000`;
  const lines = ["#EXTM3U"];
  const uris: string[] = [];
  for (let i = 0; i < count; i++) {
    const uri = `od_sub1_${i}.vtt?v=${v}`;
    uris.push(base + uri);
    lines.push(`#EXTINF:${segSec},`, uri);
    let body = "WEBVTT\n";
    for (let n = 0; n * 6 + 2 < (i + 1) * segSec; n++) {
      const s = n * 6 + 2;
      if (s >= i * segSec) body += `\n${ts(s)} --> ${ts(s + 1)}\ncue ${n}\n`;
    }
    routes[base + uri] = body;
  }
  routes[`${base}od_sub1.m3u8?v=${v}`] = lines.join("\n");
  routes[`${base}od_master.m3u8`] = [
    "#EXTM3U",
    `#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID="subs",NAME="t0",X-EVEY-TRACK="0",URI="od_sub1.m3u8?v=${v}"`,
    "#EXT-X-STREAM-INF:BANDWIDTH=1",
    `od_playlist.m3u8?v=${v}`,
  ].join("\n");
  return uris;
}

describe("useSubtitleTrack after the file's grid changed", () => {
  it("reads the rendition again on a 410 and draws the cues, during playback", async () => {
    const base = "/api/v1/media/grid1/hls/";
    const old = gridRendition(base, "a", 6, 100);
    const { result, rerender } = renderHook(({ pos }) => useSubtitleTrack("grid1", 0, pos), { initialProps: { pos: 0 } });
    await waitFor(() => expect(result.current.cues.some((c) => c.text === "cue 0")).toBe(true));

    // The server now cuts the file in 2 s segments: every URL of the playlist
    // in hand is refused, the master names another playlist.
    for (const u of old) gone.add(u);
    gridRendition(base, "b", 2, 300);
    requested.length = 0;

    rerender({ pos: 300 });
    await waitFor(() => expect(result.current.cues.some((c) => c.text === "cue 50")).toBe(true));
    expect(result.current.cues.some((c) => c.text === "cue 0")).toBe(true); // what was drawn stays
    expect(requested.filter((u) => u.endsWith("od_master.m3u8"))).toHaveLength(1);
    expect(requested.filter((u) => u.endsWith("od_sub1.m3u8?v=b"))).toHaveLength(1);
    expect(requested.filter((u) => gone.has(u))).toHaveLength(1); // one refusal was enough
    expect(requested.some((u) => u.includes("/subtitle/"))).toBe(false);
  });

  it("recovers on the next playback of the same film, the app never restarted", async () => {
    const base = "/api/v1/media/grid2/hls/";
    const old = gridRendition(base, "a", 6, 100);
    const first = renderHook(() => useSubtitleTrack("grid2", 0, 0));
    await waitFor(() => expect(first.result.current.cues.length).toBeGreaterThan(0));
    first.unmount();

    for (const u of old) gone.add(u);
    gridRendition(base, "b", 2, 300);
    requested.length = 0;

    const second = renderHook(() => useSubtitleTrack("grid2", 0, 120));
    await waitFor(() => expect(second.result.current.cues.some((c) => c.text === "cue 20")).toBe(true));
    expect(requested.filter((u) => u.endsWith("od_sub1.m3u8?v=b"))).toHaveLength(1);
  });

  it("does not ask again when the fresh playlist names the same refused segments", async () => {
    const base = "/api/v1/media/grid3/hls/";
    const uris = gridRendition(base, "a", 6, 100);
    for (const u of uris) gone.add(u);
    const { rerender } = renderHook(({ pos }) => useSubtitleTrack("grid3", 0, pos), { initialProps: { pos: 0 } });
    await waitFor(() => expect(requested.filter((u) => u.endsWith("od_master.m3u8"))).toHaveLength(2));
    for (const pos of [10, 20, 30, 40]) {
      rerender({ pos });
      await waitFor(() => expect(requested.some((u) => u.includes(`od_sub1_${Math.floor((pos + 70) / 6)}.vtt`))).toBe(true));
    }
    expect(requested.filter((u) => u.endsWith("od_master.m3u8"))).toHaveLength(2);
  });
});

describe("useSubtitleTrack", () => {
  it("reads the segments around the playhead and never the whole-film route", async () => {
    const base = "/api/v1/media/m1/hls/";
    routes[`${base}od_master.m3u8`] = master([0, 1]);
    rendition(base, 1, "fr");

    const { result } = renderHook(() => useSubtitleTrack("m1", 1, 0));
    await waitFor(() => expect(result.current.cues.length).toBeGreaterThan(0));

    expect(result.current.cues[0].text).toBe("fr 0");
    expect(requested.some((u) => u.includes("/subtitle/"))).toBe(false);
    // Window: 0..70 s covers the whole 60 s rendition here, nothing past it.
    await waitFor(() => expect(result.current.cues).toHaveLength(10));
  });

  it("moves the window with the playhead after a seek", async () => {
    const base = "/api/v1/media/m2/hls/";
    routes[`${base}od_master.m3u8`] = master([0]);
    // A long rendition: 100 segments, so the first window cannot reach the end.
    const lines = ["#EXTM3U"];
    for (let i = 0; i < 100; i++) {
      const uri = `od_sub1_${i}.vtt?v=1`;
      lines.push("#EXTINF:6,", uri);
      const s = i * 6 + 2;
      const ts = (x: number) => `00:${String(Math.floor(x / 60)).padStart(2, "0")}:${String(x % 60).padStart(2, "0")}.000`;
      routes[base + uri] = `WEBVTT\n\n${ts(s)} --> ${ts(s + 2)}\nseg ${i}\n`;
    }
    routes[`${base}od_sub1.m3u8?v=1`] = lines.join("\n");

    const { result, rerender } = renderHook(({ pos }) => useSubtitleTrack("m2", 0, pos), { initialProps: { pos: 0 } });
    await waitFor(() => expect(result.current.cues.length).toBeGreaterThan(0));
    expect(requested).not.toContain(`${base}od_sub1_90.vtt?v=1`);

    rerender({ pos: 540 });
    await waitFor(() => expect(result.current.cues.some((c) => c.text === "seg 90")).toBe(true));
    expect(requested.some((u) => u.includes("/subtitle/"))).toBe(false);
  });

  it("falls back to /subtitle for a track the master does not carry", async () => {
    routes["/api/v1/media/m3/hls/od_master.m3u8"] = master([0]);
    routes["/api/v1/media/m3/subtitle/1"] = "WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nwhole\n";

    const { result } = renderHook(() => useSubtitleTrack("m3", 1, 0));
    await waitFor(() => expect(result.current.cues.map((c) => c.text)).toEqual(["whole"]));
  });

  it("falls back to /subtitle when the packager answers no master at all", async () => {
    routes["/api/v1/media/m4/subtitle/0"] = "WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nwhole\n";

    const { result } = renderHook(() => useSubtitleTrack("m4", 0, 0));
    await waitFor(() => expect(result.current.cues.map((c) => c.text)).toEqual(["whole"]));
  });

  it("keeps the whole-film route for a caller that passes no position", async () => {
    routes["/api/v1/media/m5/hls/od_master.m3u8"] = master([0]);
    routes["/api/v1/media/m5/subtitle/0"] = "WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nwhole\n";

    const { result } = renderHook(() => useSubtitleTrack("m5", 0));
    await waitFor(() => expect(result.current.cues.map((c) => c.text)).toEqual(["whole"]));
    expect(requested.some((u) => u.includes("od_master"))).toBe(false);
  });

  it("does not pour the previous track's cues into the new one", async () => {
    const base = "/api/v1/media/m6/hls/";
    routes[`${base}od_master.m3u8`] = master([0, 1]);
    rendition(base, 0, "eng");
    rendition(base, 1, "fr");

    const { result, rerender } = renderHook(({ track }) => useSubtitleTrack("m6", track, 0), { initialProps: { track: 0 } });
    await waitFor(() => expect(result.current.cues.length).toBeGreaterThan(0));

    rerender({ track: 1 });
    await waitFor(() => expect(result.current.cues).toHaveLength(10));
    expect(result.current.cues.every((c) => c.text.startsWith("fr "))).toBe(true);
  });
});

// The server answers 202 + Retry-After while it produces a track that has no
// block index (a read of the whole film). The hook says "preparing", polls at
// the delay it was given, and delivers the cues when the 200 lands - instead
// of showing nothing for minutes, or forever behind a proxy that times out.
describe("useSubtitleTrack preparing (202)", () => {
  it("reports preparing while the server works, then the cues", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      let polls = 0;
      const mod = await import("@evey/api");
      const fetchRaw = mod.eveyFetchRaw as unknown as ReturnType<typeof vi.fn>;
      const routed = fetchRaw.getMockImplementation();
      fetchRaw.mockImplementation(async ({ url }: { url: string }) => {
        requested.push(url);
        if (url === "/api/v1/media/m7/subtitle/0") {
          polls++;
          if (polls < 3) {
            return new Response(JSON.stringify({ state: "preparing", retryAfterSec: 2 }), {
              status: 202,
              headers: { "Retry-After": "2" },
            });
          }
          return new Response("WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nready\n", { status: 200 });
        }
        return new Response("not found", { status: 404 });
      });

      const { result } = renderHook(() => useSubtitleTrack("m7", 0));
      await waitFor(() => expect(result.current.preparing).toBe(true));
      expect(result.current.cues).toEqual([]);

      await vi.advanceTimersByTimeAsync(2100);
      await vi.advanceTimersByTimeAsync(2100);
      await waitFor(() => expect(result.current.cues.map((c) => c.text)).toEqual(["ready"]));
      expect(result.current.preparing).toBe(false);
      expect(polls).toBe(3);
      fetchRaw.mockImplementation(routed);
    } finally {
      vi.useRealTimers();
    }
  });

  it("keeps at most a few tracks per kind, the least recently used dropped", async () => {
    const { SUBTITLE_TRACK_CACHE_CAP, subtitleTrackCacheSizes } = await import("./useSubtitleTrack");
    for (let i = 0; i < SUBTITLE_TRACK_CACHE_CAP + 2; i++) {
      routes[`/api/v1/media/cap${i}/subtitle/0`] = `WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nt${i}\n`;
      const { result, unmount } = renderHook(() => useSubtitleTrack(`cap${i}`, 0));
      await waitFor(() => expect(result.current.cues.map((c) => c.text)).toEqual([`t${i}`]));
      unmount();
    }
    expect(subtitleTrackCacheSizes().text).toBeLessThanOrEqual(SUBTITLE_TRACK_CACHE_CAP);
  });
});
