import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { useAuthStore, useServerListStore } from "@evey/store";
import { createAuthRefresh } from "./authRefreshCore";
import { createRefreshTokenStore, type TokenVault } from "./refreshTokenStore";

const disk = new Map<string, string>();
const vault: TokenVault = {
  read: async (k) => disk.get(k) ?? null,
  write: async (k, v) => { disk.set(k, v); },
  remove: async (k) => { disk.delete(k); },
};
const tokens = createRefreshTokenStore(vault, "rt");
const flow = createAuthRefresh(tokens);

const jwt = (claims: object) => `h.${btoa(JSON.stringify(claims))}.s`;
const now = () => Math.floor(Date.now() / 1000);
const held = (accessToken: string) => ({ accessToken, profileId: "p", isAdmin: false });
const server = (id: string) => ({ id, url: `http://${id}`, lastUsedAt: 0 });
const switchTo = (id: string) => useServerListStore.getState().setActiveServer(id);

function known(...ids: string[]) {
  useServerListStore.setState({ servers: Object.fromEntries(ids.map((id) => [id, server(id)])), activeServerId: ids[0] ?? null });
}

beforeEach(() => {
  vi.spyOn(console, "warn").mockImplementation(() => {});
  known("a", "b");
  useAuthStore.getState().logoutAll();
  disk.clear();
});
afterEach(() => vi.unstubAllGlobals());

describe("one refresh token per server", () => {
  it("never hands a server's token to another", async () => {
    await tokens.setRefreshToken("rt-a");
    switchTo("b");
    expect(await tokens.getRefreshToken()).toBeNull();
    await tokens.setRefreshToken("rt-b");
    switchTo("a");
    expect(await tokens.getRefreshToken()).toBe("rt-a");
    await tokens.clearRefreshToken();
    expect(await tokens.getRefreshToken("b")).toBe("rt-b");
  });

  it("removes the token and the session of a removed server, and nothing else", async () => {
    await tokens.setRefreshToken("rt-a", "a");
    await tokens.setRefreshToken("rt-b", "b");
    useAuthStore.setState({ tokensByServer: { a: held("acc-a"), b: held("acc-b") }, accessToken: "acc-a" });
    useServerListStore.getState().removeServer("a");
    expect([...disk.entries()]).toEqual([["rt.b", "rt-b"]]);
    expect(Object.keys(useAuthStore.getState().tokensByServer)).toEqual(["b"]);
    expect(useAuthStore.getState().accessToken).toBeNull();
  });
});

describe("a token saved before they were tied to a server", () => {
  it("goes to the only known server", async () => {
    known("a");
    disk.set("rt", "old");
    expect(await tokens.getRefreshToken()).toBe("old");
    expect([...disk.keys()]).toEqual(["rt.a"]);
  });

  it("goes to the server whose access token was issued with it", async () => {
    disk.set("rt", jwt({ iat: 5000 }));
    useAuthStore.setState({ tokensByServer: { a: held(jwt({ iat: 100 })), b: held(jwt({ iat: 5000 })) } });
    expect(await tokens.getRefreshToken()).toBeNull();
    expect([...disk.keys()]).toEqual(["rt.b"]);
  });

  it("is dropped when nothing says whose it is", async () => {
    disk.set("rt", jwt({ iat: 5000 }));
    expect(await tokens.getRefreshToken()).toBeNull();
    expect(disk.size).toBe(0);
  });

  it("waits for a server list that is still empty", async () => {
    known();
    disk.set("rt", "old");
    expect(await tokens.getRefreshToken()).toBeNull();
    expect(disk.get("rt")).toBe("old");
  });
});

describe("switching servers while a refresh is in flight", () => {
  const expired = () => jwt({ exp: now() - 10 });
  const fresh = (tag: string) => jwt({ exp: now() + 900, tag });

  // Each server answers when told to.
  function servers() {
    const sent: { url: string; token: string }[] = [];
    const answer: Record<string, (r: Response) => void> = {};
    vi.stubGlobal("fetch", vi.fn((url: string, init: { body: string }) => {
      const host = new URL(url).host;
      sent.push({ url: host, token: (JSON.parse(init.body) as { refreshToken: string }).refreshToken });
      return new Promise<Response>((resolve) => { answer[host] = resolve; });
    }));
    return { sent, answer };
  }

  beforeEach(async () => {
    await tokens.setRefreshToken("rt-a", "a");
    await tokens.setRefreshToken("rt-b", "b");
    useAuthStore.setState({ tokensByServer: { a: held(expired()), b: held(expired()) } });
    switchTo("a");
  });

  it("sends each token to its own server and keeps the answers apart", async () => {
    const { sent, answer } = servers();
    const first = flow.ensureAccessToken();
    await vi.waitFor(() => expect(sent).toHaveLength(1));
    switchTo("b");
    const second = flow.ensureAccessToken();
    await vi.waitFor(() => expect(sent).toHaveLength(2));
    expect(sent).toEqual([{ url: "a", token: "rt-a" }, { url: "b", token: "rt-b" }]);

    answer.a!(new Response(JSON.stringify({ accessToken: fresh("a"), refreshToken: "rt-a2" }), { status: 200 }));
    expect(await first).toBe("unavailable");
    const accessB = fresh("b");
    answer.b!(new Response(JSON.stringify({ accessToken: accessB, refreshToken: "rt-b2" }), { status: 200 }));
    expect(await second).toBe("refreshed");

    expect(useAuthStore.getState().accessToken).toBe(accessB);
    expect(disk.get("rt.a")).toBe("rt-a2");
    expect(disk.get("rt.b")).toBe("rt-b2");
  });

  it("does not sign out of the new server when the old one refuses", async () => {
    const { sent, answer } = servers();
    const first = flow.ensureAccessToken();
    await vi.waitFor(() => expect(sent).toHaveLength(1));
    switchTo("b");
    const before = useAuthStore.getState().accessToken;
    answer.a!(new Response("{}", { status: 401 }));
    expect(await first).toBe("unavailable");
    expect(useAuthStore.getState().accessToken).toBe(before);
    expect(disk.has("rt.a")).toBe(false);
    expect(disk.get("rt.b")).toBe("rt-b");
  });
});
