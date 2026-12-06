// A page load on /login with a live refresh cookie: the session is renewed and
// the visitor lands on the home, instead of being asked for a password while
// still signed in. Whether asking is right is authRefresh's call; the route
// only leaves the form alone when it was asked for or an SSO attempt just
// failed.
//
// `redirect` is the router's own: what it throws is a Response carrying its
// destination in `options`, and a stand-in of another shape hides a catch
// block that swallows it.
import { describe, it, expect, vi, beforeEach } from "vitest";
import { isRedirect } from "@tanstack/react-router";

const renew = vi.hoisted(() => vi.fn(async () => false));
const demo = vi.hoisted(() => ({
  allowed: false,
  setupStatus: vi.fn(async (): Promise<{ demoMode?: boolean }> => ({ demoMode: true })),
  login: vi.fn(async (): Promise<{ accessToken?: string }> => ({ accessToken: "fresh" })),
}));
const auth = vi.hoisted(() => ({ accessToken: null as string | null, setTokens: vi.fn() }));

vi.mock("@tanstack/react-router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@tanstack/react-router")>()),
  createFileRoute: () => (def: Record<string, unknown>) => def,
}));

vi.mock("@evey/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@evey/api")>()),
  adminSystemServiceGetSetupStatus: demo.setupStatus,
  userServiceLogin: demo.login,
}));

vi.mock("@evey/store", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@evey/store")>()),
  useAuthStore: { getState: () => auth },
}));

vi.mock("@/lib/authRefresh", () => ({ renewOnLoginArrival: renew }));
vi.mock("@/lib/demoAutoLogin", () => ({
  demoAutoLoginAllowed: () => demo.allowed,
  DEMO_USERNAME: "demo",
  DEMO_PASSWORD: "demo",
}));

type Search = { manual?: boolean; oidc_error?: string };
type Route = { beforeLoad: (a: { context: unknown; search: Search }) => Promise<void> };

async function load(search: Search = {}): Promise<string | null> {
  const route = (await import("./login")).Route as unknown as Route;
  // The route asks the query client for the setup status; this one runs the
  // query function and nothing else.
  const queryClient = { fetchQuery: (o: { queryFn: () => Promise<unknown> }) => o.queryFn() };
  try {
    await route.beforeLoad({ context: { queryClient }, search });
    return null;
  } catch (e) {
    if (!isRedirect(e)) throw e;
    return e.options.to ?? null;
  }
}

function tokenExpiringIn(seconds: number): string {
  const payload = btoa(JSON.stringify({ exp: Math.floor(Date.now() / 1000) + seconds }));
  return `h.${payload}.s`;
}

describe("/login with no usable token in storage", () => {
  beforeEach(() => {
    renew.mockClear();
    renew.mockResolvedValue(false);
    demo.allowed = false;
    auth.accessToken = null;
  });

  it("sends a renewed session to the home without the form", async () => {
    renew.mockResolvedValue(true);
    expect(await load()).toBe("/home");
  });

  it("shows the form when the session could not be renewed", async () => {
    expect(await load()).toBeNull();
    expect(renew).toHaveBeenCalledOnce();
  });

  it("leaves the form alone when it was asked for or an SSO attempt just failed", async () => {
    renew.mockResolvedValue(true);
    expect(await load({ manual: true })).toBeNull();
    expect(await load({ oidc_error: "denied" })).toBeNull();
    expect(renew).not.toHaveBeenCalled();
  });
});

describe("/login on the demo", () => {
  beforeEach(() => {
    renew.mockClear();
    renew.mockResolvedValue(false);
    demo.allowed = true;
    demo.setupStatus.mockClear();
    demo.setupStatus.mockResolvedValue({ demoMode: true });
    demo.login.mockClear();
    demo.login.mockResolvedValue({ accessToken: "fresh" });
    auth.accessToken = null;
    auth.setTokens.mockClear();
  });

  it("signs the visitor in and sends them to the home without the form", async () => {
    expect(await load()).toBe("/home");
    expect(auth.setTokens).toHaveBeenCalledWith("fresh");
  });

  it("shows the form when the server refuses the demo account", async () => {
    demo.login.mockRejectedValue(new Error("401"));
    expect(await load()).toBeNull();
  });

  it("shows the form on a server that is not the demo", async () => {
    demo.setupStatus.mockResolvedValue({ demoMode: false });
    expect(await load()).toBeNull();
    expect(demo.login).not.toHaveBeenCalled();
  });

  it("shows the form to a visitor who signed out on purpose or asked for it", async () => {
    demo.allowed = false;
    expect(await load()).toBeNull();
    demo.allowed = true;
    expect(await load({ manual: true })).toBeNull();
    expect(demo.login).not.toHaveBeenCalled();
  });
});

describe("/login with a token in storage", () => {
  beforeEach(() => {
    renew.mockClear();
    renew.mockResolvedValue(false);
    demo.allowed = false;
  });

  it("sends a session that is still valid to the home", async () => {
    auth.accessToken = tokenExpiringIn(600);
    expect(await load()).toBe("/home");
  });

  it("shows the form when the token has expired or is not one", async () => {
    auth.accessToken = tokenExpiringIn(-600);
    expect(await load()).toBeNull();
    auth.accessToken = "h.not-base64-json.s";
    expect(await load()).toBeNull();
  });
});
