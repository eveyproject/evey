import React from "react";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, it, expect, vi } from "vitest";
import { MediaDetailFileInfo } from "./MediaDetailFileInfo";
import type { V1MediaItem } from "@evey/api";

vi.mock("./StreamList", () => ({
  StreamList: ({ streams }: { streams: unknown[] }) => (
    <div data-testid="stream-list">{streams.length} streams</div>
  ),
}));

// MediaTechSummary issues a GetStreamInfo RPC (the playback-difficulty badge is
// decided server-side, per device). Stub it here so this file keeps testing the
// disclosure alone; the summary has its own test.
const mockListMediaItems = vi.fn().mockReturnValue({ data: { items: [] } });
vi.mock("@evey/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@evey/api")>()),
  useLibraryServiceListMediaItems: (...args: unknown[]) => mockListMediaItems(...args),
}));

// The series sections are not under test; only their page size is read here.
vi.mock("./MediaDetailSeries", () => ({ SEASON_EPISODES_PAGE_SIZE: 500 }));

vi.mock("./MediaTechSummary", () => ({
  MediaTechSummary: () => <div data-testid="media-tech-summary" />,
}));

function makeItem(overrides: Partial<V1MediaItem> = {}): V1MediaItem {
  return {
    id: "m-1",
    title: "Test Movie",
    filePath: "/media/movie.mkv",
    fileSize: "1073741824",
    containerFormat: "mkv",
    bitrate: "5000000",
    durationMs: "7200000",
    streams: [{ codec: "h264" }],
    ...overrides,
  } as V1MediaItem;
}

describe("MediaDetailFileInfo", () => {
  it("returns null when no file info available", () => {
    const { container } = render(
      <MediaDetailFileInfo item={{ id: "m-1" } as V1MediaItem} />,
    );
    expect(container.innerHTML).toBe("");
  });

  it("returns null for a container (series/season) where the API emits proto zero values", () => {
    // EmitUnpopulated serializes int64 zeros as the STRING "0"; a naive
    // truthiness check would render the disclosure with a useless "0 B".
    const { container } = render(
      <MediaDetailFileInfo
        item={{ id: "season-1", filePath: "", fileSize: "0", containerFormat: "", durationMs: "0", bitrate: "0", streams: [] } as unknown as V1MediaItem}
      />,
    );
    expect(container.innerHTML).toBe("");
  });

  it("shows no size badge when the size is the proto zero string", async () => {
    const user = userEvent.setup();
    render(<MediaDetailFileInfo item={makeItem({ fileSize: "0" })} />);
    await user.click(screen.getByText("File Info"));
    expect(screen.getByText("/media/movie.mkv")).toBeInTheDocument();
    expect(screen.queryByText("0 B")).not.toBeInTheDocument();
  });

  it("renders toggle button with file info label", () => {
    render(<MediaDetailFileInfo item={makeItem()} />);
    expect(screen.getByText("File Info")).toBeInTheDocument();
  });

  it("shows file details when expanded", async () => {
    const user = userEvent.setup();
    render(<MediaDetailFileInfo item={makeItem()} />);

    await user.click(screen.getByText("File Info"));

    expect(screen.getByText("/media/movie.mkv")).toBeInTheDocument();
    expect(screen.getByText("1.0 GB")).toBeInTheDocument();
    expect(screen.getByText("MKV")).toBeInTheDocument();
    expect(screen.getByText("5000 kbps")).toBeInTheDocument();
    expect(screen.getByText("2h")).toBeInTheDocument();
  });

  it("renders stream list when expanded", async () => {
    const user = userEvent.setup();
    render(<MediaDetailFileInfo item={makeItem()} />);

    await user.click(screen.getByText("File Info"));
    expect(screen.getByTestId("stream-list")).toBeInTheDocument();
  });

  it("hides details by default", () => {
    render(<MediaDetailFileInfo item={makeItem()} />);
    expect(screen.queryByText("/media/movie.mkv")).not.toBeInTheDocument();
  });

  it("toggles open and closed", async () => {
    const user = userEvent.setup();
    render(<MediaDetailFileInfo item={makeItem()} />);

    await user.click(screen.getByText("File Info"));
    expect(screen.getByText("/media/movie.mkv")).toBeInTheDocument();

    await user.click(screen.getByText("File Info"));
    expect(screen.queryByText("/media/movie.mkv")).not.toBeInTheDocument();
  });

  it("renders without optional fields", async () => {
    const user = userEvent.setup();
    render(<MediaDetailFileInfo item={makeItem({ filePath: "/a.mp4", fileSize: undefined, containerFormat: undefined, bitrate: undefined, durationMs: undefined, streams: [] })} />);

    await user.click(screen.getByText("File Info"));
    expect(screen.getByText("/a.mp4")).toBeInTheDocument();
    expect(screen.queryByTestId("stream-list")).not.toBeInTheDocument();
  });

  // A long path used to be cut at its end, which is the file name: the one
  // part an admin reads to know what to search for.
  it("shows the whole file path, wrapped rather than cut", async () => {
    const user = userEvent.setup();
    const path = "/media/series/Some Series (2019)/Season 03/Some.Series.S03E10.MULTI.1080p.WEB.x264-GROUP.mkv";
    render(<MediaDetailFileInfo item={makeItem({ filePath: path })} />);
    await user.click(screen.getByText("File Info"));
    const line = screen.getByText(path);
    expect(line.className).toContain("break-all");
    expect(line.className).not.toContain("truncate");
  });

  it("tells an admin the folder a series' episodes share", async () => {
    const user = userEvent.setup();
    render(
      <MediaDetailFileInfo
        item={{ id: "series-1", filePath: "", fileSize: "0", containerFormat: "", durationMs: "0", bitrate: "0", streams: [], folderPath: "/media/series/Some Series (2019)" } as unknown as V1MediaItem}
      />,
    );
    // No file of its own: the per-file summary and its request stay out.
    expect(screen.queryByTestId("media-tech-summary")).not.toBeInTheDocument();
    await user.click(screen.getByText("File Info"));
    expect(screen.getByText("Folder")).toBeInTheDocument();
    expect(screen.getByText("/media/series/Some Series (2019)")).toBeInTheDocument();
  });

  it("lists on a season the file each episode was given, relative to the folder", async () => {
    const user = userEvent.setup();
    // Out of order on purpose: the list follows the episode numbers.
    mockListMediaItems.mockReturnValue({
      data: {
        items: [
          { id: "e2", indexNumber: 2, hasIndexNumber: true, filePath: "/media/series/Some Series/S01/Some.Series.S01E02.mkv" },
          { id: "e1", indexNumber: 1, hasIndexNumber: true, filePath: "/media/series/Some Series/S01/Some.Series.S01E01.mkv" },
        ],
      },
    });
    render(
      <MediaDetailFileInfo
        item={{ id: "season-1", type: "MEDIA_ITEM_TYPE_SEASON", filePath: "", fileSize: "0", streams: [], folderPath: "/media/series/Some Series/S01" } as unknown as V1MediaItem}
      />,
    );
    await user.click(screen.getByText("File Info"));
    expect(mockListMediaItems).toHaveBeenCalledWith({ parentId: "season-1", "pagination.pageSize": 500 });
    const lines = screen.getAllByRole("listitem").map((li) => li.textContent);
    expect(lines).toEqual(["E01Some.Series.S01E01.mkv", "E02Some.Series.S01E02.mkv"]);
  });
});
