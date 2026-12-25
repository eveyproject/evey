import { describe, it, expect, vi, beforeEach } from "vitest";

// A keystore answers after the app has started, as on a device.
const disk = vi.hoisted(() => new Map<string, string>());
const later = <T,>(run: () => T) => new Promise<T>((resolve) => setTimeout(() => resolve(run()), 5));
vi.mock("expo-secure-store", () => ({
  getItemAsync: async (k: string) => disk.get(k) ?? null,
  setItemAsync: async (k: string, v: string) => { disk.set(k, v); },
  deleteItemAsync: async (k: string) => { disk.delete(k); },
}));
vi.mock("../i18n", async () => await import("@evey/client/native/i18n"));

const server = (id: string) => ({ id, url: `http://${id}`, lastUsedAt: 0 });
const saved = (key: string) => JSON.parse(disk.get(key) ?? "{}").state;

async function boot() {
  vi.resetModules();
  const store = await import("@evey/store");
  store.setZustandStorage({
    getItem: (k) => later(() => disk.get(k) ?? null),
    setItem: (k, v) => later(() => { disk.set(k, v); }),
    removeItem: (k) => later(() => { disk.delete(k); }),
  });
  const { restoreServers } = await import("./restoreServers");
  await restoreServers();
  await new Promise((r) => setTimeout(r, 40));
  return store.useServerListStore.getState();
}

describe("restoreServers", () => {
  beforeEach(() => disk.clear());

  it("keeps every saved server, its id and the active one through restarts", async () => {
    disk.set("evey-servers", JSON.stringify({ state: { servers: { a: server("a"), b: server("b") }, activeServerId: "b" }, version: 0 }));
    disk.set("evey-server-url", "http://b");
    for (let i = 0; i < 2; i++) {
      const { servers, activeServerId } = await boot();
      expect(Object.keys(servers).sort()).toEqual(["a", "b"]);
      expect(activeServerId).toBe("b");
      expect(Object.keys(saved("evey-servers").servers).sort()).toEqual(["a", "b"]);
    }
  });

  it("keeps the first server when a second one is added", async () => {
    disk.set("evey-servers", JSON.stringify({ state: { servers: { a: server("a") }, activeServerId: "a" }, version: 0 }));
    disk.set("evey-server-url", "http://a");
    const list = await boot();
    const added = list.addServer("http://b");
    list.setActiveServer(added.id);
    disk.set("evey-server-url", "http://b");
    await new Promise((r) => setTimeout(r, 20));
    const { servers, activeServerId } = await boot();
    expect(Object.values(servers).map((s) => s.url).sort()).toEqual(["http://a", "http://b"]);
    expect(servers.a).toBeTruthy();
    expect(activeServerId).toBe(added.id);
  });

  it("never writes an empty list over the saved one while starting", async () => {
    disk.set("evey-servers", JSON.stringify({ state: { servers: { a: server("a"), b: server("b") }, activeServerId: "a" }, version: 0 }));
    const sizes: number[] = [];
    const set = disk.set.bind(disk);
    const spy = vi.spyOn(disk, "set").mockImplementation((k, v) => {
      if (k === "evey-servers") sizes.push(Object.keys(JSON.parse(v).state.servers).length);
      return set(k, v);
    });
    const state = await boot();
    spy.mockRestore();
    expect(sizes.filter((n) => n < 2)).toEqual([]);
    expect(state._syncActiveToAuth).toBeTypeOf("function");
  });

  it("still brings over an install that only knows one address", async () => {
    disk.set("evey-server-url", "http://a");
    const { servers, activeServerId } = await boot();
    expect(Object.values(servers).map((s) => s.url)).toEqual(["http://a"]);
    expect(activeServerId).toBe(Object.keys(servers)[0]);
  });
});
