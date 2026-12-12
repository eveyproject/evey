import { render, screen, waitFor } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { PluginSlot } from "./PluginSlot";

vi.mock("@evey/api", () => ({
  eveyFetch: vi.fn(),
}));

vi.mock("@evey/store", () => ({
  useAuthStore: vi.fn(),
}));

// The native surface follows links through the router.
vi.mock("@tanstack/react-router", () => ({ useNavigate: () => vi.fn() }));

vi.mock("./PluginIframe", () => ({
  PluginIframe: ({ pluginId, src }: { pluginId: string; src: string }) => (
    <div data-testid={`plugin-iframe-${pluginId}`} data-src={src} />
  ),
}));

import { eveyFetch } from "@evey/api";
import { useAuthStore } from "@evey/store";

const mockEveyFetch = eveyFetch as ReturnType<typeof vi.fn>;
const mockUseAuthStore = useAuthStore as unknown as ReturnType<typeof vi.fn>;

function Wrapper({ children }: { children: ReactNode }) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return <QueryClientProvider client={qc}>{children}</QueryClientProvider>;
}

function setAuthenticated(auth: boolean) {
  mockUseAuthStore.mockImplementation((selector: (s: { accessToken: string | null }) => unknown) =>
    selector({ accessToken: auth ? "fake-token" : null }),
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  mockEveyFetch.mockResolvedValue({ plugins: [] });
  setAuthenticated(true);
});

describe("PluginSlot", () => {
  it("renders null when no plugins", async () => {
    const { container } = render(<PluginSlot name="home.section" />, { wrapper: Wrapper });
    await waitFor(() => {
      expect(container.innerHTML).toBe("");
    });
  });

  it("renders iframe for matching plugin front module", async () => {
    mockEveyFetch.mockResolvedValue({
      plugins: [
        {
          id: "p1",
          enabled: true,
          frontend: [{ slot: "player.overlay", src: "front.jsx" }],
        },
      ],
    });

    render(<PluginSlot name="player.overlay" context={{ mediaId: "m1" }} />, { wrapper: Wrapper });

    await waitFor(() => {
      expect(screen.getByTestId("plugin-iframe-p1")).toBeInTheDocument();
    });
  });

  it("skips disabled plugins", async () => {
    mockEveyFetch.mockResolvedValue({
      plugins: [
        { id: "p1", enabled: false, frontend: [{ slot: "sidebar.bottom", src: "w.jsx" }] },
      ],
    });

    const { container } = render(<PluginSlot name="sidebar.bottom" />, { wrapper: Wrapper });

    await waitFor(() => {
      expect(container.innerHTML).toBe("");
    });
  });

  it("does NOT call API when unauthenticated", async () => {
    setAuthenticated(false);
    const { container } = render(<PluginSlot name="home.section" />, { wrapper: Wrapper });

    await new Promise((r) => setTimeout(r, 50));
    expect(mockEveyFetch).not.toHaveBeenCalled();
    expect(container.innerHTML).toBe("");
  });

  it("only renders front modules matching the slot name", async () => {
    mockEveyFetch.mockResolvedValue({
      plugins: [
        {
          id: "p1",
          enabled: true,
          frontend: [
            { slot: "home.section", src: "a.jsx" },
            { slot: "player.overlay", src: "b.jsx" },
          ],
        },
      ],
    });

    render(<PluginSlot name="home.section" />, { wrapper: Wrapper });

    await waitFor(() => {
      const iframe = screen.getByTestId("plugin-iframe-p1");
      expect(iframe).toBeInTheDocument();
      // entry path is what PluginSlot passes after stripping web_root.
      // Here web_root is unset → entry stays equal to the manifest src.
      expect(iframe.getAttribute("data-src")).toBe("a.jsx");
    });
  });

  it("renders front modules from multiple plugins", async () => {
    mockEveyFetch.mockResolvedValue({
      plugins: [
        { id: "p1", enabled: true, frontend: [{ slot: "sidebar", src: "w1.jsx" }] },
        { id: "p2", enabled: true, frontend: [{ slot: "sidebar", src: "w2.jsx" }] },
      ],
    });

    render(<PluginSlot name="sidebar" />, { wrapper: Wrapper });

    await waitFor(() => {
      expect(screen.getByTestId("plugin-iframe-p1")).toBeInTheDocument();
      expect(screen.getByTestId("plugin-iframe-p2")).toBeInTheDocument();
    });
  });

  it("strips web_root prefix from the entry path", async () => {
    mockEveyFetch.mockResolvedValue({
      plugins: [
        {
          id: "p1",
          enabled: true,
          web_root: "dist",
          frontend: [{ slot: "home.section", src: "dist/index.js" }],
        },
      ],
    });

    render(<PluginSlot name="home.section" />, { wrapper: Wrapper });

    await waitFor(() => {
      const iframe = screen.getByTestId("plugin-iframe-p1");
      expect(iframe.getAttribute("data-src")).toBe("index.js");
    });
  });

  it("shows a muted error line when the plugin list fails, instead of rendering nothing", async () => {
    mockEveyFetch.mockRejectedValue(new Error("boom"));
    render(<PluginSlot name="home.section" />, { wrapper: Wrapper });
    await waitFor(() => expect(screen.getByTestId("plugin-slot-error")).toBeInTheDocument());
  });

  it("writes nothing over the video when the plugin list fails in the player", async () => {
    mockEveyFetch.mockRejectedValue(new Error("offline"));
    const { container } = render(<PluginSlot name="player.overlay" />, { wrapper: Wrapper });
    await waitFor(() => expect(mockEveyFetch).toHaveBeenCalled());
    await waitFor(() => expect(container.innerHTML).toBe(""));
    expect(screen.queryByTestId("plugin-slot-error")).toBeNull();
  });

  it("asks again for a failed plugin list, so the slot recovers without a reload", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      mockEveyFetch.mockRejectedValueOnce(new Error("offline")).mockResolvedValue({
        plugins: [{ id: "p1", enabled: true, frontend: [{ slot: "home.section", src: "index.js" }] }],
      });
      render(<PluginSlot name="home.section" />, { wrapper: Wrapper });
      await waitFor(() => expect(screen.getByTestId("plugin-slot-error")).toBeInTheDocument());

      await vi.advanceTimersByTimeAsync(30_000);

      await waitFor(() => expect(screen.getByTestId("plugin-iframe-p1")).toBeInTheDocument());
      expect(screen.queryByTestId("plugin-slot-error")).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it("draws a plugin's server-driven UI surface natively, after the slot's frames", async () => {
    mockEveyFetch.mockImplementation(({ url }: { url: string }) => {
      if (url === "/api/v1/plugins") {
        return Promise.resolve({
          plugins: [
            { id: "native", name: "Stats", sdui: [{ slot: "home.section" }] },
            { id: "frame", name: "Weather", webRoot: "dist", frontend: [{ slot: "home.section", src: "dist/a.js" }] },
          ],
        });
      }
      return Promise.resolve({ version: 1, nodes: [{ type: "text", value: "12 films" }] });
    });
    const { container } = render(<PluginSlot name="home.section" />, { wrapper: Wrapper });

    expect(await screen.findByText("12 films")).toBeTruthy();
    expect(screen.getByTestId("plugin-iframe-frame")).toBeTruthy();
    // No frame for the native plugin, and the surface comes after the frame.
    expect(screen.queryByTestId("plugin-iframe-native")).toBeNull();
    const order = Array.from(container.querySelectorAll("[data-testid]")).map((el) => el.getAttribute("data-testid"));
    expect(order).toEqual(["plugin-iframe-frame", "sdui-surface"]);
    expect(mockEveyFetch.mock.calls.map((c) => c[0].url)).toContain("/api/v1/plugins/native/sdui/home.section");
  });

  it("asks nothing of a plugin whose surface is in another slot", async () => {
    mockEveyFetch.mockResolvedValue({ plugins: [{ id: "native", sdui: [{ slot: "media.detail.sidebar" }] }] });
    const { container } = render(<PluginSlot name="home.section" />, { wrapper: Wrapper });
    await waitFor(() => expect(mockEveyFetch).toHaveBeenCalledTimes(1));
    expect(container.innerHTML).toBe("");
  });
});
