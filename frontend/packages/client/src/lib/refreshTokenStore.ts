import { useAuthStore, useServerListStore, type SavedServer } from "@evey/store";
import { clientLogger } from "../log";
import { storeHydrated } from "./storeHydrated";

const log = clientLogger("auth");

/** Where a client keeps its secrets: the device keystore, or a TV browser's local storage. */
export interface TokenVault {
  read(key: string): Promise<string | null>;
  write(key: string, value: string): Promise<void>;
  remove(key: string): Promise<void>;
}

/** Without a server id, every call is about the server active when it is made. */
export interface RefreshTokenStorage {
  getRefreshToken(serverId?: string): Promise<string | null>;
  setRefreshToken(token: string, serverId?: string): Promise<void>;
  clearRefreshToken(serverId?: string): Promise<void>;
}

const activeId = () => useServerListStore.getState().activeServerId;

async function savedStateRead(): Promise<void> {
  await Promise.all([storeHydrated(useServerListStore), storeHydrated(useAuthStore)]);
}

/** The server requests go to, once the saved list has been read. */
export async function activeServer(): Promise<SavedServer | null> {
  await savedStateRead();
  const { servers, activeServerId } = useServerListStore.getState();
  return activeServerId ? (servers[activeServerId] ?? null) : null;
}

function issuedAt(token: string | null | undefined): number | null {
  try {
    const { iat } = JSON.parse(atob((token ?? "").split(".")[1].replace(/-/g, "+").replace(/_/g, "/"))) as { iat?: unknown };
    return typeof iat === "number" ? iat : null;
  } catch {
    return null;
  }
}

// A server issues both tokens of a session in the same instant.
const SAME_ISSUE_SECONDS = 2;

/**
 * One refresh token per saved server, each under its own key: a token must
 * never be sent to another server than the one that issued it. Removing a
 * server removes its token.
 */
export function createRefreshTokenStore(vault: TokenVault, unboundKey: string): RefreshTokenStorage {
  const keyOf = (serverId: string) => `${unboundKey}.${serverId}`;

  // A token written before they were tied to a server names none. It goes to
  // the only known server, or to the one whose access token was issued with
  // it; failing that it is dropped, and that server asks for a sign-in.
  async function bindUnbound(): Promise<void> {
    const token = await vault.read(unboundKey);
    if (!token) return;
    const ids = Object.keys(useServerListStore.getState().servers);
    if (ids.length === 0) return;
    const { tokensByServer } = useAuthStore.getState();
    const at = issuedAt(token);
    const owners = ids.length === 1 ? ids : ids.filter((id) => {
      const access = issuedAt(tokensByServer[id]?.accessToken);
      return at !== null && access !== null && Math.abs(access - at) <= SAME_ISSUE_SECONDS;
    });
    if (owners.length === 1) {
      if (!(await vault.read(keyOf(owners[0])))) await vault.write(keyOf(owners[0]), token);
    } else {
      log.warn("refresh token of an unknown server dropped");
    }
    await vault.remove(unboundKey);
  }

  let binding: Promise<void> | null = null;
  function bindOnce(): Promise<void> {
    binding ??= bindUnbound().finally(() => { binding = null; });
    return binding;
  }

  useServerListStore.subscribe((state, prev) => {
    if (state.servers === prev.servers) return;
    for (const id of Object.keys(prev.servers)) {
      if (state.servers[id]) continue;
      vault.remove(keyOf(id)).catch((err) => log.warn("refresh token of a removed server not cleared", err));
    }
  });

  return {
    async getRefreshToken(serverId) {
      const asked = serverId ?? activeId();
      await savedStateRead();
      const id = asked ?? activeId();
      if (!id) return null;
      const own = await vault.read(keyOf(id));
      if (own) return own;
      await bindOnce();
      return vault.read(keyOf(id));
    },
    async setRefreshToken(token, serverId) {
      const id = serverId ?? activeId();
      if (!id) {
        log.warn("refresh token not kept: no active server");
        return;
      }
      await vault.write(keyOf(id), token);
    },
    async clearRefreshToken(serverId) {
      const id = serverId ?? activeId();
      await Promise.all([...(id ? [vault.remove(keyOf(id))] : []), vault.remove(unboundKey)]);
    },
  };
}
