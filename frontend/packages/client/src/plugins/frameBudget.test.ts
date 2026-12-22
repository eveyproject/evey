import { describe, expect, it, vi } from "vitest";
import { budgetScript, frameBudgetFor, parseBudgetReport, type FrameBudget } from "./frameBudget";
import { createBudgetReporter } from "./budgetReporter";

// A page on a simulated clock: display frames every 1000/60 ms, timers in
// order, animations as plain objects. The budget script runs against it as it
// would in a WebView, through window.ReactNativeWebView.
interface FakeAnimation {
  playState: string;
  easing: string;
  duration: number;
  keyframes: { easing: string }[];
  effect: {
    getComputedTiming(): { duration: number };
    getTiming(): { easing: string };
    getKeyframes(): { easing: string }[];
    updateTiming(t: { easing: string }): void;
  };
  pause(): void;
  play(): void;
}

function animation(duration: number, easing = "linear", keyframeEasing = "linear"): FakeAnimation {
  const a: FakeAnimation = {
    playState: "running",
    easing,
    duration,
    keyframes: [{ easing: keyframeEasing }, { easing: "linear" }],
    effect: {
      getComputedTiming: () => ({ duration: a.duration }),
      getTiming: () => ({ easing: a.easing }),
      getKeyframes: () => a.keyframes,
      updateTiming: (t) => { a.easing = t.easing; },
    },
    pause: () => { a.playState = "paused"; },
    play: () => { a.playState = "running"; },
  };
  return a;
}

// frameMs: how often the device delivers a display frame; a slow one
// delivers fewer than the display rate.
function page(budget: FrameBudget, frameMs = 1000 / 60) {
  let t = 0;
  let seq = 0;
  const timers: { id: number; at: number; every: number; fn: () => void }[] = [];
  let frames: ((ts: number) => void)[] = [];
  const posts: Record<string, unknown>[] = [];
  let seen: (es: { isIntersecting: boolean }[]) => void = () => {};
  const anims: FakeAnimation[] = [];
  const styles: { textContent: string; parentNode: unknown }[] = [];
  const head = {
    appendChild: (s: { textContent: string; parentNode: unknown }) => { s.parentNode = head; styles.push(s); },
    removeChild: (s: { textContent: string; parentNode: unknown }) => { s.parentNode = null; styles.splice(styles.indexOf(s), 1); },
  };
  const win: Record<string, unknown> = {
    performance: { now: () => t },
    setTimeout: (fn: () => void, ms = 0) => { timers.push({ id: ++seq, at: t + ms, every: 0, fn }); return seq; },
    setInterval: (fn: () => void, ms = 0) => { timers.push({ id: ++seq, at: t + ms, every: ms, fn }); return seq; },
    requestAnimationFrame: (cb: (ts: number) => void) => { frames.push(cb); return frames.length; },
    ReactNativeWebView: { postMessage: (s: string) => posts.push(JSON.parse(s)) },
    // The browser's word on whether the frame is in view (inView below).
    IntersectionObserver: function (this: unknown, cb: (es: { isIntersecting: boolean }[]) => void) {
      seen = cb;
      return { observe: () => {} };
    },
  };
  const doc = {
    hidden: false,
    head,
    documentElement: head,
    getAnimations: () => anims,
    createElement: () => ({ textContent: "", parentNode: null }),
  };
  new Function("window", "document", "console", budgetScript(budget))(win, doc, { warn: () => {} });
  const frame = frameMs;
  let nextFrame = frame;
  const advance = (ms: number) => {
    const end = t + ms;
    for (;;) {
      timers.sort((a, b) => a.at - b.at);
      const timer = timers[0];
      const at = Math.min(timer ? timer.at : Infinity, nextFrame);
      if (at > end) break;
      t = at;
      if (timer && timer.at === at) {
        if (timer.every) timer.at += timer.every;
        else timers.shift();
        timer.fn();
      } else {
        nextFrame += frame;
        const due = frames;
        frames = [];
        for (const cb of due) cb(t);
      }
    }
    t = end;
  };
  return { win, doc, posts, anims, styles, advance, now: () => t, spend: (ms: number) => { t += ms; }, inView: (v: boolean) => seen([{ isIntersecting: v }]) };
}

// A tight budget for the mechanism's own tests: the numbers below are read
// against it, whatever the surfaces are given.
const TV: FrameBudget = { fps: 6, scriptPct: 10 };

describe("frameBudgetFor", () => {
  it("holds every surface to half the display rate, a rate an animation still reads as smooth at", () => {
    expect(frameBudgetFor("tv")).toEqual({ fps: 30, scriptPct: 10 });
    expect(frameBudgetFor("mobile")).toEqual({ fps: 30, scriptPct: 25 });
    expect(frameBudgetFor("web")).toEqual({ fps: 30, scriptPct: 25 });
  });
});

describe("parseBudgetReport", () => {
  it("keeps a well formed report, its numbers rounded and clamped", () => {
    expect(parseBudgetReport({ state: "throttled", action: "steps", fps: 999.4, scriptPct: -3 }))
      .toEqual({ state: "throttled", action: "steps", fps: 240, scriptPct: 0 });
  });
  it("drops an unknown state or action and a number that is not one", () => {
    expect(parseBudgetReport({ state: "melting", action: "steps", fps: 1, scriptPct: 1 })).toBeNull();
    expect(parseBudgetReport({ state: "ok", action: "explode", fps: 1, scriptPct: 1 })).toBeNull();
    expect(parseBudgetReport({ state: "ok", action: "none", fps: Number.NaN, scriptPct: 1 })).toBeNull();
    expect(parseBudgetReport({ state: "ok", action: "none", fps: "60", scriptPct: 1 })).toBeNull();
  });
});

describe("budgetScript", () => {
  it("holds a requestAnimationFrame loop to the budget's rate, then lets it go once the page calms down", () => {
    const p = page(TV);
    let running = true;
    let calls = 0;
    const loop = () => { calls++; if (running) (p.win.requestAnimationFrame as (cb: () => void) => void)(loop); };
    (p.win.requestAnimationFrame as (cb: () => void) => void)(loop);
    p.advance(5500);
    expect(p.posts).toHaveLength(1);
    expect(p.posts[0]).toMatchObject({ type: "budget", state: "throttled", action: "raf" });
    expect(p.posts[0].fps as number).toBeGreaterThan(50);

    calls = 0;
    p.advance(5000);
    expect(calls).toBeGreaterThanOrEqual(25);
    expect(calls).toBeLessThanOrEqual(32);

    // Still asking for every frame: it stays held, and its summary a minute on names what the host does.
    expect(p.posts).toHaveLength(1);
    p.advance(60_000);
    expect(p.posts).toHaveLength(2);
    expect(p.posts[1]).toMatchObject({ state: "throttled", action: "raf" });
    running = false;
    p.advance(6000);
    expect(p.posts.at(-1)).toMatchObject({ state: "ok", action: "none" });
  });

  it("moves a smooth endless animation in steps at the budget's rate, and leaves one already in slow steps alone", () => {
    const p = page(TV);
    const drift = animation(84_000);
    const twinkle = animation(1800, "linear", "steps(2, jump-none)");
    p.anims.push(drift, twinkle);
    p.advance(5500);
    expect(p.posts[0]).toMatchObject({ state: "throttled", action: "steps", fps: 60 });
    expect(drift.easing).toBe("steps(504)");
    expect(twinkle.easing).toBe("linear");
  });

  it("stays out of the way of a page within its budget", () => {
    const p = page(TV);
    p.anims.push(animation(1800, "linear", "steps(2, jump-none)"));
    let calls = 0;
    const tick = () => { calls++; (p.win.setTimeout as (fn: () => void, ms: number) => void)(() => (p.win.requestAnimationFrame as (cb: () => void) => void)(tick), 250); };
    tick();
    p.advance(20_000);
    expect(p.posts).toEqual([]);
    expect(calls).toBeGreaterThan(70);
  });

  it("freezes a page whose callbacks take more than its share of the time, then thaws it into steps", () => {
    const p = page(TV);
    const drift = animation(84_000);
    p.anims.push(drift);
    // 20 ms of work every 100 ms: a fifth of the time.
    (p.win.setInterval as (fn: () => void, ms: number) => void)(() => p.spend(20), 100);
    p.advance(5500);
    expect(p.posts[0]).toMatchObject({ state: "frozen", action: "freeze" });
    expect(p.styles).toHaveLength(1);
    expect(drift.playState).toBe("paused");

    p.advance(10_500);
    const budget = p.posts.filter((m) => m.type === "budget");
    expect(budget[1]).toMatchObject({ state: "throttled", action: "steps" });
    expect(p.posts.filter((m) => m.type === "saturation")).toHaveLength(1);
    expect(p.styles).toHaveLength(0);
    expect(drift.playState).toBe("running");
  });

  it("measures nothing while the host holds the page", () => {
    const p = page(TV);
    p.win.__eveyFramesHeld = true;
    p.anims.push(animation(84_000));
    p.advance(20_000);
    expect(p.posts).toEqual([]);
  });

  it("hands each animation its own easing back when the page returns under its budget", () => {
    const p = page(TV);
    const drift = animation(84_000);
    p.anims.push(drift);
    p.advance(5500);
    expect(drift.easing).toBe("steps(504)");
    drift.playState = "finished";
    p.advance(6000);
    expect(p.posts.at(-1)).toMatchObject({ state: "ok" });
    expect(drift.easing).toBe("linear");
  });
});

describe("createBudgetReporter", () => {
  const report = (state: "ok" | "throttled" | "frozen", fps = 50) => ({ state, fps, scriptPct: 2, action: state === "ok" ? "none" as const : "steps" as const });

  it("sends each change of state to the server with the plugin, its version and the budget", () => {
    const send = vi.fn().mockResolvedValue(undefined);
    const onReport = createBudgetReporter({ pluginId: "plg-1", version: "1.1.0", slot: "home.top", surface: "tv", budget: TV, send });
    onReport(report("throttled"));
    expect(send).toHaveBeenCalledWith("plg-1", {
      kind: "budget", surface: "tv", slot: "home.top", version: "1.1.0", state: "throttled",
      fps: 50, budgetFps: 6, scriptPct: 2, budgetScriptPct: 10, action: "steps", windowSec: 5,
    });
    onReport(report("ok", 3));
    expect(send).toHaveBeenCalledTimes(2);
  });

  it("sends a summary of a plugin that stays over at most every five minutes, and swallows a refused send", () => {
    vi.useFakeTimers();
    try {
      const send = vi.fn().mockRejectedValue(new Error("404"));
      const onReport = createBudgetReporter({ pluginId: "plg-1", slot: "home.top", surface: "tv", budget: TV, send });
      onReport(report("throttled"));
      vi.advanceTimersByTime(60_000);
      onReport(report("throttled"));
      expect(send).toHaveBeenCalledTimes(1);
      vi.advanceTimersByTime(4 * 60_000);
      onReport(report("throttled"));
      expect(send).toHaveBeenCalledTimes(2);
    } finally {
      vi.useRealTimers();
    }
  });
});

describe("budgetScript saturation", () => {
  const WEB = frameBudgetFor("web");
  const loopOn = (p: ReturnType<typeof page>) => {
    const raf = p.win.requestAnimationFrame as (cb: () => void) => void;
    const loop = () => raf(loop);
    raf(loop);
  };
  const saturations = (p: ReturnType<typeof page>) => p.posts.filter((m) => m.type === "saturation");

  it("says once that a device delivering under half the frames owed, two windows in a row, falls behind", () => {
    const p = page(WEB, 200);
    loopOn(p);
    p.advance(9000);
    expect(saturations(p)).toHaveLength(0);
    p.advance(2000);
    expect(saturations(p)).toEqual([expect.objectContaining({ type: "saturation", delivered: 5 })]);
    p.advance(30000);
    expect(saturations(p)).toHaveLength(1);
  });

  it("says nothing of a device that keeps up, a throttled page included", () => {
    const p = page(WEB);
    loopOn(p);
    p.advance(30000);
    expect(p.posts.some((m) => m.type === "budget" && m.state === "throttled")).toBe(true);
    expect(saturations(p)).toHaveLength(0);
  });

  it("says nothing of a frame scrolled out of view, whose frames the browser slows", () => {
    const p = page(WEB, 200);
    loopOn(p);
    p.inView(false);
    p.advance(30000);
    expect(saturations(p)).toHaveLength(0);
    p.inView(true);
    p.advance(11000);
    expect(saturations(p)).toHaveLength(1);
  });

  it("says nothing of a page that asks for no frames, however slow the device", () => {
    const p = page(WEB, 200);
    p.advance(30000);
    expect(saturations(p)).toHaveLength(0);
  });

  it("counts a page frozen for its time as one the device does not keep up with", () => {
    const p = page(WEB);
    const raf = p.win.requestAnimationFrame as (cb: () => void) => void;
    const heavy = () => { p.spend(12); raf(heavy); };
    raf(heavy);
    p.advance(6000);
    expect(p.posts.some((m) => m.type === "budget" && m.state === "frozen")).toBe(true);
    expect(saturations(p)).toHaveLength(1);
  });
});

