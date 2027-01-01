import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, act } from "@testing-library/react";
import React from "react";

// The guest player: no guest session sends the viewer back to the login;
// with one, the media plays on the server's transcode with the guest token,
// the room is joined once with that token, the host's play, pause and seek
// land on the native player, OK toggles the picture and tells the room only
// while connected, and Back leaves the room and forgets the session.
const remote = vi.hoisted(() => ({ handler: null as ((e: { eventType: string }) => void) | null }));
const back = vi.hoisted(() => ({ handler: null as (() => boolean) | null }));
vi.mock("react-native", () => ({
  View: ({ children }: any) => React.createElement("div", null, children),
  Text: ({ children }: any) => React.createElement("span", null, children),
  ActivityIndicator: () => React.createElement("div", { "data-testid": "spinner" }),
  StyleSheet: { create: (s: any) => s, absoluteFillObject: {} },
  useWindowDimensions: () => ({ width: 1920, height: 1080 }),
  useTVEventHandler: (h: (e: { eventType: string }) => void) => { remote.handler = h; },
  BackHandler: { addEventListener: (_e: string, h: () => boolean) => { back.handler = h; return { remove: () => { back.handler = null; } }; } },
}));
const router = vi.hoisted(() => ({ replace: vi.fn() }));
vi.mock("expo-router", () => ({ router, useLocalSearchParams: () => ({ id: "m1" }) }));
const player = vi.hoisted(() => ({
  playing: false, currentTime: 0, duration: 100, timeUpdateEventInterval: 0, bufferOptions: {},
  play: vi.fn(), pause: vi.fn(),
  addListener: vi.fn(() => ({ remove: vi.fn() })),
  source: null as unknown,
}));
vi.mock("expo-video", () => ({ VideoView: () => React.createElement("div", { "data-testid": "video" }) }));
// The real hook's one contract this screen depends on: no source, no player.
vi.mock("@evey/client/native/useSourcedVideoPlayer", () => ({
  useSourcedVideoPlayer: (source: unknown, setup?: (p: typeof player) => void) => {
    if (source === null) return null;
    if (player.source === null) setup?.(player);
    player.source = source;
    return player;
  },
}));
vi.mock("@evey/client/native/playerBufferOptions", () => ({ playerBufferOptions: () => null }));
vi.mock("@evey/media-caps", () => ({ getDeviceProfile: () => ({}) }));
vi.mock("@evey/theme", () => ({ FONT_SIZE: { base: 16, lg: 18 } }));
vi.mock("react-i18next", () => ({ useTranslation: () => ({ t: (k: string, fallback?: string) => fallback ?? k }) }));
vi.mock("@evey/api", () => ({ formatTime: (s: number) => `${s}s` }));
vi.mock("../../src/providers/ThemeProvider", () => ({ useTheme: () => ({ colors: { accent: "#f00", overlay: "#000", success: "#0f0" } }) }));
vi.mock("../../src/hooks/useServerUrl", () => ({ useServerUrl: () => "https://s" }));
vi.mock("../../src/hooks/usePlaySession", () => ({
  buildStreamUrl: (server: string, id: string, info: { playMethod: string }, token: string) => `${server}/stream/${id}?m=${info.playMethod}&t=${token}`,
}));
const sync = vi.hoisted(() => ({
  opts: null as any,
  state: { roomId: null as string | null, connected: false },
  connect: vi.fn(), leaveRoom: vi.fn(async () => {}), sendPlay: vi.fn(), sendPause: vi.fn(),
}));
vi.mock("../../src/hooks/useSyncplay", () => ({
  useSyncplay: (o: any) => {
    sync.opts = o;
    return { state: sync.state, connect: sync.connect, leaveRoom: sync.leaveRoom, sendPlay: sync.sendPlay, sendPause: sync.sendPause };
  },
}));
const guest = vi.hoisted(() => ({ session: null as { token: string; roomId: string; mediaId: string } | null, cleared: 0 }));
vi.mock("../../src/lib/guestSession", () => ({
  readGuestSession: () => guest.session,
  clearGuestSession: () => { guest.cleared++; },
}));

import GuestWatch from "./[id]";

beforeEach(() => {
  vi.clearAllMocks();
  guest.session = { token: "gt", roomId: "r1", mediaId: "m1" };
  guest.cleared = 0;
  player.playing = false;
  player.currentTime = 0;
  player.source = null;
  sync.state = { roomId: null, connected: false };
  remote.handler = null;
  back.handler = null;
});

describe("tv guest player", () => {
  it("sends a viewer with no guest session back to the login and plays nothing", () => {
    guest.session = null;
    render(<GuestWatch />);
    expect(router.replace).toHaveBeenCalledWith("/login");
    expect(screen.queryByTestId("video")).toBeNull();
    expect(sync.connect).not.toHaveBeenCalled();
  });

  it("plays the server's transcode with the guest token and joins the room once with it", () => {
    const { rerender } = render(<GuestWatch />);
    expect(player.source).toEqual({
      uri: "https://s/stream/m1?m=PLAY_METHOD_TRANSCODE&t=gt",
      contentType: "hls",
      headers: { Authorization: "Bearer gt" },
    });
    expect(player.play).toHaveBeenCalledOnce();
    expect(sync.opts.guestToken).toBe("gt");
    rerender(<GuestWatch />);
    expect(sync.connect).toHaveBeenCalledOnce();
    expect(sync.connect).toHaveBeenCalledWith("r1");
  });

  it("says so when the stream fails, instead of a black screen", () => {
    render(<GuestWatch />);
    const calls = player.addListener.mock.calls as unknown as [string, (ev: { status: string }) => void][];
    const onStatus = calls.find(([name]) => name === "statusChange")![1];
    act(() => onStatus({ status: "error" }));
    expect(screen.getByText("player.playbackFailed")).toBeTruthy();
    act(() => onStatus({ status: "readyToPlay" }));
    expect(screen.queryByText("player.playbackFailed")).toBeNull();
  });

  it("follows the host: play, pause and seek land on the player", () => {
    render(<GuestWatch />);
    player.play.mockClear();
    sync.opts.onPlay(42_000, true);
    expect(player.currentTime).toBe(42);
    expect(player.play).toHaveBeenCalledOnce();
    // A sub-second drift applies the transition alone.
    sync.opts.onPause(99_000, false);
    expect(player.currentTime).toBe(42);
    expect(player.pause).toHaveBeenCalledOnce();
    sync.opts.onSeek(7_000);
    expect(player.currentTime).toBe(7);
    expect(sync.opts.getLocalPositionMs()).toBe(7_000);
  });

  it("survives a room message landing on a released player", () => {
    render(<GuestWatch />);
    player.pause.mockImplementationOnce(() => { throw new Error("shared object already released"); });
    expect(() => sync.opts.onPause(1_000, false)).not.toThrow();
  });

  it("toggles on OK, and tells the room only while connected", () => {
    const { rerender } = render(<GuestWatch />);
    player.play.mockClear();
    act(() => remote.handler?.({ eventType: "select" }));
    expect(player.play).toHaveBeenCalledOnce();
    expect(sync.sendPlay).not.toHaveBeenCalled();

    sync.state = { roomId: "r1", connected: true };
    player.playing = true;
    player.currentTime = 12;
    rerender(<GuestWatch />);
    act(() => remote.handler?.({ eventType: "playPause" }));
    expect(player.pause).toHaveBeenCalledOnce();
    expect(sync.sendPause).toHaveBeenCalledWith(12_000);
  });

  it("leaves the room, forgets the session and returns to the login on Back", () => {
    render(<GuestWatch />);
    let consumed: boolean | undefined;
    act(() => { consumed = back.handler?.(); });
    expect(consumed).toBe(true);
    expect(sync.leaveRoom).toHaveBeenCalledOnce();
    expect(guest.cleared).toBe(1);
    expect(router.replace).toHaveBeenCalledWith("/login");
  });
});
