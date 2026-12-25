import { describe, it, expect, vi, beforeEach } from "vitest";
import { act, renderHook } from "@testing-library/react";

const create = vi.fn(async (_data: { name: string; type: string }) => ({ id: "pl1" }));
const add = vi.fn(async (_vars: { playlistId: string; mediaItemId: string; mediaType?: string }) => ({}));
const del = vi.fn(async (_id: string) => ({}));
vi.mock("@evey/client", () => ({
  useCreatePlaylist: () => ({ mutateAsync: create }),
  useAddToPlaylist: () => ({ mutateAsync: add }),
  useDeletePlaylist: () => ({ mutateAsync: del }),
  usePlaylistList: () => ({ data: [{ id: "p0", name: "Morning" }] }),
}));
const toastSuccess = vi.fn();
const toastError = vi.fn();
vi.mock("@evey/store", () => ({ toast: { success: (...a: unknown[]) => toastSuccess(...a), error: (...a: unknown[]) => toastError(...a) } }));
vi.mock("react-i18next", () => ({ useTranslation: () => ({ t: (k: string) => k }) }));

import { useSaveQueue } from "./useSaveQueue";

const track = (id: string) => ({ id, title: id, artist: "Band", album: "Record", duration: 60 });

describe("useSaveQueue", () => {
  beforeEach(() => { create.mockClear(); add.mockClear(); del.mockClear(); toastSuccess.mockClear(); toastError.mockClear(); });

  it("creates a manual playlist and adds the tracks as music, in queue order", async () => {
    const { result } = renderHook(() => useSaveQueue());
    let ok = false;
    await act(async () => { ok = await result.current.save("  Evening ", [track("a"), track("b")]); });
    expect(ok).toBe(true);
    expect(create).toHaveBeenCalledWith({ name: "Evening", type: "manual" });
    expect(add.mock.calls.map((c) => c[0])).toEqual([
      { playlistId: "pl1", mediaItemId: "a", mediaType: "music" },
      { playlistId: "pl1", mediaItemId: "b", mediaType: "music" },
    ]);
    expect(toastSuccess).toHaveBeenCalledTimes(1);
  });

  it("takes the playlist back when a track cannot be added, and names the playlists already there", async () => {
    const { result } = renderHook(() => useSaveQueue());
    expect(result.current.taken).toEqual(["Morning"]);
    add.mockResolvedValueOnce({}).mockRejectedValueOnce(new Error("refused"));
    let ok = true;
    await act(async () => { ok = await result.current.save("Evening", [track("a"), track("b"), track("c")]); });
    expect(ok).toBe(false);
    expect(add).toHaveBeenCalledTimes(2);
    expect(del).toHaveBeenCalledWith("pl1");
    expect(toastError).toHaveBeenCalledWith("media.playlist.createError");
    expect(toastSuccess).not.toHaveBeenCalled();
  });

  it("refuses an empty name and says so when the server fails", async () => {
    const { result } = renderHook(() => useSaveQueue());
    let ok = true;
    await act(async () => { ok = await result.current.save("   ", [track("a")]); });
    expect(ok).toBe(false);
    expect(create).not.toHaveBeenCalled();
    create.mockRejectedValueOnce(new Error("down"));
    await act(async () => { ok = await result.current.save("Evening", [track("a")]); });
    expect(ok).toBe(false);
    expect(toastError).toHaveBeenCalledWith("media.playlist.createError");
  });
});
