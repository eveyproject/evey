import { describe, it, expect, vi, beforeEach } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";

vi.mock("react-i18next", () => ({ useTranslation: () => ({ t: (k: string) => k }) }));
const setFocus = vi.fn();
vi.mock("../tv/focus", () => ({
  useBackHandler: () => {},
  setFocus: (key: string) => setFocus(key),
  FocusRoot: ({ children, className }: { children?: ReactNode; className?: string }) => <div className={className}>{children}</div>,
  useFocusable: () => ({ ref: { current: null }, focused: false, focusSelf: () => {} }),
  useArrivalFocus: () => {},
}));

const saveQueue = vi.fn(async (_name: string, _tracks: unknown[]) => true);
vi.mock("./useSaveQueue", () => ({ useSaveQueue: () => ({ save: saveQueue, saving: false, taken: ["Other"] }) }));

import { MusicQueue } from "./MusicQueue";
import { useMusicQueueStore } from "./queue";

const track = (id: string) => ({ id, title: `Song ${id}`, artist: "Band", album: "Record", libraryId: "lib", duration: 60 });
const titles = () => useMusicQueueStore.getState().queue.map((q) => q.id);

describe("MusicQueue", () => {
  beforeEach(() => {
    saveQueue.mockClear();
    useMusicQueueStore.getState().clear();
    useMusicQueueStore.getState().setQueue(["a", "b", "c", "d"].map(track), 0);
  });

  it("lists what comes after the playing track, with the edits a remote can press", () => {
    render(<MusicQueue onClose={() => {}} />);
    expect(screen.getByText("Song a")).toBeTruthy();
    // The first upcoming row cannot go up, the last cannot go down.
    expect(screen.queryByLabelText("media.syncplay.moveUp: Song b")).toBeNull();
    expect(screen.queryByLabelText("media.syncplay.moveDown: Song d")).toBeNull();
    expect(screen.getByLabelText("media.syncplay.moveDown: Song b")).toBeTruthy();
  });

  it("moves a track down and up", () => {
    render(<MusicQueue onClose={() => {}} />);
    fireEvent.click(screen.getByLabelText("media.syncplay.moveDown: Song b"));
    expect(titles()).toEqual(["a", "c", "b", "d"]);
    fireEvent.click(screen.getByLabelText("media.syncplay.moveUp: Song b"));
    expect(titles()).toEqual(["a", "b", "c", "d"]);
  });

  it("removes one track and keeps the one that plays", () => {
    render(<MusicQueue onClose={() => {}} />);
    fireEvent.click(screen.getByLabelText("media.music.removeFromQueue: Song c"));
    expect(titles()).toEqual(["a", "b", "d"]);
    expect(useMusicQueueStore.getState().currentIndex).toBe(0);
    // The pressed button left with its row: the remote goes to the row that took its place.
    expect(setFocus).toHaveBeenCalledWith("music-queue-remove-d");
  });

  it("plays the row that is pressed", () => {
    render(<MusicQueue onClose={() => {}} />);
    fireEvent.click(screen.getByLabelText("Song c, Band"));
    expect(useMusicQueueStore.getState().currentIndex).toBe(2);
  });

  it("saves the queue under the name it offers, without a keyboard", async () => {
    render(<MusicQueue onClose={() => {}} />);
    fireEvent.click(screen.getByLabelText("media.music.saveQueueAsPlaylist"));
    // Every track is from one album: that is the name on offer.
    expect((screen.getByPlaceholderText("media.music.createPlaylistPrompt") as HTMLInputElement).value).toBe("Record");
    fireEvent.click(screen.getAllByLabelText("media.music.saveQueueAsPlaylist")[1]);
    await waitFor(() => expect(screen.queryByPlaceholderText("media.music.createPlaylistPrompt")).toBeNull());
    expect(saveQueue).toHaveBeenCalledTimes(1);
    expect(saveQueue.mock.calls[0][0]).toBe("Record");
    expect((saveQueue.mock.calls[0][1] as { id: string }[]).map((q) => q.id)).toEqual(["a", "b", "c", "d"]);
  });

  it("saves under a name typed over the offer, and cancel leaves the step", async () => {
    render(<MusicQueue onClose={() => {}} />);
    fireEvent.click(screen.getByLabelText("media.music.saveQueueAsPlaylist"));
    fireEvent.change(screen.getByPlaceholderText("media.music.createPlaylistPrompt"), { target: { value: "Evening" } });
    fireEvent.click(screen.getAllByLabelText("media.music.saveQueueAsPlaylist")[1]);
    await waitFor(() => expect(screen.queryByPlaceholderText("media.music.createPlaylistPrompt")).toBeNull());
    expect(saveQueue.mock.calls[0][0]).toBe("Evening");
    fireEvent.click(screen.getByLabelText("media.music.saveQueueAsPlaylist"));
    fireEvent.click(screen.getByLabelText("common.cancel"));
    expect(screen.queryByPlaceholderText("media.music.createPlaylistPrompt")).toBeNull();
  });

  it("clears what is next and says how to fill the queue again", () => {
    render(<MusicQueue onClose={() => {}} />);
    fireEvent.click(screen.getByLabelText("media.syncplay.clearQueue"));
    expect(titles()).toEqual(["a"]);
    expect(screen.getByText("media.music.queueEmptyHintTv")).toBeTruthy();
  });
});
