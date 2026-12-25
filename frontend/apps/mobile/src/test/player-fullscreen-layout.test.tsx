import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, act, cleanup } from "@testing-library/react";
import React from "react";

// Going fullscreen rotates the window AND moves the safe-area insets. Those are
// two independent native events that reach JS one or more frames apart, so the
// control bar used to be laid out two or three times in a row, each with a
// different padding and a different volume breakpoint - the "icons that settle
// in several steps" the viewer reported. These tests drive the two events
// separately and assert the bar is never PAINTED in an intermediate geometry.

type Store<T> = { get: () => T; set: (v: T) => void; subscribe: (l: () => void) => () => void };

function makeStore<T>(initial: T): Store<T> {
  let value = initial;
  const listeners = new Set<() => void>();
  return {
    get: () => value,
    set: (v: T) => {
      value = v;
      listeners.forEach((l) => l());
    },
    subscribe: (l: () => void) => {
      listeners.add(l);
      return () => { listeners.delete(l); };
    },
  };
}

const PORTRAIT = { width: 412, height: 915, scale: 2.6, fontScale: 1 };
const LANDSCAPE = { width: 915, height: 412, scale: 2.6, fontScale: 1 };
const PORTRAIT_INSETS = { top: 24, bottom: 48, left: 0, right: 0 };
// Landscape on a notched phone: the cutout moves to the left edge, the gesture
// bar to the right, and the status-bar inset collapses.
const LANDSCAPE_INSETS = { top: 0, bottom: 24, left: 48, right: 36 };

const dimsStore = makeStore(PORTRAIT);
const insetsStore = makeStore(PORTRAIT_INSETS);

function flattenStyle(style: unknown): Record<string, unknown> {
  if (!style) return {};
  if (Array.isArray(style)) return style.reduce<Record<string, unknown>>((acc, s) => ({ ...acc, ...flattenStyle(s) }), {});
  return style as Record<string, unknown>;
}

// --- react-native ---------------------------------------------------------------------
vi.mock("react-native", () => {
  const el = (tag: string) =>
    ({ children, style, pointerEvents, testID, onPress, ...rest }: any) =>
      React.createElement(
        tag,
        {
          "data-style": JSON.stringify(flattenStyle(style)),
          "data-pointer-events": pointerEvents,
          "data-testid": testID,
          "aria-label": rest.accessibilityLabel,
          onClick: onPress,
        },
        children,
      );
  return {
    View: el("div"),
    Text: el("span"),
    ScrollView: el("div"),
    Pressable: el("button"),
    ActivityIndicator: () => React.createElement("span", { "data-testid": "spinner" }),
    StatusBar: () => null,
    Modal: ({ children }: any) => React.createElement("div", null, children),
    Platform: { OS: "android", select: (o: Record<string, unknown>) => o.android },
    StyleSheet: {
      create: (o: unknown) => o,
      flatten: flattenStyle,
      absoluteFill: { position: "absolute", top: 0, left: 0, right: 0, bottom: 0 },
      absoluteFillObject: { position: "absolute", top: 0, left: 0, right: 0, bottom: 0 },
    },
    useWindowDimensions: () =>
      React.useSyncExternalStore(dimsStore.subscribe, dimsStore.get, dimsStore.get),
    Dimensions: { get: () => dimsStore.get(), addEventListener: () => ({ remove: () => undefined }) },
    BackHandler: { addEventListener: () => ({ remove: () => undefined }) },
    PanResponder: { create: () => ({ panHandlers: {} }) },
    AppState: { addEventListener: () => ({ remove: () => undefined }) },
  };
});

vi.mock("react-native-safe-area-context", () => ({
  useSafeAreaInsets: () =>
    React.useSyncExternalStore(insetsStore.subscribe, insetsStore.get, insetsStore.get),
}));

vi.mock("react-native-svg", () => ({
  default: ({ children }: any) => React.createElement("svg", null, children),
  Svg: ({ children }: any) => React.createElement("svg", null, children),
  Path: () => null,
  Text: ({ children }: any) => React.createElement("text", null, children),
}));

// --- expo ------------------------------------------------------------------------------
const lockAsyncMock = vi.fn(() => Promise.resolve());
vi.mock("expo-screen-orientation", () => ({
  lockAsync: (...a: unknown[]) => lockAsyncMock(...a),
  unlockAsync: vi.fn(() => Promise.resolve()),
  OrientationLock: { DEFAULT: 0, LANDSCAPE: 1, PORTRAIT_UP: 2 },
}));
vi.mock("expo-navigation-bar", () => ({ setVisibilityAsync: vi.fn(() => Promise.resolve()) }));
// ONE player instance for the whole screen, like the real useVideoPlayer: a
// fresh object per render would hand the track listener a new array identity on
// every pass and loop the screen forever.
const playerListeners = new Map<string, (payload?: { currentTime: number }) => void>();
const fakePlayer = {
  addListener: (name: string, cb: (payload?: { currentTime: number }) => void) => {
    playerListeners.set(name, cb);
    return { remove: () => undefined };
  },
  playing: false,
  duration: 3600,
  currentTime: 0,
  volume: 1,
  muted: false,
  availableAudioTracks: [] as unknown[],
  play: () => undefined,
  pause: () => undefined,
};
// The resume tests hand the screen a progress row and run the player's setup
// once, as the real hook does when it creates the player.
const resumeHarness = {
  progress: null as { positionMs?: string; durationMs?: string; played?: boolean } | null,
  runSetup: false,
};
// The stream URL the play session hands the screen; null = still negotiating.
const sessionHarness = { streamUrl: "http://server/stream.m3u8" as string | null };
vi.mock("expo-video", () => ({
  VideoView: () => null,
  isPictureInPictureSupported: () => false,
}));
// Mirrors the real hook's one contract the tests depend on: no source, no player.
vi.mock("@evey/client/native/useSourcedVideoPlayer", () => ({
  useSourcedVideoPlayer: (source: unknown, setup?: (p: typeof fakePlayer) => void) => {
    if (source === null) return null;
    if (resumeHarness.runSetup) {
      resumeHarness.runSetup = false;
      setup?.(fakePlayer);
    }
    return fakePlayer;
  },
}));
// The title on screen; a next-episode test swaps it under the mounted screen.
const routeHarness: { id: string; room?: string } = { id: "media-1" };
vi.mock("expo-router", () => ({
  useLocalSearchParams: () => ({ id: routeHarness.id, room: routeHarness.room }),
  router: { replace: vi.fn(), back: vi.fn(), canGoBack: () => true },
}));

// --- screen dependencies stubbed to keep this a layout test ------------------------------
vi.mock("../providers/ThemeProvider", () => ({
  useTheme: () => ({
    colors: { accent: "#f00", warning: "#fa0", text: "#fff", textMuted: "#888", bg: "#000", surface: "#111", border: "#333" },
    radii: { lg: 12, md: 8, sm: 4 },
    spacing: { xl: 24, lg: 16, md: 12, sm: 8 },
  }),
}));
vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (k: string, d?: unknown) => (typeof d === "string" ? d : k) }),
}));
vi.mock("@evey/store", async (importOriginal) => ({
  // Pure preference helpers (autoplayNextEpisode, ...) stay real; only the
  // stores are stubbed.
  ...(await importOriginal<typeof import("@evey/store")>()),
  useAuthStore: (selector: (s: any) => unknown) => selector({ profileId: "profile-1", accessToken: "tok" }),
  toast: { info: vi.fn(), error: vi.fn(), success: vi.fn() },
}));
// The screen persists the auto-play choice through the query cache; this
// layout test renders it without a QueryClientProvider.
vi.mock("@tanstack/react-query", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@tanstack/react-query")>()),
  useQueryClient: () => ({ invalidateQueries: vi.fn() }),
}));
vi.mock("@evey/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@evey/api")>()),
  useUserServiceUpdateProfile: () => ({ mutateAsync: vi.fn() }),
  useLibraryServiceGetMediaItem: () => ({ data: { id: "media-1", type: "MEDIA_ITEM_TYPE_MOVIE", title: "Some Movie", durationMs: "3600000" } }),
  useLibraryServiceListMediaItems: () => ({ data: { items: [] } }),
  usePlaybackServiceMarkAsWatched: () => ({ mutate: vi.fn() }),
  usePlaybackServiceGetWatchProgress: () => ({ data: undefined }),
  useUserServiceGetCurrentUser: () => ({ data: { id: "user-1" } }),
  useUserServiceListProfiles: () => ({ data: { profiles: profileHarness.profiles } }),
  createPlayerEventReporter: () => vi.fn(),
}));

// The running profile as the server returns it (usePlayerProfilePrefs reads it).
const profileHarness = { profiles: [] as { id: string; preferences?: Record<string, string> }[] };
// Asks the server for the stream again (the audio renegotiation).
const restartWithTracksMock = vi.fn();
vi.mock("../hooks/usePlaySession", () => ({
  usePlaySession: () => ({
    streamUrl: sessionHarness.streamUrl,
    streamToken: "tok",
    sessionId: "s1",
    streamInfo: { playMethod: "PLAY_METHOD_TRANSCODE", mediaStreams: [] },
    serverUrl: "http://server",
    isLoading: false,
    isError: false,
    shedReason: null,
    stopSession: vi.fn(),
    restartWithTracks: restartWithTracksMock,
    refuseDirectPlay: () => false,
    refuseDolbyVision: () => false,
    progress: resumeHarness.progress,
  }),
}));
vi.mock("../hooks/useAudioCapsBeacon", () => ({ useAudioCapsBeacon: () => undefined }));
vi.mock("../hooks/useProgressReporter", () => ({ useProgressReporter: () => undefined }));
vi.mock("../hooks/usePlaybackSettings", () => ({ usePlaybackSettings: () => ({ data: { skipForwardSeconds: 30, skipBackwardSeconds: 30 } }) }));
vi.mock("../hooks/useChapters", () => ({ useChapters: () => ({ data: [] }) }));
const nextEpHarness = {
  nextEpisode: null as { id: string } | null,
  playlistRef: undefined as { playlistId: string; entryId: string } | undefined,
  args: null as { currentTime: number; duration: number } | null,
  onNavigate: null as ((id: string) => void) | null,
};
vi.mock("../hooks/useNextEpisode", () => ({
  useNextEpisode: (args: { currentTime: number; duration: number; onNavigate: (id: string) => void }) => {
    nextEpHarness.args = args;
    nextEpHarness.onNavigate = args.onNavigate;
    return { visible: false, nextEpisode: nextEpHarness.nextEpisode, ended: false, cancel: vi.fn(), playlistRefFor: () => nextEpHarness.playlistRef };
  },
}));
const gateHarness = { needsPin: false };
vi.mock("../hooks/useParentalGate", () => ({
  useParentalGate: () => ({ needsPinFor: () => gateHarness.needsPin, needsPin: () => gateHarness.needsPin, profileId: "profile-1" }),
}));
vi.mock("../components/ParentalPINModal", () => ({
  ParentalPINModal: ({ visible, onClose, onVerified }: any) =>
    visible
      ? React.createElement("div", { "data-testid": "pin-modal" },
          React.createElement("button", { "aria-label": "verify-pin", onClick: onVerified }),
          React.createElement("button", { "aria-label": "cancel-pin", onClick: onClose }))
      : null,
}));
vi.mock("../hooks/useSleepTimer", () => ({ useSleepTimer: () => ({ state: null, setMinutes: vi.fn(), setEndOfEpisode: vi.fn(), cancel: vi.fn() }) }));
vi.mock("../hooks/usePlayerGestures", () => ({
  usePlayerGestures: () => ({
    panResponder: { panHandlers: {} },
    seekFlash: null,
    volumeIndicator: null,
    brightnessIndicator: null,
    cleanup: () => undefined,
  }),
}));
vi.mock("../hooks/useChromecast", () => ({ CastContext: null, CastButtonNative: null }));
vi.mock("../hooks/useCastSession", () => ({
  useCastSession: () => ({
    castConnected: false, castClient: null, castCurrentTime: 0, castDuration: 0,
    castIsPlaying: false, castVolume: 1, castIsMuted: false, castDeviceName: null, handleCast: vi.fn(),
  }),
}));
const syncJoinRoom = vi.hoisted(() => vi.fn());
vi.mock("../hooks/useSyncPlay", () => ({
  useSyncPlay: () => ({
    state: { connected: false, roomCode: "", isHost: false, members: [], queue: [], trackIndex: 0 },
    createRoom: vi.fn(), joinByCode: vi.fn(), joinRoom: syncJoinRoom, leaveRoom: vi.fn(),
    sendPlay: vi.fn(), sendPause: vi.fn(), sendSeek: vi.fn(), sendNext: vi.fn(), sendPrev: vi.fn(),
  }),
}));


vi.mock("../components/BottomSheet", () => ({ BottomSheet: () => null }));
vi.mock("../components/SleepTimerPicker", () => ({ SleepTimerPicker: () => null }));
vi.mock("../components/ChaptersPicker", () => ({ ChaptersPicker: () => null }));
vi.mock("../components/StreamInfoPanel", () => ({ StreamInfoPanel: () => null }));
vi.mock("../components/SkipIntroOverlay", () => ({ SkipIntroOverlay: () => null }));
vi.mock("../components/SyncPlayBar", () => ({ SyncPlayBar: () => null }));
vi.mock("../components/SyncPlayModal", () => ({ SyncPlayModal: () => null }));
vi.mock("../components/player/PlayerEpisodesPanel", () => ({ PlayerEpisodesPanel: () => null }));
vi.mock("../components/player/CastControllerScreen", () => ({ CastControllerScreen: () => null }));
vi.mock("../components/player/GestureIndicators", () => ({ GestureIndicators: () => null }));
vi.mock("../components/player/NextEpisodeOverlay", () => ({ NextEpisodeOverlay: () => null }));
vi.mock("../components/player/PlayerSeekBar", () => ({ PlayerSeekBar: () => null }));
// The appearance the subtitle plane is drawn with, as last handed to it.
const overlayHarness = { style: null as unknown };
vi.mock("../components/player/SubtitleOverlay", () => ({
  SubtitleOverlay: ({ style }: { style: unknown }) => {
    overlayHarness.style = style;
    return null;
  },
}));
vi.mock("../components/player/PlayerSettingsPanel", () => ({ PlayerSettingsPanel: () => null }));
vi.mock("../features/plugins/PluginSlot", () => ({ PluginSlot: () => null }));
vi.mock("../lib/audioBoost", () => ({ setAudioBoost: vi.fn(), releaseAudioBoost: vi.fn(() => Promise.resolve()), hasAudioBoost: () => true, canBoostSource: () => true }));
vi.mock("../lib/playerBrightness", () => ({
  openingPlayerBrightness: vi.fn(() => Promise.resolve(0.5)),
  setPlayerBrightness: vi.fn(() => Promise.resolve()),
  releasePlayerBrightness: vi.fn(() => Promise.resolve()),
}));
vi.mock("../lib/deviceVolume", () => ({
  hasDeviceVolumeControl: () => false,
  noteObservedDeviceVolume: vi.fn(),
  readDeviceVolumeFraction: vi.fn(() => Promise.resolve(null)),
  readDeviceVolumeSteps: vi.fn(async () => 15),
  setDeviceVolumeFraction: vi.fn(),
}));
vi.mock("../lib/downloads", () => ({
  getDownloadPath: vi.fn(() => Promise.resolve(null)),
  getDownloadedMedia: vi.fn(() => Promise.resolve(null)),
  hasRenderableAudio: () => true,
}));
const refuseAudioCodecMock = vi.fn((_codec: string) => false);
vi.mock("../lib/deviceCodecs", () => ({
  getDeviceAudioCodecs: () => [],
  refuseAudioCodec: (codec: string) => refuseAudioCodecMock(codec),
}));
vi.mock("../lib/subtitleStyle", () => ({
  DEFAULT_SUBTITLE_STYLE: { fontScale: 1 },
  getSubtitleStylePref: vi.fn(() => Promise.resolve(null)),
  saveSubtitleStylePref: vi.fn(),
  getSubtitleFontPref: vi.fn(() => Promise.resolve("")),
  saveSubtitleFontPref: vi.fn(),
}));
vi.mock("../lib/externalSubtitle", () => ({ pickExternalSubtitle: vi.fn() }));

import { router } from "expo-router";
import { getSubtitleStylePref } from "../lib/subtitleStyle";
import PlayerScreen from "../../app/(auth)/player/[id]";

// The bottom bar is the block the viewer watches jump: absolutely pinned to the
// bottom edge, padded from the safe-area insets.
function styledDivs(): { el: Element; style: Record<string, unknown> }[] {
  return Array.from(document.querySelectorAll("[data-style]")).map((el) => ({
    el,
    style: JSON.parse(el.getAttribute("data-style") || "{}") as Record<string, unknown>,
  }));
}

function findBottomBar() {
  return styledDivs().find(
    (d) => d.style.position === "absolute" && d.style.bottom === 0 && d.style.paddingBottom !== undefined,
  );
}

function findControlsOverlay() {
  return styledDivs().find((d) => d.style.backgroundColor === "rgba(0,0,0,0.4)");
}

interface Snapshot {
  painted: boolean;
  padding: string | null;
  volumeBarShown: boolean;
}

// What the eye actually sees: is the control layer painted at all, and with
// which geometry. `opacity: 0` / pointerEvents none counts as not painted.
function snapshot(): Snapshot {
  const overlay = findControlsOverlay();
  const bar = findBottomBar();
  const painted = !!overlay && overlay.style.opacity !== 0 && !!bar;
  return {
    painted,
    padding: bar
      ? `${bar.style.paddingTop ?? "-"}/${bar.style.paddingBottom}/${bar.style.paddingLeft}/${bar.style.paddingRight}`
      : null,
    // The volume slider + percentage only exist above the 600px breakpoint, so
    // they appear mid-rotation and push every icon on their right.
    volumeBarShown: !!document.body.textContent?.includes("%"),
  };
}

describe("player fullscreen layout", () => {
  beforeEach(() => {
    dimsStore.set(PORTRAIT);
    insetsStore.set(PORTRAIT_INSETS);
    vi.useFakeTimers();
  });
  afterEach(() => {
    cleanup();
    vi.runOnlyPendingTimers();
    vi.useRealTimers();
  });

  // Mounting settles a couple of promises (download lookup, subtitle style),
  // so flush them before reading the first snapshot.
  async function mount() {
    await act(async () => { render(React.createElement(PlayerScreen)); });
  }

  it("paints the controls once when the window and the insets land in separate frames", async () => {
    await mount();
    const before = snapshot();
    expect(before.painted).toBe(true);

    // 1. the window rotates (Dimensions "change" reaches JS first)...
    act(() => { dimsStore.set(LANDSCAPE); });
    const afterResize = snapshot();

    // 2. ...then the safe-area insets arrive in their own native event.
    act(() => { insetsStore.set(LANDSCAPE_INSETS); });
    const afterInsets = snapshot();

    // 3. geometry settles.
    act(() => { vi.advanceTimersByTime(1000); });
    const settled = snapshot();

    expect(settled.painted).toBe(true);
    expect(settled).not.toEqual(before); // the rotation did change the layout

    // One step: every painted frame in between is either the portrait layout we
    // came from or the landscape one we end on. A painted third geometry IS the
    // "placement computed twice" being reported.
    for (const mid of [afterResize, afterInsets]) {
      if (mid.painted) expect([before, settled]).toContainEqual(mid);
    }
  });

  it("never paints the controls in an intermediate geometry when the insets land first", async () => {
    await mount();
    const before = snapshot();

    act(() => { insetsStore.set(LANDSCAPE_INSETS); });
    const afterInsets = snapshot();
    act(() => { dimsStore.set(LANDSCAPE); });
    const afterResize = snapshot();
    act(() => { vi.advanceTimersByTime(1000); });
    const settled = snapshot();

    expect(settled.painted).toBe(true);
    expect(settled).not.toEqual(before);
    for (const mid of [afterInsets, afterResize]) {
      if (mid.painted) expect([before, settled]).toContainEqual(mid);
    }
  });

  it("sizes the video stage from the native layout, not from a JS pixel measure", async () => {
    await mount();
    // A stage sized `width: screenW, height: screenH` can only follow the
    // rotation one JS commit AFTER the native views have already rotated, so
    // the whole overlay is drawn at the previous orientation's size in between.
    const pixelSized = styledDivs().filter(
      (d) => d.style.width === PORTRAIT.width && d.style.height === PORTRAIT.height,
    );
    expect(pixelSized).toHaveLength(0);
  });
});

// Where playback begins: the rule of every client (resolveStartPositionMs).
describe("player resume position", () => {
  beforeEach(() => {
    dimsStore.set(PORTRAIT);
    insetsStore.set(PORTRAIT_INSETS);
    fakePlayer.currentTime = 0;
    resumeHarness.runSetup = true;
  });
  afterEach(() => {
    cleanup();
    resumeHarness.progress = null;
    resumeHarness.runSetup = false;
  });

  it("starts over a title stopped in its last seconds", async () => {
    resumeHarness.progress = { positionMs: "3590000", durationMs: "3600000" };
    await act(async () => { render(React.createElement(PlayerScreen)); });
    expect(fakePlayer.currentTime).toBe(0);
  });

  it("resumes a title stopped mid-way", async () => {
    resumeHarness.progress = { positionMs: "600000", durationMs: "3600000" };
    await act(async () => { render(React.createElement(PlayerScreen)); });
    expect(fakePlayer.currentTime).toBe(600);
  });
});

// The room screen resolves a code and hands the room over in the route: the
// player is what opens the room's socket, once.
describe("player joining a room", () => {
  beforeEach(() => {
    dimsStore.set(PORTRAIT);
    insetsStore.set(PORTRAIT_INSETS);
    syncJoinRoom.mockClear();
  });
  afterEach(() => {
    cleanup();
    routeHarness.room = undefined;
  });

  it("joins the room named in the route once, and none without one", async () => {
    routeHarness.room = "room-7";
    let view: ReturnType<typeof render> | undefined;
    await act(async () => { view = render(React.createElement(PlayerScreen)); });
    await act(async () => { view?.rerender(React.createElement(PlayerScreen)); });
    expect(syncJoinRoom).toHaveBeenCalledTimes(1);
    expect(syncJoinRoom).toHaveBeenCalledWith("room-7");
    cleanup();

    routeHarness.room = undefined;
    syncJoinRoom.mockClear();
    await act(async () => { render(React.createElement(PlayerScreen)); });
    expect(syncJoinRoom).not.toHaveBeenCalled();
  });
});

// The end of a film held its last frame: the viewer had to go back by hand.
describe("player at the end of a film", () => {
  beforeEach(() => {
    dimsStore.set(PORTRAIT);
    insetsStore.set(PORTRAIT_INSETS);
  });
  afterEach(() => {
    cleanup();
    vi.mocked(router.back).mockClear();
  });

  it("leaves the player once the film has played to its end", async () => {
    await act(async () => { render(React.createElement(PlayerScreen)); });
    expect(router.back).not.toHaveBeenCalled();
    act(() => { playerListeners.get("playToEnd")?.(); });
    expect(router.back).toHaveBeenCalled();
  });

  // While the stream URL is still negotiated there is no native player, so no
  // listener exists for an empty player's "end" to reach (on Android, expo-video
  // reports a sourceless player as ended at once: beta.80 left every film before
  // its first byte on it).
  it("installs no player listener before the stream URL is known", async () => {
    sessionHarness.streamUrl = null;
    playerListeners.clear();
    try {
      await act(async () => { render(React.createElement(PlayerScreen)); });
      expect(playerListeners.has("playToEnd")).toBe(false);
      expect(playerListeners.size).toBe(0);
      expect(router.back).not.toHaveBeenCalled();
    } finally {
      sessionHarness.streamUrl = "http://server/stream.m3u8";
    }
  });

  it("hands over to the up-next countdown when another episode follows", async () => {
    nextEpHarness.nextEpisode = { id: "ep-2" };
    await act(async () => { render(React.createElement(PlayerScreen)); });
    act(() => { playerListeners.get("timeUpdate")?.({ currentTime: 3599.2 }); });
    act(() => { playerListeners.get("playToEnd")?.(); });
    expect(router.back).not.toHaveBeenCalled();
    // The last tick stopped short: the clock is pinned on the end, which is
    // what starts the countdown.
    expect(nextEpHarness.args?.currentTime).toBe(3600);
    nextEpHarness.nextEpisode = null;
  });
});

// The up-next countdown, "play now" and the episode buttons jump past the media
// page, so a PIN-protected episode must ask for the PIN here.
describe("player episode parental gate", () => {
  beforeEach(() => {
    vi.mocked(router.replace).mockClear();
    gateHarness.needsPin = false;
  });
  afterEach(() => {
    cleanup();
    gateHarness.needsPin = false;
  });

  async function mount() {
    await act(async () => { render(React.createElement(PlayerScreen)); });
  }

  it("navigates straight away when no PIN is needed", async () => {
    await mount();
    act(() => { nextEpHarness.onNavigate?.("ep-2"); });
    expect(router.replace).toHaveBeenCalledWith("/(auth)/player/ep-2");
    expect(document.querySelector("[data-testid=pin-modal]")).toBeNull();
  });

  it("keeps the playlist in the route of the title it moves to", async () => {
    nextEpHarness.playlistRef = { playlistId: "pl-1", entryId: "show" };
    await mount();
    act(() => { nextEpHarness.onNavigate?.("ep-2"); });
    expect(router.replace).toHaveBeenCalledWith("/(auth)/player/ep-2?playlist=pl-1&entry=show");
    nextEpHarness.playlistRef = undefined;
  });

  it("holds the navigation behind the PIN modal until it is verified", async () => {
    gateHarness.needsPin = true;
    await mount();
    act(() => { nextEpHarness.onNavigate?.("ep-2"); });
    expect(router.replace).not.toHaveBeenCalled();
    expect(document.querySelector("[data-testid=pin-modal]")).not.toBeNull();

    act(() => { (document.querySelector("[aria-label=verify-pin]") as HTMLElement).click(); });
    expect(router.replace).toHaveBeenCalledWith("/(auth)/player/ep-2");
    expect(document.querySelector("[data-testid=pin-modal]")).toBeNull();
  });

  it("stays on the episode when the PIN modal is closed", async () => {
    gateHarness.needsPin = true;
    await mount();
    act(() => { nextEpHarness.onNavigate?.("ep-2"); });
    act(() => { (document.querySelector("[aria-label=cancel-pin]") as HTMLElement).click(); });
    expect(router.replace).not.toHaveBeenCalled();
    expect(document.querySelector("[data-testid=pin-modal]")).toBeNull();
  });
});

// The player opened an audio track it cannot decode: the codec leaves the
// declaration and the server is asked again, once per media. The real
// refuseAudioCodec takes a codec out once, so the mock does the same.
describe("player audio decoder failure", () => {
  const DTS_FAILURE =
    "A playback exception has occurred: MediaCodecAudioRenderer error, index=2, format=Format(2, DTS 1509 Kbps, video/x-matroska, audio/vnd.dts, null, -1, en, [-1, -1, -1.0, null], [6, 48000]), format_supported=NO_UNSUPPORTED_TYPE Decoder init failed: [-49999]";
  const EAC3_FAILURE = DTS_FAILURE.replace("DTS 1509 Kbps", "E-AC-3 640 Kbps").replace("audio/vnd.dts", "audio/eac3");

  beforeEach(() => {
    const refused = new Set<string>();
    refuseAudioCodecMock.mockClear().mockImplementation((codec: string) => {
      if (refused.has(codec)) return false;
      refused.add(codec);
      return true;
    });
    restartWithTracksMock.mockClear();
    routeHarness.id = "media-1";
  });
  afterEach(() => {
    cleanup();
    refuseAudioCodecMock.mockReset().mockImplementation(() => false);
    routeHarness.id = "media-1";
  });

  function fail(message: string) {
    act(() => {
      (playerListeners.get("statusChange") as unknown as (ev: unknown) => void)?.({ status: "error", error: { message } });
    });
  }

  async function nextEpisode(rerender: (ui: React.ReactElement) => void) {
    routeHarness.id = "media-2";
    await act(async () => { rerender(React.createElement(PlayerScreen)); });
  }

  // An error no rule reads: the server is asked once more for the title
  // before the error screen, and no more than once.
  it("asks the server once more on an unclassified error, then gives up", async () => {
    await act(async () => { render(React.createElement(PlayerScreen)); });
    fail("decoder died");
    expect(restartWithTracksMock).toHaveBeenCalledTimes(1);
    fail("decoder died");
    fail("decoder died");
    expect(restartWithTracksMock).toHaveBeenCalledTimes(1);
  });

  it("asks the server again once, and not twice for the same media", async () => {
    await act(async () => { render(React.createElement(PlayerScreen)); });
    fail(DTS_FAILURE);
    expect(refuseAudioCodecMock).toHaveBeenCalledWith("dts");
    expect(restartWithTracksMock).toHaveBeenCalledTimes(1);
    fail(EAC3_FAILURE);
    expect(restartWithTracksMock).toHaveBeenCalledTimes(1);
  });

  it("asks again on the next episode when it fails on another codec", async () => {
    let view!: ReturnType<typeof render>;
    await act(async () => { view = render(React.createElement(PlayerScreen)); });
    fail(DTS_FAILURE);
    await nextEpisode(view.rerender);
    fail(EAC3_FAILURE);
    expect(refuseAudioCodecMock).toHaveBeenLastCalledWith("eac3");
    expect(restartWithTracksMock).toHaveBeenCalledTimes(2);
  });

  // The codec stays out; the next episode still gets its one plain
  // renegotiation before the error screen, and no more.
  it("does not take the codec out again on the next episode, and asks the server once more only", async () => {
    let view!: ReturnType<typeof render>;
    await act(async () => { view = render(React.createElement(PlayerScreen)); });
    fail(DTS_FAILURE);
    await nextEpisode(view.rerender);
    fail(DTS_FAILURE);
    expect(restartWithTracksMock).toHaveBeenCalledTimes(2);
    fail(DTS_FAILURE);
    expect(restartWithTracksMock).toHaveBeenCalledTimes(2);
  });
});

// The subtitle appearance is the profile's; this device's last value only
// stands in while the profile holds none, even when the keystore answers late.
describe("player subtitle appearance", () => {
  const PROFILE_STYLE = { fontSize: 150, color: "#ffff00", bgColor: "#000000", bgOpacity: 50, position: "top", shadow: true };
  const LOCAL_STYLE = { fontSize: 80, color: "#ffffff", bgColor: "#000000", bgOpacity: 75, position: "bottom", shadow: false };

  let answerKeystore: (v: unknown) => void = () => undefined;
  beforeEach(() => {
    overlayHarness.style = null;
    vi.mocked(getSubtitleStylePref).mockImplementation(
      () => new Promise((resolve) => { answerKeystore = resolve as (v: unknown) => void; }) as ReturnType<typeof getSubtitleStylePref>,
    );
  });
  afterEach(() => {
    cleanup();
    profileHarness.profiles = [];
    vi.mocked(getSubtitleStylePref).mockReset().mockImplementation(() => Promise.resolve(null));
  });

  it("keeps the profile's appearance when this device's older value arrives after it", async () => {
    profileHarness.profiles = [{ id: "profile-1", preferences: { subtitle_style: JSON.stringify(PROFILE_STYLE) } }];
    await act(async () => { render(React.createElement(PlayerScreen)); });
    expect(overlayHarness.style).toEqual(PROFILE_STYLE);
    await act(async () => { answerKeystore(LOCAL_STYLE); });
    expect(overlayHarness.style).toEqual(PROFILE_STYLE);
  });

  it("uses this device's value when the profile holds none", async () => {
    await act(async () => { render(React.createElement(PlayerScreen)); });
    await act(async () => { answerKeystore(LOCAL_STYLE); });
    expect(overlayHarness.style).toEqual(LOCAL_STYLE);
  });
});
