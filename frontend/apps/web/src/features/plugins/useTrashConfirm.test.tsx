import { describe, it, expect, vi, beforeEach } from "vitest";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";

const fetchMock = vi.fn();
vi.mock("@evey/api", () => ({
  eveyFetch: (opts: { url: string; method: string; data?: unknown }) => fetchMock(opts),
  formatBytes: (b: number | string, locale?: string) => `${b} ${locale?.startsWith("fr") ? "o" : "B"}`,
}));

import i18n from "i18next";
import { confirmGuards } from "./useHostConfirm";
import { qualityLine, restoreTrashed, useTrashConfirm, type TrashResult } from "./useTrashConfirm";

let api: ReturnType<typeof useTrashConfirm>;
function Host() {
  api = useTrashConfirm({ id: "plg-lib", name: "Librarian" });
  return api.dialog;
}

const PREVIEW = "/api/v1/admin/media/trash/preview";
const TRASH = "/api/v1/admin/media/trash";
const RESTORE = "/api/v1/admin/media/trash/restore-batch";

// The server's record, NOT what the plugin sent: the dialog shows this path.
// As grpc-gateway sends it: 64-bit numbers are strings.
const dune = {
  id: "m1",
  state: "ok",
  title: "Dune",
  year: 2021,
  filePath: "/media/Dune (2021)/Dune.mkv",
  fileSize: "8000",
  height: 2160,
  videoCodec: "hevc",
  hdr: "HDR",
  bitrate: "25000000",
  audioCodec: "eac3",
  channels: 6,
};
const heat = { ...dune, id: "m2", title: "Heat", year: 1995, filePath: "/media/Heat.mkv", fileSize: "1000" };
const none: TrashResult = { trashed: [], failed: [] };

async function open(ids: string[]): Promise<{ outcome: Promise<TrashResult> }> {
  render(<Host />);
  let outcome: Promise<TrashResult> = Promise.resolve(none);
  await act(async () => { outcome = api.request(ids); });
  return { outcome };
}

describe("useTrashConfirm options", () => {
  beforeEach(() => { fetchMock.mockReset(); confirmGuards.armDelayMs = 0; confirmGuards.cooldownMs = 0; });

  async function confirm(ids: string[], options?: Parameters<typeof api.request>[1]) {
    let outcome: Promise<TrashResult> = Promise.resolve({ trashed: [], failed: [] });
    await act(async () => { outcome = api.request(ids, options); });
    const yes = await screen.findByTestId("trash-confirm-btn");
    await act(async () => { fireEvent.click(yes); await outcome; });
    return fetchMock.mock.calls.at(-1)![0] as { url: string; data: unknown };
  }

  it("previews the ids alone, and records the reason and the kept copies with the move", async () => {
    fetchMock.mockResolvedValueOnce({ items: [dune, heat] }).mockResolvedValueOnce({ trashed: [] });
    render(<Host />);
    const post = await confirm(["m1", "m2"], { reason: "duplicate", kept: { m1: "m9" } });
    expect(fetchMock).toHaveBeenNthCalledWith(1, { url: PREVIEW, method: "POST", data: { ids: ["m1", "m2"] } });
    expect(post).toEqual({ url: TRASH, method: "POST", data: { ids: ["m1", "m2"], reason: "duplicate", kept: [{ id: "m1", keptId: "m9" }] } });
    // The plugin's reason is recorded, never shown: the dialog is the server's record.
    expect(screen.queryByText(/duplicate/i)).toBeNull();
  });

  it("leaves out what was not given, and the kept copy of an item that does not go", async () => {
    fetchMock.mockResolvedValueOnce({ items: [dune] }).mockResolvedValueOnce({ trashed: [] });
    render(<Host />);
    expect(await confirm(["m1"])).toEqual({ url: TRASH, method: "POST", data: { ids: ["m1"] } });

    fetchMock.mockResolvedValueOnce({ items: [dune, { ...heat, state: "not_found" }] }).mockResolvedValueOnce({ trashed: [] });
    const post = await confirm(["m1", "m2"], { reason: "manual", kept: { m2: "m9" } });
    expect(post.data).toEqual({ ids: ["m1"], reason: "manual" });
  });

  it("keeps the options of the dialog that is open when another call is refused", async () => {
    fetchMock.mockResolvedValueOnce({ items: [dune] }).mockResolvedValueOnce({ trashed: [] });
    render(<Host />);
    let outcome: Promise<TrashResult> = Promise.resolve({ trashed: [], failed: [] });
    await act(async () => { outcome = api.request(["m1"], { reason: "duplicate" }); });
    await expect(api.request(["m1"], { reason: "manual" })).rejects.toThrow("a confirmation is already open");
    const yes = await screen.findByTestId("trash-confirm-btn");
    await act(async () => { fireEvent.click(yes); await outcome; });
    expect((fetchMock.mock.calls.at(-1)![0] as { data: unknown }).data).toEqual({ ids: ["m1"], reason: "duplicate" });
  });
});

describe("useTrashConfirm", () => {
  beforeEach(() => { fetchMock.mockReset(); confirmGuards.armDelayMs = 0; confirmGuards.cooldownMs = 0; });

  it("words the quality from the fields the server worked out", () => {
    expect(qualityLine(dune)).toBe("2160p HEVC HDR · 25.0 Mb/s · EAC3 5.1");
    expect(qualityLine({ id: "x", state: "ok", height: 1080, videoCodec: "h264", audioCodec: "aac", channels: 2 })).toBe("1080p H264 · AAC 2.0");
    expect(qualityLine({ id: "x", state: "ok" })).toBe("");
  });

  it("reads every item in one request, shows the server's record and moves nothing on cancel", async () => {
    fetchMock.mockResolvedValueOnce({ items: [dune, heat] });
    const { outcome } = await open(["m1", "m2"]);
    expect(await screen.findByText("/media/Dune (2021)/Dune.mkv")).toBeInTheDocument();
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(fetchMock).toHaveBeenCalledWith({ url: PREVIEW, method: "POST", data: { ids: ["m1", "m2"] } });
    expect(screen.getByTestId("trash-confirm-summary")).toHaveTextContent("2 files, 9000 B");
    expect(screen.getByTestId("trash-confirm-list")).toHaveTextContent("2160p HEVC HDR · 25.0 Mb/s · EAC3 5.1");
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await expect(outcome).rejects.toThrow("cancelled");
    expect(fetchMock).toHaveBeenCalledTimes(1); // no trash call
  });

  it("moves a full list of 200 with two requests: the preview and one move", async () => {
    const many = Array.from({ length: 200 }, (_, i) => ({ ...dune, id: `m${i}`, filePath: `/media/f${i}.mkv` }));
    fetchMock
      .mockResolvedValueOnce({ items: many })
      .mockResolvedValueOnce({ trashed: many.map((m) => ({ id: m.id, trashedPath: `/media/.evey-trash/${m.id}.mkv` })) });
    const { outcome } = await open(many.map((m) => m.id));
    expect(await screen.findByRole("dialog")).toHaveAccessibleName("Move 200 files to the trash?");
    const yes = screen.getByTestId("trash-confirm-btn");
    await act(async () => { fireEvent.click(yes); await outcome; });
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(fetchMock).toHaveBeenLastCalledWith({ url: TRASH, method: "POST", data: { ids: many.map((m) => m.id) } });
    expect((await outcome).trashed).toHaveLength(200);
  });

  it("greys what cannot go to the trash, moves only the rest and reports each outcome", async () => {
    fetchMock
      .mockResolvedValueOnce({ items: [dune, { id: "s1", state: "no_file", title: "Show" }, { id: "ghost", state: "not_found" }, heat, { ...heat, id: "out", state: "outside_library", filePath: "/elsewhere/x.mkv" }] })
      .mockResolvedValueOnce({ trashed: [{ id: "m1", trashedPath: "/media/.evey-trash/Dune (2021)/Dune.mkv", pending: true }], failed: [{ id: "m2", message: "permission denied" }] });
    const { outcome } = await open(["m1", "s1", "ghost", "m2", "out"]);
    const rows = (await screen.findByTestId("trash-confirm-list")).querySelectorAll("li");
    expect(rows).toHaveLength(5);
    expect(rows[0].className).not.toContain("opacity-50");
    expect(rows[1].className).toContain("opacity-50");
    expect(rows[1]).toHaveTextContent("A folder, not a file");
    expect(rows[2]).toHaveTextContent("ghost");
    expect(rows[2]).toHaveTextContent("No longer in the library");
    expect(rows[4]).toHaveTextContent("Outside its library's folders");
    expect(screen.getByRole("dialog")).toHaveAccessibleName("Move 2 files to the trash?");
    expect(screen.getByTestId("trash-confirm-summary")).toHaveTextContent("2 files, 9000 B");
    const yes = screen.getByRole("button", { name: "Move 2 to the trash" });
    await act(async () => { fireEvent.click(yes); await outcome; });
    expect(fetchMock).toHaveBeenLastCalledWith({ url: TRASH, method: "POST", data: { ids: ["m1", "m2"] } });
    await expect(outcome).resolves.toEqual({
      trashed: [{ id: "m1", trashedPath: "/media/.evey-trash/Dune (2021)/Dune.mkv", pending: true }],
      failed: [
        { id: "s1", message: "media item has no file of its own" },
        { id: "ghost", message: "media item not found" },
        { id: "out", message: "media file is outside its library's folders" },
        { id: "m2", message: "permission denied" },
      ],
    });
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it("rejects without a dialog when nothing asked can go to the trash", async () => {
    fetchMock.mockResolvedValueOnce({ items: [{ id: "ghost", state: "not_found" }] });
    render(<Host />);
    await expect(api.request(["ghost"])).rejects.toThrow("none of these items can be moved to the trash");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it("reports every item as failed when the move call itself fails", async () => {
    fetchMock.mockResolvedValueOnce({ items: [dune, heat] }).mockRejectedValueOnce(new Error("forbidden"));
    const { outcome } = await open(["m1", "m2"]);
    const yes = await screen.findByTestId("trash-confirm-btn");
    await act(async () => { fireEvent.click(yes); await outcome; });
    await expect(outcome).resolves.toEqual({ trashed: [], failed: [{ id: "m1", message: "forbidden" }, { id: "m2", message: "forbidden" }] });
  });

  it("writes sizes for the interface language", async () => {
    await act(async () => { await i18n.changeLanguage("fr"); });
    try {
      fetchMock.mockResolvedValueOnce({ items: [dune] });
      const { outcome } = await open(["m1"]);
      expect(await screen.findByTestId("trash-confirm-summary")).toHaveTextContent("8000 o");
      expect(screen.getByTestId("trash-confirm-list")).toHaveTextContent("Dune (2021) - 8000 o");
      fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
      await expect(outcome).rejects.toThrow("cancelled");
    } finally {
      await act(async () => { await i18n.changeLanguage("en"); });
    }
  });

  it("says the files can be restored or deleted later, not to empty a folder by hand", async () => {
    fetchMock.mockResolvedValueOnce({ items: [dune] });
    const { outcome } = await open(["m1"]);
    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent("Nothing is deleted from the disk");
    expect(dialog).toHaveTextContent("restored or deleted for good later, from the trash");
    expect(dialog).not.toHaveTextContent("yourself");
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await expect(outcome).rejects.toThrow("cancelled");
  });

  it("breaks a long path after its folders, never inside a word", async () => {
    fetchMock.mockResolvedValueOnce({ items: [{ ...dune, filePath: "/media/Night of the Living Dead (1968)/Night of the Living Dead.mkv" }] });
    const { outcome } = await open(["m1"]);
    const path = await screen.findByTestId("confirm-path");
    expect(path).toHaveTextContent("/media/Night of the Living Dead (1968)/Night of the Living Dead.mkv");
    expect(path.querySelectorAll("wbr")).toHaveLength(3); // after each "/"
    expect(path.className).toContain("font-mono");
    expect(path.className).not.toContain("break-all");
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await expect(outcome).rejects.toThrow("cancelled");
  });

  it("opens one confirmation at a time", async () => {
    fetchMock.mockResolvedValue({ items: [dune] });
    const { outcome: first } = await open(["m1"]);
    await expect(api.request(["m1"])).rejects.toThrow("a confirmation is already open");
    fireEvent.click(await screen.findByRole("button", { name: "Cancel" }));
    await expect(first).rejects.toThrow("cancelled");
  });
});

describe("restoreTrashed", () => {
  beforeEach(() => { fetchMock.mockReset(); });

  it("puts a whole list back with one request", async () => {
    const paths = Array.from({ length: 200 }, (_, i) => `/media/.evey-trash/f${i}.mkv`);
    fetchMock.mockResolvedValueOnce({
      restored: paths.slice(1).map((p) => ({ trashedPath: p, restoredPath: p.replace("/.evey-trash", "") })),
      failed: [{ trashedPath: paths[0], message: "a file already exists where it was" }],
    });
    const res = await restoreTrashed(paths);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(fetchMock).toHaveBeenCalledWith({ url: RESTORE, method: "POST", data: { trashedPaths: paths } });
    expect(res.restored).toHaveLength(199);
    expect(res.restored[0]).toEqual({ trashedPath: paths[1], restoredPath: "/media/f1.mkv" });
    expect(res.failed).toEqual([{ trashedPath: paths[0], message: "a file already exists where it was" }]);
  });

  it("reports every path as failed when the call itself fails", async () => {
    fetchMock.mockRejectedValueOnce(new Error("forbidden"));
    await expect(restoreTrashed(["/m/.evey-trash/a.mkv", "/m/.evey-trash/b.mkv"])).resolves.toEqual({
      restored: [],
      failed: [{ trashedPath: "/m/.evey-trash/a.mkv", message: "forbidden" }, { trashedPath: "/m/.evey-trash/b.mkv", message: "forbidden" }],
    });
  });
});
