// A watch-together link is /player/<id>?room=...&code=... behind the signed-in
// area. Opened by a friend without an account, the sign-in redirect used to
// drop the query, and with it the only way into the room.
import { describe, it, expect, vi, beforeEach } from "vitest";

const authState = { accessToken: "", profileId: null as string | null, logout: vi.fn() };

vi.mock("@evey/store", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@evey/store")>()),
  useAuthStore: { getState: () => authState },
  loadProfileCache: () => Promise.resolve([]),
}));

vi.mock("@/lib/authRefresh", () => ({
  isTokenExpired: () => true,
  refreshTokenWithOutcome: async () => "denied",
}));

async function redirectOf(search: Record<string, unknown>): Promise<{ to?: string; search?: Record<string, unknown> }> {
  const mod = await import("./_auth");
  const fn = (mod.Route as unknown as { options: { beforeLoad: (a: unknown) => Promise<void> } }).options.beforeLoad;
  try {
    await fn({ location: { pathname: "/player/m1", search } });
  } catch (thrown) {
    const r = thrown as { to?: string; search?: Record<string, unknown>; options?: { to?: string; search?: Record<string, unknown> } };
    return { to: r?.options?.to ?? r?.to, search: r?.options?.search ?? r?.search };
  }
  return {};
}

beforeEach(() => vi.resetModules());

describe("signed-out visitor on a watch-together link", () => {
  it("is sent to sign-in with the room's code", async () => {
    const r = await redirectOf({ room: "room-1", code: "ABC123" });
    expect(r.to).toBe("/login");
    expect(r.search).toEqual({ join: "ABC123" });
  });

  // The router turns an all-digit query value into a number.
  it("keeps an all-digit code", async () => {
    const r = await redirectOf({ room: "room-1", code: 482913 });
    expect(r.search).toEqual({ join: "482913" });
  });

  it("is sent to a plain sign-in from any other page", async () => {
    const r = await redirectOf({});
    expect(r.to).toBe("/login");
    expect(r.search).toEqual({});
  });
});
