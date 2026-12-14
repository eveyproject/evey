import { render, screen, fireEvent, waitFor, within } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";

vi.mock("@evey/api", () => ({ eveyFetch: vi.fn(), eveyFetchRaw: vi.fn(), getAdminPluginServiceListPluginsQueryKey: () => ["/api/v1/admin/plugins"] }));
vi.mock("@evey/store", () => ({ useAuthStore: (sel: (s: Record<string, unknown>) => unknown) => sel({ accessToken: "token" }) }));
const { navigateMock } = vi.hoisted(() => ({ navigateMock: vi.fn() }));
vi.mock("@tanstack/react-router", () => ({ useNavigate: () => navigateMock }));
vi.mock("../plugins/PluginIframe", () => ({ PluginIframe: () => null }));

import { eveyFetch, eveyFetchRaw } from "@evey/api";
import { PluginSlot } from "../plugins/PluginSlot";
import { SduiSurface } from "./SduiSurface";
import { _resetSduiAssets } from "./sduiAssets";
import { EXAMPLES_ON_DISK, exampleServer } from "../../test/sduiExampleServer";

const fetchMock = eveyFetch as ReturnType<typeof vi.fn>;
const assetMock = eveyFetchRaw as unknown as ReturnType<typeof vi.fn>;
const assetsFetched = () => assetMock.mock.calls.map((c) => (c[0] as { url: string }).url).sort();

function Wrapper({ children }: { children: ReactNode }) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return <QueryClientProvider client={qc}>{children}</QueryClientProvider>;
}

let server: ReturnType<typeof exampleServer>;
beforeEach(() => {
  vi.clearAllMocks();
  server = exampleServer();
  fetchMock.mockImplementation(server.handle);
  _resetSduiAssets();
  assetMock.mockImplementation(async () => new Response(new Blob(["bytes"]), { status: 200 }));
  let made = 0;
  URL.createObjectURL = () => `blob:picture-${++made}`;
  URL.revokeObjectURL = () => undefined;
  HTMLMediaElement.prototype.play = () => Promise.resolve();
  HTMLMediaElement.prototype.pause = () => undefined;
  // Every surface is in view as soon as it is drawn.
  vi.stubGlobal(
    "IntersectionObserver",
    class {
      constructor(private cb: IntersectionObserverCallback) {}
      observe(target: Element) {
        this.cb([{ isIntersecting: true, target } as IntersectionObserverEntry], this as unknown as IntersectionObserver);
      }
      disconnect() {}
    },
  );
});

// The whole path of a native surface in the web app, on the two reference
// plugins: the plugin list, the slot, the document the plugin builds, its
// validation, the renderer, and a pressed button back to the plugin.
describe.skipIf(!EXAMPLES_ON_DISK)("the example plugins in the web app's slots", () => {
  it("draws the library stats in the home, as a grid of two panels", async () => {
    const { container } = render(<PluginSlot name="home.section" />, { wrapper: Wrapper });

    expect(await screen.findByText("Library at a glance")).toBeTruthy();
    expect(screen.getByText("All libraries")).toBeTruthy();
    expect(container.querySelector("[data-sdui-root] > [data-sdui-row]")!.className).toContain("grid");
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

// The weather example in the web app: its sky is a video of the plugin
// fetched from the Evey server, its city is searched in a text field and
// chosen in a list, for a profile and for the server.
describe.skipIf(!EXAMPLES_ON_DISK)("the weather example in the web app", () => {
  beforeEach(() => {
    server = exampleServer(undefined, { weather: true });
    fetchMock.mockImplementation(server.handle);
  });

  it("draws the sky of the moment as a video, the sun over it, and the figures", async () => {
    const { container } = render(<SduiSurface pluginId="plg-weather" slot="home.section" />, { wrapper: Wrapper });

    expect(await screen.findByText("7 °C")).toBeTruthy();
    const frame = container.querySelector('[data-sdui-node="layers"]') as HTMLElement;
    expect(frame.style.aspectRatio).toBe("3 / 1");
    expect(within(frame).getByText("Paris")).toBeTruthy();
    expect(within(frame).getByText("Clear - Feels like 5°")).toBeTruthy();
    expect(within(frame).getByText("High 9° - Low 3°")).toBeTruthy();

    await waitFor(() => expect(container.querySelector("video")).not.toBeNull());
    const video = container.querySelector("video")!;
    expect([video.muted, video.loop, video.controls]).toEqual([true, true, false]);
    await waitFor(() => expect(within(frame).getByAltText("Sun")).toBeTruthy());
    // The files the page asked the Evey server for: this sky, its poster,
    // the sun and the day's photo. No other sky, and no other host.
    await waitFor(() =>
      expect(assetsFetched()).toEqual([
        "/api/v1/plugins/plg-weather/assets/sky/clear-day.jpg",
        "/api/v1/plugins/plg-weather/assets/sky/clear-day.mp4",
        "/api/v1/plugins/plg-weather/assets/sun-photo.jpg?v=bundled",
        "/api/v1/plugins/plg-weather/assets/sun.png",
      ]),
    );
    expect(server.calls.find((c) => c.url.includes("/sdui/"))!.params).toEqual({ surface: "web", version: 1 });
  });

  it("mounts beside the other plugins of the home", async () => {
    render(<PluginSlot name="home.section" />, { wrapper: Wrapper });
    expect(await screen.findByText("Library at a glance")).toBeTruthy();
    expect(await screen.findByText("7 °C")).toBeTruthy();
  });

  it("searches a city in the profile's settings, tells the two apart, and keeps the one chosen", async () => {
    render(<SduiSurface pluginId="plg-weather" slot="settings.user.appearance" />, { wrapper: Wrapper });
    const field = (await screen.findByLabelText("Change city")) as HTMLInputElement;
    expect(screen.getByText("The server's default")).toBeTruthy();

    fireEvent.change(field, { target: { value: "Springfield" } });
    fireEvent.click(screen.getByRole("button", { name: "Search" }));

    const cities = await screen.findByRole("radiogroup", { name: "Choose a city" });
    expect(server.calls.at(-1)).toMatchObject({
      url: "/api/v1/plugins/plg-weather/sdui/settings.user.appearance/actions",
      method: "POST",
      data: { name: "search", params: { q: "Springfield" } },
    });
    const options = within(cities).getAllByRole("radio");
    expect(options.map((o) => o.textContent)).toEqual(["SpringfieldMissouri, United States", "SpringfieldIllinois, United States"]);

    fireEvent.click(options[1]);
    expect(await screen.findByText("Springfield - Illinois, United States")).toBeTruthy();
    expect(JSON.parse(server.store.get("place:profile-1") ?? "null")).toMatchObject({ name: "Springfield", admin1: "Illinois" });
    // The server's default is not this profile's to change.
    expect(server.config.get("city")).toBe("Paris");
    expect(screen.queryByRole("radiogroup", { name: "Choose a city" })).toBeNull();
    expect(screen.getByRole("button", { name: "Use the server's default city" })).toBeTruthy();
  });

  it("keeps the profile's unit, chosen in a list", async () => {
    render(<SduiSurface pluginId="plg-weather" slot="settings.user.appearance" />, { wrapper: Wrapper });
    const units = await screen.findByRole("radiogroup", { name: "Temperature unit" });
    expect(within(units).getAllByRole("radio").map((o) => o.getAttribute("aria-checked"))).toEqual(["true", "false", "false"]);

    fireEvent.click(within(units).getByText("Fahrenheit (°F)"));
    await waitFor(() => expect(within(screen.getByRole("radiogroup", { name: "Temperature unit" })).getAllByRole("radio").map((o) => o.getAttribute("aria-checked"))).toEqual(["false", "false", "true"]));
    expect(server.store.get("units:profile-1")).toBe("fahrenheit");
  });

  it("sets the server's default city and unit from the administration", async () => {
    render(<SduiSurface pluginId="plg-weather" slot="admin.plugin.config" />, { wrapper: Wrapper });
    const field = await screen.findByLabelText("Change city");
    expect(screen.getByText("Default city and unit of the server")).toBeTruthy();

    fireEvent.change(field, { target: { value: "Springfield" } });
    fireEvent.submit(field.closest("form")!);
    const cities = await screen.findByRole("radiogroup", { name: "Choose a city" });
    fireEvent.click(within(cities).getAllByRole("radio")[0]);

    expect(await screen.findByText("Springfield - Missouri, United States")).toBeTruthy();
    expect(Object.fromEntries(server.config)).toMatchObject({ city: "Springfield", region: "Missouri", country: "United States", lat: "37.21533", lon: "-93.29824" });
    expect(server.store.size).toBe(0);

    fireEvent.click(screen.getByText("Fahrenheit (°F)"));
    await waitFor(() => expect(server.config.get("units")).toBe("fahrenheit"));
  });
});
