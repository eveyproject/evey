import { render, screen, fireEvent, waitFor, within } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";

vi.mock("@evey/api", () => ({ eveyFetch: vi.fn(), getAdminPluginServiceListPluginsQueryKey: () => ["/api/v1/admin/plugins"] }));
vi.mock("@evey/store", () => ({ useAuthStore: (sel: (s: Record<string, unknown>) => unknown) => sel({ accessToken: "token" }) }));
const { navigateMock } = vi.hoisted(() => ({ navigateMock: vi.fn() }));
vi.mock("@tanstack/react-router", () => ({ useNavigate: () => navigateMock }));
vi.mock("../plugins/PluginIframe", () => ({ PluginIframe: () => null }));

import { eveyFetch } from "@evey/api";
import { PluginSlot } from "../plugins/PluginSlot";
import { EXAMPLES_ON_DISK, exampleServer } from "../../test/sduiExampleServer";

const fetchMock = eveyFetch as ReturnType<typeof vi.fn>;

function Wrapper({ children }: { children: ReactNode }) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return <QueryClientProvider client={qc}>{children}</QueryClientProvider>;
}

let server: ReturnType<typeof exampleServer>;
beforeEach(() => {
  vi.clearAllMocks();
  server = exampleServer();
  fetchMock.mockImplementation(server.handle);
});

// The whole path of a native surface in the web app, on the two reference
// plugins: the plugin list, the slot, the document the plugin builds, its
// validation, the renderer, and a pressed button back to the plugin.
describe.skipIf(!EXAMPLES_ON_DISK)("the example plugins in the web app's slots", () => {
  it("draws the library stats in the home, as a grid of two panels", async () => {
    const { container } = render(<PluginSlot name="home.section" />, { wrapper: Wrapper });

    expect(await screen.findByText("Library at a glance")).toBeTruthy();
    expect(screen.getByText("All libraries")).toBeTruthy();
    expect(container.querySelector("[data-sdui-root]")!.className).toContain("grid");
    expect(container.querySelectorAll('[data-sdui-node="panel"]')).toHaveLength(2);
    expect(screen.getByRole("progressbar", { name: "Episodes" }).getAttribute("aria-valuenow")).toBe("60");
    expect(screen.getByText("60 %")).toBeTruthy();

    fireEvent.click(screen.getByText("Search the library"));
    expect(navigateMock).toHaveBeenCalledWith({ to: "/search" });
    // The notes plugin fills another slot: it is not asked here.
    expect(server.calls.some((c) => c.url.includes("plg-notes"))).toBe(false);
  });

  it("gives the stats the library on screen, and its rows lead there", async () => {
    render(<PluginSlot name="library.sidebar" context={{ libraryId: "lib-1" }} />, { wrapper: Wrapper });

    expect(await screen.findByText("This library")).toBeTruthy();
    expect(server.calls.find((c) => c.url.includes("/sdui/"))!.params).toEqual({ surface: "web", version: 1, libraryId: "lib-1" });
    const row = screen.getByText("30 %").closest("a")!;
    expect(row.getAttribute("href")).toBe("/library/lib-1");
    fireEvent.click(row);
    expect(navigateMock).toHaveBeenCalledWith({ to: "/library/lib-1" });
  });

  it("records a verdict from a title's page and redraws the panel the plugin answers", async () => {
    render(<PluginSlot name="media.detail.sidebar" context={{ mediaId: "media-1" }} />, { wrapper: Wrapper });

    const panel = within(await screen.findByTestId("sdui-surface"));
    expect(panel.getAllByText("No verdict yet")).toHaveLength(2);
    // The node of a later schema is drawn as its fallback.
    expect(panel.getByText("Score: 1 / 2")).toBeTruthy();
    expect(panel.queryByRole("button", { name: "Clear my verdict" })).toBeNull();

    fireEvent.click(panel.getByRole("button", { name: "I liked it" }));
    await waitFor(() => expect(panel.getAllByText("You liked it")).toHaveLength(2));
    expect(panel.getByText("Score: 2 / 2")).toBeTruthy();
    expect(panel.getByText("once")).toBeTruthy();
    expect(server.calls.at(-1)).toMatchObject({
      url: "/api/v1/plugins/plg-notes/sdui/media.detail.sidebar/actions",
      method: "POST",
      data: { name: "verdict", params: { value: "like" } },
    });
    expect(server.store.get("note:user-1:profile-1:media-1")).toBe('{"verdict":"like","changes":1}');

    fireEvent.click(panel.getByRole("button", { name: "Clear my verdict" }));
    await waitFor(() => expect(panel.getAllByText("No verdict yet")).toHaveLength(2));
    expect(panel.getByText("2 times")).toBeTruthy();
  });

  it("reloads on the refresh button and leaves the page on the navigate button", async () => {
    render(<PluginSlot name="media.detail.sidebar" context={{ mediaId: "media-1" }} />, { wrapper: Wrapper });
    await screen.findByText("Your verdict");

    // Another device gave a verdict meanwhile.
    server.store.set("note:user-1:profile-1:media-1", '{"verdict":"dislike","changes":1}');
    const before = server.calls.length;
    fireEvent.click(screen.getByRole("button", { name: "Reload" }));
    await waitFor(() => expect(screen.getAllByText("Not for you")).toHaveLength(2));
    expect(server.calls.slice(before).map((c) => c.method)).toEqual(["GET"]);

    fireEvent.click(screen.getByText("Search for something else"));
    expect(navigateMock).toHaveBeenCalledWith({ to: "/search" });
  });
});
