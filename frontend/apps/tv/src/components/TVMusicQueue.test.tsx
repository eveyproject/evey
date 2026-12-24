import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import React from "react";

vi.mock("react-native", () => ({
  View: ({ children }: any) => React.createElement("div", null, children),
  Text: ({ children }: any) => React.createElement("span", null, children),
  ScrollView: ({ children }: any) => React.createElement("div", null, children),
  Modal: ({ children }: any) => React.createElement("div", null, children),
  Pressable: ({ children, onPress, accessibilityLabel, disabled }: any) =>
    React.createElement("button", { onClick: onPress, "aria-label": accessibilityLabel, disabled }, typeof children === "function" ? children({ focused: false }) : children),
  StyleSheet: { create: (s: any) => s, hairlineWidth: 1 },
}));
vi.mock("@expo/vector-icons/Ionicons", () => ({ default: ({ name }: any) => React.createElement("i", { "data-icon": name }) }));
vi.mock("react-i18next", () => ({ useTranslation: () => ({ t: (k: string) => k }) }));
vi.mock("@evey/api", () => ({ formatDurationSec: (s: number) => `${s}s` }));
vi.mock("../providers/ThemeProvider", () => ({
  useTheme: () => ({ colors: { surfaceRaised: "#222", surface: "#111", border: "#333", accent: "#f00", text: "#fff", textMuted: "#888", onAccent: "#000" } }),
}));
vi.mock("./FocusableCard", () => ({
  FocusableCard: ({ children, onPress, accessibilityLabel }: any) => React.createElement("button", { onClick: onPress, "aria-label": accessibilityLabel }, children),
}));

import { TVMusicQueue } from "./TVMusicQueue";
import { useMusicQueueStore } from "../stores/musicQueue";

const track = (id: string) => ({ id, title: `Song ${id}`, artist: "Band", album: "Record", libraryId: "lib", duration: 60 });
const ids = () => useMusicQueueStore.getState().queue.map((q) => q.id);

describe("TVMusicQueue", () => {
  beforeEach(() => {
    useMusicQueueStore.getState().clear();
    useMusicQueueStore.getState().setQueue(["a", "b", "c", "d"].map(track), 0);
  });

  it("renders nothing while closed", () => {
    const { container } = render(<TVMusicQueue visible={false} onClose={() => {}} />);
    expect(container.textContent).toBe("");
  });

  it("moves a track with the row's own buttons", () => {
    render(<TVMusicQueue visible onClose={() => {}} />);
    fireEvent.click(screen.getByLabelText("media.syncplay.moveDown: Song b"));
    expect(ids()).toEqual(["a", "c", "b", "d"]);
    fireEvent.click(screen.getByLabelText("media.syncplay.moveUp: Song b"));
    expect(ids()).toEqual(["a", "b", "c", "d"]);
  });

  it("removes a track, plays a pressed row, and clears what is next", () => {
    render(<TVMusicQueue visible onClose={() => {}} />);
    fireEvent.click(screen.getByLabelText("media.music.removeFromQueue: Song c"));
    expect(ids()).toEqual(["a", "b", "d"]);
    fireEvent.click(screen.getByText("Song b"));
    expect(useMusicQueueStore.getState().currentIndex).toBe(1);
    fireEvent.click(screen.getByLabelText("media.syncplay.clearQueue"));
    // Clearing keeps the track that plays and nothing else.
    expect(ids()).toEqual(["b"]);
    expect(screen.getByText("media.music.queueEmptyHintTv")).toBeTruthy();
  });
});
