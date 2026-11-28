import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import React from "react";

const eveyFetchRawMock = vi.fn();

// The component reads BYTES: the same route answers WebVTT for a text track
// and a binary blob for a bitmap track, and decoding the latter as UTF-8
// would corrupt it before the two can be told apart.
function vttResponse(vtt: string) {
  const bytes = new TextEncoder().encode(vtt);
  // A Response shape: the hook now reads ok/status (a 202 means "preparing").
  return { ok: true, status: 200, arrayBuffer: () => Promise.resolve(bytes.buffer) };
}

vi.mock("@evey/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@evey/api")>()),
  eveyFetchRaw: (...args: unknown[]) => eveyFetchRawMock(...args),
}));

vi.mock("react-native", () => ({
  View: ({ children, style, ...rest }: Record<string, unknown>) =>
    React.createElement("div", { ...rest, "data-style": JSON.stringify(style) }, children as React.ReactNode),
  Text: ({ children, style, ...rest }: Record<string, unknown>) =>
    React.createElement("span", { ...rest, "data-testid": "subtitle-text", "data-style": JSON.stringify(style) }, children as React.ReactNode),
  Image: ({ source, style, ...rest }: Record<string, unknown>) =>
    React.createElement("img", {
      ...rest,
      "data-testid": "subtitle-image",
      src: (source as { uri?: string })?.uri,
      "data-style": JSON.stringify(style),
    }),
  StyleSheet: { create: (s: Record<string, unknown>) => s, absoluteFill: { position: "absolute" } },
  useWindowDimensions: () => ({ width: 1920, height: 1080 }),
}));

import { SubtitleOverlay } from "./SubtitleOverlay";

const VTT = `WEBVTT

00:00:01.000 --> 00:00:03.000
Hello there

00:00:05.000 --> 00:00:07.000
Second line
`;

beforeEach(() => {
  eveyFetchRawMock.mockReset();
});

describe("SubtitleOverlay (TV)", () => {
  it("renders nothing and fetches nothing when no track is chosen", () => {
    const { container } = render(<SubtitleOverlay mediaId="m1" subtitleIndex={null} currentTimeSec={2} />);
    expect(container.innerHTML).toBe("");
    expect(eveyFetchRawMock).not.toHaveBeenCalled();
  });

  // The TV drew NO subtitle: a text track went to the server as
  // `?subtitleTrack=`, which answered a sidecar that nobody went to fetch.
  it("draws the active text cue, on the ordinal RELATIVE to subtitles", async () => {
    eveyFetchRawMock.mockResolvedValue(vttResponse(VTT));
    const { findByTestId } = render(<SubtitleOverlay mediaId="m2" subtitleIndex={1} currentTimeSec={2} />);
    expect((await findByTestId("subtitle-text")).textContent).toBe("Hello there");
    expect(eveyFetchRawMock).toHaveBeenCalledWith({ url: "/api/v1/media/m2/subtitle/1", method: "GET" });
  });

  it("renders nothing between two cues", async () => {
    eveyFetchRawMock.mockResolvedValue(vttResponse(VTT));
    const { container, rerender } = render(<SubtitleOverlay mediaId="m3" subtitleIndex={0} currentTimeSec={2} />);
    await waitFor(() => expect(container.querySelector("[data-testid='subtitle-text']")).not.toBeNull());
    rerender(<SubtitleOverlay mediaId="m3" subtitleIndex={0} currentTimeSec={4} />);
    expect(container.querySelector("[data-testid='subtitle-text']")).toBeNull();
  });

  it("caches per (media, track) - a remount does not refetch", async () => {
    eveyFetchRawMock.mockResolvedValue(vttResponse(VTT));
    const { findByTestId, unmount } = render(<SubtitleOverlay mediaId="m-cache" subtitleIndex={0} currentTimeSec={2} />);
    await findByTestId("subtitle-text");
    unmount();

    eveyFetchRawMock.mockClear();
    const { findByTestId: again } = render(<SubtitleOverlay mediaId="m-cache" subtitleIndex={0} currentTimeSec={2} />);
    await again("subtitle-text");
    expect(eveyFetchRawMock).not.toHaveBeenCalled();
  });
});

// A bitmap track arrives through the SAME route, as a binary blob. Scaling is
// done on the SUBTITLE PLANE, which is not the video resolution: every 2160p
// disc measured carries a 1920x1080 plane, so going through the media
// dimensions would shift every cue by a factor of two.
describe("SubtitleOverlay (TV), bitmap track", () => {
  const MAGIC = "EVEYPGS1";

  function pgsResponse() {
    const png = new Uint8Array([137, 80, 78, 71]);
    const header = {
      screenW: 1920,
      screenH: 1080,
      cues: [{ s: 0, e: 5000, x: 192, y: 972, w: 960, h: 54, o: 0, l: png.length }],
    };
    const hj = new TextEncoder().encode(JSON.stringify(header));
    const out = new Uint8Array(MAGIC.length + 4 + hj.length + png.length);
    for (let i = 0; i < MAGIC.length; i++) out[i] = MAGIC.charCodeAt(i);
    new DataView(out.buffer).setUint32(MAGIC.length, hj.length, false);
    out.set(hj, MAGIC.length + 4);
    out.set(png, MAGIC.length + 4 + hj.length);
    return { ok: true, status: 200, arrayBuffer: () => Promise.resolve(out.buffer) };
  }

  it("draws the image cue in place, without server burn-in", async () => {
    eveyFetchRawMock.mockResolvedValue(pgsResponse());
    render(<SubtitleOverlay mediaId="m9" subtitleIndex={0} currentTimeSec={1} />);
    const img = await screen.findByTestId("subtitle-image");
    expect(img.getAttribute("src")).toMatch(/^data:image\/png;base64,/);
    // 1920x1080 window (mock) = 1920x1080 plane, so 1:1 scale
    const style = JSON.parse(img.getAttribute("data-style") ?? "{}");
    expect(style.left).toBeCloseTo(192, 5);
    expect(style.top).toBeCloseTo(972, 5);
    expect(style.width).toBeCloseTo(960, 5);
    expect(style.height).toBeCloseTo(54, 5);
  });

  it("draws nothing outside the cue's time window", async () => {
    eveyFetchRawMock.mockResolvedValue(pgsResponse());
    const { container } = render(<SubtitleOverlay mediaId="m10" subtitleIndex={0} currentTimeSec={1} />);
    await waitFor(() => expect(container.querySelector("[data-testid='subtitle-image']")).not.toBeNull());
    // the cue covers 0-5000ms
    const { container: later } = render(<SubtitleOverlay mediaId="m10" subtitleIndex={0} currentTimeSec={9} />);
    expect(later.querySelector("[data-testid='subtitle-image']")).toBeNull();
  });
});
