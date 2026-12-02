import { describe, it, expect, vi, beforeEach } from "vitest";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { RequestItem, RequestOutcome } from "@evey/client";

const fetchMock = vi.fn();
vi.mock("@evey/api", () => ({
  eveyFetch: (opts: { url: string; method: string; data?: unknown }) => fetchMock(opts),
  formatBytes: (b: number | string, locale?: string) => `${b} ${locale?.startsWith("fr") ? "o" : "B"}`,
}));

import { confirmGuards } from "./useHostConfirm";
import { useRequestConfirm } from "./useRequestConfirm";
import { useTrashConfirm } from "./useTrashConfirm";

let api: ReturnType<typeof useRequestConfirm>;
let trashApi: ReturnType<typeof useTrashConfirm>;
function Host() {
  api = useRequestConfirm({ id: "plg-lib", name: "Librarian" });
  trashApi = useTrashConfirm({ id: "plg-lib", name: "Librarian" });
  return <>{api.dialog}{trashApi.dialog}</>;
}

const PREVIEW = "/api/v1/admin/media-requests/missing/preview";
const CREATE = "/api/v1/admin/media-requests/missing";
const asked: RequestItem[] = [{ type: "movie", tmdbId: 603 }, { type: "movie", tmdbId: 604 }, { type: "movie", tmdbId: 605 }, { type: "movie", tmdbId: 9 }];
// What the server resolved: two films to request, one already asked, one unknown.
const preview = (matchingAutomations: number) => ({
  items: [
    { mediaType: "movie", tmdbId: 603, title: "The Matrix", year: 1999, posterUrl: "https://image.tmdb.org/t/p/w500/m.jpg", state: "ok" },
    { mediaType: "movie", tmdbId: 604, title: "The Matrix Reloaded", year: 2003, posterUrl: "", state: "ok" },
    { mediaType: "movie", tmdbId: 605, title: "The Matrix Revolutions", year: 2003, posterUrl: "", state: "already_requested" },
    { mediaType: "movie", tmdbId: 9, state: "unknown" },
  ],
  matchingAutomations,
});
const none: RequestOutcome = { requested: [], skipped: [], failed: [], automations: 0 };

// Wrapped: an async function returning the promise itself would wait for the answer.
async function open(items = asked): Promise<{ outcome: Promise<RequestOutcome> }> {
  render(<Host />);
  let outcome: Promise<RequestOutcome> = Promise.resolve(none);
  await act(async () => { outcome = api.request(items); });
  return { outcome };
}

describe("useRequestConfirm", () => {
  beforeEach(() => { fetchMock.mockReset(); confirmGuards.armDelayMs = 0; confirmGuards.cooldownMs = 0; });

  it("shows the server's resolution of each film and requests nothing on cancel", async () => {
    fetchMock.mockResolvedValueOnce(preview(1));
    const { outcome } = await open();
    expect(fetchMock).toHaveBeenCalledWith({
      url: PREVIEW,
      method: "POST",
      data: { items: [{ mediaType: "movie", tmdbId: 603 }, { mediaType: "movie", tmdbId: 604 }, { mediaType: "movie", tmdbId: 605 }, { mediaType: "movie", tmdbId: 9 }] },
    });
    expect(await screen.findByText("The Matrix (1999)")).toBeInTheDocument();
    expect(screen.getByRole("dialog")).toHaveAccessibleName("Request 2 films?");
    expect(screen.getByAltText("The Matrix")).toHaveAttribute("src", "https://image.tmdb.org/t/p/w500/m.jpg");
    expect(screen.queryByTestId("request-confirm-no-automation")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await expect(outcome).rejects.toThrow("cancelled");
    expect(fetchMock).toHaveBeenCalledTimes(1); // the preview, no creation
  });

  it("greys the films it will leave out, each with its reason", async () => {
    fetchMock.mockResolvedValueOnce(preview(1));
    const { outcome } = await open();
    const rows = (await screen.findByTestId("request-confirm-list")).querySelectorAll("li");
    expect(rows).toHaveLength(4);
    expect(rows[0]).toHaveAttribute("data-state", "ok");
    expect(rows[0].className).not.toContain("opacity-50");
    expect(rows[2]).toHaveAttribute("data-state", "already_requested");
    expect(rows[2].className).toContain("opacity-50");
    expect(rows[2]).toHaveTextContent("Already requested");
    expect(rows[3]).toHaveTextContent("TMDB 9");
    expect(rows[3]).toHaveTextContent("Unknown title");
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await expect(outcome).rejects.toThrow("cancelled");
  });

  it("warns that nothing will forward the requests when no automation matches, and still lets them through", async () => {
    fetchMock.mockResolvedValueOnce(preview(0)).mockResolvedValueOnce({ requested: [{ mediaType: "movie", tmdbId: 603, requestId: "req-1" }, { mediaType: "movie", tmdbId: 604, requestId: "req-2" }] });
    const { outcome } = await open();
    const warning = await screen.findByTestId("request-confirm-no-automation");
    expect(warning).toHaveTextContent("nothing will forward them");
    expect(warning).toHaveTextContent("Automations");
    const yes = screen.getByRole("button", { name: "Request 2 films" });
    expect(yes).toBeEnabled();
    await act(async () => { fireEvent.click(yes); await outcome; });
    await expect(outcome).resolves.toMatchObject({ automations: 0, requested: [{ tmdbId: 603 }, { tmdbId: 604 }] });
  });

  it("on yes, posts once the films shown as requestable and reports the rest as skipped", async () => {
    fetchMock.mockResolvedValueOnce(preview(2)).mockResolvedValueOnce({
      requested: [{ mediaType: "movie", tmdbId: 603, requestId: "req-1" }],
      // Requested by someone else between the preview and the yes.
      skipped: [{ mediaType: "movie", tmdbId: 604, reason: "already_requested" }],
    });
    const { outcome } = await open();
    const yes = await screen.findByTestId("request-confirm-btn");
    await act(async () => { fireEvent.click(yes); await outcome; });
    await expect(outcome).resolves.toEqual({
      requested: [{ type: "movie", tmdbId: 603, requestId: "req-1" }],
      skipped: [
        { type: "movie", tmdbId: 605, reason: "already_requested" },
        { type: "movie", tmdbId: 9, reason: "unknown" },
        { type: "movie", tmdbId: 604, reason: "already_requested" },
      ],
      failed: [],
      automations: 2,
    });
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(fetchMock).toHaveBeenLastCalledWith({ url: CREATE, method: "POST", data: { items: [{ mediaType: "movie", tmdbId: 603 }, { mediaType: "movie", tmdbId: 604 }] } });
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it("reports every film as failed when the creation call itself fails", async () => {
    fetchMock.mockResolvedValueOnce(preview(1)).mockRejectedValueOnce(new Error("forbidden"));
    const { outcome } = await open();
    const yes = await screen.findByTestId("request-confirm-btn");
    await act(async () => { fireEvent.click(yes); await outcome; });
    await expect(outcome).resolves.toMatchObject({
      requested: [],
      failed: [{ type: "movie", tmdbId: 603, message: "forbidden" }, { type: "movie", tmdbId: 604, message: "forbidden" }],
    });
  });

  it("offers only to close when no film can be requested, and answers with the reasons", async () => {
    fetchMock.mockResolvedValueOnce({ items: [{ mediaType: "movie", tmdbId: 605, title: "The Matrix Revolutions", state: "in_library" }], matchingAutomations: 0 });
    const { outcome } = await open([{ type: "movie", tmdbId: 605 }]);
    expect(await screen.findByTestId("request-confirm-nothing")).toBeInTheDocument();
    expect(screen.getByRole("dialog")).toHaveAccessibleName("No film to request");
    expect(screen.getByTestId("request-confirm-list")).toHaveTextContent("Already in the library");
    expect(screen.queryByTestId("request-confirm-btn")).not.toBeInTheDocument();
    expect(screen.queryByTestId("request-confirm-no-automation")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    await expect(outcome).resolves.toEqual({ requested: [], skipped: [{ type: "movie", tmdbId: 605, reason: "in_library" }], failed: [], automations: 0 });
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it("says a film could not be looked up, which asking again may fix", async () => {
    fetchMock
      .mockResolvedValueOnce({ items: [preview(1).items[0], { mediaType: "movie", tmdbId: 77, state: "lookup_failed" }], matchingAutomations: 1 })
      .mockResolvedValueOnce({ skipped: [{ mediaType: "movie", tmdbId: 603, reason: "lookup_failed" }] });
    const { outcome } = await open([{ type: "movie", tmdbId: 603 }, { type: "movie", tmdbId: 77 }]);
    const rows = (await screen.findByTestId("request-confirm-list")).querySelectorAll("li");
    expect(rows[1]).toHaveAttribute("data-state", "lookup_failed");
    expect(rows[1]).toHaveTextContent("TMDB 77");
    expect(rows[1]).toHaveTextContent("Could not be looked up, try again");
    const yes = screen.getByTestId("request-confirm-btn");
    await act(async () => { fireEvent.click(yes); await outcome; });
    await expect(outcome).resolves.toMatchObject({
      requested: [],
      skipped: [{ type: "movie", tmdbId: 77, reason: "lookup_failed" }, { type: "movie", tmdbId: 603, reason: "lookup_failed" }],
    });
  });

  it("rejects without a dialog when the server refuses the preview", async () => {
    fetchMock.mockRejectedValueOnce(new Error("Only movies can be requested this way for now"));
    render(<Host />);
    await expect(api.request(asked)).rejects.toThrow("Only movies");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("shares the single confirmation with trash and purge", async () => {
    fetchMock.mockResolvedValue(preview(1));
    const { outcome: first } = await open();
    await expect(api.request(asked)).rejects.toThrow("a confirmation is already open");
    await expect(trashApi.request(["m1"])).rejects.toThrow("a confirmation is already open");
    fireEvent.click(await screen.findByRole("button", { name: "Cancel" }));
    await expect(first).rejects.toThrow("cancelled");
    // The slot is free again.
    let second: Promise<RequestOutcome> = Promise.resolve(none);
    await act(async () => { second = api.request(asked); });
    fireEvent.click(await screen.findByRole("button", { name: "Cancel" }));
    await expect(second).rejects.toThrow("cancelled");
  });
});
