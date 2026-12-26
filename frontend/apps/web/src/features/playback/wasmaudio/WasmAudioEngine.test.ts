import { afterEach, describe, expect, it, vi } from "vitest";
import { WasmAudioEngine } from "./WasmAudioEngine";

const workers: FakeWorker[] = [];
class FakeWorker {
  onmessage: ((e: MessageEvent) => void) | null = null;
  onerror: ((e: ErrorEvent) => void) | null = null;
  postMessage = vi.fn();
  terminate = vi.fn();
  constructor() { workers.push(this); }
}

function video(): HTMLVideoElement {
  const v = document.createElement("video");
  Object.defineProperty(v, "paused", { value: false });
  return v;
}

const tick = () => new Promise((r) => setTimeout(r, 0));

afterEach(() => {
  workers.length = 0;
  vi.unstubAllGlobals();
});

describe("WasmAudioEngine teardown", () => {
  it("starts no worker when it is closed while the AAC playlist loads", async () => {
    vi.stubGlobal("Worker", FakeWorker);
    let answer!: (r: Response) => void;
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>((r) => { answer = r; })));
    const engine = new WasmAudioEngine(video(), "/ac3.m3u8", { aacPlaylistUrl: "/aac.m3u8" });
    const started = engine.start();
    engine.destroy();
    answer(new Response("", { status: 404 }));
    await started;
    expect(workers).toHaveLength(0);
  });
});

// The rescue is for a decoder that stopped answering: the pump is then parked
// on the very decode that will never end.
describe("WasmAudioEngine starvation rescue", () => {
  function starved(fetchWasm: () => Promise<Response>) {
    vi.stubGlobal("Worker", FakeWorker);
    const asked: string[] = [];
    vi.stubGlobal("fetch", vi.fn((url: string, init?: RequestInit) => {
      asked.push(url);
      if (url.startsWith("/aac")) return new Promise<Response>(() => {});
      return Promise.race([
        fetchWasm(),
        new Promise<Response>((_, no) => init?.signal?.addEventListener("abort", () => no(new Error("aborted")))),
      ]);
    }));
    const engine = new WasmAudioEngine(video(), "/ac3.m3u8", {});
    const priv = engine as unknown as Record<string, unknown> & { pump: () => Promise<void>; revertToNativeLeg: (r: string) => void };
    Object.assign(priv, {
      segments: [{ url: "/ac3-0", start: 0, dur: 6 }, { url: "/ac3-1", start: 6, dur: 6 }],
      nativeSegments: [{ url: "/aac-0", start: 0, dur: 6, native: true }, { url: "/aac-1", start: 6, dur: 6, native: true }],
      nativeState: "active", wasmState: "ready", switched: true, worker: new FakeWorker(), ctx: { close: async () => {} }, aacCfg: {},
    });
    void priv.pump();
    return { engine, priv, asked };
  }

  it.each([
    ["a worker that never answers", () => Promise.resolve(new Response(new Uint8Array(8)))],
    ["a segment that never arrives", () => new Promise<Response>(() => {})],
  ])("asks for the AAC segments after %s", async (_name, fetchWasm) => {
    const { engine, priv, asked } = starved(fetchWasm);
    await tick();
    await tick();
    expect(asked).toEqual(["/ac3-0"]);
    priv.revertToNativeLeg("starvation");
    await tick();
    expect(asked[1]).toMatch(/^\/aac-/);
    expect(engine.mode()).toBe("aac-latched");
    engine.destroy();
  });
});
