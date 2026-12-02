import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";

const fetchMock = vi.fn();
vi.mock("@evey/api", () => ({
  eveyFetch: (opts: { url: string; method: string; data?: unknown }) => fetchMock(opts),
  formatBytes: (b: number | string, locale?: string) => `${b} ${locale?.startsWith("fr") ? "o" : "B"}`,
}));

import { confirmGuards } from "./useHostConfirm";
import { useMergeConfirm } from "./useMergeConfirm";
import { usePurgeConfirm } from "./usePurgeConfirm";
import { useRequestConfirm } from "./useRequestConfirm";
import { useTrashConfirm } from "./useTrashConfirm";

// What the host confirmations share, proven on each: one lock that is
// always given back, an answer that says what really happened, a dialog that
// names who asks, and the two guards against a plugin timing or repeating
// its request.

type Api = { request: (arg: never) => Promise<unknown>; dialog: React.ReactNode };

interface Kind {
  name: string;
  use: (plugin: { id: string; name: string }) => Api;
  arg: unknown;
  /** What the server answers to the read the dialog is built from. */
  loaded: unknown;
  /** What it answers to the action, and what the plugin must then get. */
  done: unknown;
  result: unknown;
  button: string;
  asks: string;
}

const kinds: Kind[] = [
  {
    name: "trash",
    use: (p) => useTrashConfirm(p) as unknown as Api,
    arg: ["m1"],
    loaded: { items: [{ id: "m1", state: "ok", title: "Dune", filePath: "/media/Dune.mkv", fileSize: "8000" }] },
    done: { trashed: [{ id: "m1", trashedPath: "/media/.evey-trash/Dune.mkv" }] },
    result: { trashed: [{ id: "m1", trashedPath: "/media/.evey-trash/Dune.mkv", pending: false }], failed: [] },
    button: "trash-confirm-btn",
    asks: "Librarian asks to remove these files",
  },
  {
    name: "purge",
    use: (p) => usePurgeConfirm(p) as unknown as Api,
    arg: { all: true },
    loaded: { items: [{ trashedPath: "/media/.evey-trash/Dune.mkv", originalPath: "/media/Dune.mkv", size: "8000" }] },
    done: { purgedPaths: ["/media/.evey-trash/Dune.mkv"], freedBytes: "8000" },
    result: { purged: ["/media/.evey-trash/Dune.mkv"], freedBytes: 8000, failed: [] },
    button: "purge-confirm-btn",
    asks: "Librarian asks to empty these files",
  },
  {
    name: "request",
    use: (p) => useRequestConfirm(p) as unknown as Api,
    arg: [{ type: "movie", tmdbId: 603 }],
    loaded: { items: [{ mediaType: "movie", tmdbId: 603, title: "The Matrix", state: "ok" }], matchingAutomations: 1 },
    done: { requested: [{ mediaType: "movie", tmdbId: 603, requestId: "req-1" }] },
    result: { requested: [{ type: "movie", tmdbId: 603, requestId: "req-1" }], skipped: [], failed: [], automations: 1 },
    button: "request-confirm-btn",
    asks: "Librarian asks to request these films",
  },
  {
    name: "merge",
    use: (p) => useMergeConfirm(p) as unknown as Api,
    arg: { from: "s-dup", into: "s-main" },
    loaded: {
      state: "ok",
      source: { id: "s-dup", title: "Dark", year: 2017, folder: "/tv/Dark [dup]", episodes: 1 },
      target: { id: "s-main", title: "Dark", year: 2017, folder: "/tv/Dark", episodes: 9 },
      moves: [{ episodeId: "e1", season: 1, episode: 1, fromPath: "/tv/Dark [dup]/S01E01.mkv", toPath: "/tv/Dark/S01E01.mkv", size: "4000", state: "ok" }],
    },
    done: { moved: [{ episodeId: "e1", season: 1, episode: 1, fromPath: "/tv/Dark [dup]/S01E01.mkv", toPath: "/tv/Dark/S01E01.mkv" }], sourceRemoved: true },
    result: { moved: [{ episodeId: "e1", season: 1, episode: 1, fromPath: "/tv/Dark [dup]/S01E01.mkv", toPath: "/tv/Dark/S01E01.mkv" }], skipped: [], failed: [], sourceRemoved: true },
    button: "merge-confirm-btn",
    asks: "Librarian asks to merge two entries",
  },
];

function deferred<T>() {
  let resolve: (v: T) => void = () => {};
  const promise = new Promise<T>((r) => { resolve = r; });
  return { promise, resolve };
}

/** How a promise stands after a short wait: its value, its error message, or "pending". */
async function state(p: Promise<unknown>, ms = 100): Promise<unknown> {
  return Promise.race([
    p.then((v) => v, (e: Error) => `rejected: ${e.message}`),
    new Promise((r) => setTimeout(() => r("pending"), ms)),
  ]);
}

const wait = (ms: number) => act(async () => { await new Promise((r) => setTimeout(r, ms)); });

describe.each(kinds)("host confirmation lifecycle: $name", (kind) => {
  let api: Api;
  function Host({ plugin = { id: "plg-lib", name: "Librarian" } }: { plugin?: { id: string; name: string } }) {
    api = kind.use(plugin);
    return <>{api.dialog}</>;
  }
  const ask = () => api.request(kind.arg as never);
  async function open() {
    let outcome: Promise<unknown> = Promise.resolve();
    await act(async () => { outcome = ask(); });
    await screen.findByRole("dialog");
    return { outcome };
  }

  beforeEach(() => {
    fetchMock.mockReset();
    confirmGuards.armDelayMs = 0;
    confirmGuards.cooldownMs = 0;
  });
  afterEach(() => {
    confirmGuards.armDelayMs = 1000;
    confirmGuards.cooldownMs = 2000;
  });

  it("names the plugin that asks, from the host's record", async () => {
    fetchMock.mockResolvedValueOnce(kind.loaded);
    render(<Host />);
    const { outcome } = await open();
    expect(screen.getByRole("dialog")).toHaveTextContent(kind.asks);
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await expect(outcome).rejects.toThrow("cancelled");
  });

  it("opens on a plain Cancel that holds the focus without the accent ring", async () => {
    fetchMock.mockResolvedValueOnce(kind.loaded);
    render(<Host />);
    const { outcome } = await open();
    const cancel = screen.getByRole("button", { name: "Cancel" });
    expect(cancel).toHaveFocus();
    expect(cancel.className).toContain("bg-transparent"); // the ghost button, in every dialog
    expect(cancel.className).toContain("focus-visible:outline-[color:var(--text-muted)]!");
    fireEvent.click(cancel);
    await expect(outcome).rejects.toThrow("cancelled");
  });

  it("gives the lock back and answers cancelled when the page leaves while the dialog is loading", async () => {
    const load = deferred<unknown>();
    fetchMock.mockReturnValueOnce(load.promise);
    const first = render(<Host />);
    const outcome = ask();
    outcome.catch(() => {});
    first.unmount();
    await act(async () => { load.resolve(kind.loaded); });
    expect(await state(outcome)).toBe("rejected: cancelled");
    expect(fetchMock).toHaveBeenCalledTimes(1); // nothing ran
    // The single confirmation is free: a new page can ask.
    fetchMock.mockResolvedValueOnce(kind.loaded);
    render(<Host />);
    const again = await open();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await expect(again.outcome).rejects.toThrow("cancelled");
  });

  it("answers with what really happened when the page leaves while the action runs", async () => {
    const action = deferred<unknown>();
    fetchMock.mockResolvedValueOnce(kind.loaded).mockReturnValueOnce(action.promise);
    const page = render(<Host />);
    const { outcome } = await open();
    outcome.catch(() => {});
    fireEvent.click(screen.getByTestId(kind.button));
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2));
    page.unmount();
    expect(await state(outcome, 50)).toBe("pending"); // not "cancelled": the server is doing it
    await act(async () => { action.resolve(kind.done); });
    expect(await state(outcome)).toEqual(kind.result);
    // And the lock came back with the answer.
    fetchMock.mockResolvedValueOnce(kind.loaded);
    render(<Host />);
    const again = await open();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await expect(again.outcome).rejects.toThrow("cancelled");
  });

  it("cancels a pending confirmation when the page turns to another plugin", async () => {
    fetchMock.mockResolvedValueOnce(kind.loaded);
    const page = render(<Host />);
    const { outcome } = await open();
    outcome.catch(() => {});
    page.rerender(<Host plugin={{ id: "plg-other", name: "Other" }} />);
    expect(await state(outcome)).toBe("rejected: cancelled");
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it("keeps the confirm button disabled for a moment after the dialog opens", async () => {
    confirmGuards.armDelayMs = 150;
    fetchMock.mockResolvedValueOnce(kind.loaded).mockResolvedValueOnce(kind.done);
    render(<Host />);
    const { outcome } = await open();
    const yes = screen.getByTestId(kind.button);
    const label = yes.textContent;
    expect(yes).toBeDisabled();
    fireEvent.click(yes);
    expect(fetchMock).toHaveBeenCalledTimes(1); // a click that lands too early does nothing
    expect(screen.getByRole("button", { name: "Cancel" })).toBeEnabled();
    await wait(220);
    expect(yes).toBeEnabled();
    expect(yes.textContent).toBe(label); // same label, same size: nothing shifts
    await act(async () => { fireEvent.click(yes); await outcome; });
    await expect(outcome).resolves.toEqual(kind.result);
  });

  it("refuses to reopen a confirmation right after a no, then allows it again", async () => {
    confirmGuards.cooldownMs = 150;
    fetchMock.mockResolvedValue(kind.loaded);
    render(<Host />);
    const first = await open();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await expect(first.outcome).rejects.toThrow("cancelled");
    await expect(ask()).rejects.toThrow("a confirmation was just refused");
    expect(fetchMock).toHaveBeenCalledTimes(1); // refused before reading anything
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    await wait(220);
    const second = await open();
    confirmGuards.cooldownMs = 0; // this last no must not hold back the next test
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await expect(second.outcome).rejects.toThrow("cancelled");
  });

  // The wait after a no is a duration: a wall clock set back (a time sync,
  // a drifting host) made it last as long as the jump, and the next ask was
  // refused (measured: this file failed under load with the clock going back
  // some 600 ms between two answers).
  it("lets the wait after a no run out even when the wall clock is set back", async () => {
    confirmGuards.cooldownMs = 150;
    fetchMock.mockResolvedValue(kind.loaded);
    render(<Host />);
    const first = await open();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await expect(first.outcome).rejects.toThrow("cancelled");
    const realNow = Date.now.bind(Date);
    const clock = vi.spyOn(Date, "now").mockImplementation(() => realNow() - 60_000);
    try {
      await wait(220);
      const second = await open();
      confirmGuards.cooldownMs = 0;
      fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
      await expect(second.outcome).rejects.toThrow("cancelled");
    } finally {
      clock.mockRestore();
    }
  });
});
