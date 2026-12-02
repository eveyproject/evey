import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, within } from "@testing-library/react";
import { SecretsStatusBanner, PluginConfigReentryNotice } from "./SecretsReentry";
import { ApiKeysCard } from "./serverConfig/ApiKeysCard";

const sysInfo = vi.hoisted(() => ({ data: undefined as unknown }));
vi.mock("@evey/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@evey/api")>()),
  useAdminSystemServiceGetSystemInfo: () => ({ data: sysInfo.data }),
}));
vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (k: string, o?: Record<string, string>) => (o ? `${k} ${JSON.stringify(o)}` : k) }),
}));
vi.mock("@evey/store", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("./serverConfig/hooks", () => ({
  useSetConfigEntry: () => ({ mutate: vi.fn(), isPending: false }),
  useDeleteConfigEntry: () => ({ mutate: vi.fn(), isPending: false }),
}));

beforeEach(() => {
  sysInfo.data = undefined;
});

describe("SecretsStatusBanner", () => {
  it("stays hidden while the key is loaded and every secret opens", () => {
    sysInfo.data = { secrets: { keyOk: true, keyId: "ab12", needsReentry: [] } };
    render(<SecretsStatusBanner />);
    expect(screen.queryByTestId("secrets-banner")).toBeNull();
  });

  it("lists every secret to type again", () => {
    sysInfo.data = {
      secrets: {
        keyOk: true,
        needsReentry: [
          { kind: "server_config", ref: "api.tmdb_key" },
          { kind: "plugin_config", ref: "p1", field: "token", label: "Importer" },
          { kind: "plugin_lan", ref: "p1", label: "Importer" },
          { kind: "webhook", ref: "w1", field: "secret", label: "Hook" },
        ],
      },
    };
    render(<SecretsStatusBanner />);
    const list = within(screen.getByTestId("secrets-banner-list")).getAllByRole("listitem");
    expect(list).toHaveLength(4);
    expect(list[0]).toHaveTextContent("api.tmdb_key");
    expect(list[1]).toHaveTextContent("Importer");
    expect(list[1]).toHaveTextContent("token");
    expect(list[3]).toHaveTextContent("Hook");
  });

  it("says the key cannot be read, with the reason", () => {
    sysInfo.data = { secrets: { keyOk: false, keyError: "malformed key file", needsReentry: [] } };
    render(<SecretsStatusBanner />);
    const banner = screen.getByTestId("secrets-banner");
    expect(banner).toHaveTextContent("admin.secrets.keyMissingTitle");
    expect(banner).toHaveTextContent("malformed key file");
  });
});

describe("re-entry markers", () => {
  it("the plugin config notice names the fields, and is silent without any", () => {
    const { rerender } = render(<PluginConfigReentryNotice fields={["token", "password"]} />);
    expect(screen.getByTestId("plugin-config-reentry")).toHaveTextContent("token, password");
    rerender(<PluginConfigReentryNotice fields={[]} />);
    expect(screen.queryByTestId("plugin-config-reentry")).toBeNull();
  });

  it("an API key that cannot be decrypted carries the badge", () => {
    render(<ApiKeysCard entries={[{ key: "api.omdb_key", value: "••••••••", needsReentry: true }, { key: "api.tmdb_key", value: "••••••••" }]} />);
    expect(within(screen.getByTestId("api-key-row-api.omdb_key")).getByTestId("secret-reentry-badge")).toBeInTheDocument();
    expect(within(screen.getByTestId("api-key-row-api.tmdb_key")).queryByTestId("secret-reentry-badge")).toBeNull();
  });
});
