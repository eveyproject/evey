import { describe, it, expect, vi, beforeEach } from "vitest";
import { act, fireEvent, render, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";

vi.mock("react-i18next", () => ({ useTranslation: () => ({ t: (k: string) => k }) }));
vi.mock("@evey/api", () => ({ getBaseURL: () => "http://evey.local", getFreshAccessToken: async () => "tok" }));
vi.mock("@evey/client", () => ({ coverArtUri: () => undefined }));
vi.mock("@evey/client/web", () => ({ useScreenWakeLock: () => {} }));
vi.mock("../tv/focus", () => ({ FocusRoot: ({ children }: { children?: ReactNode }) => <div>{children}</div> }));
vi.mock("../components/ui", () => ({ Pressable: ({ label }: { label: string }) => <button aria-label={label} /> }));
vi.mock("./MusicQueue", () => ({ MusicQueue: () => null }));
vi.mock("./barFocus", () => ({ barMayTakeFocus: () => false }));

import { MusicBar } from "./MusicBar";
import { useMusicQueueStore } from "./queue";

const track = (id: string) => ({ id, title: id, artist: "Band", album: "Record", duration: 60 });

describe("MusicBar", () => {
  beforeEach(() => {
    vi.spyOn(HTMLMediaElement.prototype, "play").mockResolvedValue(undefined);
    vi.spyOn(HTMLMediaElement.prototype, "pause").mockImplementation(() => {});
    vi.spyOn(HTMLMediaElement.prototype, "load").mockImplementation(() => {});
    useMusicQueueStore.getState().clear();
  });

  it("goes on to the next track when the browser cannot play one", async () => {
    const { container } = render(<MusicBar />);
    act(() => useMusicQueueStore.getState().setQueue([track("a"), track("b")], 0));
    const audio = container.querySelector("audio")!;
    await waitFor(() => expect(audio.getAttribute("src")).toContain("/tracks/a/stream"));
    fireEvent.error(audio);
    expect(useMusicQueueStore.getState()).toMatchObject({ currentIndex: 1, isPlaying: true });
    await waitFor(() => expect(audio.getAttribute("src")).toContain("/tracks/b/stream"));
    fireEvent.error(audio);
    expect(useMusicQueueStore.getState().isPlaying).toBe(false);
  });
});
