import { describe, it, expect, vi, beforeEach } from "vitest";

const store = new Map<string, string>();
let broken = false;
vi.mock("expo-secure-store", () => ({
  isAvailableAsync: vi.fn(async () => !broken),
  getItemAsync: vi.fn(async (k: string) => {
    if (broken) throw new Error("no keystore");
    return store.get(k) ?? null;
  }),
  setItemAsync: vi.fn(async (k: string, v: string) => {
    if (broken) throw new Error("no keystore");
    store.set(k, v);
  }),
  deleteItemAsync: vi.fn(async (k: string) => {
    if (broken) throw new Error("no keystore");
    store.delete(k);
  }),
}));

import { useServerListStore } from "@evey/store";
import {
  canSaveCredentials, clearSavedCredentials, getSavedCredentials, migrateSavedCredentials, saveCredentials,
} from "./saved-credentials";

const server = (id: string) => ({ id, url: `http://${id}`, lastUsedAt: 0 });
const known = (...ids: string[]) =>
  useServerListStore.setState({ servers: Object.fromEntries(ids.map((id) => [id, server(id)])), activeServerId: ids[0] ?? null });
const oldEntry = () => {
  store.set("evey-saved-username", "alice");
  store.set("evey-saved-password", "s3cret");
};

// "Remember me" lives in the keystore, apart from the tokens, and never throws:
// without a keystore the login screen hides the checkbox, and a refused write
// is reported to the caller instead of passing for a saved login.
describe("saved credentials", () => {
  beforeEach(() => {
    broken = false;
    known();
    store.clear();
  });

  it("round-trips a login and clears it", async () => {
    expect(await getSavedCredentials("a")).toBeNull();
    expect(await canSaveCredentials()).toBe(true);
    expect(await saveCredentials("a", "alice", "s3cret")).toBe(true);
    expect(await getSavedCredentials("a")).toEqual({ username: "alice", password: "s3cret" });
    await clearSavedCredentials("a");
    expect(await getSavedCredentials("a")).toBeNull();
    expect(store.size).toBe(0);
  });

  it("keeps each server's login to itself", async () => {
    await saveCredentials("a", "alice", "for-a");
    expect(await getSavedCredentials("b")).toBeNull();
    await saveCredentials("b", "bob", "for-b");
    await saveCredentials("b", "bob", "for-b-2");
    expect(await getSavedCredentials("a")).toEqual({ username: "alice", password: "for-a" });
    expect(await getSavedCredentials("b")).toEqual({ username: "bob", password: "for-b-2" });
    await clearSavedCredentials("b");
    expect(await getSavedCredentials("a")).toEqual({ username: "alice", password: "for-a" });
  });

  it("treats an unreadable entry as nothing", async () => {
    store.set("evey-saved-login.a", "{broken");
    expect(await getSavedCredentials("a")).toBeNull();
    store.set("evey-saved-login.a", JSON.stringify({ username: "alice" }));
    expect(await getSavedCredentials("a")).toBeNull();
  });

  it("forgets the login of a server removed from the list, and only that one", async () => {
    known("a", "b");
    await saveCredentials("a", "alice", "for-a");
    await saveCredentials("b", "bob", "for-b");
    useServerListStore.getState().removeServer("b");
    await vi.waitFor(() => expect([...store.keys()]).toEqual(["evey-saved-login.a"]));
  });

  it("gives an entry saved without a server to the only known one", async () => {
    known("a");
    oldEntry();
    await migrateSavedCredentials();
    expect(await getSavedCredentials("a")).toEqual({ username: "alice", password: "s3cret" });
    expect([...store.keys()]).toEqual(["evey-saved-login.a"]);
  });

  it("drops an entry saved without a server when several are known", async () => {
    known("a", "b");
    oldEntry();
    expect(await getSavedCredentials("a")).toBeNull();
    await migrateSavedCredentials();
    expect(await getSavedCredentials("a")).toBeNull();
    expect(await getSavedCredentials("b")).toBeNull();
    expect(store.size).toBe(0);
  });

  it("never lets an unattributed entry fall to the last server left", async () => {
    known("a", "b");
    oldEntry();
    useServerListStore.getState().removeServer("a");
    await vi.waitFor(() => expect(store.size).toBe(0));
    await migrateSavedCredentials();
    expect(await getSavedCredentials("b")).toBeNull();
  });

  it("does not replace a login already saved for the server", async () => {
    known("a");
    await saveCredentials("a", "bob", "newer");
    oldEntry();
    await migrateSavedCredentials();
    expect(await getSavedCredentials("a")).toEqual({ username: "bob", password: "newer" });
    expect(store.size).toBe(1);
  });

  it("never throws without a keystore", async () => {
    broken = true;
    await expect(canSaveCredentials()).resolves.toBe(false);
    await expect(saveCredentials("a", "alice", "x")).resolves.toBe(false);
    await expect(getSavedCredentials("a")).resolves.toBeNull();
    await expect(clearSavedCredentials("a")).resolves.toBeUndefined();
    await expect(migrateSavedCredentials()).resolves.toBeUndefined();
  });
});
