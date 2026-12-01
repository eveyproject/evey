import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { MergeOutcome } from "@evey/client";

const fetchMock = vi.fn();
vi.mock("@evey/api", () => ({
  eveyFetch: (opts: { url: string; method: string; data?: unknown }) => fetchMock(opts),
  formatBytes: (b: number | string, locale?: string) => `${b} ${locale?.startsWith("fr") ? "o" : "B"}`,
}));

import { confirmGuards } from "./useHostConfirm";
import { mergeScan, useMergeConfirm } from "./useMergeConfirm";
import { useTrashConfirm } from "./useTrashConfirm";

let api: ReturnType<typeof useMergeConfirm>;
let trashApi: ReturnType<typeof useTrashConfirm>;
function Host() {
  api = useMergeConfirm({ id: "plg-lib", name: "Librarian" });
  trashApi = useTrashConfirm({ id: "plg-lib", name: "Librarian" });
  return <>{api.dialog}{trashApi.dialog}</>;
}

const PREVIEW = "/api/v1/admin/media/series/merge/preview";
const MERGE = "/api/v1/admin/media/series/merge";
const ids = { from: "s-dup", into: "s-main" };
const body = { sourceId: "s-dup", targetId: "s-main" };

// The server's preview, as grpc-gateway sends it: 64-bit numbers are strings.
const e1 = { episodeId: "e1", season: 1, episode: 1, fromPath: "/tv/Dark (2017) [dup]/S01E01.mkv", toPath: "/tv/Dark (2017)/Season 1/S01E01.mkv", size: "4000", companions: 2, state: "ok" };
const e2 = { episodeId: "e2", season: 1, episode: 2, fromPath: "/tv/Dark (2017) [dup]/S01E02.mkv", toPath: "/tv/Dark (2017)/Season 1/S01E02.mkv", size: "5000", companions: 0, state: "ok" };
const e3 = { episodeId: "e3", season: 1, episode: 3, fromPath: "/tv/Dark (2017) [dup]/S01E03.mkv", toPath: "", size: "6000", companions: 1, state: "conflict_episode" };
const e4 = { episodeId: "e4", season: 2, episode: 10, fromPath: "/tv/Dark (2017) [dup]/S02E10.mkv", toPath: "/tv/Dark (2017)/Season 2/S02E10.mkv", size: "7000", companions: 0, state: "conflict_path" };
const source = { id: "s-dup", title: "Dark", year: 2017, folder: "/tv/Dark (2017) [dup]", episodes: 4 };
const target = { id: "s-main", title: "Dark", year: 2017, folder: "/tv/Dark (2017)", episodes: 20 };
const preview = { state: "ok", source, target, moves: [e1, e3, e2, e4] };
const none: MergeOutcome = { moved: [], skipped: [], failed: [], sourceRemoved: false };

async function ask(arg: { from: string; into: string } = ids) {
  let outcome: Promise<MergeOutcome> = Promise.resolve(none);
  await act(async () => { outcome = api.request(arg); });
  outcome.catch(() => {});
  // Wrapped: an async function that returned the promise itself would wait for the answer.
  return { outcome };
}

describe("useMergeConfirm", () => {
  beforeEach(() => { fetchMock.mockReset(); confirmGuards.armDelayMs = 0; confirmGuards.cooldownMs = 0; });
  afterEach(() => { confirmGuards.armDelayMs = 1000; confirmGuards.cooldownMs = 2000; });

  it("builds the dialog from the server's preview alone, and moves nothing on cancel", async () => {
    fetchMock.mockResolvedValueOnce(preview);
    render(<Host />);
    // A plugin that lies about what it merges: only the two ids reach the server.
    const { outcome } = await ask({ ...ids, title: "Forged title", folder: "/etc" } as never);
    const dialog = await screen.findByRole("dialog");
    expect(fetchMock).toHaveBeenCalledWith({ url: PREVIEW, method: "POST", data: body });
    expect(dialog).toHaveAccessibleName("Merge these two entries of the series?");
    expect(dialog).not.toHaveTextContent("Forged title");
    expect(dialog).not.toHaveTextContent("/etc");
    expect(screen.getByTestId("merge-confirm-explain")).toHaveTextContent("Librarian asks to merge two entries of the same series");

    const from = screen.getByTestId("merge-confirm-from");
    expect(from).toHaveTextContent("Emptied entry");
    expect(from).toHaveTextContent("Dark (2017)");
    expect(from).toHaveTextContent("4 episodes with a file");
    expect(from).toHaveTextContent("/tv/Dark (2017) [dup]");
    const into = screen.getByTestId("merge-confirm-into");
    expect(into).toHaveTextContent("Receiving entry");
    expect(into).toHaveTextContent("20 episodes with a file");

    // A move, not a deletion: a plain warning, never the danger note of a purge.
    const warning = screen.getByTestId("merge-confirm-warning");
    expect(warning).toHaveTextContent("The files are moved on the disk, and the emptied entry leaves the library");
    expect(warning).toHaveAttribute("data-variant", "warning");

    expect(screen.getByTestId("merge-confirm-summary")).toHaveTextContent("2 files move, 9000 B. 2 episodes stay where they are.");
    const rows = [...screen.getByTestId("merge-confirm-list").querySelectorAll("li")];
    // The files that move first, then the ones that stay, each with its reason.
    expect(rows.map((r) => r.getAttribute("data-state"))).toEqual(["ok", "ok", "conflict_episode", "conflict_path"]);
    expect(rows[0]).toHaveTextContent("S01E01 - 4000 B - 2 subtitle and .nfo files with it");
    expect(rows[0]).toHaveTextContent("/tv/Dark (2017) [dup]/S01E01.mkv");
    expect(rows[0]).toHaveTextContent("/tv/Dark (2017)/Season 1/S01E01.mkv");
    expect(rows[1]).toHaveTextContent("S01E02 - 5000 B");
    expect(rows[2]).toHaveTextContent("The receiving entry already has this episode");
    expect(rows[3]).toHaveTextContent("S02E10");
    expect(rows[3]).toHaveTextContent("A file is already in the way at the destination");
    // An episode that stays shows where it is, not where it would have gone.
    expect(rows[3]).not.toHaveTextContent("/tv/Dark (2017)/Season 2/S02E10.mkv");

    expect(screen.getByRole("button", { name: "Move 2 files" })).toBeEnabled();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await expect(outcome).rejects.toThrow("cancelled");
    expect(fetchMock).toHaveBeenCalledTimes(1); // no merge call
  });

  it("on yes, posts the two ids once and answers with what the server did", async () => {
    fetchMock.mockResolvedValueOnce(preview).mockResolvedValueOnce({
      moved: [e1],
      skipped: [e3, e4],
      failed: [{ episodeId: "e2", fromPath: e2.fromPath, message: "read-only file system" }],
      sourceRemoved: false,
    });
    render(<Host />);
    const { outcome } = await ask();
    const yes = await screen.findByTestId("merge-confirm-btn");
    await act(async () => { fireEvent.click(yes); await outcome; });
    await expect(outcome).resolves.toEqual({
      moved: [{ episodeId: "e1", season: 1, episode: 1, fromPath: e1.fromPath, toPath: e1.toPath }],
      skipped: [
        { episodeId: "e3", season: 1, episode: 3, fromPath: e3.fromPath, state: "conflict_episode" },
        { episodeId: "e4", season: 2, episode: 10, fromPath: e4.fromPath, state: "conflict_path" },
      ],
      failed: [{ episodeId: "e2", fromPath: e2.fromPath, message: "read-only file system" }],
      sourceRemoved: false,
    });
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(fetchMock).toHaveBeenLastCalledWith({ url: MERGE, method: "POST", data: body });
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it("says when the emptied entry left the library, and reads a bare answer as nothing done", async () => {
    fetchMock.mockResolvedValueOnce({ ...preview, moves: [e1] }).mockResolvedValueOnce({ moved: [e1], sourceRemoved: true });
    render(<Host />);
    let { outcome } = await ask();
    expect(await screen.findByRole("button", { name: "Move the file" })).toBeInTheDocument();
    expect(screen.getByTestId("merge-confirm-summary")).toHaveTextContent("1 file moves, 4000 B.");
    await act(async () => { fireEvent.click(screen.getByTestId("merge-confirm-btn")); await outcome; });
    await expect(outcome).resolves.toMatchObject({ moved: [{ episodeId: "e1" }], skipped: [], failed: [], sourceRemoved: true });

    fetchMock.mockResolvedValueOnce(preview).mockResolvedValueOnce({});
    ({ outcome } = await ask());
    await act(async () => { fireEvent.click(await screen.findByTestId("merge-confirm-btn")); await outcome; });
    await expect(outcome).resolves.toEqual(none);
  });

  it.each([
    ["not_found", "One of the two entries is no longer in the library."],
    ["not_series", "One of the two entries is not a series."],
    ["same_entry", "Both ids name the same entry."],
    ["different_library", "The two entries are in different libraries."],
    ["different_series", "The two entries are not the same series."],
    ["no_folder", "Evey found no series folder on the disk for one of the two entries."],
  ])("explains a preview in state %s, offers no merge, and rejects once closed", async (state, reason) => {
    // Moves sent with a refusal are not drawn: nothing moves between these two.
    fetchMock.mockResolvedValueOnce({ state, source, target, moves: [e1] });
    render(<Host />);
    const { outcome } = await ask();
    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveAccessibleName("These two entries cannot be merged");
    expect(screen.getByTestId("merge-confirm-refused")).toHaveTextContent(reason);
    expect(screen.queryByTestId("merge-confirm-btn")).toBeNull();
    expect(screen.queryByTestId("merge-confirm-list")).toBeNull();
    expect(screen.queryByTestId("merge-confirm-warning")).toBeNull();
    expect(screen.queryByRole("button", { name: "Cancel" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    await expect(outcome).rejects.toThrow(`media.mergeSeries refused: ${state}`);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    // Closing an explanation is not a no: the plugin may ask again at once.
    confirmGuards.cooldownMs = 5000;
    fetchMock.mockResolvedValueOnce(preview);
    const { outcome: again } = await ask();
    const cancel = await screen.findByRole("button", { name: "Cancel" });
    confirmGuards.cooldownMs = 0; // this no must not hold back the next test
    fireEvent.click(cancel);
    await expect(again).rejects.toThrow("cancelled");
  });

  it("draws no card for an entry the server no longer knows", async () => {
    fetchMock.mockResolvedValueOnce({ state: "not_found", target });
    render(<Host />);
    const { outcome } = await ask();
    await screen.findByRole("dialog");
    expect(screen.queryByTestId("merge-confirm-from")).toBeNull();
    expect(screen.getByTestId("merge-confirm-into")).toHaveTextContent("Dark (2017)");
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    await expect(outcome).rejects.toThrow("media.mergeSeries refused: not_found");
  });

  it("does not take a state it does not know for a yes", async () => {
    fetchMock.mockResolvedValueOnce({ state: "later_state", source, target, moves: [e1] });
    render(<Host />);
    const { outcome } = await ask();
    expect(await screen.findByTestId("merge-confirm-refused")).toHaveTextContent("Evey cannot merge these two entries.");
    expect(screen.queryByTestId("merge-confirm-btn")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    await expect(outcome).rejects.toThrow("media.mergeSeries refused: later_state");

    // Nor an episode in a state it does not know: that one stays.
    fetchMock.mockResolvedValueOnce({ state: "ok", source, target, moves: [{ ...e1, state: "later_state" }] });
    const { outcome: second } = await ask();
    expect(await screen.findByTestId("merge-confirm-nothing")).toBeInTheDocument();
    expect(screen.getByTestId("merge-confirm-list")).toHaveTextContent("Cannot be moved");
    expect(screen.queryByTestId("merge-confirm-btn")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    await expect(second).resolves.toMatchObject({ skipped: [{ episodeId: "e1", state: "later_state" }] });
  });

  it("offers no merge when every episode stays, and answers with the reasons", async () => {
    const noFile = { ...e2, state: "no_file", size: "0", toPath: "" };
    const outside = { ...e1, state: "outside_library" };
    fetchMock.mockResolvedValueOnce({ ...preview, moves: [e3, e4, noFile, outside] });
    render(<Host />);
    const { outcome } = await ask();
    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveAccessibleName("Nothing to merge");
    expect(screen.getByTestId("merge-confirm-nothing")).toHaveTextContent("No episode can move");
    const list = screen.getByTestId("merge-confirm-list");
    expect(list.querySelectorAll("li")).toHaveLength(4);
    expect(list).toHaveTextContent("No file on the disk");
    expect(list).toHaveTextContent("Outside its library's folders");
    expect(screen.queryByTestId("merge-confirm-btn")).toBeNull();
    expect(screen.queryByTestId("merge-confirm-warning")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    await expect(outcome).resolves.toEqual({
      moved: [],
      skipped: [
        { episodeId: "e3", season: 1, episode: 3, fromPath: e3.fromPath, state: "conflict_episode" },
        { episodeId: "e4", season: 2, episode: 10, fromPath: e4.fromPath, state: "conflict_path" },
        { episodeId: "e2", season: 1, episode: 2, fromPath: e2.fromPath, state: "no_file" },
        { episodeId: "e1", season: 1, episode: 1, fromPath: e1.fromPath, state: "outside_library" },
      ],
      failed: [],
      sourceRemoved: false,
    });
    expect(fetchMock).toHaveBeenCalledTimes(1); // no merge call
  });

  it("rejects with the server's message, without a dialog, when the preview fails", async () => {
    fetchMock.mockRejectedValueOnce(new Error("forbidden"));
    render(<Host />);
    await expect(api.request(ids)).rejects.toThrow("forbidden");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    // The single confirmation is free again.
    fetchMock.mockResolvedValueOnce(preview);
    const { outcome: again } = await ask();
    fireEvent.click(await screen.findByRole("button", { name: "Cancel" }));
    await expect(again).rejects.toThrow("cancelled");
  });

  it("tells the administrator when the merge call fails, then rejects with the same message", async () => {
    fetchMock.mockResolvedValueOnce(preview).mockRejectedValueOnce(new Error("library is being scanned"));
    render(<Host />);
    const { outcome } = await ask();
    let settled = false;
    outcome.then(() => { settled = true; }, () => { settled = true; });
    const yes = await screen.findByTestId("merge-confirm-btn");
    await act(async () => { fireEvent.click(yes); });
    const failed = await screen.findByTestId("merge-confirm-failed");
    expect(failed).toHaveTextContent("The merge did not go through: library is being scanned");
    expect(failed).toHaveAttribute("role", "alert");
    // Nothing left to say yes to, and the plugin waits until this was read.
    expect(screen.queryByTestId("merge-confirm-btn")).toBeNull();
    expect(settled).toBe(false);
    await act(async () => { fireEvent.click(screen.getByRole("button", { name: "Close" })); await outcome.catch(() => {}); });
    await expect(outcome).rejects.toThrow("library is being scanned");
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(fetchMock).toHaveBeenCalledTimes(2); // one merge call, not retried
    // The next dialog starts clean.
    fetchMock.mockResolvedValueOnce(preview);
    const { outcome: again } = await ask();
    await screen.findByTestId("merge-confirm-btn");
    expect(screen.queryByTestId("merge-confirm-failed")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await expect(again).rejects.toThrow("cancelled");
  });

  it("answers the plugin when the page leaves while the failure is shown", async () => {
    fetchMock.mockResolvedValueOnce(preview).mockRejectedValueOnce(new Error("boom"));
    const page = render(<Host />);
    const { outcome } = await ask();
    const yes = await screen.findByTestId("merge-confirm-btn");
    await act(async () => { fireEvent.click(yes); });
    await screen.findByTestId("merge-confirm-failed");
    page.unmount();
    await expect(outcome).rejects.toThrow("boom");
    // And the lock came back.
    fetchMock.mockResolvedValueOnce(preview);
    render(<Host />);
    const { outcome: again } = await ask();
    fireEvent.click(await screen.findByRole("button", { name: "Cancel" }));
    await expect(again).rejects.toThrow("cancelled");
  });

  it("holds the plugin back after a no", async () => {
    confirmGuards.cooldownMs = 150;
    fetchMock.mockResolvedValue(preview);
    render(<Host />);
    const { outcome: first } = await ask();
    fireEvent.click(await screen.findByRole("button", { name: "Cancel" }));
    await expect(first).rejects.toThrow("cancelled");
    await expect(api.request(ids)).rejects.toThrow("a confirmation was just refused");
    expect(fetchMock).toHaveBeenCalledTimes(1); // refused before reading anything
    await act(async () => { await new Promise((r) => setTimeout(r, 200)); }); // the next test asks freely
  });

  it("counts every episode and draws the first 500", async () => {
    const many = Array.from({ length: 620 }, (_, i) => ({ ...e1, episodeId: `e${i}`, episode: i + 1, size: "10" }));
    fetchMock.mockResolvedValueOnce({ ...preview, moves: many });
    render(<Host />);
    const { outcome } = await ask();
    expect(await screen.findByTestId("merge-confirm-summary")).toHaveTextContent("620 files move, 6200 B.");
    expect(screen.getByTestId("merge-confirm-list").querySelectorAll("li")).toHaveLength(501);
    expect(screen.getByTestId("merge-confirm-more")).toHaveTextContent("and 120 more episodes");
    expect(screen.getByRole("button", { name: "Move 620 files" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await expect(outcome).rejects.toThrow("cancelled");
  });

  describe("a file the catalog lists is gone from the disk", () => {
    const SCAN = { url: "/api/v1/libraries/lib-tv/scan", method: "POST" };
    const gone = { ...e2, state: "missing_file", toPath: "" };
    const skippedGone = { episodeId: "e2", season: 1, episode: 2, fromPath: e2.fromPath, state: "missing_file" };
    beforeEach(() => { mergeScan.graceMs = 30; });
    afterEach(() => { mergeScan.graceMs = 1500; });

    it("says so, and offers a scan of the preview's library that answers without merging", async () => {
      fetchMock.mockResolvedValueOnce({ ...preview, libraryId: "lib-tv", moves: [gone, e3] });
      // The scan answers when it ends: the dialog does not wait for it.
      fetchMock.mockReturnValueOnce(new Promise(() => {}));
      render(<Host />);
      const { outcome } = await ask();
      const dialog = await screen.findByRole("dialog");
      expect(dialog).toHaveAccessibleName("Nothing to merge");
      expect(screen.getByTestId("merge-confirm-list")).toHaveTextContent("This file is no longer on the disk");
      const note = screen.getByTestId("merge-confirm-stale");
      expect(note).toHaveTextContent("Evey's catalog is out of date for the files that are no longer on the disk");
      expect(note).toHaveAttribute("data-variant", "info");
      // Not every episode is a duplicate: the trash hint is not for this case.
      expect(screen.queryByTestId("merge-confirm-conflict-hint")).toBeNull();
      expect(screen.queryByTestId("merge-confirm-btn")).toBeNull();
      const scan = screen.getByRole("button", { name: "Scan the library" });
      // A safe action: usable at once, and not drawn as a danger.
      expect(scan).toBeEnabled();
      expect(scan.className).not.toContain("danger");
      await act(async () => { fireEvent.click(scan); await outcome; });
      await expect(outcome).resolves.toEqual({
        moved: [],
        skipped: [skippedGone, { episodeId: "e3", season: 1, episode: 3, fromPath: e3.fromPath, state: "conflict_episode" }],
        failed: [],
        sourceRemoved: false,
        rescan: true,
      });
      expect(fetchMock).toHaveBeenCalledTimes(2); // the preview and the scan, no merge
      expect(fetchMock).toHaveBeenLastCalledWith(SCAN);
      await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    });

    it("is usable before the confirm button is armed", async () => {
      confirmGuards.armDelayMs = 5000;
      fetchMock.mockResolvedValueOnce({ ...preview, libraryId: "lib-tv", moves: [e1, gone] }).mockResolvedValueOnce({});
      render(<Host />);
      const { outcome } = await ask();
      expect(await screen.findByTestId("merge-confirm-btn")).toBeDisabled();
      const scan = screen.getByTestId("merge-confirm-scan-btn");
      expect(scan).toBeEnabled();
      await act(async () => { fireEvent.click(scan); await outcome; });
      await expect(outcome).resolves.toMatchObject({ rescan: true, moved: [] });
    });

    it("keeps the dialog open and says why when the scan is refused", async () => {
      fetchMock.mockResolvedValueOnce({ ...preview, libraryId: "lib-tv", moves: [gone] }).mockRejectedValueOnce(new Error("a scan is already running"));
      render(<Host />);
      const { outcome } = await ask();
      let settled = false;
      outcome.then(() => { settled = true; }, () => { settled = true; });
      await act(async () => { fireEvent.click(await screen.findByTestId("merge-confirm-scan-btn")); });
      const failed = await screen.findByTestId("merge-confirm-scan-failed");
      expect(failed).toHaveTextContent("The scan could not be started: a scan is already running");
      expect(failed).toHaveAttribute("role", "alert");
      expect(screen.getByRole("dialog")).toBeInTheDocument();
      expect(settled).toBe(false);
      // The administrator may try again; this time it starts.
      fetchMock.mockResolvedValueOnce({});
      await act(async () => { fireEvent.click(screen.getByTestId("merge-confirm-scan-btn")); await outcome; });
      await expect(outcome).resolves.toMatchObject({ rescan: true, skipped: [skippedGone] });
      expect(fetchMock).toHaveBeenCalledTimes(3);
      // The refusal does not come back with the next dialog.
      fetchMock.mockResolvedValueOnce({ ...preview, libraryId: "lib-tv", moves: [gone] });
      const again = await ask();
      await screen.findByTestId("merge-confirm-scan-btn");
      expect(screen.queryByTestId("merge-confirm-scan-failed")).toBeNull();
      fireEvent.click(screen.getByRole("button", { name: "Close" }));
      await expect(again.outcome).resolves.toEqual({ moved: [], skipped: [skippedGone], failed: [], sourceRemoved: false });
    });

    it("offers both the scan and the merge when some episodes can move", async () => {
      const both = { ...preview, libraryId: "lib-tv", moves: [e1, gone] };
      fetchMock.mockResolvedValueOnce(both).mockResolvedValueOnce({ moved: [e1], skipped: [gone], sourceRemoved: false });
      render(<Host />);
      let { outcome } = await ask();
      expect(await screen.findByTestId("merge-confirm-stale")).toBeInTheDocument();
      expect(screen.getByTestId("merge-confirm-scan-btn")).toBeInTheDocument();
      expect(screen.getByRole("button", { name: "Cancel" })).toBeInTheDocument();
      // Confirm merges as before: no scan, no rescan in the answer.
      await act(async () => { fireEvent.click(screen.getByTestId("merge-confirm-btn")); await outcome; });
      const merged = await outcome;
      expect(merged).toEqual({
        moved: [{ episodeId: "e1", season: 1, episode: 1, fromPath: e1.fromPath, toPath: e1.toPath }],
        skipped: [skippedGone],
        failed: [],
        sourceRemoved: false,
      });
      expect("rescan" in merged).toBe(false);
      expect(fetchMock).toHaveBeenLastCalledWith({ url: MERGE, method: "POST", data: body });

      // Scan does only the scan: nothing is merged.
      fetchMock.mockReset();
      fetchMock.mockResolvedValueOnce(both).mockResolvedValueOnce({});
      ({ outcome } = await ask());
      await act(async () => { fireEvent.click(await screen.findByTestId("merge-confirm-scan-btn")); await outcome; });
      await expect(outcome).resolves.toEqual({ moved: [], skipped: [skippedGone], failed: [], sourceRemoved: false, rescan: true });
      expect(fetchMock.mock.calls.map(([o]) => (o as { url: string }).url)).toEqual([PREVIEW, SCAN.url]);
    });

    it("offers no scan without a missing file, or without knowing the library", async () => {
      fetchMock.mockResolvedValueOnce({ ...preview, libraryId: "lib-tv" });
      render(<Host />);
      const first = await ask();
      await screen.findByTestId("merge-confirm-btn");
      expect(screen.queryByTestId("merge-confirm-scan-btn")).toBeNull();
      expect(screen.queryByTestId("merge-confirm-stale")).toBeNull();
      fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
      await expect(first.outcome).rejects.toThrow("cancelled");

      fetchMock.mockResolvedValueOnce({ ...preview, moves: [gone] });
      const second = await ask();
      expect(await screen.findByTestId("merge-confirm-nothing")).toBeInTheDocument();
      expect(screen.queryByTestId("merge-confirm-scan-btn")).toBeNull();
      fireEvent.click(screen.getByRole("button", { name: "Close" }));
      await expect(second.outcome).resolves.toMatchObject({ skipped: [skippedGone] });
    });
  });

  it("tells what to do when every episode is already on both sides", async () => {
    fetchMock.mockResolvedValueOnce({ ...preview, libraryId: "lib-tv", moves: [e3, { ...e1, state: "conflict_episode" }] });
    render(<Host />);
    const { outcome } = await ask();
    expect(await screen.findByTestId("merge-confirm-conflict-hint")).toHaveTextContent(
      "These episodes exist in both entries. Put the copy you do not want in the trash from the page that asked, then ask for the merge again.",
    );
    expect(screen.queryByTestId("merge-confirm-scan-btn")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    await expect(outcome).resolves.toMatchObject({ moved: [], skipped: [{ state: "conflict_episode" }, { state: "conflict_episode" }] });

    // Another reason among them: the hint would not be the whole story.
    fetchMock.mockResolvedValueOnce({ ...preview, moves: [e3, e4] });
    const mixed = await ask();
    await screen.findByTestId("merge-confirm-nothing");
    expect(screen.queryByTestId("merge-confirm-conflict-hint")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    await mixed.outcome;
  });

  it("opens one confirmation at a time, a trash one included", async () => {
    fetchMock.mockResolvedValue(preview);
    render(<Host />);
    const { outcome: first } = await ask();
    await expect(api.request(ids)).rejects.toThrow("a confirmation is already open");
    await expect(trashApi.request(["m1"])).rejects.toThrow("a confirmation is already open");
    fireEvent.click(await screen.findByRole("button", { name: "Cancel" }));
    await expect(first).rejects.toThrow("cancelled");
    // And the other way round: a trash dialog holds a merge back.
    fetchMock.mockResolvedValueOnce({ items: [{ id: "m1", state: "ok", title: "Dune", filePath: "/media/Dune.mkv", fileSize: "8000" }] });
    let trash: Promise<unknown> = Promise.resolve();
    await act(async () => { trash = trashApi.request(["m1"]); });
    trash.catch(() => {});
    await screen.findByTestId("trash-confirm-btn");
    await expect(api.request(ids)).rejects.toThrow("a confirmation is already open");
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await expect(trash).rejects.toThrow("cancelled");
  });
});
