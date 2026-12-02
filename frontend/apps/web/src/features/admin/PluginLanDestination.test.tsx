import { render, screen, fireEvent, within } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { PluginLanDestination, displayUrl, groupFingerprint, labelProblem, presetOf, serverKindLabel, validTemplate } from "./PluginLanDestination";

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

  it("a stored Jellyfin grant reopens on its preset and names it in plain words", () => {
    mockData = {
      pluginId: "bridge", sourceId: "src-1", label: "Den", permissionDeclared: true, granted: true, scheme: "http", host: "jf", port: 8096,
      pinnedIp: "172.18.0.5", injectMode: "header", injectName: "Authorization",
      injectValueTemplate: 'MediaBrowser Token="{key}"', hasSecret: true,
    };
    renderDest();
    expect(screen.getByTestId("lan-summary-key-text")).toHaveTextContent("Jellyfin API key, sent in the Authorization header");
    expect(screen.getByTestId("lan-summary").textContent).not.toContain("{key}");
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
    expect(screen.getByTestId("lan-summary-key-state")).toHaveTextContent("stored");
    expect(container.textContent).not.toContain("should-never-show");
    expect(container.querySelector('input[type="password"]')).toBeNull();
    expect(screen.getByTestId("lan-address-changed")).toHaveTextContent("192.168.1.99");
  });

  it.each([
    ["the Jellyfin preset", { injectMode: "header", injectName: "Authorization", injectValueTemplate: 'MediaBrowser Token="{key}"' }, "Jellyfin API key, sent in the Authorization header"],
    ["the Jellyfin fallback preset", { injectMode: "query", injectName: "ApiKey", injectValueTemplate: "{key}" }, "Jellyfin API key, in the address (fallback)"],
    ["the Plex preset", { injectMode: "query", injectName: "X-Plex-Token", injectValueTemplate: "" }, "Plex token (X-Plex-Token)"],
    ["a custom header", { injectMode: "header", injectName: "X-Api-Key", injectValueTemplate: "Bearer {key}" }, "In the X-Api-Key header"],
    ["a custom parameter", { injectMode: "query", injectName: "token", injectValueTemplate: "{key}" }, "In the token parameter of the address"],
    ["no key", { injectMode: "none" }, "No key"],
  ])("the granted summary names %s in plain words, never its template", (_name, inject, text) => {
    mockData = {
      pluginId: "bridge", sourceId: "src-1", label: "Den", permissionDeclared: true, granted: true, scheme: "http", host: "jf", port: 8096,
      pinnedIp: "172.18.0.5", hasSecret: true, ...inject,
    };
    renderDest();
    expect(screen.getByTestId("lan-summary-key-text")).toHaveTextContent(text);
    expect(screen.getByTestId("lan-summary").textContent).not.toContain("{key}");
    expect(screen.queryByTestId("lan-summary-key-state") === null).toBe(inject.injectMode === "none");
  });

  it("the summary leaves out the default port and hides the fingerprint until asked", () => {
    mockData = {
      pluginId: "bridge", sourceId: "src-1", label: "Den", permissionDeclared: true, granted: true, scheme: "https", host: "watch.example", port: 443,
      pinnedIp: "203.0.113.7", certSha256: FP, injectMode: "none",
    };
    renderDest();
    expect(screen.getByTestId("lan-summary-url")).toHaveTextContent("https://watch.example");
    expect(screen.getByTestId("lan-summary").textContent).not.toContain(":443");
    expect(screen.getByTestId("lan-summary-ip")).toHaveTextContent("203.0.113.7");
    expect(screen.getByTestId("lan-summary-cert")).toHaveTextContent("Certificate verified");
    expect(screen.queryByTestId("lan-summary-fingerprint")).toBeNull();
    expect(screen.getByTestId("lan-summary").textContent).not.toContain(groupFingerprint(FP));
    const toggle = screen.getByTestId("lan-summary-cert-toggle");
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    fireEvent.click(toggle);
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByTestId("lan-summary-fingerprint")).toHaveTextContent(groupFingerprint(FP));
    expect(screen.getByTestId("lan-summary-fingerprint-copy")).toBeInTheDocument();
    fireEvent.click(toggle);
    expect(screen.queryByTestId("lan-summary-fingerprint")).toBeNull();
  });

  it("displayUrl ends with the base path the tool answers under", () => {
    expect(displayUrl({ scheme: "http", host: "192.168.1.20", port: 8264, basePath: "/radarr" })).toBe("http://192.168.1.20:8264/radarr");
    expect(displayUrl({ scheme: "http", host: "radarr", port: 7878, basePath: "" })).toBe("http://radarr:7878");
  });

  it("displayUrl drops only the default port of the scheme", () => {
    expect(displayUrl({ scheme: "https", host: "a", port: 443 })).toBe("https://a");
    expect(displayUrl({ scheme: "http", host: "a", port: 80 })).toBe("http://a");
    expect(displayUrl({ scheme: "http", host: "a", port: 443 })).toBe("http://a:443");
    expect(displayUrl({ scheme: "https", host: "a", port: 8920 })).toBe("https://a:8920");
  });

  it("revoke is a quiet outlined action, not a solid danger button", () => {
    mockData = { pluginId: "bridge", sourceId: "src-1", label: "Den", permissionDeclared: true, granted: true, scheme: "http", host: "jf", port: 8096, pinnedIp: "172.18.0.5", injectMode: "none" };
    renderDest();
    const revoke = screen.getByTestId("lan-revoke");
    expect(revoke.className).not.toContain("bg-[var(--danger-bg)]");
    expect(revoke.className).toContain("bg-transparent");
    expect(revoke.className).toContain("text-[var(--color-danger)]");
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
    expect(screen.getByTestId("lan-summary-key-state")).toHaveTextContent("key to type again");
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
    fireEvent.click(screen.getByTestId("lan-server-kind-jellyfin"));
    expect((screen.getByTestId("lan-preset") as HTMLSelectElement).value).toBe("jellyfin");
    fireEvent.click(screen.getByTestId("lan-server-kind-plex"));
    expect((screen.getByTestId("lan-preset") as HTMLSelectElement).value).toBe("plex");
    // Back to "detect automatically": the key settings stay as they are.
    fireEvent.click(screen.getByTestId("lan-server-kind-auto"));
    expect((screen.getByTestId("lan-preset") as HTMLSelectElement).value).toBe("plex");
    fireEvent.click(screen.getByTestId("lan-server-kind-jellyfin"));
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
    // A taken name is reported under the name field at once, not under the buttons.
    expect(screen.getByTestId("lan-label")).toHaveAttribute("aria-invalid", "true");
    expect(screen.getByText("Another server of this plugin already has this name.")).toBeInTheDocument();
    expect(screen.queryByTestId("lan-grant-hint")).toBeNull();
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
    expect(screen.getByTestId("lan-server-kind-plex")).toHaveAttribute("aria-checked", "true");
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

  it("the server types are a radio group at the top of the form, and Plex preselects the Plex preset", () => {
    renderDest();
    const group = screen.getByRole("radiogroup", { name: "Server type" });
    const form = screen.getByTestId("lan-form");
    // The type cards come before every other field of the form.
    expect(form.querySelector("input, select, [role=radiogroup]")).toBe(group);
    const radios = within(group).getAllByRole("radio");
    expect(radios.map((r) => r.textContent)).toEqual([
      "Detect automaticallyThe plugin finds out",
      "JellyfinAPI key in the Authorization header",
      "PlexX-Plex-Token",
    ]);
    expect(screen.getByTestId("lan-server-kind-auto")).toHaveAttribute("aria-checked", "true");
    expect(radios.map((r) => r.tabIndex)).toEqual([0, -1, -1]);
    fireEvent.click(screen.getByRole("radio", { name: /^Plex/ }));
    expect(screen.getByTestId("lan-server-kind-plex")).toHaveAttribute("aria-checked", "true");
    expect(screen.getByTestId("lan-server-kind-auto")).toHaveAttribute("aria-checked", "false");
    expect((screen.getByTestId("lan-preset") as HTMLSelectElement).value).toBe("plex");
    expect(screen.getByTestId("lan-secret")).toBeInTheDocument();
  });

  it("the arrow keys move through the server types and pick them", () => {
    renderDest();
    fireEvent.keyDown(screen.getByTestId("lan-server-kind-auto"), { key: "ArrowRight" });
    expect(screen.getByTestId("lan-server-kind-jellyfin")).toHaveAttribute("aria-checked", "true");
    expect(document.activeElement).toBe(screen.getByTestId("lan-server-kind-jellyfin"));
    expect((screen.getByTestId("lan-preset") as HTMLSelectElement).value).toBe("jellyfin");
    fireEvent.keyDown(screen.getByTestId("lan-server-kind-jellyfin"), { key: "End" });
    expect(screen.getByTestId("lan-server-kind-plex")).toHaveAttribute("aria-checked", "true");
    fireEvent.keyDown(screen.getByTestId("lan-server-kind-plex"), { key: "ArrowRight" });
    expect(screen.getByTestId("lan-server-kind-auto")).toHaveAttribute("aria-checked", "true");
  });

  it("an empty name is reported under the name field only after a submit attempt", () => {
    probeResult = { scheme: "http", host: "media", port: 8096, resolvedIp: "172.18.0.5", plainHttp: true, reachable: true };
    renderDest();
    fireEvent.change(screen.getByTestId("lan-url"), { target: { value: "http://media:8096" } });
    fireEvent.click(screen.getByTestId("lan-check"));
    fireEvent.click(screen.getByTestId("lan-confirm-ip"));
    const message = "Give this server a name, 80 characters at most.";
    expect(screen.queryByText(message)).toBeNull();
    const grant = screen.getByTestId("lan-grant") as HTMLButtonElement;
    expect(grant.disabled).toBe(false);
    fireEvent.click(grant);
    expect(mockAdd).not.toHaveBeenCalled();
    const label = screen.getByTestId("lan-label");
    const error = screen.getByText(message);
    // Under its own field: inside the name field's wrapper, linked to the input.
    expect(label.parentElement).toContainElement(error);
    expect(label).toHaveAttribute("aria-describedby", error.id);
    expect(document.activeElement).toBe(label);
    expect(grant.disabled).toBe(true);
    fireEvent.change(label, { target: { value: "Salon" } });
    expect(screen.queryByText(message)).toBeNull();
    fireEvent.click(grant);
    expect(mockAdd).toHaveBeenCalledWith(expect.objectContaining({ data: expect.objectContaining({ label: "Salon" }) }));
  });

  it("an empty name is also reported once the field is left", () => {
    renderDest();
    expect(screen.queryByText("Give this server a name, 80 characters at most.")).toBeNull();
    fireEvent.blur(screen.getByTestId("lan-label"));
    expect(screen.getByText("Give this server a name, 80 characters at most.")).toBeInTheDocument();
  });

  it("\"No key\" hides the fields that only matter with a key", () => {
    renderDest();
    expect((screen.getByTestId("lan-preset") as HTMLSelectElement).value).toBe("custom");
    expect((screen.getByTestId("lan-mode") as HTMLSelectElement).value).toBe("none");
    expect(screen.queryByTestId("lan-name")).toBeNull();
    expect(screen.queryByTestId("lan-template")).toBeNull();
    expect(screen.queryByTestId("lan-secret")).toBeNull();
    fireEvent.change(screen.getByTestId("lan-mode"), { target: { value: "header" } });
    expect(screen.getByTestId("lan-name")).toBeInTheDocument();
    expect(screen.getByTestId("lan-template")).toBeInTheDocument();
    expect(screen.getByTestId("lan-secret")).toHaveAttribute("type", "password");
    fireEvent.change(screen.getByTestId("lan-mode"), { target: { value: "none" } });
    expect(screen.queryByTestId("lan-secret")).toBeNull();
  });

  it("groups the form in Server, Connection and Access key sections", () => {
    renderDest();
    const server = screen.getByRole("region", { name: "Server" });
    const connection = screen.getByRole("region", { name: "Connection" });
    const key = screen.getByRole("region", { name: "Access key" });
    expect(within(server).getByTestId("lan-label")).toBeInTheDocument();
    expect(within(connection).getByTestId("lan-url")).toBeInTheDocument();
    expect(within(connection).getByTestId("lan-check")).toBeInTheDocument();
    expect(within(key).getByTestId("lan-preset")).toBeInTheDocument();
  });

  it("a standing warning is a note, one that answers a check is announced", () => {
    probeResult = { scheme: "http", host: "jellyfin", port: 8096, resolvedIp: "172.18.0.5", plainHttp: true, reachable: true };
    renderDest();
    const note = screen.getByTestId("lan-data-warning");
    expect(note).toHaveAttribute("role", "note");
    expect(note).toHaveTextContent("The plugin will see the data");
    expect(note.querySelector("svg")).toHaveAttribute("aria-hidden", "true");
    check("http://jellyfin:8096");
    expect(screen.getByTestId("lan-plain-http")).toHaveAttribute("role", "alert");
  });
});
