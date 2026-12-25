import * as SecureStore from "expo-secure-store";
import { useServerListStore } from "@evey/store";

// Opt-in "remember me" credentials, stored in the device keystore (SecureStore
// encrypts via Android Keystore / iOS Keychain). Kept separate from the token
// storage so a token purge (logout on another device, reuse-detection) never
// wipes the saved login. One entry per saved server: a password must never be
// shown or sent to another server than the one it was typed for.
const loginKey = (serverId: string) => `evey-saved-login.${serverId}`;
// Entries written before a login was tied to its server.
const UNBOUND_USER_KEY = "evey-saved-username";
const UNBOUND_PASS_KEY = "evey-saved-password";

export interface SavedCredentials {
  username: string;
  password: string;
}

export async function getSavedCredentials(serverId: string): Promise<SavedCredentials | null> {
  try {
    const raw = await SecureStore.getItemAsync(loginKey(serverId));
    const { username, password } = JSON.parse(raw ?? "{}") as Partial<SavedCredentials>;
    return username && password ? { username, password } : null;
  } catch {
    return null;
  }
}

// Whether this device has a keystore to remember a login in. Without one the
// login screen hides the checkbox instead of offering a promise it can't keep.
export async function canSaveCredentials(): Promise<boolean> {
  try {
    return await SecureStore.isAvailableAsync();
  } catch {
    return false;
  }
}

// Resolves false when the keystore refused the write, so the caller can say so.
export async function saveCredentials(serverId: string, username: string, password: string): Promise<boolean> {
  try {
    await SecureStore.setItemAsync(loginKey(serverId), JSON.stringify({ username, password }));
    return true;
  } catch {
    return false;
  }
}

export async function clearSavedCredentials(serverId: string): Promise<void> {
  await forget(loginKey(serverId));
}

async function forget(...keys: string[]): Promise<void> {
  try {
    await Promise.all(keys.map((k) => SecureStore.deleteItemAsync(k)));
  } catch {
    /* ignore */
  }
}

// Runs at boot, once the server list is known. An unbound entry goes to the
// only known server; with several, nothing says whose it is and it is dropped.
export async function migrateSavedCredentials(): Promise<void> {
  try {
    const [username, password] = await Promise.all([
      SecureStore.getItemAsync(UNBOUND_USER_KEY),
      SecureStore.getItemAsync(UNBOUND_PASS_KEY),
    ]);
    if (!username && !password) return;
    const ids = Object.keys(useServerListStore.getState().servers);
    if (username && password && ids.length === 1 && !(await getSavedCredentials(ids[0]))) {
      if (!(await saveCredentials(ids[0], username, password))) return;
    }
    await forget(UNBOUND_USER_KEY, UNBOUND_PASS_KEY);
  } catch {
    /* no keystore: nothing was saved */
  }
}

// Every screen that removes a server goes through the list. An unbound entry
// goes too, or it would fall to the last server left at the next boot.
useServerListStore.subscribe((state, prev) => {
  if (state.servers === prev.servers) return;
  const removed = Object.keys(prev.servers).filter((id) => !state.servers[id]);
  if (removed.length > 0) void forget(...removed.map(loginKey), UNBOUND_USER_KEY, UNBOUND_PASS_KEY);
});
