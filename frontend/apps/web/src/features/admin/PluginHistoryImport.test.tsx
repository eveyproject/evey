import { render, screen, fireEvent, within } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { PluginHistoryImport, applyRefusal, formatPosition } from "./PluginHistoryImport";

type MutOpts = { mutation?: { onSuccess?: (...a: unknown[]) => void; onError?: (e: Error) => void } };

const mockSave = vi.fn();
const mockSimulate = vi.fn();
const mockApply = vi.fn();
const mockDiscard = vi.fn();
let applyOpts: MutOpts = {};
let mockMapping: { entries?: Record<string, string>[] } = {};
let mockSourceUsers: Record<string, string>[] | undefined;
let mockStatus: Record<string, unknown> | undefined;
let mockPreview: Record<string, unknown> | undefined;

vi.mock("@evey/api", () => ({
  useAdminPluginServiceListHistoryImportSourceUsers: () => ({
    data: mockSourceUsers ? { users: mockSourceUsers } : undefined,
    isSuccess: !!mockSourceUsers, isFetching: false, error: null, refetch: vi.fn(),
  }),
  useAdminPluginServiceGetHistoryImportMapping: () => ({ data: mockMapping, isLoading: false }),
  useAdminPluginServiceSetHistoryImportMapping: () => ({ mutate: mockSave, isPending: false }),
  useAdminPluginServiceStartHistoryImportPreview: () => ({ mutate: mockSimulate, isPending: false }),
  useAdminPluginServiceGetHistoryImportPreview: () => ({ data: mockPreview }),
  useAdminPluginServiceApplyHistoryImport: (opts: MutOpts) => {
    applyOpts = opts;
    return { mutate: mockApply, isPending: false };
  },
  useAdminPluginServiceDiscardHistoryImportPreview: () => ({ mutate: mockDiscard, isPending: false }),
  useAdminPluginServiceGetHistoryImportStatus: () => ({ data: mockStatus }),
  getAdminPluginServiceGetHistoryImportMappingQueryKey: (id: string) => ["map", id],
  getAdminPluginServiceGetHistoryImportPreviewQueryKey: (id: string) => ["preview", id],
  getAdminPluginServiceGetHistoryImportStatusQueryKey: (id: string) => ["status", id],
  useUserServiceListUsers: () => ({ data: { users: [{ id: "u1", username: "alice" }, { id: "u2", username: "bob" }] } }),
  useUserServiceListAllProfiles: () => ({
    data: { profiles: [
      { id: "p1", userId: "u1", name: "Alice", isDefault: true, avatarPath: "a.png" },
      { id: "p1k", userId: "u1", name: "Kids" },
      { id: "p2", userId: "u2", name: "Bob", isDefault: true },
    ] },
  }),
  apiErrorMessage: (_e: unknown, _t: unknown, fallback: string) => fallback,
}));
vi.mock("@evey/store", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("@/hooks/useDemoMode", () => ({ useDemoLockFor: () => ({ locked: false, lock: {} }) }));
vi.mock("@tanstack/react-query", async (importActual) => {
  const actual = await importActual<typeof import("@tanstack/react-query")>();
  return { ...actual, useQueryClient: () => ({ invalidateQueries: vi.fn(), setQueryData: vi.fn() }) };
});

const SAVED = { entries: [
  { sourceUserId: "s1", sourceUserName: "Mum", userId: "u1", profileId: "p1" },
  { sourceUserId: "s2", sourceUserName: "Dad", userId: "u2", profileId: "p2" },
] };

function readyPreview(): Record<string, unknown> {
  return {
    ready: true,
    previewId: "pv1",
    expiresAt: new Date(Date.now() + 3600_000).toISOString(),
    changes: 4,
    positionsReplaced: 1,
    users: [
      {
        sourceUserId: "s1", sourceUserName: "Mum", userName: "alice", profileName: "Alice",
        newlyWatched: 2, alreadyWatched: 5, positionsNew: 1, positionsReplaced: 1, positionsKept: 3,
        playCountsRaised: 0, unmatched: 1, ignored: 0, changes: 4,
        items: [
          { mediaItemId: "m1", kind: "movie", title: "Some Film", change: "watched" },
          {
            mediaItemId: "m2", kind: "episode", seriesTitle: "Some Show", title: "Pilot", season: 1, episode: 2,
            change: "position_replaced", eveyPositionMs: "600000", finalPositionMs: "3725000",
          },
        ],
        unmatchedItems: [{ kind: "movie", title: "Lost Film", year: 1999 }],
        languagesChange: true, sourceAudioLanguage: "fr", sourceSubtitleLanguage: "en", profileSubtitleLanguage: "de",
        matchedByFile: 5, matchedByIds: 2, matchedByTitle: 1, divergentIds: 1,
        divergentItems: [
          { mediaItemId: "m1", kind: "movie", title: "Some Film", sourceTitle: "Another Film", sourceIds: { tmdb: "2" }, eveyIds: { tmdb: "1" } },
        ],
      },
      {
        sourceUserId: "s2", sourceUserName: "Dad", userName: "bob", profileName: "Bob",
        newlyWatched: 1, positionsReplaced: 0, changes: 1, items: [],
      },
    ],
  };
}

function withReadyPreview() {
  mockMapping = SAVED;
  mockStatus = { phase: "preview_ready", previewId: "pv1" };
  mockPreview = readyPreview();
}

describe("PluginHistoryImport", () => {
  beforeEach(() => {
    for (const m of [mockSave, mockSimulate, mockApply, mockDiscard]) m.mockReset();
    mockMapping = { entries: [] };
    mockSourceUsers = [{ id: "s1", name: "Mum" }, { id: "s2", name: "Dad" }, { id: "s3", name: "Guest" }];
    mockStatus = { neverRun: true };
    mockPreview = { ready: false };
  });

  it("saves only the mapped rows of the table", () => {
    render(<PluginHistoryImport pluginId="bridge" />);
    expect(screen.getByTestId("history-mapping-table")).toBeInTheDocument();
    fireEvent.change(screen.getByTestId("history-user-s1"), { target: { value: "u1" } });
    expect((screen.getByTestId("history-profile-s1") as HTMLSelectElement).value).toBe("p1");
    fireEvent.change(screen.getByTestId("history-profile-s1"), { target: { value: "p1k" } });
    fireEvent.change(screen.getByTestId("history-user-s3"), { target: { value: "u2" } });
    fireEvent.click(screen.getByTestId("history-save"));
    expect(mockSave).toHaveBeenCalledWith({
      pluginId: "bridge",
      data: { entries: [
        { sourceUserId: "s1", sourceUserName: "Mum", userId: "u1", profileId: "p1k" },
        { sourceUserId: "s3", sourceUserName: "Guest", userId: "u2", profileId: "p2" },
      ] },
    });
  });

  it("keeps a mapped user the server no longer lists", () => {
    mockMapping = { entries: [{ sourceUserId: "old", sourceUserName: "Gone", userId: "u1", profileId: "p1" }] };
    render(<PluginHistoryImport pluginId="bridge" />);
    expect(screen.getByTestId("history-row-old")).toHaveTextContent("no longer listed");
  });

  it("simulate needs a saved mapping, then starts the preview", () => {
    const { unmount } = render(<PluginHistoryImport pluginId="bridge" />);
    expect((screen.getByTestId("history-simulate") as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByTestId("history-simulate-hint")).toHaveTextContent("Map at least one user");
    expect(screen.getByTestId("history-never-run")).toBeInTheDocument();
    unmount();

    mockMapping = SAVED;
    render(<PluginHistoryImport pluginId="bridge" />);
    const simulate = screen.getByTestId("history-simulate") as HTMLButtonElement;
    expect(simulate.disabled).toBe(false);
    fireEvent.click(simulate);
    expect(mockSimulate).toHaveBeenCalledWith({ pluginId: "bridge", data: {} });
    fireEvent.change(screen.getByTestId("history-user-s3"), { target: { value: "u2" } });
    expect(simulate.disabled).toBe(true);
    expect(screen.getByTestId("history-simulate-hint")).toHaveTextContent("Save the mapping first");
  });

  it("shows the progress while the simulation reads the source", () => {
    mockMapping = SAVED;
    mockStatus = { phase: "previewing", running: true, usersDone: 1, usersTotal: 2, currentSourceUser: "Dad", received: 500 };
    mockPreview = readyPreview();
    render(<PluginHistoryImport pluginId="bridge" />);
    expect(screen.getByTestId("history-progress")).toHaveTextContent("1 of 2");
    expect(screen.getByTestId("history-progress")).toHaveTextContent("Dad");
    expect((screen.getByTestId("history-simulate") as HTMLButtonElement).disabled).toBe(true);
    // An older preview is not offered while a new one is being built.
    expect(screen.queryByTestId("history-preview")).toBeNull();
  });

  it("shows the preview per user with replaced positions highlighted", () => {
    withReadyPreview();
    render(<PluginHistoryImport pluginId="bridge" />);
    expect(screen.getByTestId("history-preview-totals")).toHaveTextContent("4 watch states would be written, 1 resume positions replaced");
    expect(screen.getByTestId("history-preview-expires")).toBeInTheDocument();
    const mum = screen.getByTestId("history-preview-user-s1");
    expect(mum).toHaveTextContent("to alice - Alice");
    expect(within(mum).getByTestId("history-count-watched-s1")).toHaveTextContent("2");
    expect(within(mum).getByTestId("history-count-kept-s1")).toHaveTextContent("3");
    expect(within(mum).getByTestId("history-count-replaced-s1").dataset.highlight).toBe("true");
    expect(screen.getByTestId("history-count-replaced-s2").dataset.highlight).toBeUndefined();
    const items = within(mum).getByTestId("history-items-s1");
    expect(items).toHaveTextContent("Some Film");
    const replaced = items.querySelector('[data-change="position_replaced"]');
    expect(replaced).toHaveTextContent("Some Show - S01E02 - Pilot");
    expect(replaced).toHaveTextContent("resume at 10:00 replaced by 1:02:05");
    expect(within(mum).getByTestId("history-unmatched-s1")).toHaveTextContent("Lost Film (1999)");
    expect(screen.queryByTestId("history-report")).toBeNull();
  });

  it("tells how records were matched and lists the ids that disagree with Evey", () => {
    withReadyPreview();
    render(<PluginHistoryImport pluginId="bridge" />);
    const mum = screen.getByTestId("history-preview-user-s1");
    expect(within(mum).getByTestId("history-match-methods-s1")).toHaveTextContent("Matched by file: 5, by ids: 2, by title and year: 1");
    const div = within(mum).getByTestId("history-divergent-s1");
    expect(div).toHaveTextContent("Some Film");
    expect(div).toHaveTextContent("source: Another Film (tmdb 2), Evey: tmdb 1");
    expect(screen.queryByTestId("history-divergent-s2")).toBeNull();
  });

  it("applies the preview id with the excluded users", () => {
    withReadyPreview();
    render(<PluginHistoryImport pluginId="bridge" />);
    fireEvent.click(screen.getByTestId("history-include-s2"));
    expect(screen.getByTestId("history-preview-user-s2")).toHaveTextContent("excluded");
    fireEvent.click(screen.getByTestId("history-apply"));
    expect(mockApply).toHaveBeenCalledWith({
      pluginId: "bridge",
      data: { previewId: "pv1", excludedSourceUserIds: ["s2"], languageSourceUserIds: [] },
    });
    fireEvent.click(screen.getByTestId("history-include-s1"));
    expect((screen.getByTestId("history-apply") as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByTestId("history-apply-hint")).toBeInTheDocument();
  });

  it("shows the source picture, an initials fallback, the languages and the profile picture", () => {
    mockMapping = SAVED;
    mockSourceUsers = [
      { id: "s1", name: "Mum", avatarDataUrl: "data:image/png;base64,AAAA", audioLanguage: "fr", subtitleLanguage: "en", subtitleMode: "Always" },
      { id: "s2", name: "Dad" },
    ];
    render(<PluginHistoryImport pluginId="bridge" />);
    const img = screen.getByTestId("history-source-avatar-s1").querySelector("img")!;
    expect(img.getAttribute("src")).toBe("data:image/png;base64,AAAA");
    expect(screen.getByTestId("history-source-avatar-s2").querySelector("img")).toBeNull();
    expect(screen.getByTestId("history-source-avatar-s2")).toHaveTextContent("D");
    expect(screen.getByTestId("history-languages-s1")).toHaveTextContent("Audio French - Subtitles English - mode Always");
    expect(screen.queryByTestId("history-languages-s2")).toBeNull();
    expect(screen.getByTestId("history-profile-avatar-s1").querySelector("img")!.getAttribute("src")).toBe("/api/v1/profiles/p1/avatar");
    expect(screen.getByTestId("history-profile-avatar-s2")).toHaveTextContent("B");
  });

  it("pre-selects a suggestion, marks it, and saves it only on Save", () => {
    mockSourceUsers = [{ id: "s3", name: "Guest", suggestedUserId: "u2", suggestedProfileId: "p2" }, { id: "s4", name: "Zed" }];
    render(<PluginHistoryImport pluginId="bridge" />);
    expect((screen.getByTestId("history-user-s3") as HTMLSelectElement).value).toBe("u2");
    expect((screen.getByTestId("history-profile-s3") as HTMLSelectElement).value).toBe("p2");
    expect(screen.getByTestId("history-suggested-s3")).toBeInTheDocument();
    expect(screen.queryByTestId("history-suggested-s4")).toBeNull();
    expect(mockSave).not.toHaveBeenCalled();
    fireEvent.click(screen.getByTestId("history-save"));
    expect(mockSave).toHaveBeenCalledWith({
      pluginId: "bridge",
      data: { entries: [{ sourceUserId: "s3", sourceUserName: "Guest", userId: "u2", profileId: "p2" }] },
    });
    fireEvent.change(screen.getByTestId("history-user-s3"), { target: { value: "u1" } });
    expect(screen.queryByTestId("history-suggested-s3")).toBeNull();
  });

  it("does not suggest over a saved mapping", () => {
    mockMapping = { entries: [{ sourceUserId: "s3", sourceUserName: "Guest", userId: "u1", profileId: "p1" }] };
    mockSourceUsers = [{ id: "s3", name: "Guest", suggestedUserId: "u2", suggestedProfileId: "p2" }];
    render(<PluginHistoryImport pluginId="bridge" />);
    expect((screen.getByTestId("history-user-s3") as HTMLSelectElement).value).toBe("u1");
    expect(screen.queryByTestId("history-suggested-s3")).toBeNull();
  });

  it("offers the language checkbox only when the languages change and sends the checked ids", () => {
    withReadyPreview();
    render(<PluginHistoryImport pluginId="bridge" />);
    expect(screen.getByTestId("history-languages-change-s1")).toHaveTextContent(
      "Languages: audio: profile none -> source French, subtitles: profile German -> source English",
    );
    expect(screen.queryByTestId("history-languages-change-s2")).toBeNull();
    const box = screen.getByTestId("history-apply-languages-s1") as HTMLInputElement;
    expect(box.checked).toBe(false);
    fireEvent.click(box);
    fireEvent.click(screen.getByTestId("history-apply"));
    expect(mockApply).toHaveBeenLastCalledWith({
      pluginId: "bridge",
      data: { previewId: "pv1", excludedSourceUserIds: [], languageSourceUserIds: ["s1"] },
    });
  });

  it("never sends the languages of an excluded user", () => {
    withReadyPreview();
    render(<PluginHistoryImport pluginId="bridge" />);
    fireEvent.click(screen.getByTestId("history-apply-languages-s1"));
    fireEvent.click(screen.getByTestId("history-include-s1"));
    fireEvent.click(screen.getByTestId("history-apply"));
    expect(mockApply).toHaveBeenLastCalledWith({
      pluginId: "bridge",
      data: { previewId: "pv1", excludedSourceUserIds: ["s1"], languageSourceUserIds: [] },
    });
  });

  it("discards the preview", () => {
    withReadyPreview();
    render(<PluginHistoryImport pluginId="bridge" />);
    fireEvent.click(screen.getByTestId("history-discard"));
    expect(mockDiscard).toHaveBeenCalledWith({ pluginId: "bridge" });
  });

  it.each([
    ["preview_expired", "This simulation expired"],
    ["preview_stale", "Watch states changed in Evey since the simulation"],
    ["preview_missing", "This simulation no longer exists"],
    ["mapping_changed", "The mapping changed since the simulation"],
  ])("a refused apply (%s) explains why and offers to simulate again", (reason, text) => {
    withReadyPreview();
    mockApply.mockImplementation(() =>
      applyOpts.mutation?.onError?.(new Error(`rpc error: code = FailedPrecondition desc = ${reason}`)),
    );
    render(<PluginHistoryImport pluginId="bridge" />);
    fireEvent.click(screen.getByTestId("history-apply"));
    expect(screen.getByTestId("history-refusal")).toHaveTextContent(text);
    fireEvent.click(screen.getByTestId("history-simulate-again"));
    expect(mockSimulate).toHaveBeenCalledWith({ pluginId: "bridge", data: {} });
  });

  it("flags a preview past its expiry time", () => {
    withReadyPreview();
    mockPreview = { ...readyPreview(), expiresAt: new Date(Date.now() - 1000).toISOString() };
    render(<PluginHistoryImport pluginId="bridge" />);
    expect(screen.getByTestId("history-preview-expired")).toHaveTextContent("This simulation expired");
    expect(screen.queryByTestId("history-preview-expires")).toBeNull();
  });

  it("the applied report renders the counts, the misses and the skipped users", () => {
    mockStatus = {
      phase: "applied",
      startedAt: new Date(0).toISOString(), finishedAt: new Date(1000).toISOString(),
      imported: 12, unmatched: 3, ignored: 4,
      unmatchedItems: [{ sourceUserName: "Mum", kind: "episode", title: "Some Show", year: 2010, season: 1, episode: 2 }],
      skippedUsers: [{ sourceUserId: "s9", sourceUserName: "Guest", records: 7 }],
      errors: ["Dad: timeout"],
    };
    render(<PluginHistoryImport pluginId="bridge" />);
    expect(screen.getByTestId("history-imported")).toHaveTextContent("12");
    expect(screen.getByTestId("history-unmatched")).toHaveTextContent("3");
    expect(screen.getByTestId("history-ignored")).toHaveTextContent("4");
    expect(screen.getByTestId("history-unmatched-list")).toHaveTextContent("Some Show (2010) S01E02");
    expect(screen.getByTestId("history-skipped")).toHaveTextContent("Guest: 7 records");
    expect(screen.getByTestId("history-errors")).toHaveTextContent("Dad: timeout");
  });
});

describe("history import helpers", () => {
  it("reads the refusal reason out of the error text", () => {
    expect(applyRefusal(new Error("rpc error: code = FailedPrecondition desc = preview_stale"))).toBe("preview_stale");
    expect(applyRefusal({ message: "x", errorCode: "mapping_changed" })).toBe("mapping_changed");
    expect(applyRefusal(new Error("boom"))).toBeNull();
    expect(applyRefusal(null)).toBeNull();
  });

  it("formats positions as a clock", () => {
    expect(formatPosition("0")).toBe("0:00");
    expect(formatPosition("65000")).toBe("1:05");
    expect(formatPosition(3725000)).toBe("1:02:05");
  });
});
