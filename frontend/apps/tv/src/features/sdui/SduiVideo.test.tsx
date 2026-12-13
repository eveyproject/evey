import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, render, screen } from "@testing-library/react";
import React from "react";

// Where the surface sits in the window, and whether its screen is in front:
// the test moves both.
const { place, focus, players, swaps } = vi.hoisted(() => ({
  // Times a video view that was showing one player was handed another.
  swaps: { count: 0 },
  place: { y: 100, height: 300 },
  focus: { on: true },
  players: [] as { source: any; loop: boolean; muted: boolean; play: ReturnType<typeof vi.fn>; release: ReturnType<typeof vi.fn> }[],
}));

vi.mock("react-native", () => ({
  View: React.forwardRef(({ children, testID, onLayout }: any, ref: any) => {
    React.useImperativeHandle(ref, () => ({ measureInWindow: (cb: (x: number, y: number, w: number, h: number) => void) => cb(0, place.y, 1920, place.height) }));
    React.useEffect(() => onLayout?.(), [onLayout]);
    return React.createElement("div", { "data-testid": testID }, children);
  }),
  Dimensions: { get: () => ({ width: 1920, height: 1080 }) },
  StyleSheet: { create: (s: any) => s, absoluteFill: {} },
}));
vi.mock("expo-image", () => ({
  Image: ({ testID, source, accessibilityLabel, cachePolicy }: any) =>
    React.createElement("img", { "data-testid": testID, src: source?.uri, "data-auth": source?.headers?.Authorization, "data-cache": cachePolicy, alt: accessibilityLabel ?? "" }),
}));
vi.mock("expo-video", () => ({
  createVideoPlayer: (source: any) => {
    const player = { source, loop: false, muted: false, play: vi.fn(), release: vi.fn() };
    players.push(player);
    return player;
  },
  VideoView: ({ testID, nativeControls, focusable, allowsPictureInPicture, contentFit, player }: any) => {
    const first = React.useRef(player);
    if (first.current !== player) swaps.count++;
    return (
    React.createElement("div", { "data-testid": testID, "data-controls": String(nativeControls), "data-focusable": String(focusable), "data-pip": String(allowsPictureInPicture), "data-fit": contentFit })
    );
  },
}));
vi.mock("expo-router", () => ({
  // Runs the effect while the screen is in front, its cleanup when it is not.
  useFocusEffect: (effect: () => void | (() => void)) => {
    const on = focus.on;
    React.useEffect(() => (on ? effect() : undefined), [effect, on]);
  },
}));

import { _resetSduiVideoGate, holdSduiVideos } from "@evey/client";
import { SduiVideo } from "./SduiVideo";

const source = { uri: "http://evey.test/api/v1/plugins/plg-1/assets/sky/clear-day.mp4", headers: { Authorization: "Bearer token" } };
const poster = { uri: "http://evey.test/api/v1/plugins/plg-1/assets/sky/clear-day.jpg", headers: { Authorization: "Bearer token" } };
// A new element each time, so a rerender reads the screen's focus again.
const makeVideo = () => <SduiVideo source={source} poster={poster} alt="Clear" style={{}} />;
const playing = () => screen.queryByTestId("sdui-video-player") !== null;

beforeEach(() => {
  vi.useFakeTimers();
  place.y = 100;
  place.height = 300;
  focus.on = true;
  players.length = 0;
  swaps.count = 0;
  _resetSduiVideoGate();
});
afterEach(() => {
  vi.useRealTimers();
});

describe("SduiVideo (the background video of a native surface)", () => {
  it("plays the plugin's file from the Evey server as the viewer: muted, looping, kept on the device", () => {
    render(makeVideo());
    expect(players).toHaveLength(1);
    expect(players[0].source).toEqual({ uri: source.uri, headers: { Authorization: "Bearer token" }, useCaching: true });
    expect(players[0].loop).toBe(true);
    expect(players[0].muted).toBe(true);
    expect(players[0].play).toHaveBeenCalledTimes(1);
  });

  it("shows no controls and takes no focus from the remote", () => {
    render(makeVideo());
    const view = screen.getByTestId("sdui-video-player");
    expect(view.getAttribute("data-controls")).toBe("false");
    expect(view.getAttribute("data-focusable")).toBe("false");
    expect(view.getAttribute("data-pip")).toBe("false");
    expect(view.getAttribute("data-fit")).toBe("cover");
  });

  it("stands its poster under the video, fetched as the viewer and kept on disk", () => {
    render(makeVideo());
    const img = screen.getByTestId("sdui-video-poster");
    expect(img.getAttribute("src")).toBe(poster.uri);
    expect(img.getAttribute("data-auth")).toBe("Bearer token");
    expect(img.getAttribute("data-cache")).toBe("disk");
  });

  it("downloads nothing while the surface is below the screen, and plays once scrolled to", () => {
    place.y = 2000;
    render(makeVideo());
    expect(players).toHaveLength(0);
    expect(playing()).toBe(false);
    expect(screen.getByTestId("sdui-video-poster")).toBeTruthy();

    place.y = 400;
    act(() => void vi.advanceTimersByTime(800));
    expect(players).toHaveLength(1);
    expect(playing()).toBe(true);
  });

  it("gives the decoder back when the surface scrolls away", () => {
    render(makeVideo());
    place.y = -900;
    act(() => void vi.advanceTimersByTime(800));
    expect(players[0].release).toHaveBeenCalledTimes(1);
    expect(playing()).toBe(false);
  });

  it("gives the decoder back when another screen comes in front, and takes one again on return", () => {
    const view = render(makeVideo());
    expect(playing()).toBe(true);

    focus.on = false;
    view.rerender(makeVideo());
    expect(players[0].release).toHaveBeenCalledTimes(1);
    expect(playing()).toBe(false);
    expect(screen.getByTestId("sdui-video-poster")).toBeTruthy();

    focus.on = true;
    view.rerender(makeVideo());
    expect(players).toHaveLength(2);
    expect(playing()).toBe(true);
  });

  it("has given the decoder back by the time a playback holds the gate", () => {
    render(makeVideo());
    let resume = () => {};
    act(() => {
      resume = holdSduiVideos();
      // Before the hold returns to whoever starts the film.
      expect(players[0].release).toHaveBeenCalledTimes(1);
    });
    expect(playing()).toBe(false);
    // Unmounting the view does not release a second time.
    expect(players[0].release).toHaveBeenCalledTimes(1);

    act(() => resume());
    act(() => void vi.advanceTimersByTime(800));
    expect(players).toHaveLength(2);
    expect(playing()).toBe(true);
  });

  it("does not start while a playback holds the gate", () => {
    const resume = holdSduiVideos();
    render(makeVideo());
    act(() => void vi.advanceTimersByTime(2000));
    expect(players).toHaveLength(0);
    act(() => resume());
    act(() => void vi.advanceTimersByTime(800));
    expect(players).toHaveLength(1);
  });

  it("releases the decoder once when the surface goes away", () => {
    const view = render(makeVideo());
    view.unmount();
    expect(players[0].release).toHaveBeenCalledTimes(1);
  });

  // A view that is handed another player after its own was let go makes the
  // renderer compare the two, and a player that was let go cannot be read.
  it("takes a new view with a new player when the viewer's token or the file changes, and never hands a view another player", () => {
    const view = render(makeVideo());
    expect(players).toHaveLength(1);

    view.rerender(<SduiVideo source={{ uri: source.uri, headers: { Authorization: "Bearer renewed" } }} poster={poster} alt="Clear" style={{}} />);
    expect(players).toHaveLength(2);
    expect(players[0].release).toHaveBeenCalledTimes(1);
    expect(players[1].source.headers).toEqual({ Authorization: "Bearer renewed" });
    expect(playing()).toBe(true);

    view.rerender(<SduiVideo source={{ uri: source.uri.replace("clear-day", "rain"), headers: { Authorization: "Bearer renewed" } }} poster={poster} alt="Rain" style={{}} />);
    expect(players).toHaveLength(3);
    expect(players[1].release).toHaveBeenCalledTimes(1);
    expect(players[2].release).not.toHaveBeenCalled();
    expect(playing()).toBe(true);
    expect(swaps.count).toBe(0);
  });

  it("plays without a poster when the document names none", () => {
    render(<SduiVideo source={source} poster={null} alt="" style={{}} />);
    expect(screen.queryByTestId("sdui-video-poster")).toBeNull();
    expect(playing()).toBe(true);
  });
});
