import React from "react";
import { render, screen, fireEvent, within } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { PluginLanSources } from "./PluginLanSources";

let mockList: Record<string, unknown> | undefined;
const mockAdd = vi.fn();
const mockSet = vi.fn();

vi.mock("@evey/api", () => ({
  useAdminPluginServiceListPluginLanDestinations: () => ({ data: mockList, isLoading: false }),
  useAdminPluginServiceProbePluginLanDestination: () => ({ mutate: vi.fn(), isPending: false }),
  useAdminPluginServiceSetPluginLanDestination: () => ({ mutate: mockSet, isPending: false }),
  useAdminPluginServiceSetPluginLanDestination2: () => ({ mutate: mockAdd, isPending: false }),
  getAdminPluginServiceListPluginLanDestinationsQueryKey: (id: string) => ["lan", id],
  apiErrorMessage: (_e: unknown, _t: unknown, fallback: string) => fallback,
}));
// The import section is tested on its own; here only which source it is given matters.
vi.mock("./PluginHistoryImport", () => ({
  HistoryImportScope: () => React.createElement("div", { "data-testid": "history-scope" }),
  PluginHistoryImport: (p: { pluginId: string; sourceId: string; granted: boolean }) =>
    React.createElement("div", {
      "data-testid": "import-panel",
      "data-plugin": p.pluginId,
      "data-source": p.sourceId,
      "data-granted": String(p.granted),
    }),
}));
vi.mock("@evey/store", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("@/hooks/useDemoMode", () => ({ useDemoLockFor: () => ({ locked: false, lock: {} }) }));
vi.mock("react-dom", async (importOriginal) => {
  const actual = await importOriginal<typeof import("react-dom")>();
  return { ...actual, createPortal: (node: React.ReactNode) => node };
});
vi.mock("@tanstack/react-query", async (importActual) => {
  const actual = await importActual<typeof import("@tanstack/react-query")>();
  return { ...actual, useQueryClient: () => ({ invalidateQueries: vi.fn() }) };
});

const JELLYFIN = {
  sourceId: "src-a", label: "Jellyfin du salon", serverKind: "jellyfin", granted: true,
  scheme: "http", host: "jellyfin", port: 8096, pinnedIp: "172.18.0.5", injectMode: "header", injectName: "Authorization", hasSecret: true,
};
const PLEX = {
  sourceId: "src-b", label: "Plex maison", serverKind: "", granted: true,
  scheme: "http", host: "plex", port: 32400, pinnedIp: "172.18.0.6", injectMode: "query", injectName: "X-Plex-Token", hasSecret: true,
  secretNeedsReentry: true,
};

describe("PluginLanSources", () => {
  beforeEach(() => {
    mockAdd.mockClear();
    mockSet.mockClear();
    mockList = { permissionDeclared: true, destinations: [JELLYFIN, PLEX] };
  });

  it("renders nothing when the manifest lacks network.lan", () => {
    mockList = { permissionDeclared: false, destinations: [] };
    const { container } = render(<PluginLanSources pluginId="switcher" historyImport />);
    expect(container.innerHTML).toBe("");
  });

  it("lists one card per source, titled by its label, with its kind and address", () => {
    render(<PluginLanSources pluginId="switcher" historyImport={false} />);
    expect(screen.getByTestId("lan-source-title-src-a")).toHaveTextContent("Jellyfin du salon");
    expect(screen.getByTestId("lan-source-subtitle-src-a")).toHaveTextContent("Jellyfin http://jellyfin:8096");
    // The type is a small badge with the icon of its card in the form.
    const badge = screen.getByTestId("lan-source-kind-src-a");
    expect(badge).toHaveTextContent("Jellyfin");
    expect(badge.querySelector("svg")).toHaveAttribute("aria-hidden", "true");
    expect(screen.getByTestId("lan-source-kind-src-b")).toHaveTextContent("detected automatically");
    expect(screen.getByTestId("lan-source-title-src-b")).toHaveTextContent("Plex maison");
    expect(screen.getByTestId("lan-source-subtitle-src-b")).toHaveTextContent("detected automatically http://plex:32400");
    expect(screen.getByTestId("lan-source-attention-src-b")).toBeInTheDocument();
    expect(screen.queryByTestId("lan-source-attention-src-a")).toBeNull();
    expect(screen.queryByTestId("history-scope")).toBeNull();
    expect(screen.queryByTestId("import-panel")).toBeNull();
  });

  it("hides a default port in the header and gives only the open card its actions", () => {
    mockList = { permissionDeclared: true, destinations: [{ ...JELLYFIN, scheme: "https", host: "watch.example", port: 443 }, PLEX] };
    render(<PluginLanSources pluginId="switcher" historyImport={false} />);
    const subtitle = screen.getByTestId("lan-source-subtitle-src-a");
    expect(subtitle).toHaveTextContent("https://watch.example");
    expect(subtitle.textContent).not.toContain(":443");
    // The closed card has no actions; the open one has Change and Revoke.
    const card = within(screen.getByTestId("lan-source-src-a"));
    expect(card.getByTestId("lan-change")).toBeInTheDocument();
    expect(card.getByTestId("lan-revoke")).toBeInTheDocument();
    expect(within(screen.getByTestId("lan-source-src-b")).queryByTestId("lan-revoke")).toBeNull();
  });

  it("opens the first card only, and each card toggles on its own", () => {
    render(<PluginLanSources pluginId="switcher" historyImport />);
    const a = screen.getByTestId("lan-source-toggle-src-a");
    const b = screen.getByTestId("lan-source-toggle-src-b");
    expect(a.getAttribute("aria-expanded")).toBe("true");
    expect(b.getAttribute("aria-expanded")).toBe("false");
    expect(within(screen.getByTestId("lan-source-src-a")).getByTestId("lan-summary")).toBeInTheDocument();
    expect(within(screen.getByTestId("lan-source-src-b")).queryByTestId("lan-summary")).toBeNull();
    fireEvent.click(b);
    fireEvent.click(a);
    expect(a.getAttribute("aria-expanded")).toBe("false");
    expect(b.getAttribute("aria-expanded")).toBe("true");
  });

  it("gives each open source its own import section, scope box once at the top", () => {
    render(<PluginLanSources pluginId="switcher" historyImport />);
    fireEvent.click(screen.getByTestId("lan-source-toggle-src-b"));
    expect(screen.getAllByTestId("history-scope")).toHaveLength(1);
    const panels = screen.getAllByTestId("import-panel");
    expect(panels.map((p) => p.getAttribute("data-source"))).toEqual(["src-a", "src-b"]);
    expect(panels.every((p) => p.getAttribute("data-plugin") === "switcher")).toBe(true);
    expect(within(screen.getByTestId("lan-source-src-a")).getByTestId("import-panel").getAttribute("data-source")).toBe("src-a");
    expect(within(screen.getByTestId("lan-source-src-b")).getByTestId("import-panel").getAttribute("data-source")).toBe("src-b");
  });

  it("revokes the source of its own card after a confirmation that names it", () => {
    render(<PluginLanSources pluginId="switcher" historyImport />);
    fireEvent.click(within(screen.getByTestId("lan-source-src-a")).getByTestId("lan-revoke"));
    expect(mockSet).not.toHaveBeenCalled();
    expect(screen.getByTestId("lan-revoke-text")).toHaveTextContent("Jellyfin du salon");
    expect(screen.getByTestId("lan-revoke-text")).toHaveTextContent("user mapping");
    fireEvent.click(screen.getByTestId("lan-revoke-confirm"));
    expect(mockSet).toHaveBeenCalledWith({ pluginId: "switcher", sourceId: "src-a", data: { revoke: true } });
  });

  it("adds a server through the form with a label and a type that preselects the key preset", () => {
    render(<PluginLanSources pluginId="switcher" historyImport />);
    expect(screen.queryByTestId("lan-add-form")).toBeNull();
    fireEvent.click(screen.getByTestId("lan-add"));
    const form = within(screen.getByTestId("lan-add-form"));
    fireEvent.click(form.getByTestId("lan-server-kind-plex"));
    expect((form.getByTestId("lan-preset") as HTMLSelectElement).value).toBe("plex");
    fireEvent.click(form.getByTestId("lan-server-kind-jellyfin"));
    expect((form.getByTestId("lan-preset") as HTMLSelectElement).value).toBe("jellyfin");
    // A label already used by another source of the plugin is refused.
    fireEvent.change(form.getByTestId("lan-label"), { target: { value: "plex maison" } });
    expect(form.getAllByText("Another server of this plugin already has this name.").length).toBeGreaterThan(0);
    expect((form.getByTestId("lan-grant") as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(form.getByTestId("lan-cancel"));
    expect(screen.queryByTestId("lan-add-form")).toBeNull();
    expect(mockAdd).not.toHaveBeenCalled();
  });

  it("says when no server is set yet", () => {
    mockList = { permissionDeclared: true, destinations: [] };
    render(<PluginLanSources pluginId="switcher" historyImport />);
    expect(screen.getByTestId("lan-no-sources")).toBeInTheDocument();
    expect(screen.queryByTestId("import-panel")).toBeNull();
    expect(screen.getByTestId("lan-add")).toBeInTheDocument();
  });
});
