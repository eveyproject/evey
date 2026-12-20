import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { PluginUiMode } from "./PluginUiMode";

const setMode = vi.fn();

vi.mock("@evey/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@evey/api")>()),
  useAdminPluginServiceSetPluginUiMode: () => ({ mutate: setMode, isPending: false }),
}));

vi.mock("@evey/store", () => ({
  toast: { success: vi.fn(), error: vi.fn() },
  useDemoStore: (sel: (s: { demoLocked: string[] }) => unknown) => sel({ demoLocked: [] }),
}));

function Wrapper({ children }: { children: React.ReactNode }) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return <QueryClientProvider client={qc}>{children}</QueryClientProvider>;
}

beforeEach(() => setMode.mockReset());

describe("PluginUiMode", () => {
  it("is not shown for a plugin with no screen provided both ways", () => {
    render(<PluginUiMode plugin={{ id: "p1", dualSlots: [] }} />, { wrapper: Wrapper });
    expect(screen.queryByTestId("plugin-ui-mode")).not.toBeInTheDocument();
  });

  it("follows the author by default and names their preference", () => {
    render(<PluginUiMode plugin={{ id: "p1", dualSlots: ["home.section"], preferredUi: "webview", uiMode: "" }} />, { wrapper: Wrapper });
    const author = screen.getByTestId("plugin-ui-mode-author");
    expect(author).toHaveAttribute("aria-checked", "true");
    expect(author).toHaveTextContent("Default (Web module)");
    expect(screen.getByTestId("plugin-ui-mode-native")).toHaveAttribute("aria-checked", "false");
  });

  it("an author who named nothing prefers the native interface", () => {
    render(<PluginUiMode plugin={{ id: "p1", dualSlots: ["home.section"] }} />, { wrapper: Wrapper });
    expect(screen.getByTestId("plugin-ui-mode-author")).toHaveTextContent("Default (Native)");
  });

  it("saves the admin's choice, and an empty mode to hand it back to the author", async () => {
    const { rerender } = render(<PluginUiMode plugin={{ id: "p1", dualSlots: ["home.section"], uiMode: "" }} />, { wrapper: Wrapper });
    await userEvent.click(screen.getByTestId("plugin-ui-mode-webview"));
    expect(setMode).toHaveBeenLastCalledWith({ pluginId: "p1", data: { uiMode: "webview" } });

    rerender(<PluginUiMode plugin={{ id: "p1", dualSlots: ["home.section"], uiMode: "webview" }} />);
    expect(screen.getByTestId("plugin-ui-mode-webview")).toHaveAttribute("aria-checked", "true");
    await userEvent.click(screen.getByTestId("plugin-ui-mode-author"));
    expect(setMode).toHaveBeenLastCalledWith({ pluginId: "p1", data: { uiMode: "" } });
  });

  it("offers the automatic choice, and names it when it is the author's", async () => {
    render(<PluginUiMode plugin={{ id: "p1", dualSlots: ["home.section"], preferredUi: "auto", uiMode: "" }} />, { wrapper: Wrapper });
    expect(screen.getByTestId("plugin-ui-mode-author")).toHaveTextContent("Default (Automatic)");
    await userEvent.click(screen.getByTestId("plugin-ui-mode-auto"));
    expect(setMode).toHaveBeenLastCalledWith({ pluginId: "p1", data: { uiMode: "auto" } });
  });
});
