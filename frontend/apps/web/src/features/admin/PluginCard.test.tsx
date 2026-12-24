import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, it, expect, vi } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { PluginCard } from "./PluginCard";

vi.mock("@tanstack/react-router", () => ({
  Link: ({ children, to, className }: { children: React.ReactNode; to: string; className?: string }) => (
    <a href={to} className={className}>{children}</a>
  ),
  useRouterState: () => ({ location: { pathname: "/" } }),
}));

vi.mock("@evey/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@evey/api")>()),
  useAdminPluginServiceGetPluginConfig: () => ({ data: undefined, isLoading: false }),
  useAdminPluginServiceUpdatePluginConfig: () => ({ mutate: vi.fn(), isPending: false }),
  useAdminPluginServiceGetPluginLogs: () => ({ data: undefined, isLoading: false }),
  eveyFetch: vi.fn().mockReturnValue(new Promise(() => {})),
}));

vi.mock("@evey/store", () => ({
  toast: { success: vi.fn(), error: vi.fn() },
  useDemoStore: (sel: (s: { demoLocked: string[] }) => unknown) => sel({ demoLocked: [] }),
}));

// PluginUpdateDialog opens a Modal via createPortal; render inline for test assertions
vi.mock("react-dom", async (importOriginal) => {
  const actual = await importOriginal<typeof import("react-dom")>();
  return { ...actual, createPortal: (node: React.ReactNode) => node };
});

function Wrapper({ children }: { children: React.ReactNode }) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return <QueryClientProvider client={qc}>{children}</QueryClientProvider>;
}

const basePlugin = {
  id: "p1",
  name: "My Plugin",
  version: "1.0.0",
  language: "go",
  description: "A test plugin",
  state: "PLUGIN_STATE_RUNNING" as const,
  enabled: true,
};

describe("PluginCard", () => {
  it("renders plugin name and version", () => {
    render(
      <PluginCard
        plugin={basePlugin as never}
        onEnable={vi.fn()}
        onDisable={vi.fn()}
        onUninstall={vi.fn()}
      />,
      { wrapper: Wrapper },
    );
    expect(screen.getByText("My Plugin")).toBeInTheDocument();
    expect(screen.getByText("v1.0.0 - go")).toBeInTheDocument();
  });

  it("shows the version alone for a plugin without a language", () => {
    render(
      <PluginCard
        plugin={{ ...basePlugin, language: "" } as never}
        onEnable={vi.fn()}
        onDisable={vi.fn()}
        onUninstall={vi.fn()}
      />,
      { wrapper: Wrapper }
    );
    expect(screen.getByText("v1.0.0")).toBeInTheDocument();
  });

  it("shows the Deprecated API badge with the deprecated fields the plugin sent and their replacements", () => {
    render(
      <PluginCard
        plugin={{
          ...basePlugin,
          deprecatedApi: true,
          deprecatedFields: ["EmitEventRequest.payload -> payload_json", "EventResponse.result -> result_json"],
        } as never}
        onEnable={vi.fn()}
        onDisable={vi.fn()}
        onUninstall={vi.fn()}
      />,
      { wrapper: Wrapper },
    );
    const badge = screen.getByTestId("plugin-deprecated-api");
    expect(badge).toHaveTextContent("Deprecated API");
    expect(badge.getAttribute("title")).toContain("EmitEventRequest.payload -> payload_json; EventResponse.result -> result_json");
    expect(badge.getAttribute("title")).toContain("keep working");
    expect(badge.getAttribute("title")).not.toMatch(/0\.2\.0|refuse/);
  });

  it("shows no Deprecated API badge for a plugin that sent no deprecated field", () => {
    render(
      <PluginCard
        plugin={{ ...basePlugin, deprecatedApi: false, deprecatedFields: [] } as never}
        onEnable={vi.fn()}
        onDisable={vi.fn()}
        onUninstall={vi.fn()}
      />,
      { wrapper: Wrapper },
    );
    expect(screen.queryByTestId("plugin-deprecated-api")).toBeNull();
  });

  it("renders description when present", () => {
    render(
      <PluginCard
        plugin={basePlugin as never}
        onEnable={vi.fn()}
        onDisable={vi.fn()}
        onUninstall={vi.fn()}
      />,
      { wrapper: Wrapper },
    );
    expect(screen.getByText("A test plugin")).toBeInTheDocument();
  });

  it("shows Disable button when enabled", () => {
    render(
      <PluginCard
        plugin={basePlugin as never}
        onEnable={vi.fn()}
        onDisable={vi.fn()}
        onUninstall={vi.fn()}
      />,
      { wrapper: Wrapper },
    );
    expect(screen.getByRole("button", { name: "Disable" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Enable" })).not.toBeInTheDocument();
  });

  it("shows Enable button when disabled", () => {
    render(
      <PluginCard
        plugin={{ ...basePlugin, enabled: false } as never}
        onEnable={vi.fn()}
        onDisable={vi.fn()}
        onUninstall={vi.fn()}
      />,
      { wrapper: Wrapper },
    );
    expect(screen.getByRole("button", { name: "Enable" })).toBeInTheDocument();
  });

  it("calls onDisable when Disable clicked", async () => {
    const onDisable = vi.fn();
    render(
      <PluginCard
        plugin={basePlugin as never}
        onEnable={vi.fn()}
        onDisable={onDisable}
        onUninstall={vi.fn()}
      />,
      { wrapper: Wrapper },
    );
    await userEvent.click(screen.getByRole("button", { name: "Disable" }));
    expect(onDisable).toHaveBeenCalledOnce();
  });

  it("calls onEnable when Enable clicked", async () => {
    const onEnable = vi.fn();
    render(
      <PluginCard
        plugin={{ ...basePlugin, enabled: false } as never}
        onEnable={onEnable}
        onDisable={vi.fn()}
        onUninstall={vi.fn()}
      />,
      { wrapper: Wrapper },
    );
    await userEvent.click(screen.getByRole("button", { name: "Enable" }));
    expect(onEnable).toHaveBeenCalledOnce();
  });

  it("calls onUninstall when Uninstall clicked", async () => {
    const onUninstall = vi.fn();
    render(
      <PluginCard
        plugin={basePlugin as never}
        onEnable={vi.fn()}
        onDisable={vi.fn()}
        onUninstall={onUninstall}
      />,
      { wrapper: Wrapper },
    );
    await userEvent.click(screen.getByRole("button", { name: "Uninstall" }));
    expect(onUninstall).toHaveBeenCalledOnce();
  });

  it("shows Running badge for running state", () => {
    render(
      <PluginCard
        plugin={basePlugin as never}
        onEnable={vi.fn()}
        onDisable={vi.fn()}
        onUninstall={vi.fn()}
      />,
      { wrapper: Wrapper },
    );
    expect(screen.getByText("Running")).toBeInTheDocument();
  });

  it("shows Error badge for error state", () => {
    render(
      <PluginCard
        plugin={{ ...basePlugin, state: "PLUGIN_STATE_ERROR" } as never}
        onEnable={vi.fn()}
        onDisable={vi.fn()}
        onUninstall={vi.fn()}
      />,
      { wrapper: Wrapper },
    );
    expect(screen.getByText("Error")).toBeInTheDocument();
  });

  it("shows 'Update from source...' button", () => {
    render(
      <PluginCard
        plugin={basePlugin as never}
        onEnable={vi.fn()}
        onDisable={vi.fn()}
        onUninstall={vi.fn()}
      />,
      { wrapper: Wrapper },
    );
    expect(screen.getByTestId("plugin-update-toggle")).toBeInTheDocument();
  });

  it("reveals source input when Update button clicked", async () => {
    render(
      <PluginCard
        plugin={basePlugin as never}
        onEnable={vi.fn()}
        onDisable={vi.fn()}
        onUninstall={vi.fn()}
      />,
      { wrapper: Wrapper },
    );
    await userEvent.click(screen.getByTestId("plugin-update-toggle"));
    expect(screen.getByPlaceholderText("https://example.com/plugin-v2.zip")).toBeInTheDocument();
    expect(screen.getByTestId("plugin-update-preview-btn")).toBeDisabled();
  });

  it("disables the toggle button while a toggle is in flight (anti double-submit)", () => {
    // toggling is driven by the parent mutation's isPending, so it clears on
    // settle (success AND error) - unlike a local on-click flag that would
    // stay stuck on a failed toggle.
    const { rerender } = render(
      <PluginCard plugin={basePlugin as never} onEnable={vi.fn()} onDisable={vi.fn()} onUninstall={vi.fn()} toggling={false} />,
      { wrapper: Wrapper },
    );
    expect(screen.getByRole("button", { name: "Disable" })).toBeEnabled();

    rerender(
      <PluginCard plugin={basePlugin as never} onEnable={vi.fn()} onDisable={vi.fn()} onUninstall={vi.fn()} toggling={true} />,
    );
    expect(screen.getByRole("button", { name: "Disable" })).toBeDisabled();
  });

  it("re-enables the toggle button after a failed toggle settles", () => {
    // Regression guard: a failed enable/disable leaves plugin.enabled unchanged;
    // the button must still recover once toggling (isPending) returns to false.
    const plugin = { ...basePlugin, enabled: false };
    const { rerender } = render(
      <PluginCard plugin={plugin as never} onEnable={vi.fn()} onDisable={vi.fn()} onUninstall={vi.fn()} toggling={true} />,
      { wrapper: Wrapper },
    );
    expect(screen.getByRole("button", { name: "Enable" })).toBeDisabled();

    // Mutation failed: isPending -> false, plugin.enabled stays false.
    rerender(
      <PluginCard plugin={plugin as never} onEnable={vi.fn()} onDisable={vi.fn()} onUninstall={vi.fn()} toggling={false} />,
    );
    expect(screen.getByRole("button", { name: "Enable" })).toBeEnabled();
  });

  it("opens PluginUpdateDialog after entering source and clicking Preview", async () => {
    render(
      <PluginCard
        plugin={basePlugin as never}
        onEnable={vi.fn()}
        onDisable={vi.fn()}
        onUninstall={vi.fn()}
      />,
      { wrapper: Wrapper },
    );
    await userEvent.click(screen.getByTestId("plugin-update-toggle"));
    await userEvent.type(screen.getByPlaceholderText("https://example.com/plugin-v2.zip"), "https://example.com/plugin-v2.zip");
    await userEvent.click(screen.getByTestId("plugin-update-preview-btn"));
    // Dialog opens (the plain "Update" text also lives on the toggle button,
    // so assert the modal itself rather than a text match)
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });

  describe("signature states", () => {
    const renderCard = (signature?: object) =>
      render(
        <PluginCard
          plugin={{ ...basePlugin, signature } as never}
          onEnable={vi.fn()}
          onDisable={vi.fn()}
          onUninstall={vi.fn()}
        />,
        { wrapper: Wrapper },
      );
    const fp = "sha256:abcd1234ef567890";

    it("shows the publisher name and the full fingerprint on hover for a trusted key", () => {
      renderCard({ verified: true, trusted: true, publisher: "Acme", keyFingerprint: fp });
      const badge = screen.getByTestId("plugin-signature");
      expect(badge).toHaveTextContent("Signed by Acme");
      expect(badge).toHaveAttribute("title", fp);
      expect(screen.queryByTestId("plugin-trust-key")).not.toBeInTheDocument();
    });

    it("offers Trust this key for a verified but unknown key", async () => {
      renderCard({ verified: true, trusted: false, keyFingerprint: fp });
      expect(screen.getByTestId("plugin-signature")).toHaveTextContent("Signed - unknown key sha256:abcd1234...");
      await userEvent.click(screen.getByTestId("plugin-trust-key"));
      expect(screen.getByTestId("plugin-trust-confirm")).toBeDisabled();
    });

    it("shows Unsigned when there is no signature", () => {
      renderCard(undefined);
      expect(screen.getByTestId("plugin-signature")).toHaveTextContent("Unsigned");
      expect(screen.queryByTestId("plugin-trust-key")).not.toBeInTheDocument();
    });

    it("shows Invalid signature when the key is present and verification failed", () => {
      renderCard({ verified: false, keyFingerprint: fp, error: "signature mismatch" });
      expect(screen.getByTestId("plugin-signature")).toHaveTextContent("Invalid signature");
    });
  });
});
