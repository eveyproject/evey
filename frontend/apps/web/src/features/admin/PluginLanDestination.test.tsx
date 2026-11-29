import { render, screen, fireEvent } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { PluginLanDestination, groupFingerprint, labelProblem, presetOf, serverKindLabel, validTemplate } from "./PluginLanDestination";

const mockProbe = vi.fn();
const mockSet = vi.fn();
const mockAdd = vi.fn();
type Probe = Record<string, unknown>;
let mockData: Record<string, unknown> | undefined;
let probeResult: Probe = {};

vi.mock("@evey/api", () => ({
  useAdminPluginServiceProbePluginLanDestination: (opts: { mutation: { onSuccess: (r: Probe, v: unknown) => void } }) => ({
    mutate: (vars: { data: { url: string } }) => { mockProbe(vars); opts.mutation.onSuccess(probeResult, vars); },
    isPending: false,
  }),
  useAdminPluginServiceSetPluginLanDestination: () => ({ mutate: mockSet, isPending: false }),
  useAdminPluginServiceSetPluginLanDestination2: () => ({ mutate: mockAdd, isPending: false }),
  getAdminPluginServiceListPluginLanDestinationsQueryKey: (id: string) => ["lan", id],
  apiErrorMessage: (_e: unknown, _t: unknown, fallback: string) => fallback,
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

const FP = "ab".repeat(32);

// A stored source is edited in place (PUT); without one the form adds a new source (POST).
function renderDest(otherLabels: string[] = []) {
  return render(<PluginLanDestination pluginId="bridge" source={mockData?.granted ? mockData : undefined} otherLabels={otherLabels} />);
}

function check(url: string) {
  const label = screen.getByTestId("lan-label") as HTMLInputElement;
  if (!label.value) fireEvent.change(label, { target: { value: "Living room" } });
  fireEvent.change(screen.getByTestId("lan-url"), { target: { value: url } });
  fireEvent.click(screen.getByTestId("lan-check"));
}

describe("PluginLanDestination", () => {
  beforeEach(() => {
    mockProbe.mockClear();
    mockSet.mockClear();
    mockAdd.mockClear();
    mockData = { pluginId: "bridge", permissionDeclared: true, granted: false };
    probeResult = {};
  });

  it("warns about plain HTTP and the data the plugin will see", () => {
    probeResult = { scheme: "http", host: "jellyfin", port: 8096, resolvedIp: "172.18.0.5", plainHttp: true, reachable: true };
    renderDest();
    expect(screen.getByTestId("lan-data-warning")).toBeInTheDocument();
    check("http://jellyfin:8096");
    expect(mockProbe).toHaveBeenCalledWith({ pluginId: "bridge", data: { url: "http://jellyfin:8096" } });
    expect(screen.getByTestId("lan-plain-http")).toHaveTextContent("unencrypted");
    expect(screen.getByTestId("lan-probe-ip")).toHaveTextContent("172.18.0.5");
  });

  it("blocks the grant until the probe is confirmed, then sends what was confirmed", () => {
    probeResult = { scheme: "https", host: "plex.lan", port: 32400, resolvedIp: "192.168.1.20", reachable: true, certSha256: FP, certSubject: "CN=*.plex.direct" };
    renderDest();
    const grant = () => screen.getByTestId("lan-grant") as HTMLButtonElement;
    expect(grant().disabled).toBe(true);
    check("https://plex.lan:32400");
    expect(screen.getByTestId("lan-probe-cert")).toHaveTextContent(groupFingerprint(FP));
    expect(grant().disabled).toBe(true);
    fireEvent.click(screen.getByTestId("lan-confirm-ip"));
    expect(grant().disabled).toBe(true);
    fireEvent.click(screen.getByTestId("lan-confirm-cert"));
    expect(grant().disabled).toBe(false);

    fireEvent.change(screen.getByTestId("lan-mode"), { target: { value: "header" } });
    expect(grant().disabled).toBe(true);
    fireEvent.change(screen.getByTestId("lan-name"), { target: { value: "X-Plex-Token" } });
    fireEvent.change(screen.getByTestId("lan-secret"), { target: { value: "s3cret-token" } });
    expect(grant().disabled).toBe(false);
    fireEvent.click(grant());
    expect(mockAdd).toHaveBeenCalledWith({
      pluginId: "bridge",
      data: {
        label: "Living room", serverKind: "",
        url: "https://plex.lan:32400", injectMode: "header", injectName: "X-Plex-Token", injectValueTemplate: "{key}", secret: "s3cret-token",
        confirmedIp: "192.168.1.20", confirmedCertSha256: FP,
      },
    });

    // Editing the address voids the probe.
    fireEvent.change(screen.getByTestId("lan-url"), { target: { value: "https://other:32400" } });
    expect(grant().disabled).toBe(true);
    expect(screen.queryByTestId("lan-probe")).toBeNull();
  });

  it("the Jellyfin preset sends the key in the Authorization header through its template", () => {
    probeResult = { scheme: "http", host: "jellyfin", port: 8096, resolvedIp: "172.18.0.5", plainHttp: true, reachable: true };
    renderDest();
    check("http://jellyfin:8096");
    fireEvent.click(screen.getByTestId("lan-confirm-ip"));
    fireEvent.change(screen.getByTestId("lan-preset"), { target: { value: "jellyfin" } });
    expect(screen.queryByTestId("lan-mode")).toBeNull();
    expect(screen.queryByTestId("lan-template")).toBeNull();
    fireEvent.change(screen.getByTestId("lan-secret"), { target: { value: "jf-key" } });
    fireEvent.click(screen.getByTestId("lan-grant"));
    expect(mockAdd).toHaveBeenCalledWith({
      pluginId: "bridge",
      data: {
        label: "Living room", serverKind: "",
        url: "http://jellyfin:8096", injectMode: "header", injectName: "Authorization",
        injectValueTemplate: 'MediaBrowser Token="{key}"', secret: "jf-key", confirmedIp: "172.18.0.5", confirmedCertSha256: "",
      },
    });
  });

  it("the Plex preset sends the bare key as X-Plex-Token in the query", () => {
    probeResult = { scheme: "http", host: "plex", port: 32400, resolvedIp: "172.18.0.6", plainHttp: true, reachable: true };
    renderDest();
    check("http://plex:32400");
    fireEvent.click(screen.getByTestId("lan-confirm-ip"));
    fireEvent.change(screen.getByTestId("lan-preset"), { target: { value: "plex" } });
    fireEvent.change(screen.getByTestId("lan-secret"), { target: { value: "plex-key" } });
    fireEvent.click(screen.getByTestId("lan-grant"));
    expect(mockAdd).toHaveBeenCalledWith(expect.objectContaining({
      data: expect.objectContaining({ injectMode: "query", injectName: "X-Plex-Token", injectValueTemplate: "{key}" }),
    }));
  });

  it("the Jellyfin ApiKey preset is an explicit fallback that sends the key as ApiKey in the query", () => {
    probeResult = { scheme: "http", host: "jellyfin", port: 8096, resolvedIp: "172.18.0.5", plainHttp: true, reachable: true };
    renderDest();
    check("http://jellyfin:8096");
    fireEvent.click(screen.getByTestId("lan-confirm-ip"));
    expect(screen.queryByTestId("lan-preset-fallback")).toBeNull();
    fireEvent.change(screen.getByTestId("lan-preset"), { target: { value: "jellyfinQuery" } });
    expect(screen.getByTestId("lan-preset-fallback")).toHaveTextContent("Authorization header");
    fireEvent.change(screen.getByTestId("lan-secret"), { target: { value: "jf-key" } });
    fireEvent.click(screen.getByTestId("lan-grant"));
    expect(mockAdd).toHaveBeenCalledTimes(1);
    expect(mockAdd).toHaveBeenCalledWith(expect.objectContaining({
      data: expect.objectContaining({ injectMode: "query", injectName: "ApiKey", injectValueTemplate: "{key}", secret: "jf-key" }),
    }));
  });

  it("the header preset stays the default choice for Jellyfin: the fallback is never picked on its own", () => {
    probeResult = { scheme: "http", host: "jellyfin", port: 8096, resolvedIp: "172.18.0.5", plainHttp: true, reachable: true };
    renderDest();
    check("http://jellyfin:8096");
    fireEvent.click(screen.getByTestId("lan-confirm-ip"));
    fireEvent.change(screen.getByTestId("lan-preset"), { target: { value: "jellyfin" } });
    fireEvent.change(screen.getByTestId("lan-secret"), { target: { value: "jf-key" } });
    fireEvent.click(screen.getByTestId("lan-grant"));
    expect(mockAdd).toHaveBeenCalledTimes(1);
    expect(mockAdd).toHaveBeenCalledWith(expect.objectContaining({
      data: expect.objectContaining({ injectMode: "header", injectName: "Authorization" }),
    }));
    expect((screen.getByTestId("lan-preset") as HTMLSelectElement).value).toBe("jellyfin");
  });

  it("custom mode shows the template and blocks an invalid one", () => {
    probeResult = { scheme: "http", host: "jf", port: 8096, resolvedIp: "172.18.0.5", plainHttp: true, reachable: true };
    renderDest();
    check("http://jf:8096");
    fireEvent.click(screen.getByTestId("lan-confirm-ip"));
    fireEvent.change(screen.getByTestId("lan-mode"), { target: { value: "header" } });
    fireEvent.change(screen.getByTestId("lan-name"), { target: { value: "Authorization" } });
    fireEvent.change(screen.getByTestId("lan-secret"), { target: { value: "k" } });
    const grant = () => screen.getByTestId("lan-grant") as HTMLButtonElement;
    expect(grant().disabled).toBe(false);
    fireEvent.change(screen.getByTestId("lan-template"), { target: { value: "Bearer" } });
    expect(grant().disabled).toBe(true);
    expect(screen.getByText(/must hold \{key\} exactly once/)).toBeInTheDocument();
    fireEvent.change(screen.getByTestId("lan-template"), { target: { value: "Bearer {key}" } });
    expect(grant().disabled).toBe(false);
    fireEvent.click(grant());
    expect(mockAdd).toHaveBeenCalledWith(expect.objectContaining({
      data: expect.objectContaining({ injectName: "Authorization", injectValueTemplate: "Bearer {key}" }),
    }));
  });

  it("a stored Jellyfin grant reopens on its preset and shows its template", () => {
    mockData = {
      pluginId: "bridge", sourceId: "src-1", label: "Den", permissionDeclared: true, granted: true, scheme: "http", host: "jf", port: 8096,
      pinnedIp: "172.18.0.5", injectMode: "header", injectName: "Authorization",
      injectValueTemplate: 'MediaBrowser Token="{key}"', hasSecret: true,
    };
    renderDest();
    expect(screen.getByTestId("lan-summary-template")).toHaveTextContent('MediaBrowser Token="{key}"');
    fireEvent.click(screen.getByTestId("lan-change"));
    expect((screen.getByTestId("lan-preset") as HTMLSelectElement).value).toBe("jellyfin");
  });

  it("presetOf and validTemplate mirror the server rules", () => {
    expect(presetOf("header", "authorization", 'MediaBrowser Token="{key}"')).toBe("jellyfin");
    expect(presetOf("query", "X-Plex-Token", "")).toBe("plex");
    expect(presetOf("query", "ApiKey", "{key}")).toBe("jellyfinQuery");
    expect(presetOf("header", "ApiKey", "{key}")).toBe("custom");
    expect(validTemplate("")).toBe(true);
    expect(validTemplate('MediaBrowser Token="{key}"')).toBe(true);
    expect(validTemplate("{key}{key}")).toBe(false);
    expect(validTemplate("no placeholder")).toBe(false);
    expect(validTemplate("{key}\r\nX-Evil: 1")).toBe(false);
    expect(validTemplate("x".repeat(256) + "{key}")).toBe(false);
  });

  it("an unreachable server shows its error and blocks the grant", () => {
    probeResult = { scheme: "http", host: "nas", port: 8096, reachable: false, error: "connection refused" };
    renderDest();
    check("http://nas:8096");
    expect(screen.getByTestId("lan-unreachable")).toHaveTextContent("connection refused");
    expect(screen.queryByTestId("lan-confirm-ip")).toBeNull();
    expect((screen.getByTestId("lan-grant") as HTMLButtonElement).disabled).toBe(true);
  });

  it("the granted view never renders a key value and reports a changed address", () => {
    mockData = {
      pluginId: "bridge", sourceId: "src-1", label: "Den", permissionDeclared: true, granted: true, scheme: "https", host: "plex.lan", port: 32400,
      pinnedIp: "192.168.1.20", certSha256: FP, injectMode: "header", injectName: "X-Plex-Token", hasSecret: true,
      grantedByName: "admin", grantedAt: new Date(0).toISOString(), addressChanged: true, currentIp: "192.168.1.99",
      // Not in the message; present here to prove the view never prints a key.
      secret: "should-never-show",
    };
    const { container } = renderDest();
    expect(screen.getByTestId("lan-summary-key")).toHaveTextContent("key stored");
    expect(container.textContent).not.toContain("should-never-show");
    expect(container.querySelector('input[type="password"]')).toBeNull();
    expect(screen.getByTestId("lan-address-changed")).toHaveTextContent("192.168.1.99");
  });

  it("revoke asks for confirmation first", () => {
    mockData = { pluginId: "bridge", sourceId: "src-1", label: "Den", permissionDeclared: true, granted: true, scheme: "http", host: "jf", port: 8096, pinnedIp: "172.18.0.5", injectMode: "none" };
    renderDest();
    fireEvent.click(screen.getByTestId("lan-revoke"));
    expect(mockSet).not.toHaveBeenCalled();
    // The confirmation names the source and says its import data goes with it.
    expect(screen.getByTestId("lan-revoke-text")).toHaveTextContent("Den");
    expect(screen.getByTestId("lan-revoke-text")).toHaveTextContent("user mapping and its last import report");
    fireEvent.click(screen.getByTestId("lan-revoke-confirm"));
    expect(mockSet).toHaveBeenCalledWith({ pluginId: "bridge", sourceId: "src-1", data: { revoke: true } });
  });

  it("changing the destination requires the key again", () => {
    mockData = { pluginId: "bridge", sourceId: "src-1", label: "Den", permissionDeclared: true, granted: true, scheme: "http", host: "jf", port: 8096, pinnedIp: "172.18.0.5", injectMode: "query", injectName: "ApiKey", hasSecret: true };
    probeResult = { scheme: "http", host: "jf2", port: 8096, resolvedIp: "172.18.0.6", plainHttp: true, reachable: true };
    renderDest();
    fireEvent.click(screen.getByTestId("lan-change"));
    expect((screen.getByTestId("lan-secret") as HTMLInputElement).value).toBe("");
    check("http://jf2:8096");
    fireEvent.click(screen.getByTestId("lan-confirm-ip"));
    expect((screen.getByTestId("lan-grant") as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByTestId("lan-grant-hint")).toHaveTextContent("key");
  });

  it("a key the server can no longer read must be typed again, even for the same destination", () => {
    mockData = {
      pluginId: "bridge", sourceId: "src-1", label: "Den", permissionDeclared: true, granted: true, scheme: "http", host: "jf", port: 8096,
      pinnedIp: "172.18.0.5", injectMode: "header", injectName: "X-Api-Key", hasSecret: true, secretNeedsReentry: true,
    };
    probeResult = { scheme: "http", host: "jf", port: 8096, resolvedIp: "172.18.0.5", plainHttp: true, reachable: true };
    renderDest();
    expect(screen.getByTestId("lan-secret-reentry")).toHaveTextContent("can no longer be read");
    expect(screen.getByTestId("lan-summary-key")).toHaveTextContent("key to type again");
    fireEvent.click(screen.getByTestId("lan-change"));
    check("http://jf:8096");
    fireEvent.click(screen.getByTestId("lan-confirm-ip"));
    expect((screen.getByTestId("lan-secret") as HTMLInputElement).placeholder).toBe("");
    expect((screen.getByTestId("lan-grant") as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(screen.getByTestId("lan-secret"), { target: { value: "new-key" } });
    expect((screen.getByTestId("lan-grant") as HTMLButtonElement).disabled).toBe(false);
  });

  it("choosing a server type preselects its key preset, and the type and label travel with the grant", () => {
    probeResult = { scheme: "http", host: "media", port: 8096, resolvedIp: "172.18.0.5", plainHttp: true, reachable: true };
    renderDest();
    fireEvent.change(screen.getByTestId("lan-server-kind"), { target: { value: "jellyfin" } });
    expect((screen.getByTestId("lan-preset") as HTMLSelectElement).value).toBe("jellyfin");
    fireEvent.change(screen.getByTestId("lan-server-kind"), { target: { value: "plex" } });
    expect((screen.getByTestId("lan-preset") as HTMLSelectElement).value).toBe("plex");
    // Back to "detect automatically": the key settings stay as they are.
    fireEvent.change(screen.getByTestId("lan-server-kind"), { target: { value: "" } });
    expect((screen.getByTestId("lan-preset") as HTMLSelectElement).value).toBe("plex");
    fireEvent.change(screen.getByTestId("lan-server-kind"), { target: { value: "jellyfin" } });
    fireEvent.change(screen.getByTestId("lan-label"), { target: { value: "  Salon  " } });
    check("http://media:8096");
    fireEvent.click(screen.getByTestId("lan-confirm-ip"));
    fireEvent.change(screen.getByTestId("lan-secret"), { target: { value: "jf-key" } });
    fireEvent.click(screen.getByTestId("lan-grant"));
    expect(mockSet).not.toHaveBeenCalled();
    expect(mockAdd).toHaveBeenCalledWith({
      pluginId: "bridge",
      data: expect.objectContaining({
        label: "Salon", serverKind: "jellyfin", injectMode: "header", injectName: "Authorization",
        injectValueTemplate: 'MediaBrowser Token="{key}"', secret: "jf-key",
      }),
    });
  });

  it("a label is required and unique among the plugin's sources", () => {
    probeResult = { scheme: "http", host: "media", port: 8096, resolvedIp: "172.18.0.5", plainHttp: true, reachable: true };
    renderDest(["Plex maison"]);
    fireEvent.change(screen.getByTestId("lan-label"), { target: { value: "plex MAISON" } });
    check("http://media:8096");
    fireEvent.click(screen.getByTestId("lan-confirm-ip"));
    const grant = () => screen.getByTestId("lan-grant") as HTMLButtonElement;
    expect(grant().disabled).toBe(true);
    expect(screen.getByTestId("lan-grant-hint")).toHaveTextContent("already has this name");
    fireEvent.change(screen.getByTestId("lan-label"), { target: { value: "Jellyfin du salon" } });
    expect(grant().disabled).toBe(false);
    expect(labelProblem("   ", [])).toBe("admin.plugin.lan.labelRequired");
    expect(labelProblem("x".repeat(81), [])).toBe("admin.plugin.lan.labelRequired");
    expect(labelProblem("A", ["b"])).toBeNull();
  });

  it("editing a source changes it in place and keeps its label and type", () => {
    mockData = {
      pluginId: "bridge", sourceId: "src-2", label: "Plex maison", serverKind: "plex", permissionDeclared: true, granted: true,
      scheme: "http", host: "plex", port: 32400, pinnedIp: "172.18.0.6", injectMode: "query", injectName: "X-Plex-Token", hasSecret: true,
    };
    probeResult = { scheme: "http", host: "plex", port: 32400, resolvedIp: "172.18.0.6", plainHttp: true, reachable: true };
    renderDest(["Jellyfin du salon"]);
    fireEvent.click(screen.getByTestId("lan-change"));
    expect((screen.getByTestId("lan-label") as HTMLInputElement).value).toBe("Plex maison");
    expect((screen.getByTestId("lan-server-kind") as HTMLSelectElement).value).toBe("plex");
    check("http://plex:32400");
    fireEvent.click(screen.getByTestId("lan-confirm-ip"));
    fireEvent.click(screen.getByTestId("lan-grant"));
    expect(mockAdd).not.toHaveBeenCalled();
    expect(mockSet).toHaveBeenCalledWith({
      pluginId: "bridge", sourceId: "src-2",
      data: expect.objectContaining({ label: "Plex maison", serverKind: "plex", secret: "" }),
    });
  });

  it("names a server kind for the card subtitle", () => {
    const t = (k: string) => k;
    expect(serverKindLabel("", t)).toBe("admin.plugin.lan.serverKindDetected");
    expect(serverKindLabel("plex", t)).toBe("admin.plugin.lan.serverKindPlex");
    expect(serverKindLabel("emby", t)).toBe("emby");
  });
});
