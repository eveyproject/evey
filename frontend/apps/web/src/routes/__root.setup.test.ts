// A server that was never set up sends every page to the setup assistant.
// `redirect` is the router's own, so a catch block that swallows what it
// throws fails here.
import { describe, it, expect, vi, beforeEach } from "vitest";
import { isRedirect } from "@tanstack/react-router";

const setupStatus = vi.hoisted(() => vi.fn(async (): Promise<{ setupComplete?: boolean }> => ({})));

vi.mock("@tanstack/react-router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@tanstack/react-router")>()),
  createRootRouteWithContext: () => (def: Record<string, unknown>) => def,
}));

vi.mock("@evey/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@evey/api")>()),
  adminSystemServiceGetSetupStatus: setupStatus,
}));

type Route = {
  beforeLoad: (a: { context: unknown; location: { pathname: string } }) => Promise<void>;
};

async function load(pathname: string): Promise<string | null> {
  const route = (await import("./__root")).Route as unknown as Route;
  const queryClient = { fetchQuery: (o: { queryFn: () => Promise<unknown> }) => o.queryFn() };
  try {
    await route.beforeLoad({ context: { queryClient }, location: { pathname } });
    return null;
  } catch (e) {
    if (!isRedirect(e)) throw e;
    return e.options.to ?? null;
  }
}

describe("a page load on a server", () => {
  beforeEach(() => {
    setupStatus.mockReset();
  });

  it("goes to the setup assistant when the server was never set up", async () => {
    setupStatus.mockResolvedValue({ setupComplete: false });
    expect(await load("/home")).toBe("/setup");
  });

  it("stays on the setup assistant once there", async () => {
    setupStatus.mockResolvedValue({ setupComplete: false });
    expect(await load("/setup")).toBeNull();
  });

  it("loads the page on a server that is set up, or that does not answer", async () => {
    setupStatus.mockResolvedValue({ setupComplete: true });
    expect(await load("/home")).toBeNull();
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    setupStatus.mockRejectedValue(new Error("unreachable"));
    expect(await load("/home")).toBeNull();
    warn.mockRestore();
  });
});
