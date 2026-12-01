import React from "react";
import { act, render, screen } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";

const params = vi.hoisted(() => ({ pluginId: "p1" }));
vi.mock("@tanstack/react-router", () => ({
  createLazyFileRoute: () => (opts: { component: React.ComponentType }) => ({ ...opts, useParams: () => params }),
  Link: ({ children, to }: any) => React.createElement("a", { href: to }, children),
}));
const entries = vi.hoisted(() => ({ list: [] as any[], slot: "" }));
vi.mock("@/features/plugins/usePluginSlot", () => ({
  usePluginSlotEntries: (slot: string) => {
    entries.slot = slot;
    return entries.list;
  },
}));
vi.mock("@/components/ui/PageHeader", () => ({ PageHeader: ({ title }: any) => React.createElement("h1", null, title) }));
const frameProps = vi.hoisted(() => ({ last: null as any }));
const fetchMock = vi.hoisted(() => vi.fn());
vi.mock("@evey/api", () => ({
  eveyFetch: (opts: unknown) => fetchMock(opts),
  formatBytes: (b: number | string) => `${b} B`,
}));
vi.mock("@/features/plugins/PluginIframe", () => ({
  PluginIframe: (p: any) => (frameProps.last = p, React.createElement)("iframe", { "data-testid": "frame", "data-plugin": p.pluginId, src: p.src, "data-external": String(p.externalFetch) }),
}));
const core = vi.hoisted(() => ({ list: [] as any[], loading: false }));
vi.mock("@/features/admin/pluginCorePage", () => ({
  useCorePagePlugins: () => ({ plugins: core.list, isLoading: core.loading }),
}));
vi.mock("@/features/admin/PluginLanSources", () => ({
  PluginLanSources: (p: any) =>
    React.createElement("div", { "data-testid": "lan-panel", "data-plugin": p.pluginId, "data-import": String(p.historyImport) }),
}));

import { Route } from "./extensions.$pluginId.lazy";
const Page = (Route as unknown as { component: React.ComponentType }).component;

beforeEach(() => {
  entries.list = [];
  core.list = [];
  core.loading = false;
  params.pluginId = "p1";
});

// The page hosts exactly the plugin named in the URL, from the admin.nav
// slot, in its iframe with its own external-fetch policy; a plugin that is
// not installed, disabled, or without an admin module gets a plain notice
// and no frame, with the way back to the plugins list either way.
describe("plugin extension page", () => {
  it("frames the plugin named by the URL", () => {
    entries.list = [
      { pluginId: "other", name: "Other", entryPath: "/plugins/other/admin.html", externalFetch: false },
      { pluginId: "p1", name: "Stats", entryPath: "/plugins/p1/admin.html", externalFetch: true },
    ];
    render(<Page />);
    expect(entries.slot).toBe("admin.nav");
    expect(screen.getByRole("heading")).toHaveTextContent("Stats");
    const frame = screen.getByTestId("frame");
    expect(frame.getAttribute("data-plugin")).toBe("p1");
    expect(frame.getAttribute("src")).toBe("/plugins/p1/admin.html");
    expect(frame.getAttribute("data-external")).toBe("true");
    expect(screen.getByRole("link").getAttribute("href")).toBe("/admin/plugins");
  });

  it("explains an unknown plugin instead of framing anything", () => {
    params.pluginId = "ghost";
    entries.list = [{ pluginId: "p1", name: "Stats", entryPath: "/x", externalFetch: false }];
    render(<Page />);
    expect(screen.queryByTestId("frame")).toBeNull();
    expect(screen.getByText(/not installed, enabled, or has no admin page/)).toBeInTheDocument();
    expect(screen.getByRole("link").getAttribute("href")).toBe("/admin/plugins");
  });

  it("draws Evey's import and LAN sections for a plugin without an admin page", () => {
    core.list = [{ pluginId: "p1", name: "Bridge", enabled: true, historyImport: true, lan: true }];
    render(<Page />);
    expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent("Bridge");
    // The import lives inside each LAN source's card.
    expect(screen.getByTestId("lan-panel").getAttribute("data-plugin")).toBe("p1");
    expect(screen.getByTestId("lan-panel").getAttribute("data-import")).toBe("true");
    expect(screen.queryByTestId("frame")).toBeNull();
  });

  it("shows both the sections and the plugin's own page when it has one", () => {
    entries.list = [{ pluginId: "p1", name: "Bridge", entryPath: "/plugins/p1/admin.html", externalFetch: false }];
    core.list = [{ pluginId: "p1", name: "Bridge", enabled: true, historyImport: true, lan: false }];
    render(<Page />);
    // Without network.lan there is no source to import from: a notice says so.
    expect(screen.getByTestId("history-needs-lan")).toBeInTheDocument();
    expect(screen.queryByTestId("lan-panel")).toBeNull();
    expect(screen.getByTestId("frame")).toBeInTheDocument();
  });

  it("waits for the plugin list before saying the plugin is unknown", () => {
    core.loading = true;
    render(<Page />);
    expect(screen.queryByText(/not installed, enabled, or has no admin page/)).toBeNull();
  });

  it("offers each bridge call only to a plugin holding its permission", () => {
    entries.list = [{ pluginId: "p1", name: "Stats", entryPath: "/x", externalFetch: [], hostPermissions: ["media.request"] }];
    render(<Page />);
    expect(frameProps.last.onMediaRequest).toBeTypeOf("function");
    expect(frameProps.last.onTrashRequest).toBeUndefined();
    expect(frameProps.last.onPurgeRequest).toBeUndefined();
    expect(frameProps.last.onTrashedRequest).toBeUndefined();
    expect(frameProps.last.onRestoreRequest).toBeUndefined();
    expect(frameProps.last.onMergeRequest).toBeUndefined();
    expect(frameProps.last.fillViewport).toBe(true);
  });

  it("offers catalog posters only to a plugin holding media.gaps, and trashed posters with media.trash", () => {
    entries.list = [{ pluginId: "p1", name: "Stats", entryPath: "/x", externalFetch: [], hostPermissions: ["media.gaps"] }];
    const page = render(<Page />);
    expect(frameProps.last.catalogPosters).toBe(true);
    expect(frameProps.last.onTrashedPosterRequest).toBeUndefined();
    page.unmount();
    entries.list = [{ pluginId: "p1", name: "Stats", entryPath: "/x", externalFetch: [], hostPermissions: ["media.trash", "media.request", "media.merge"] }];
    render(<Page />);
    expect(frameProps.last.catalogPosters).toBe(false);
    expect(frameProps.last.onTrashedPosterRequest).toBeTypeOf("function");
  });

  it("offers the series merge only to a plugin holding media.merge", () => {
    entries.list = [{ pluginId: "p1", name: "Stats", entryPath: "/x", externalFetch: [], hostPermissions: ["media.merge"] }];
    render(<Page />);
    expect(frameProps.last.onMergeRequest).toBeTypeOf("function");
    expect(frameProps.last.onTrashRequest).toBeUndefined();
    expect(frameProps.last.onMediaRequest).toBeUndefined();
  });

  it("names the plugin of the page in the confirmation, and cancels it when the page turns to another plugin", async () => {
    entries.list = [
      { pluginId: "p1", name: "Stats", entryPath: "/x", externalFetch: [], hostPermissions: ["media.trash"] },
      { pluginId: "p2", name: "Other", entryPath: "/y", externalFetch: [], hostPermissions: ["media.trash"] },
    ];
    fetchMock.mockResolvedValue({ items: [{ id: "m1", state: "ok", title: "Dune", filePath: "/media/Dune.mkv", fileSize: "8000" }] });
    const page = render(<Page />);
    let outcome: Promise<unknown> = Promise.resolve();
    await act(async () => { outcome = frameProps.last.onTrashRequest(["m1"]); });
    outcome.catch(() => {});
    expect(await screen.findByRole("dialog")).toHaveTextContent("Stats asks to remove these files");
    params.pluginId = "p2";
    page.rerender(<Page />);
    await expect(outcome).rejects.toThrow("cancelled");
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(fetchMock).toHaveBeenCalledTimes(1); // the record was read, nothing was moved
  });
});
