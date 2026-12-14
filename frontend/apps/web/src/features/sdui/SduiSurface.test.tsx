import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";

vi.mock("@evey/api", () => ({ eveyFetch: vi.fn(), getAdminPluginServiceListPluginsQueryKey: () => ["/api/v1/admin/plugins"] }));
vi.mock("@evey/store", () => ({ useAuthStore: vi.fn() }));
const { navigateMock } = vi.hoisted(() => ({ navigateMock: vi.fn() }));
vi.mock("@tanstack/react-router", () => ({ useNavigate: () => navigateMock }));

import { eveyFetch } from "@evey/api";
import { useAuthStore } from "@evey/store";
import { SduiSurface } from "./SduiSurface";

const fetchMock = eveyFetch as ReturnType<typeof vi.fn>;
const authMock = useAuthStore as unknown as ReturnType<typeof vi.fn>;

function Wrapper({ children }: { children: ReactNode }) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return <QueryClientProvider client={qc}>{children}</QueryClientProvider>;
}

beforeEach(() => {
  vi.clearAllMocks();
  authMock.mockImplementation((selector: (s: { accessToken: string | null }) => unknown) => selector({ accessToken: "token" }));
});

describe("SduiSurface (web)", () => {
  it("draws the document the plugin answers for the slot, asked as the web", async () => {
    fetchMock.mockResolvedValue({ version: 1, nodes: [{ type: "text", value: "Seen twice" }] });
    render(<SduiSurface pluginId="plg-notes" slot="media.detail.sidebar" context={{ mediaId: "m1" }} />, { wrapper: Wrapper });

    expect(await screen.findByText("Seen twice")).toBeTruthy();
    const surface = screen.getByTestId("sdui-surface");
    expect(surface.getAttribute("data-plugin-id")).toBe("plg-notes");
    expect(surface.getAttribute("data-slot")).toBe("media.detail.sidebar");
    expect(fetchMock).toHaveBeenCalledWith({
      url: "/api/v1/plugins/plg-notes/sdui/media.detail.sidebar",
      method: "GET",
      params: { surface: "web", version: 1, mediaId: "m1" },
      signal: expect.any(AbortSignal),
    });
  });

  it("takes no room while it loads or when the plugin has nothing to show", async () => {
    fetchMock.mockResolvedValue({ version: 1, nodes: [] });
    const { container } = render(<SduiSurface pluginId="plg-notes" slot="home.section" />, { wrapper: Wrapper });
    expect(container.innerHTML).toBe("");
    await waitFor(() => expect(fetchMock).toHaveBeenCalled());
    await waitFor(() => expect(container.innerHTML).toBe(""));
  });

  it("says so when the plugin does not answer, except over a playing video", async () => {
    fetchMock.mockRejectedValue(new Error("504"));
    render(<SduiSurface pluginId="plg-notes" slot="home.section" />, { wrapper: Wrapper });
    expect(await screen.findByTestId("sdui-surface-error")).toBeTruthy();
  });

  it("follows a link through the router", async () => {
    fetchMock.mockResolvedValue({ version: 1, nodes: [{ type: "link", label: "Open", to: "/media/m2" }] });
    render(<SduiSurface pluginId="plg-notes" slot="home.section" />, { wrapper: Wrapper });
    fireEvent.click(await screen.findByText("Open"));
    expect(navigateMock).toHaveBeenCalledWith({ to: "/media/m2" });
  });

  it("presses an invoke button and shows the document the plugin answers", async () => {
    fetchMock.mockResolvedValueOnce({ version: 1, nodes: [{ type: "button", label: "Rate 4", action: { type: "invoke", name: "rate", params: { stars: "4" } } }] });
    render(<SduiSurface pluginId="plg-notes" slot="media.detail.sidebar" context={{ mediaId: "m1" }} />, { wrapper: Wrapper });
    const button = await screen.findByRole("button", { name: "Rate 4" });

    fetchMock.mockResolvedValueOnce({ version: 1, nodes: [{ type: "text", value: "4 stars" }] });
    fireEvent.click(button);

    expect(await screen.findByText("4 stars")).toBeTruthy();
    expect(fetchMock).toHaveBeenLastCalledWith({
      url: "/api/v1/plugins/plg-notes/sdui/media.detail.sidebar/actions",
      method: "POST",
      params: { surface: "web", version: 1, mediaId: "m1" },
      data: { name: "rate", params: { stars: "4" } },
      signal: expect.any(AbortSignal),
    });
  });
});

describe("SduiSurface (web): when something does not answer", () => {
  const rateable = { version: 1, nodes: [{ type: "text", value: "0 stars" }, { type: "button", label: "Rate 4", action: { type: "invoke", name: "rate", params: { stars: "4" } } }] };

  it("keeps the document and says, in one quiet line, that the action did not go through", async () => {
    fetchMock.mockResolvedValueOnce(rateable);
    render(<SduiSurface pluginId="plg-notes" slot="media.detail.sidebar" context={{ mediaId: "m1" }} />, { wrapper: Wrapper });
    const button = await screen.findByRole("button", { name: "Rate 4" });
    expect(screen.queryByTestId("sdui-surface-notice")).toBeNull();

    fetchMock.mockRejectedValueOnce(Object.assign(new Error("504"), { httpStatus: 504 }));
    fireEvent.click(button);

    const notice = await screen.findByTestId("sdui-surface-notice");
    expect(notice.getAttribute("data-notice")).toBe("action");
    expect(notice.textContent).toBe("That did not go through. Try again.");
    expect(screen.getByText("0 stars")).toBeTruthy();
    expect(screen.queryByTestId("sdui-surface-error")).toBeNull();

    // The next press that goes through takes the line away.
    fetchMock.mockResolvedValueOnce({ version: 1, nodes: [{ type: "text", value: "4 stars" }] });
    fireEvent.click(await screen.findByRole("button", { name: "Rate 4" }));
    expect(await screen.findByText("4 stars")).toBeTruthy();
    expect(screen.queryByTestId("sdui-surface-notice")).toBeNull();
  });

  it("draws nothing, and no error, for a surface the server says is not there", async () => {
    fetchMock.mockRejectedValue(Object.assign(new Error("not found"), { httpStatus: 404 }));
    const { container } = render(<SduiSurface pluginId="plg-notes" slot="media.detail.sidebar" context={{ mediaId: "hidden" }} />, { wrapper: Wrapper });
    await waitFor(() => expect(fetchMock).toHaveBeenCalled());
    await new Promise((r) => setTimeout(r, 50));
    expect(container.textContent).toBe("");
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });
});
