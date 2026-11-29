import { render, screen } from "@testing-library/react";
import { describe, it, expect, vi } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { PluginCard } from "./PluginCard";

vi.mock("@tanstack/react-router", () => ({
  Link: ({ children, to, params, ...rest }: { children: React.ReactNode; to: string; params?: Record<string, string> }) => (
    <a href={Object.entries(params ?? {}).reduce((h, [k, v]) => h.replace("$" + k, v), to)} {...rest}>{children}</a>
  ),
  useRouterState: () => ({ location: { pathname: "/" } }),
}));

let mockLan: Record<string, unknown> = { permissionDeclared: true, destinations: [] };
vi.mock("@evey/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@evey/api")>()),
  useAdminPluginServiceGetPluginConfig: () => ({ data: undefined, isLoading: false }),
  useAdminPluginServiceUpdatePluginConfig: () => ({ mutate: vi.fn(), isPending: false }),
  useAdminPluginServiceGetPluginLogs: () => ({ data: undefined, isLoading: false }),
  useAdminPluginServiceListPluginLanDestinations: () => ({ data: mockLan, isLoading: false }),
  useAdminPluginServiceProbePluginLanDestination: () => ({ mutate: vi.fn(), isPending: false }),
  useAdminPluginServiceSetPluginLanDestination: () => ({ mutate: vi.fn(), isPending: false }),
  eveyFetch: vi.fn().mockReturnValue(new Promise(() => {})),
}));

vi.mock("@evey/store", () => ({
  toast: { success: vi.fn(), error: vi.fn() },
  useDemoStore: (sel: (s: { demoLocked: string[] }) => unknown) => sel({ demoLocked: [] }),
}));

function Wrapper({ children }: { children: React.ReactNode }) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return <QueryClientProvider client={qc}>{children}</QueryClientProvider>;
}

const basePlugin = { id: "p1", name: "Bridge", version: "1.0.0", language: "go", state: "PLUGIN_STATE_RUNNING" as const, enabled: true };

function renderCard(permissions: string[]) {
  render(
    <PluginCard plugin={{ ...basePlugin, permissions } as never} onEnable={vi.fn()} onDisable={vi.fn()} onUninstall={vi.fn()} />,
    { wrapper: Wrapper },
  );
}

// The LAN server and the history import live on the plugin's own page; the
// card only says what is there and links to it.
describe("PluginCard permission sections", () => {
  it("has no plugin page summary without the permissions", () => {
    renderCard(["network"]);
    expect(screen.queryByTestId("plugin-page-summary")).toBeNull();
    expect(screen.queryByTestId("plugin-page-link")).toBeNull();
  });

  it("links an import plugin to its page instead of embedding the panels", () => {
    mockLan = { permissionDeclared: true, destinations: [
      { sourceId: "a", granted: true, scheme: "http", host: "media", port: 8096 },
      { sourceId: "b", granted: true, scheme: "http", host: "plex", port: 32400 },
    ] };
    renderCard(["network.lan", "history.import"]);
    expect(screen.getByTestId("plugin-page-link").getAttribute("href")).toBe("/admin/extensions/p1");
    expect(screen.getByTestId("plugin-page-summary-lan")).toHaveTextContent("2 servers");
    expect(screen.getByTestId("plugin-page-summary-history")).toBeInTheDocument();
    expect(screen.queryByTestId("plugin-lan-destination")).toBeNull();
    expect(screen.queryByTestId("plugin-history-import")).toBeNull();
  });

  it("says when the LAN server needs attention", () => {
    mockLan = { permissionDeclared: true, destinations: [
      { sourceId: "a", granted: true, scheme: "http", host: "media", port: 8096, secretNeedsReentry: true },
    ] };
    renderCard(["network.lan"]);
    expect(screen.getByTestId("plugin-page-summary-lan")).toHaveTextContent("1 server - needs your attention");
    expect(screen.queryByTestId("plugin-page-summary-history")).toBeNull();
  });

  it("says when no server is set", () => {
    mockLan = { permissionDeclared: true, destinations: [] };
    renderCard(["network.lan"]);
    expect(screen.getByTestId("plugin-page-summary-lan")).toHaveTextContent("not set");
  });
});
