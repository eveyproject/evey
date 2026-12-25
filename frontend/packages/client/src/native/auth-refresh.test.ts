import { describe, it, expect, vi, beforeEach } from "vitest";

const secure: Record<string, string> = {};
vi.mock("expo-secure-store", () => ({
  getItemAsync: vi.fn((k: string) => Promise.resolve(secure[k] ?? null)),
  setItemAsync: vi.fn((k: string, v: string) => {
    secure[k] = v;
    return Promise.resolve();
  }),
  deleteItemAsync: vi.fn((k: string) => {
    delete secure[k];
    return Promise.resolve();
  }),
}));

// Read at import: the flow watches the store from the moment it is built.
const authState = vi.hoisted(() => ({ accessToken: null as string | null, setTokens: vi.fn(), logout: vi.fn() }));
const list = vi.hoisted(() => ({ servers: { s: { id: "s", url: "http://srv.test", lastUsedAt: 0 } }, activeServerId: "s" }));
vi.mock("@evey/store", () => ({
  useServerListStore: { getState: () => list, subscribe: () => () => {} },
  useAuthStore: { getState: () => authState, subscribe: () => () => {} },
}));

import { refreshAccessTokenIfNeeded, forceRefresh, ensureAccessToken } from "./auth-refresh";
import { setRefreshToken, getRefreshToken } from "./refresh-token";

function jwt(exp: number): string {
  const body = Buffer.from(JSON.stringify({ exp })).toString("base64url");
  return `h.${body}.s`;
}

const past = () => jwt(Math.floor(Date.now() / 1000) - 10);

beforeEach(() => {
  Object.keys(secure).forEach((k) => delete secure[k]);
  authState.accessToken = null;
  authState.setTokens = vi.fn();
  authState.logout = vi.fn();
  vi.unstubAllGlobals();
});

describe("refreshAccessTokenIfNeeded - what ends a session and what does not", () => {
  it("renews an expired token and rotates the stored refresh token", async () => {
    authState.accessToken = past();
    await setRefreshToken("rt-old");
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => ({ ok: true, json: async () => ({ accessToken: "fresh", refreshToken: "rt-new" }) })),
    );

    expect(await refreshAccessTokenIfNeeded()).toBe(true);
    expect(authState.setTokens).toHaveBeenCalledWith("fresh");
    expect(await getRefreshToken()).toBe("rt-new");
  });

  // Under /tv the page holds the server's _csrf cookie; a refresh POST carrying
  // it without the header is refused 403 and read as a dead session - every
  // access-token expiry signed the viewer out (production).
  it("sends the refresh without cookies", async () => {
    authState.accessToken = past();
    await setRefreshToken("rt-old");
    const fetchMock = vi.fn(async (_url: string, _init?: RequestInit) => ({ ok: true, json: async () => ({ accessToken: "fresh" }) }));
    vi.stubGlobal("fetch", fetchMock);

    await refreshAccessTokenIfNeeded();
    expect(fetchMock.mock.calls[0]?.[1]).toMatchObject({ credentials: "omit" });
  });

  // The old code treated ANY !res.ok as a refusal: a proxy 502 during a token
  // expiry logged the user out AND burned their still-valid refresh token.
  it("keeps the session on a 5xx: a server hiccup is not a refusal", async () => {
    authState.accessToken = past();
    await setRefreshToken("rt-502");
    vi.stubGlobal("fetch", vi.fn(async () => ({ ok: false, status: 502, json: async () => ({}) })));

    expect(await refreshAccessTokenIfNeeded()).toBe(false);
    expect(authState.logout).not.toHaveBeenCalled();
    expect(await getRefreshToken()).toBe("rt-502");
  });

  it("logs out and clears the stored token only when the server refuses (401)", async () => {
    authState.accessToken = past();
    await setRefreshToken("rt-dead");
    vi.stubGlobal("fetch", vi.fn(async () => ({ ok: false, status: 401, json: async () => ({}) })));

    expect(await refreshAccessTokenIfNeeded()).toBe(false);
    expect(authState.logout).toHaveBeenCalled();
    expect(await getRefreshToken()).toBeNull();
  });

  it("keeps the session on a network blip", async () => {
    authState.accessToken = past();
    await setRefreshToken("rt-ok");
    vi.stubGlobal("fetch", vi.fn(async () => { throw new Error("offline"); }));

    expect(await refreshAccessTokenIfNeeded()).toBe(false);
    expect(authState.logout).not.toHaveBeenCalled();
    expect(await getRefreshToken()).toBe("rt-ok");
  });

  // Overwriting a live token with undefined logs the user out just as surely
  // as a refusal, only without saying so.
  it("keeps the session when a 200 carries no token", async () => {
    authState.accessToken = past();
    await setRefreshToken("rt-empty");
    vi.stubGlobal("fetch", vi.fn(async () => ({ ok: true, json: async () => ({}) })));

    expect(await refreshAccessTokenIfNeeded()).toBe(false);
    expect(authState.setTokens).not.toHaveBeenCalled();
    expect(authState.logout).not.toHaveBeenCalled();
  });
});

// The boolean above collapses "the server said no" and "nobody answered" into
// one false. Callers that ROUTE on the answer need them apart: bouncing to
// /login on an unanswered refresh locks a user out of their own downloads
// while offline, and /login cannot be completed offline either.
describe("ensureAccessToken - a dead link is not a dead session", () => {
  it("reports 'valid' without a round-trip when the token is still fresh", async () => {
    authState.accessToken = jwt(Math.floor(Date.now() / 1000) + 3600);
    const fetchSpy = vi.fn();
    vi.stubGlobal("fetch", fetchSpy);

    expect(await ensureAccessToken()).toBe("valid");
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it("reports 'refreshed' when a new token lands", async () => {
    authState.accessToken = past();
    await setRefreshToken("rt-old");
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => ({ ok: true, json: async () => ({ accessToken: "fresh" }) })),
    );

    expect(await ensureAccessToken()).toBe("refreshed");
  });

  it("reports 'unavailable' - NOT 'refused' - when the network is down", async () => {
    authState.accessToken = past();
    await setRefreshToken("rt-ok");
    vi.stubGlobal("fetch", vi.fn(async () => { throw new Error("offline"); }));

    expect(await ensureAccessToken()).toBe("unavailable");
    expect(authState.logout).not.toHaveBeenCalled();
    expect(await getRefreshToken()).toBe("rt-ok");
  });

  it("reports 'unavailable' on a proxy 5xx, keeping the refresh token", async () => {
    authState.accessToken = past();
    await setRefreshToken("rt-502");
    vi.stubGlobal("fetch", vi.fn(async () => ({ ok: false, status: 502, json: async () => ({}) })));

    expect(await ensureAccessToken()).toBe("unavailable");
    expect(await getRefreshToken()).toBe("rt-502");
  });

  it("reports 'refused' only when the server rejects the credential", async () => {
    authState.accessToken = past();
    await setRefreshToken("rt-dead");
    vi.stubGlobal("fetch", vi.fn(async () => ({ ok: false, status: 401, json: async () => ({}) })));

    expect(await ensureAccessToken()).toBe("refused");
    expect(authState.logout).toHaveBeenCalled();
  });

  // An unreachable but ROUTABLE host (captive portal, sleeping NAS) leaves
  // fetch pending for the OS connect timeout. The (auth) layout renders
  // nothing while a refresh is in flight, so an unbounded one is a blank app.
  it("gives up on a refresh that never answers instead of hanging", async () => {
    authState.accessToken = past();
    await setRefreshToken("rt-hang");
    vi.useFakeTimers();
    vi.stubGlobal(
      "fetch",
      vi.fn((_url: string, init?: { signal?: AbortSignal }) =>
        new Promise((_resolve, reject) => {
          init?.signal?.addEventListener("abort", () => reject(new Error("aborted")));
        }),
      ),
    );

    const pending = ensureAccessToken();
    await vi.advanceTimersByTimeAsync(10_000);
    expect(await pending).toBe("unavailable");
    expect(authState.logout).not.toHaveBeenCalled();
    vi.useRealTimers();
  });
});

// The single-flight guard is not an optimization. The server rotates and
// single-uses refresh tokens: a second concurrent call finds the row already
// claimed, reads it as reuse, and purges every session for the user. Bootstrap,
// the AppState resume and a 401 retry genuinely fire together, so this has to
// hold - and until now nothing tested it.
describe("concurrent callers share one round-trip", () => {
  function slowFetch(resolveWith: unknown) {
    let release!: () => void;
    const gate = new Promise<void>((r) => { release = r; });
    const spy = vi.fn(async () => { await gate; return resolveWith; });
    return { spy, release };
  }

  it("hits /auth/refresh once for three simultaneous callers", async () => {
    authState.accessToken = past();
    await setRefreshToken("rt-1");
    const { spy, release } = slowFetch({ ok: true, json: async () => ({ accessToken: "fresh" }) });
    vi.stubGlobal("fetch", spy);

    const all = Promise.all([ensureAccessToken(), ensureAccessToken(), refreshAccessTokenIfNeeded()]);
    release();
    const [a, b, c] = await all;

    expect(spy).toHaveBeenCalledTimes(1);
    expect(a).toBe("refreshed");
    expect(b).toBe("refreshed");
    expect(c).toBe(true);
  });

  it("coalesces ensureAccessToken with the fetcher's own forceRefresh", async () => {
    authState.accessToken = past();
    await setRefreshToken("rt-2");
    const { spy, release } = slowFetch({ ok: true, json: async () => ({ accessToken: "fresh" }) });
    vi.stubGlobal("fetch", spy);
    authState.setTokens = vi.fn((tok: string) => { authState.accessToken = tok; });

    const all = Promise.all([ensureAccessToken(), forceRefresh()]);
    release();
    await all;

    expect(spy).toHaveBeenCalledTimes(1);
  });

  // The slot must be released whatever the outcome, or the first network blip
  // freezes every later refresh on a resolved promise.
  it("lets a later caller refresh again after a failed round", async () => {
    authState.accessToken = past();
    await setRefreshToken("rt-3");
    vi.stubGlobal("fetch", vi.fn(async () => { throw new Error("offline"); }));
    expect(await ensureAccessToken()).toBe("unavailable");

    vi.stubGlobal(
      "fetch",
      vi.fn(async () => ({ ok: true, json: async () => ({ accessToken: "fresh" }) })),
    );
    expect(await ensureAccessToken()).toBe("refreshed");
  });
});

describe("forceRefresh - contract with the fetcher's refresh handler", () => {
  // `null` is reserved for a REFUSAL: the fetcher latches its refresh-failure
  // state and fires unauthorized on it. Returning null for a transient error
  // used to latch that state until the app restarted.
  it("THROWS on transient unavailability so the fetcher does not latch", async () => {
    authState.accessToken = past();
    await setRefreshToken("rt-blip");
    vi.stubGlobal("fetch", vi.fn(async () => { throw new Error("offline"); }));

    await expect(forceRefresh()).rejects.toThrow();
    expect(authState.logout).not.toHaveBeenCalled();
  });

  it("returns null only when the server REFUSES the credential", async () => {
    authState.accessToken = past();
    await setRefreshToken("rt-dead");
    vi.stubGlobal("fetch", vi.fn(async () => ({ ok: false, status: 401, json: async () => ({}) })));

    expect(await forceRefresh()).toBeNull();
    expect(authState.logout).toHaveBeenCalled();
  });

  // A 403 is the gate in front of the server (remote access switched off, a
  // bouncer, the CSRF guard), not the server refusing the credential: it
  // used to be read as a refusal and burned every device's refresh token.
  it("THROWS on a 403, the gate's answer, and keeps the session", async () => {
    authState.accessToken = past();
    await setRefreshToken("rt-gated");
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => ({ ok: false, status: 403, headers: new Headers({ "X-Evey-Remote-Access": "disabled" }), json: async () => ({}) })),
    );

    await expect(forceRefresh()).rejects.toThrow(/unavailable/);
    expect(authState.logout).not.toHaveBeenCalled();
  });
});
