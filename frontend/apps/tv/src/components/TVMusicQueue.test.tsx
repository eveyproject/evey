import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import React from "react";

vi.mock("react-native", () => ({
  View: ({ children }: any) => React.createElement("div", null, children),
  Text: ({ children }: any) => React.createElement("span", null, children),
  ScrollView: ({ children }: any) => React.createElement("div", null, children),
  TextInput: ({ value, onChangeText, placeholder }: any) =>
    React.createElement("input", { value, placeholder, onChange: (e: any) => onChangeText(e.target.value) }),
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

const saveQueue = vi.hoisted(() => ({ fn: vi.fn(async (_name: string, _tracks: unknown[]) => true) }));
vi.mock("./ToastContainer", () => ({ ToastContainer: () => React.createElement("div", { "data-testid": "toasts" }) }));
vi.mock("../lib/useSaveQueue", () => ({ useSaveQueue: () => ({ save: saveQueue.fn, saving: false, taken: ["Record"] }) }));

import { TVMusicQueue } from "./TVMusicQueue";
import { useMusicQueueStore } from "../stores/musicQueue";

const track = (id: string) => ({ id, title: `Song ${id}`, artist: "Band", album: "Record", libraryId: "lib", duration: 60 });
const ids = () => useMusicQueueStore.getState().queue.map((q) => q.id);

describe("TVMusicQueue", () => {
  beforeEach(() => {
    saveQueue.fn.mockClear();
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

  it("saves the queue under the name it offers, without a keyboard", async () => {
    render(<TVMusicQueue visible onClose={() => {}} />);
    fireEvent.click(screen.getByLabelText("media.music.saveQueueAsPlaylist"));
    // "Record" is taken by another playlist: the offer is the next free name.
    expect((screen.getByPlaceholderText("media.music.createPlaylistPrompt") as HTMLInputElement).value).toBe("Record 2");
    fireEvent.click(screen.getAllByLabelText("media.music.saveQueueAsPlaylist")[1]);
    await waitFor(() => expect(screen.queryByPlaceholderText("media.music.createPlaylistPrompt")).toBeNull());
    expect(saveQueue.fn.mock.calls[0][0]).toBe("Record 2");
    expect((saveQueue.fn.mock.calls[0][1] as { id: string }[]).map((q) => q.id)).toEqual(["a", "b", "c", "d"]);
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

  it("shows the toasts itself, the root layout's being under the modal", () => {
    render(<TVMusicQueue visible onClose={() => {}} />);
    expect(screen.getByTestId("toasts")).toBeTruthy();
  });
});
