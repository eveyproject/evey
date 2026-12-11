import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { renderHook, act } from "@testing-library/react";

// A paused room sends nothing for as long as the pause lasts: the socket pings
// so the server keeps it, and the proxy in front does not cut it as idle. The
// ping stops with the socket, and never outlives the hook.
vi.mock("@evey/store", () => ({ useAuthStore: { getState: () => ({ accessToken: "jwt" }) } }));

class FakeWS {
  static OPEN = 1;
  static instances: FakeWS[] = [];
  readyState = 0;
  sent: string[] = [];
  onopen: (() => void) | null = null;
  onclose: (() => void) | null = null;
  onmessage: ((e: MessageEvent) => void) | null = null;
  constructor(public url: string, public protocols: string[]) {
    FakeWS.instances.push(this);
  }
  send(data: string) { this.sent.push(data); }
  close() { this.readyState = 3; }
  open() { this.readyState = FakeWS.OPEN; this.onopen?.(); }
  drop() { this.readyState = 3; this.onclose?.(); }
}

import { useSyncPlaySocket, SYNCPLAY_PING_INTERVAL_MS } from "./useSyncPlaySocket";

const pings = (ws: FakeWS) => ws.sent.filter((m) => JSON.parse(m).type === "ping").length;

beforeEach(() => {
  vi.useFakeTimers();
  FakeWS.instances = [];
  (globalThis as unknown as { WebSocket: unknown }).WebSocket = FakeWS;
});
afterEach(() => {
  vi.useRealTimers();
});

describe("useSyncPlaySocket keepalive", () => {
  it("pings while open, stops when the socket closes, and when the room is left", () => {
    const { result, unmount } = renderHook(() => useSyncPlaySocket({ serverUrl: "http://srv" }));
    act(() => { result.current.connect("room-1"); });
    const ws = FakeWS.instances[0]!;
    act(() => { vi.advanceTimersByTime(SYNCPLAY_PING_INTERVAL_MS * 2); });
    expect(pings(ws)).toBe(0);

    act(() => { ws.open(); });
    act(() => { vi.advanceTimersByTime(SYNCPLAY_PING_INTERVAL_MS * 3); });
    expect(pings(ws)).toBe(3);

    act(() => { ws.drop(); });
    act(() => { vi.advanceTimersByTime(SYNCPLAY_PING_INTERVAL_MS * 3); });
    expect(pings(ws)).toBe(3);

    // The reconnect opens a fresh socket that pings on its own.
    const again = FakeWS.instances[FakeWS.instances.length - 1]!;
    expect(again).not.toBe(ws);
    act(() => { again.open(); });
    act(() => { vi.advanceTimersByTime(SYNCPLAY_PING_INTERVAL_MS); });
    expect(pings(again)).toBe(1);

    act(() => { result.current.disconnect(); });
    act(() => { vi.advanceTimersByTime(SYNCPLAY_PING_INTERVAL_MS * 3); });
    expect(pings(again)).toBe(1);
    unmount();
  });

  it("stops pinging when the hook unmounts", () => {
    const { result, unmount } = renderHook(() => useSyncPlaySocket({ serverUrl: "http://srv" }));
    act(() => { result.current.connect("room-1"); });
    const ws = FakeWS.instances[0]!;
    act(() => { ws.open(); });
    unmount();
    act(() => { vi.advanceTimersByTime(SYNCPLAY_PING_INTERVAL_MS * 3); });
    expect(pings(ws)).toBe(0);
  });
});
