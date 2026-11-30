import { render, screen, fireEvent, within } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { HistoryImportScope, PluginHistoryImport, applyRefusal, formatPosition } from "./PluginHistoryImport";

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
let mockLan: Record<string, unknown> | undefined;
// Every query hook records the (plugin, source) it was asked for.
const queryArgs: [string, string, string][] = [];
const q = (name: string, id: string, src: string) => queryArgs.push([name, id, src]);

vi.mock("@evey/api", () => ({
  // The list answers only once the component enables the query, like react-query.
  useAdminPluginServiceListHistoryImportSourceUsers: (id: string, src: string, opts?: { query?: { enabled?: boolean } }) => {
    q("users", id, src);
    const on = !!opts?.query?.enabled && !!mockSourceUsers;
    return { data: on ? { users: mockSourceUsers } : undefined, isSuccess: on, isFetching: false, error: null, refetch: vi.fn() };
  },
  useAdminPluginServiceGetHistoryImportMapping: (id: string, src: string) => {
    q("mapping", id, src);
    return { data: mockMapping, isLoading: false };
  },
  useAdminPluginServiceSetHistoryImportMapping: () => ({ mutate: mockSave, isPending: false }),
  useAdminPluginServiceStartHistoryImportPreview: () => ({ mutate: mockSimulate, isPending: false }),
  useAdminPluginServiceGetHistoryImportPreview: (id: string, src: string) => {
    q("preview", id, src);
    return { data: mockPreview };
  },
  useAdminPluginServiceApplyHistoryImport: (opts: MutOpts) => {
    applyOpts = opts;
    return { mutate: mockApply, isPending: false };
  },
  useAdminPluginServiceDiscardHistoryImportPreview: () => ({ mutate: mockDiscard, isPending: false }),
  useAdminPluginServiceGetHistoryImportStatus: (id: string, src: string) => {
    q("status", id, src);
    return { data: mockStatus };
  },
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
    mockLan = { permissionDeclared: true, granted: true };
  });

  it("saves only the mapped rows of the table", () => {
    render(<PluginHistoryImport pluginId="bridge" sourceId="src-1" granted={!!mockLan?.granted} />);
    expect(screen.getByTestId("history-mapping-table")).toBeInTheDocument();
    fireEvent.change(screen.getByTestId("history-user-s1"), { target: { value: "u1" } });
    expect((screen.getByTestId("history-profile-s1") as HTMLSelectElement).value).toBe("p1");
    fireEvent.change(screen.getByTestId("history-profile-s1"), { target: { value: "p1k" } });
    fireEvent.change(screen.getByTestId("history-user-s3"), { target: { value: "u2" } });
    fireEvent.click(screen.getByTestId("history-save"));
    expect(mockSave).toHaveBeenCalledWith({
      pluginId: "bridge",
      sourceId: "src-1",
      data: { entries: [
        { sourceUserId: "s1", sourceUserName: "Mum", userId: "u1", profileId: "p1k" },
        { sourceUserId: "s3", sourceUserName: "Guest", userId: "u2", profileId: "p2" },
      ] },
    });
  });

  it("asks every query for the source it shows", () => {
    queryArgs.length = 0;
    render(<PluginHistoryImport pluginId="bridge" sourceId="src-9" granted />);
    expect(queryArgs.length).toBeGreaterThanOrEqual(4);
    for (const [, id, src] of queryArgs) {
      expect(id).toBe("bridge");
      expect(src).toBe("src-9");
    }
    expect(new Set(queryArgs.map((a) => a[0]))).toEqual(new Set(["users", "mapping", "preview", "status"]));
  });

  it("keeps a mapped user the server no longer lists", () => {
    mockMapping = { entries: [{ sourceUserId: "old", sourceUserName: "Gone", userId: "u1", profileId: "p1" }] };
    render(<PluginHistoryImport pluginId="bridge" sourceId="src-1" granted={!!mockLan?.granted} />);
    expect(screen.getByTestId("history-row-old")).toHaveTextContent("no longer listed");
  });

  it("simulate needs a saved mapping, then starts the preview", () => {
    const { unmount } = render(<PluginHistoryImport pluginId="bridge" sourceId="src-1" granted={!!mockLan?.granted} />);
    expect((screen.getByTestId("history-simulate") as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByTestId("history-simulate-hint")).toHaveTextContent("Map at least one user");
    expect(screen.queryByTestId("history-report")).toBeNull();
    expect(screen.queryByText("No import has run yet.")).toBeNull();
    unmount();

    mockMapping = SAVED;
    render(<PluginHistoryImport pluginId="bridge" sourceId="src-1" granted={!!mockLan?.granted} />);
    const simulate = screen.getByTestId("history-simulate") as HTMLButtonElement;
    expect(simulate.disabled).toBe(false);
    fireEvent.click(simulate);
    expect(mockSimulate).toHaveBeenCalledWith({ pluginId: "bridge", sourceId: "src-1", data: {} });
    fireEvent.change(screen.getByTestId("history-user-s3"), { target: { value: "u2" } });
    expect(simulate.disabled).toBe(true);
    expect(screen.getByTestId("history-simulate-hint")).toHaveTextContent("Save the mapping first");
  });

  it("shows the progress while the simulation reads the source", () => {
    mockMapping = SAVED;
    mockStatus = { phase: "previewing", running: true, usersDone: 1, usersTotal: 2, currentSourceUser: "Dad", received: 500 };
    mockPreview = readyPreview();
    render(<PluginHistoryImport pluginId="bridge" sourceId="src-1" granted={!!mockLan?.granted} />);
    expect(screen.getByTestId("history-progress")).toHaveTextContent("1 of 2");
    expect(screen.getByTestId("history-progress")).toHaveTextContent("Dad");
    expect((screen.getByTestId("history-simulate") as HTMLButtonElement).disabled).toBe(true);
    // An older preview is not offered while a new one is being built.
    expect(screen.queryByTestId("history-preview")).toBeNull();
  });

  it("shows the preview per user with replaced positions highlighted", () => {
    withReadyPreview();
    render(<PluginHistoryImport pluginId="bridge" sourceId="src-1" granted={!!mockLan?.granted} />);
    expect(screen.getByTestId("history-preview-totals")).toHaveTextContent(
      "2 users: 3 titles become watched, 1 resume point added, 1 resume point replaced, nothing is unwatched.",
    );
    expect(screen.getByTestId("history-preview-expires")).toBeInTheDocument();
    const mum = screen.getByTestId("history-preview-user-s1");
    // The profile name matches the user name but for its case: shown once.
    expect(within(mum).getByTestId("history-user-header-s1")).toHaveTextContent(/^MMum->Aalice$/);
    expect(within(mum).getByTestId("history-user-summary-s1")).toHaveTextContent(
      "2 titles become watched, 1 resume point added, 1 resume point replaced, 5 already up to date.",
    );
    expect(within(mum).getByTestId("history-part-s1-positionsReplaced").dataset.highlight).toBe("true");
    expect(within(mum).getByTestId("history-part-s1-newlyWatched").dataset.highlight).toBeUndefined();
    expect(within(mum).getByTestId("history-count-watched-s1")).toHaveTextContent("2");
    expect(within(mum).getByTestId("history-count-kept-s1")).toHaveTextContent("3");
    expect(within(mum).getByTestId("history-count-replaced-s1").dataset.highlight).toBe("true");
    // Zero counters are not listed in the details.
    expect(screen.queryByTestId("history-count-replaced-s2")).toBeNull();
    expect(screen.queryByTestId("history-count-ignored-s1")).toBeNull();
    const items = within(mum).getByTestId("history-items-s1");
    expect(items).toHaveTextContent("Some Film");
    const replaced = items.querySelector('[data-change="position_replaced"]');
    expect(replaced).toHaveTextContent("S01E02 - Pilot");
    expect(replaced).toHaveTextContent("resume at 10:00 replaced by 1:02:05");
    expect(within(mum).getByTestId("history-unmatched-s1")).toHaveTextContent("Lost Film (1999)");
    expect(screen.queryByTestId("history-report")).toBeNull();
  });

  it("tells how records were matched and lists the ids that disagree with Evey", () => {
    withReadyPreview();
    render(<PluginHistoryImport pluginId="bridge" sourceId="src-1" granted={!!mockLan?.granted} />);
    const mum = screen.getByTestId("history-preview-user-s1");
    expect(within(mum).getByTestId("history-match-methods-s1")).toHaveTextContent("Matched by file: 5, by ids: 2, by title and year: 1");
    const div = within(mum).getByTestId("history-divergent-s1");
    expect(div).toHaveTextContent("Some Film");
    expect(div).toHaveTextContent("Some Film: the source says Another Film (tmdb 2), Evey keeps tmdb 1");
    expect(screen.queryByTestId("history-divergent-s2")).toBeNull();
  });

  it("applies the preview id with the excluded users", () => {
    withReadyPreview();
    render(<PluginHistoryImport pluginId="bridge" sourceId="src-1" granted={!!mockLan?.granted} />);
    fireEvent.click(screen.getByTestId("history-include-s2"));
    expect(screen.getByTestId("history-preview-user-s2")).toHaveTextContent("excluded");
    fireEvent.click(screen.getByTestId("history-apply"));
    expect(mockApply).toHaveBeenCalledWith({
      pluginId: "bridge",
      sourceId: "src-1",
      data: { previewId: "pv1", excludedSourceUserIds: ["s2"], languageSourceUserIds: [], choices: [] },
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
    render(<PluginHistoryImport pluginId="bridge" sourceId="src-1" granted={!!mockLan?.granted} />);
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
    render(<PluginHistoryImport pluginId="bridge" sourceId="src-1" granted={!!mockLan?.granted} />);
    expect((screen.getByTestId("history-user-s3") as HTMLSelectElement).value).toBe("u2");
    expect((screen.getByTestId("history-profile-s3") as HTMLSelectElement).value).toBe("p2");
    expect(screen.getByTestId("history-suggested-s3")).toBeInTheDocument();
    expect(screen.queryByTestId("history-suggested-s4")).toBeNull();
    expect(mockSave).not.toHaveBeenCalled();
    fireEvent.click(screen.getByTestId("history-save"));
    expect(mockSave).toHaveBeenCalledWith({
      pluginId: "bridge",
      sourceId: "src-1",
      data: { entries: [{ sourceUserId: "s3", sourceUserName: "Guest", userId: "u2", profileId: "p2" }] },
    });
    fireEvent.change(screen.getByTestId("history-user-s3"), { target: { value: "u1" } });
    expect(screen.queryByTestId("history-suggested-s3")).toBeNull();
  });

  it("does not suggest over a saved mapping", () => {
    mockMapping = { entries: [{ sourceUserId: "s3", sourceUserName: "Guest", userId: "u1", profileId: "p1" }] };
    mockSourceUsers = [{ id: "s3", name: "Guest", suggestedUserId: "u2", suggestedProfileId: "p2" }];
    render(<PluginHistoryImport pluginId="bridge" sourceId="src-1" granted={!!mockLan?.granted} />);
    expect((screen.getByTestId("history-user-s3") as HTMLSelectElement).value).toBe("u1");
    expect(screen.queryByTestId("history-suggested-s3")).toBeNull();
  });

  it("offers the language checkbox only when the languages change and sends the checked ids", () => {
    withReadyPreview();
    render(<PluginHistoryImport pluginId="bridge" sourceId="src-1" granted={!!mockLan?.granted} />);
    expect(screen.getByTestId("history-cat-languages-s1")).toHaveTextContent(
      "Languagesaudio: profile none -> source French, subtitles: profile German -> source English",
    );
    expect(screen.queryByTestId("history-cat-languages-s2")).toBeNull();
    const box = screen.getByTestId("history-apply-languages-s1") as HTMLInputElement;
    expect(box.checked).toBe(false);
    fireEvent.click(box);
    fireEvent.click(screen.getByTestId("history-apply"));
    expect(mockApply).toHaveBeenLastCalledWith({
      pluginId: "bridge",
      sourceId: "src-1",
      data: { previewId: "pv1", excludedSourceUserIds: [], languageSourceUserIds: ["s1"], choices: [] },
    });
  });

  it("never sends the languages of an excluded user", () => {
    withReadyPreview();
    render(<PluginHistoryImport pluginId="bridge" sourceId="src-1" granted={!!mockLan?.granted} />);
    fireEvent.click(screen.getByTestId("history-apply-languages-s1"));
    fireEvent.click(screen.getByTestId("history-include-s1"));
    fireEvent.click(screen.getByTestId("history-apply"));
    expect(mockApply).toHaveBeenLastCalledWith({
      pluginId: "bridge",
      sourceId: "src-1",
      data: { previewId: "pv1", excludedSourceUserIds: ["s1"], languageSourceUserIds: [], choices: [] },
    });
  });

  it("discards the preview", () => {
    withReadyPreview();
    render(<PluginHistoryImport pluginId="bridge" sourceId="src-1" granted={!!mockLan?.granted} />);
    fireEvent.click(screen.getByTestId("history-discard"));
    expect(mockDiscard).toHaveBeenCalledWith({ pluginId: "bridge", sourceId: "src-1" });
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
    render(<PluginHistoryImport pluginId="bridge" sourceId="src-1" granted={!!mockLan?.granted} />);
    fireEvent.click(screen.getByTestId("history-apply"));
    expect(screen.getByTestId("history-refusal")).toHaveTextContent(text);
    fireEvent.click(screen.getByTestId("history-simulate-again"));
    expect(mockSimulate).toHaveBeenCalledWith({ pluginId: "bridge", sourceId: "src-1", data: {} });
  });

  it("flags a preview past its expiry time", () => {
    withReadyPreview();
    mockPreview = { ...readyPreview(), expiresAt: new Date(Date.now() - 1000).toISOString() };
    render(<PluginHistoryImport pluginId="bridge" sourceId="src-1" granted={!!mockLan?.granted} />);
    expect(screen.getByTestId("history-preview-expired")).toHaveTextContent("This simulation expired");
    expect(screen.queryByTestId("history-preview-expires")).toBeNull();
  });

  it("an applied import says when, by whom and what each user got", () => {
    mockStatus = {
      phase: "applied",
      startedAt: new Date(0).toISOString(), finishedAt: new Date(Date.UTC(2030, 0, 2, 3, 4)).toISOString(),
      received: 2028, imported: 2028, unmatched: 0, ignored: 0, written: 1981, appliedByName: "admin",
      appliedUsers: [
        {
          sourceUserName: "Mum", userName: "alice", profileName: "Kids",
          newlyWatched: 34, positionsNew: 3, positionsReplaced: 0, playCountsRaised: 0, upToDate: 40,
          favoritesAdded: 17, ratingsSet: 0, playlistsCreated: 1, languages: true, avatar: false,
        },
        { sourceUserName: "Dad", userName: "bob", profileName: "Bob", upToDate: 7 },
      ],
      unmatchedItems: [],
      skippedUsers: [{ sourceUserId: "s9", sourceUserName: "Guest", records: 7 }],
      errors: [],
    };
    render(<PluginHistoryImport pluginId="bridge" sourceId="src-1" granted={!!mockLan?.granted} />);
    const head = screen.getByTestId("history-applied-headline");
    expect(head).toHaveTextContent(/^Import applied on .*2030.* by admin$/);
    const mum = screen.getByTestId("history-applied-user-0");
    expect(mum).toHaveTextContent(
      "Mum -> alice (Kids): 34 titles became watched, 3 resume points added, 17 favorites added, 1 playlist created, languages set.",
    );
    expect(mum).not.toHaveTextContent("replaced");
    expect(mum).not.toHaveTextContent("picture");
    expect(mum).not.toHaveTextContent(/\b0\b/);
    expect(screen.getByTestId("history-applied-user-1")).toHaveTextContent("Dad -> bob: nothing changed, Evey already had all of it.");
    expect(screen.getByTestId("history-applied-unwatched")).toHaveTextContent("Nothing was unwatched.");
    expect(screen.getByTestId("history-applied-totals")).toHaveTextContent(
      "Received 2,028 records: 1,981 written, 47 already up to date, 0 not found in Evey.",
    );
    expect(screen.getByTestId("history-skipped")).toHaveTextContent("Guest: 7 records");
    expect(screen.queryByTestId("history-unmatched-list")).toBeNull();
    // The bare counters are gone.
    expect(screen.queryByTestId("history-imported")).toBeNull();
    expect(screen.queryByText(/Imported:/)).toBeNull();
    expect(screen.queryByText("Last import")).toBeNull();
  });

  it("an applied report keeps the misses collapsed, and an old report still reads", () => {
    mockStatus = {
      phase: "applied",
      finishedAt: new Date(1000).toISOString(),
      received: 12, imported: 9, unmatched: 3, ignored: 0,
      unmatchedItems: [{ sourceUserName: "Mum", kind: "episode", title: "Some Show", year: 2010, season: 1, episode: 2 }],
      errors: ["Dad: timeout"],
    };
    render(<PluginHistoryImport pluginId="bridge" sourceId="src-1" granted={!!mockLan?.granted} />);
    expect(screen.getByTestId("history-applied-headline")).toHaveTextContent(/^Import applied on .+$/);
    expect(screen.getByTestId("history-applied-headline")).not.toHaveTextContent(" by ");
    expect(screen.queryByTestId("history-applied-users")).toBeNull();
    expect(screen.getByTestId("history-applied-totals")).toHaveTextContent("Received 12 records: 9 found in Evey, 3 not found.");
    const list = screen.getByTestId("history-unmatched-list");
    expect(list).toHaveTextContent("Some Show (2010) S01E02");
    expect((list.closest("details") as HTMLDetailsElement).open).toBe(false);
    expect(screen.getByTestId("history-errors")).toHaveTextContent("Dad: timeout");
  });
});

function optionsPreview(): Record<string, unknown> {
  const base = readyPreview();
  const [mum, dad] = base.users as Record<string, unknown>[];
  return {
    ...base,
    users: [
      {
        ...mum,
        languagesChange: false,
        favoritesNew: 3, favoritesPresent: 2, ratingsNew: 0, ratingsKept: 4,
        avatarAvailable: true, profileHasAvatar: true,
        parentalChange: true, sourceHasParentalLimit: true, sourceParentalMaxAge: 12, sourceBlockedTags: ["horror"],
        profileHasParentalLimit: false, profileParentalEffective: false,
        libraryAccessChange: true, sourceAllLibraries: false, sourceLibraries: ["Films"], unresolvedLibraries: ["Concerts"],
        userAllLibraries: true, userId: "u1",
      },
      {
        ...dad,
        userId: "u2",
        playlists: [
          { name: "Friday", exists: false, itemsTotal: 5, itemsMatched: 4, itemsNew: 4 },
          { name: "Done", exists: true, itemsTotal: 2, itemsMatched: 2, itemsNew: 0 },
          { name: "Classics", exists: true, itemsTotal: 10, itemsMatched: 9, itemsNew: 3 },
        ],
      },
    ],
  };
}

describe("PluginHistoryImport readability", () => {
  beforeEach(() => {
    for (const m of [mockSave, mockSimulate, mockApply, mockDiscard]) m.mockReset();
    mockMapping = { entries: [] };
    mockSourceUsers = [{ id: "s1", name: "Mum" }, { id: "s2", name: "Dad" }];
    mockStatus = { neverRun: true };
    mockPreview = { ready: false };
    mockLan = { permissionDeclared: true, granted: true };
  });

  it("says what the import copies and what it never touches", () => {
    render(<HistoryImportScope />);
    const box = screen.getByTestId("history-scope");
    expect(box).toHaveTextContent("What the import copies");
    expect(box).toHaveTextContent("What it never touches");
    expect(box).toHaveTextContent("nothing is ever unwatched");
  });

  it("loads the source users on its own when the destination is granted, else waits for the button", () => {
    const { unmount } = render(<PluginHistoryImport pluginId="bridge" sourceId="src-1" granted={!!mockLan?.granted} />);
    expect(screen.getByTestId("history-row-s1")).toBeInTheDocument();
    expect(screen.getByTestId("history-load-users")).toHaveTextContent("Reload users");
    unmount();

    mockLan = { permissionDeclared: true, granted: false };
    render(<PluginHistoryImport pluginId="bridge" sourceId="src-1" granted={!!mockLan?.granted} />);
    expect(screen.queryByTestId("history-mapping-table")).toBeNull();
    expect(screen.getByTestId("history-load-users")).toHaveTextContent("Load users");
    fireEvent.click(screen.getByTestId("history-load-users"));
    expect(screen.getByTestId("history-row-s1")).toBeInTheDocument();
  });

  it("falls back to the initial when a picture fails to load", () => {
    mockMapping = SAVED;
    render(<PluginHistoryImport pluginId="bridge" sourceId="src-1" granted={!!mockLan?.granted} />);
    const holder = screen.getByTestId("history-profile-avatar-s1");
    const img = holder.querySelector("img")!;
    expect(img.getAttribute("src")).toBe("/api/v1/profiles/p1/avatar");
    fireEvent.error(img);
    expect(holder.querySelector("img")).toBeNull();
    expect(holder).toHaveTextContent("A");
  });

  it("shows the source user's parental limits and libraries under its name, only when present", () => {
    mockSourceUsers = [
      { id: "s1", name: "Mum", hasParentalLimit: true, parentalMaxAge: 12, blockedTags: ["horror", "gore"], libraries: ["Films"], unresolvedLibraries: ["Concerts"] } as unknown as Record<string, string>,
      { id: "s2", name: "Dad", allLibraries: true } as unknown as Record<string, string>,
      { id: "s3", name: "Guest" },
    ];
    render(<PluginHistoryImport pluginId="bridge" sourceId="src-1" granted={!!mockLan?.granted} />);
    expect(screen.getByTestId("history-parental-s1")).toHaveTextContent("Parental: limited to 12+, blocked tags: horror, gore");
    expect(screen.getByTestId("history-libraries-s1")).toHaveTextContent("Libraries: Films, Concerts (not in Evey)");
    expect(screen.queryByTestId("history-parental-s2")).toBeNull();
    // Full access is the usual case: no line for it.
    expect(screen.queryByTestId("history-libraries-s2")).toBeNull();
    expect(screen.queryByTestId("history-libraries-s3")).toBeNull();
  });

  it("the summary sentences leave out the zero numbers and follow the included users", () => {
    withReadyPreview();
    render(<PluginHistoryImport pluginId="bridge" sourceId="src-1" granted={!!mockLan?.granted} />);
    const dad = screen.getByTestId("history-user-summary-s2");
    expect(dad).toHaveTextContent(/^1 title becomes watched\.$/);
    fireEvent.click(screen.getByTestId("history-include-s1"));
    expect(screen.getByTestId("history-preview-totals")).toHaveTextContent(/^1 user: 1 title becomes watched, nothing is unwatched\.$/);
    fireEvent.click(screen.getByTestId("history-include-s2"));
    expect(screen.getByTestId("history-preview-totals")).toHaveTextContent("No user is included.");
  });

  it("shows only the categories with something to do, unchecked, and sends the checked ones as choices", () => {
    withReadyPreview();
    mockPreview = optionsPreview();
    render(<PluginHistoryImport pluginId="bridge" sourceId="src-1" granted={!!mockLan?.granted} />);
    expect(screen.getByTestId("history-cat-favorites-s1")).toHaveTextContent("3 new, 2 already there");
    expect(screen.queryByTestId("history-cat-ratings-s1")).toBeNull();
    expect(screen.queryByTestId("history-cat-languages-s1")).toBeNull();
    expect(screen.getByTestId("history-cat-avatar-s1")).toHaveTextContent("replaces the profile's picture");
    expect(screen.getByTestId("history-cat-parental-s1")).toHaveTextContent("no limit -> limited to 12+, blocked tags: horror");
    expect(screen.getByTestId("history-parental-noeffect-s1")).toHaveTextContent("Takes effect only with a PIN or on a kids profile");
    expect(screen.getByTestId("history-cat-libraryAccess-s1")).toHaveTextContent("all libraries -> Films, Concerts (not in Evey)");
    expect(screen.getByTestId("history-libraries-userwide-s1")).toHaveTextContent("Applies to every profile of alice.");
    const lists = screen.getByTestId("history-playlists-s2");
    expect(lists).toHaveTextContent("Friday: new, 4 of 5 found");
    expect(lists).toHaveTextContent("Classics: completed with 3 titles, 9 of 10 found");
    expect(lists).not.toHaveTextContent("Done");
    expect(screen.queryByTestId("history-cat-favorites-s2")).toBeNull();
    for (const box of ["history-apply-favorites-s1", "history-apply-parental-s1", "history-apply-playlists-s2"]) {
      expect((screen.getByTestId(box) as HTMLInputElement).checked).toBe(false);
    }

    fireEvent.click(screen.getByTestId("history-apply"));
    expect(mockApply).toHaveBeenLastCalledWith({
      pluginId: "bridge",
      sourceId: "src-1",
      data: { previewId: "pv1", excludedSourceUserIds: [], languageSourceUserIds: [], choices: [] },
    });

    fireEvent.click(screen.getByTestId("history-apply-playlists-s2"));
    fireEvent.click(screen.getByTestId("history-apply-parental-s1"));
    fireEvent.click(screen.getByTestId("history-apply-favorites-s1"));
    fireEvent.click(screen.getByTestId("history-apply"));
    expect(mockApply).toHaveBeenLastCalledWith({
      pluginId: "bridge",
      sourceId: "src-1",
      data: {
        previewId: "pv1",
        excludedSourceUserIds: [],
        languageSourceUserIds: [],
        choices: [
          { sourceUserId: "s1", favorites: true, parental: true },
          { sourceUserId: "s2", playlists: true },
        ],
      },
    });
  });

  it("never puts an excluded user in the choices", () => {
    withReadyPreview();
    mockPreview = optionsPreview();
    render(<PluginHistoryImport pluginId="bridge" sourceId="src-1" granted={!!mockLan?.granted} />);
    fireEvent.click(screen.getByTestId("history-apply-favorites-s1"));
    fireEvent.click(screen.getByTestId("history-apply-playlists-s2"));
    fireEvent.click(screen.getByTestId("history-include-s1"));
    expect((screen.getByTestId("history-apply-favorites-s1") as HTMLInputElement).disabled).toBe(true);
    fireEvent.click(screen.getByTestId("history-apply"));
    expect(mockApply).toHaveBeenLastCalledWith({
      pluginId: "bridge",
      sourceId: "src-1",
      data: { previewId: "pv1", excludedSourceUserIds: ["s1"], languageSourceUserIds: [], choices: [{ sourceUserId: "s2", playlists: true }] },
    });
  });

  it("blocks the apply when two users ask one Evey user for different libraries", () => {
    withReadyPreview();
    const pv = optionsPreview();
    const [mum, dad] = pv.users as Record<string, unknown>[];
    pv.users = [mum, { ...dad, userId: "u1", libraryAccessChange: true, sourceAllLibraries: true }];
    mockPreview = pv;
    render(<PluginHistoryImport pluginId="bridge" sourceId="src-1" granted={!!mockLan?.granted} />);
    fireEvent.click(screen.getByTestId("history-apply-libraryAccess-s1"));
    expect((screen.getByTestId("history-apply") as HTMLButtonElement).disabled).toBe(false);
    fireEvent.click(screen.getByTestId("history-apply-libraryAccess-s2"));
    expect(screen.getByTestId("history-libraries-conflict-s1")).toBeInTheDocument();
    expect(screen.getByTestId("history-apply-hint-conflict")).toBeInTheDocument();
    expect((screen.getByTestId("history-apply") as HTMLButtonElement).disabled).toBe(true);
  });

  it("groups the episodes under their series and words every change", () => {
    withReadyPreview();
    const pv = readyPreview();
    const [mum, dad] = pv.users as Record<string, unknown>[];
    pv.users = [
      {
        ...mum,
        items: [
          { mediaItemId: "e2", kind: "episode", seriesTitle: "Show A", title: "Two", season: 1, episode: 2, change: "watched" },
          { mediaItemId: "f1", kind: "movie", title: "Some Film", change: "last_played" },
          { mediaItemId: "e1", kind: "episode", seriesTitle: "Show A", title: "One", season: 1, episode: 1, change: "watched" },
          { mediaItemId: "b1", kind: "episode", seriesTitle: "Show B", title: "Start", season: 2, episode: 1, change: "position_new", finalPositionMs: "60000" },
          { mediaItemId: "e3", kind: "episode", seriesTitle: "Show A", title: "Three", season: 1, episode: 3, change: "last_played" },
        ],
      },
      dad,
    ];
    mockPreview = pv;
    render(<PluginHistoryImport pluginId="bridge" sourceId="src-1" granted={!!mockLan?.granted} />);
    const list = screen.getByTestId("history-items-s1");
    const rows = [...list.children];
    expect(rows).toHaveLength(3);
    expect(rows[0]).toHaveTextContent("Show A: 2 episodes become watched, 1 last watched date updated");
    expect(rows[0].querySelectorAll("li")[0]).toHaveTextContent("S01E01 - One");
    expect(rows[0].querySelectorAll("li")[2]).toHaveTextContent("S01E03 - Threelast watched date updated");
    expect(rows[1]).toHaveTextContent("Some Filmlast watched date updated");
    expect(rows[2]).toHaveTextContent("Show B: 1 resume point added");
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
