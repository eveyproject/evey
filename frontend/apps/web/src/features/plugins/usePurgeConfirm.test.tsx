import { describe, it, expect, vi, beforeEach } from "vitest";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { PurgeOutcome } from "@evey/client";

const fetchMock = vi.fn();
const rawMock = vi.fn();
vi.mock("@evey/api", () => ({
  eveyFetch: (opts: { url: string; method: string }) => fetchMock(opts),
  eveyFetchRaw: (opts: { url: string; method: string }) => rawMock(opts),
  formatBytes: (b: number | string, locale?: string) => `${b} ${locale?.startsWith("fr") ? "o" : "B"}`,
}));

import { confirmGuards } from "./useHostConfirm";
import { listTrashed, trashedPoster, usePurgeConfirm } from "./usePurgeConfirm";
import { useTrashConfirm } from "./useTrashConfirm";

let api: ReturnType<typeof usePurgeConfirm>;
let trashApi: ReturnType<typeof useTrashConfirm>;
function Host() {
  api = usePurgeConfirm({ id: "plg-lib", name: "Librarian" });
  trashApi = useTrashConfirm({ id: "plg-lib", name: "Librarian" });
  return <>{api.dialog}{trashApi.dialog}</>;
}

// The server's list, as grpc-gateway sends it: 64-bit numbers are strings.
const dune = {
  trashedPath: "/media/.evey-trash/Dune (2021)/Dune.mkv",
  originalPath: "/media/Dune (2021)/Dune.mkv",
  libraryId: "lib-1",
  libraryName: "Movies",
  size: "8000",
  companions: 2,
  companionsSize: "500",
  trashedAt: new Date(0).toISOString(),
};
const heat = { ...dune, trashedPath: "/media/.evey-trash/Heat.mkv", originalPath: "/media/Heat.mkv", size: "1000", companions: 0, companionsSize: "0" };
const serverList = { items: [dune, heat], totalSize: "9500" };
const none: PurgeOutcome = { purged: [], freedBytes: 0, failed: [] };
// What a trashed file reads as when the server recorded nothing of it.
const unrecorded = { title: "", year: 0, itemType: "", seriesTitle: "", season: 0, episode: 0, reason: "", keptPath: "", trashedBy: "", pluginId: "", hasPoster: false, tmdbId: 0, imdbId: "" };
const LIST = { url: "/api/v1/admin/media/trash", method: "GET" };
const PURGE = "/api/v1/admin/media/trash/purge";

describe("listTrashed", () => {
  beforeEach(() => { fetchMock.mockReset(); confirmGuards.armDelayMs = 0; confirmGuards.cooldownMs = 0; });

  it("reads the admin listing and turns the numeric strings into numbers", async () => {
    fetchMock.mockResolvedValueOnce(serverList);
    const res = await listTrashed();
    expect(fetchMock).toHaveBeenCalledWith(LIST);
    expect(res.totalSize).toBe(9500);
    expect(res.items[0]).toEqual({ ...dune, size: 8000, companions: 2, companionsSize: 500, ...unrecorded });
  });

  it("hands on what the server recorded of each trashed file", async () => {
    const recorded = {
      title: "Dune", year: 2021, itemType: "movie", seriesTitle: "", season: 0, episode: 0,
      reason: "duplicate", keptPath: "/media/Dune (2021) 4K/Dune.mkv", trashedBy: "admin", pluginId: "plg-lib",
      hasPoster: true, tmdbId: 438631, imdbId: "tt1160419",
    };
    const episode = { ...heat, title: "Pilot", itemType: "episode", seriesTitle: "Dark", season: 1, episode: 2, reason: "duplicate_episode", hasPoster: true };
    fetchMock.mockResolvedValueOnce({ items: [{ ...dune, ...recorded }, episode, { ...heat, itemType: "later_kind", year: "1995" }] });
    const res = await listTrashed();
    expect(res.items[0]).toEqual({ ...dune, size: 8000, companions: 2, companionsSize: 500, ...recorded });
    expect(res.items[1]).toMatchObject({ title: "Pilot", itemType: "episode", seriesTitle: "Dark", season: 1, episode: 2, reason: "duplicate_episode", hasPoster: true, keptPath: "", tmdbId: 0 });
    // A kind this client does not know reads as none; a number sent as text is a number.
    expect(res.items[2]).toMatchObject({ itemType: "", year: 1995, hasPoster: false });
  });

  it("answers an empty trash as an empty list", async () => {
    fetchMock.mockResolvedValueOnce({});
    await expect(listTrashed()).resolves.toEqual({ items: [], totalSize: 0 });
  });
});

describe("trashedPoster", () => {
  const path = "/media/.evey-trash/Dune (2021)/Dune & co.mkv";
  beforeEach(() => rawMock.mockReset());

  it("asks the admin endpoint for the image at the width given, on the session", async () => {
    const blob = new Blob(["x"], { type: "image/webp" });
    rawMock.mockResolvedValueOnce({ ok: true, status: 200, blob: async () => blob });
    await expect(trashedPoster(path, 342)).resolves.toBe(blob);
    // No authToken: the administrator's own session, like the other trash calls.
    expect(rawMock).toHaveBeenCalledWith({ url: `/api/v1/admin/media/trash/poster?trashed_path=${encodeURIComponent(path)}&w=342`, method: "GET" });
    expect(rawMock.mock.calls[0][0].url).toContain("Dune%20%26%20co.mkv");
  });

  it("answers no poster on a 404, however the fetcher reports it", async () => {
    rawMock.mockResolvedValueOnce({ ok: false, status: 404 });
    await expect(trashedPoster(path, 342)).rejects.toThrow("no poster");
    rawMock.mockRejectedValueOnce(Object.assign(new Error("not found"), { httpStatus: 404 }));
    await expect(trashedPoster(path, 342)).rejects.toThrow("no poster");
  });

  it("passes any other refusal on", async () => {
    rawMock.mockResolvedValueOnce({ ok: false, status: 403 });
    await expect(trashedPoster(path, 342)).rejects.toThrow("trashed poster unavailable: 403");
    rawMock.mockRejectedValueOnce(Object.assign(new Error("forbidden"), { httpStatus: 403 }));
    await expect(trashedPoster(path, 342)).rejects.toThrow("forbidden");
  });
});

describe("usePurgeConfirm", () => {
  beforeEach(() => { fetchMock.mockReset(); confirmGuards.armDelayMs = 0; confirmGuards.cooldownMs = 0; });

  it("shows the server's list, not the plugin's, and deletes nothing on cancel", async () => {
    fetchMock.mockResolvedValueOnce(serverList);
    render(<Host />);
    let outcome: Promise<PurgeOutcome> = Promise.resolve(none);
    await act(async () => { outcome = api.request([dune.trashedPath, "/media/.evey-trash/never-there.mkv"]); });
    expect(await screen.findByText("/media/Dune (2021)/Dune.mkv")).toBeInTheDocument();
    expect(fetchMock).toHaveBeenCalledWith(LIST);
    // One file left of the two asked: the unknown path is gone, Heat was not asked.
    expect(screen.getByTestId("purge-confirm-list").querySelectorAll("li")).toHaveLength(1);
    expect(screen.queryByText("/media/Heat.mkv")).not.toBeInTheDocument();
    expect(screen.getByTestId("purge-confirm-summary")).toHaveTextContent("1 file, 8500 B freed");
    expect(screen.getByTestId("purge-confirm-list")).toHaveTextContent("8500 B - Movies");
    // The warning is a compact danger note; the explanation stays in normal text.
    const warning = screen.getByTestId("purge-confirm-warning");
    expect(warning).toHaveTextContent("cannot be undone");
    expect(warning).toHaveAttribute("data-variant", "danger");
    expect(warning).toHaveAttribute("role", "note");
    const explain = screen.getByTestId("purge-confirm-explain");
    expect(explain).toHaveTextContent("Librarian asks to empty these files from the trash");
    expect(explain.className).not.toContain("--danger");
    expect(screen.getByTestId("confirm-path").querySelectorAll("wbr").length).toBeGreaterThan(0);
    expect(screen.getByRole("dialog")).toHaveAccessibleName("Delete 1 file from the trash for good?");
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await expect(outcome).rejects.toThrow("cancelled");
    expect(fetchMock).toHaveBeenCalledTimes(1); // no purge call
  });

  it("on yes, posts once the paths that were shown and maps the server's answer", async () => {
    fetchMock
      .mockResolvedValueOnce(serverList)
      .mockResolvedValueOnce({ purgedPaths: [dune.trashedPath], freedBytes: "8500", failed: [{ trashedPath: heat.trashedPath, message: "read-only file system" }] });
    render(<Host />);
    let outcome: Promise<PurgeOutcome> = Promise.resolve(none);
    await act(async () => { outcome = api.request([heat.trashedPath, dune.trashedPath, "/media/.evey-trash/gone.mkv"]); });
    const yes = await screen.findByTestId("purge-confirm-btn");
    await act(async () => { fireEvent.click(yes); await outcome; });
    await expect(outcome).resolves.toEqual({
      purged: [dune.trashedPath],
      freedBytes: 8500,
      failed: [{ trashedPath: heat.trashedPath, message: "read-only file system" }],
    });
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(fetchMock).toHaveBeenLastCalledWith({ url: PURGE, method: "POST", data: { trashedPaths: [dune.trashedPath, heat.trashedPath] } });
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it("{ all: true } confirms everything the server lists, and posts those paths", async () => {
    fetchMock.mockResolvedValueOnce(serverList).mockResolvedValueOnce({ purgedPaths: [dune.trashedPath, heat.trashedPath], freedBytes: "9500" });
    render(<Host />);
    let outcome: Promise<PurgeOutcome> = Promise.resolve(none);
    await act(async () => { outcome = api.request({ all: true }); });
    expect(await screen.findByTestId("purge-confirm-summary")).toHaveTextContent("2 files, 9500 B freed");
    const yes = screen.getByRole("button", { name: "Delete 2 for good" });
    await act(async () => { fireEvent.click(yes); await outcome; });
    await expect(outcome).resolves.toEqual({ purged: [dune.trashedPath, heat.trashedPath], freedBytes: 9500, failed: [] });
    expect(fetchMock).toHaveBeenLastCalledWith({ url: PURGE, method: "POST", data: { trashedPaths: [dune.trashedPath, heat.trashedPath] } });
  });

  it("rejects without a dialog when nothing asked is in the trash", async () => {
    fetchMock.mockResolvedValue(serverList);
    render(<Host />);
    await expect(api.request(["/media/.evey-trash/gone.mkv"])).rejects.toThrow("none of these files is in the trash");
    fetchMock.mockResolvedValue({ items: [] });
    await expect(api.request({ all: true })).rejects.toThrow("the trash is empty");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(fetchMock).toHaveBeenCalledTimes(2); // two listings, no purge
  });

  it("reports every path as failed when the purge call itself fails", async () => {
    fetchMock.mockResolvedValueOnce(serverList).mockRejectedValueOnce(new Error("forbidden"));
    render(<Host />);
    let outcome: Promise<PurgeOutcome> = Promise.resolve(none);
    await act(async () => { outcome = api.request({ all: true }); });
    const yes = await screen.findByTestId("purge-confirm-btn");
    await act(async () => { fireEvent.click(yes); await outcome; });
    await expect(outcome).resolves.toEqual({
      purged: [],
      freedBytes: 0,
      failed: [
        { trashedPath: dune.trashedPath, message: "forbidden" },
        { trashedPath: heat.trashedPath, message: "forbidden" },
      ],
    });
  });

  it("counts every file, draws the first 500, and deletes all of them in calls of 500", async () => {
    const many = Array.from({ length: 1200 }, (_, i) => ({ ...heat, trashedPath: `/media/.evey-trash/f${i}.mkv`, originalPath: `/media/f${i}.mkv`, size: "10" }));
    fetchMock.mockResolvedValueOnce({ items: many });
    fetchMock.mockImplementation(async (opts: { data?: { trashedPaths?: string[] } }) => ({ purgedPaths: opts.data?.trashedPaths ?? [], freedBytes: String((opts.data?.trashedPaths ?? []).length * 10) }));
    render(<Host />);
    let outcome: Promise<PurgeOutcome> = Promise.resolve(none);
    await act(async () => { outcome = api.request({ all: true }); });
    expect(await screen.findByTestId("purge-confirm-summary")).toHaveTextContent("1200 files, 12000 B freed");
    expect(screen.getByRole("dialog")).toHaveAccessibleName("Delete 1200 files from the trash for good?");
    expect(screen.getByTestId("purge-confirm-list").querySelectorAll("li")).toHaveLength(501); // 500 files and the count of the rest
    expect(screen.getByTestId("purge-confirm-more")).toHaveTextContent("and 700 more files");
    const yes = screen.getByRole("button", { name: "Delete 1200 for good" });
    await act(async () => { fireEvent.click(yes); await outcome; });
    const posts = fetchMock.mock.calls.slice(1).map(([o]) => (o as { data: { trashedPaths: string[] } }).data.trashedPaths);
    expect(posts.map((p) => p.length)).toEqual([500, 500, 200]);
    expect(posts.flat()).toEqual(many.map((m) => m.trashedPath));
    const res = await outcome;
    expect(res.purged).toHaveLength(1200);
    expect(res.freedBytes).toBe(12000);
  });

  it("opens one confirmation at a time, a trash one included", async () => {
    fetchMock.mockResolvedValue(serverList);
    render(<Host />);
    let first: Promise<PurgeOutcome> = Promise.resolve(none);
    await act(async () => { first = api.request({ all: true }); });
    await expect(api.request({ all: true })).rejects.toThrow("a confirmation is already open");
    await expect(trashApi.request(["m1"])).rejects.toThrow("a confirmation is already open");
    fireEvent.click(await screen.findByRole("button", { name: "Cancel" }));
    await expect(first).rejects.toThrow("cancelled");
    // The slot is free again.
    let second: Promise<PurgeOutcome> = Promise.resolve(none);
    await act(async () => { second = api.request({ all: true }); });
    fireEvent.click(await screen.findByRole("button", { name: "Cancel" }));
    await expect(second).rejects.toThrow("cancelled");
  });
});
