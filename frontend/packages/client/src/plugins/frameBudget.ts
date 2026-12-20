// A front plugin draws inside the app's own window: every frame its page
// produces is one the app has to compose again, and its scripts run on a
// thread the app shares. The host gives each plugin a budget, a frame rate
// and a share of the time, measures the page against it all the time it is
// shown, and holds a plugin that goes over back to its budget. The frame rate
// is the one an animation still reads as smooth at: what protects the app
// while the viewer moves is the frame hold (window.__eveyFramesHeld), not a
// low rate at rest.
//
// The measure and the hold live in a script the host installs in the page
// before the plugin's bundle (BUDGET_SCRIPT). It reports to the host only
// when its state changes, and now and then while a plugin stays over: the
// host logs those reports and forwards them to the server, where they land
// in the plugin's own log.

export interface FrameBudget {
  /** Frames per second a plugin may make the app draw, averaged over the window. */
  fps: number;
  /** Share of the time, in percent, its frame and timer callbacks may take. */
  scriptPct: number;
}

/** The display rate the frames asked for are counted at. */
const DISPLAY_FPS = 60;

/** The frame rate a plugin is held to at rest: half the display rate. */
export const REST_FPS = DISPLAY_FPS / 2;

/**
 * The budget of a surface. The frame rate is the same everywhere; a
 * television set runs the app on a modest chip, so a plugin's scripts get a
 * tenth of the time there, a quarter on a phone or in a browser.
 */
export function frameBudgetFor(surface: string): FrameBudget {
  return { fps: REST_FPS, scriptPct: surface === "tv" ? 10 : 25 };
}

export type BudgetState = "ok" | "throttled" | "frozen";
export type BudgetAction = "none" | "raf" | "steps" | "freeze";

/** A report the page's budget script sends its host. */
export interface BudgetReport {
  state: BudgetState;
  /** Frames per second the plugin asked for over the window. */
  fps: number;
  /** Share of the time its callbacks took over the window, in percent. */
  scriptPct: number;
  /** What the host did to hold it to its budget. */
  action: BudgetAction;
}

const STATES: readonly BudgetState[] = ["ok", "throttled", "frozen"];
const ACTIONS: readonly BudgetAction[] = ["none", "raf", "steps", "freeze"];

/** Reads a report off the wire; null for anything not well formed. The numbers are the page's word, clamped. */
export function parseBudgetReport(m: Record<string, unknown>): BudgetReport | null {
  if (!STATES.includes(m.state as BudgetState) || !ACTIONS.includes(m.action as BudgetAction)) return null;
  if (typeof m.fps !== "number" || typeof m.scriptPct !== "number") return null;
  if (!Number.isFinite(m.fps) || !Number.isFinite(m.scriptPct)) return null;
  return {
    state: m.state as BudgetState,
    action: m.action as BudgetAction,
    fps: Math.min(240, Math.max(0, Math.round(m.fps))),
    scriptPct: Math.min(100, Math.max(0, Math.round(m.scriptPct))),
  };
}

/** Seconds of measure a report covers. */
export const BUDGET_WINDOW_SEC = 5;

/**
 * The page side, installed before the plugin's bundle (after the frame hold
 * on a native host, which it builds on).
 *
 * Measure, once a second over a sliding window:
 * - frames asked for: the display frames in which the page had a
 *   requestAnimationFrame callback waiting, and the rate of its running
 *   CSS and Web Animations (a smooth animation moves at the display rate,
 *   one in steps(n) at n steps per iteration);
 * - time: what its requestAnimationFrame, setTimeout and setInterval
 *   callbacks took.
 * Nothing is measured while the host holds the page, the page is hidden, or
 * its frame is scrolled out of view (a browser slows the frames of a frame
 * nobody sees, which is not the device falling behind).
 *
 * Over the frame budget, the page is throttled: its requestAnimationFrame
 * callbacks run at the budget's rate, and each animation faster than the
 * budget moves in steps at that rate (its effect easing, which the browser
 * applies on top of the plugin's own). Over the time budget, it is frozen for
 * a while: animations paused, callbacks queued. Back under the budget for a
 * whole window, everything is handed back.
 *
 * Saturation: a page that asks for frames all the time and gets fewer than
 * half of those its budget allows, two windows in a row, is one this device
 * does not keep up with; so is one frozen for its time. The script says so
 * once ({type: "saturation"}), and the host may draw the plugin's native
 * surface instead (automatic interface mode).
 */
export function budgetScript(budget: FrameBudget): string {
  return `(function(){
  var FPS = ${Number(budget.fps)}, SCRIPT = ${Number(budget.scriptPct)}, DISPLAY = ${DISPLAY_FPS};
  var WINDOW = ${BUDGET_WINDOW_SEC}, FREEZE_MS = 10000, SUMMARY_MS = 60000;
  var perf = window.performance;
  var now = function () { return perf && perf.now ? perf.now() : Date.now(); };
  var setT = window.setTimeout.bind(window), setI = window.setInterval.bind(window);
  var raf = window.requestAnimationFrame.bind(window);
  var send = function (m) {
    try {
      if (window.ReactNativeWebView) window.ReactNativeWebView.postMessage(JSON.stringify(m));
      else if (window.parent && window.parent !== window) window.parent.postMessage(m, "*");
    } catch (e) {}
  };
  var post = function (m) { m.type = "budget"; send(m); };
  var saturated = false, slowWindows = 0, satSamples = [];
  var saturate = function (fps, got) {
    if (saturated) return;
    saturated = true;
    send({ type: "saturation", fps: Math.round(fps), delivered: Math.round(got) });
  };
  // Out of view: a frame's root intersects the top window's viewport.
  var offscreen = false;
  try {
    if (window.IntersectionObserver) {
      new window.IntersectionObserver(function (es) {
        if (es.length) offscreen = !es[es.length - 1].isIntersecting;
      }).observe(document.documentElement);
    }
  } catch (e) {}
  var held = function () { return !!window.__eveyFramesHeld || document.hidden || offscreen; };

  var scriptMs = 0;
  var timed = function (fn, self, args) {
    var t0 = now();
    try { return fn.apply(self, args); } finally { scriptMs += now() - t0; }
  };

  // requestAnimationFrame: the callbacks waiting run together in one display
  // frame. Held back, they wait on a timer rather than on every frame, and the
  // frames they waited through still count as asked for: unheld, they would
  // have run in each of them.
  var pending = [], seq = 0, pumping = false, lastRun = -1e9, asked = 0, ran = 0, waitingSince = 0;
  var state = "ok", frozenUntil = 0;
  var schedule = function () {
    if (pumping || !pending.length) return;
    pumping = true;
    var t = now();
    var wait = state === "frozen" ? frozenUntil - t : state === "throttled" ? lastRun + 1000 / FPS - t : 0;
    if (wait > 4) setT(function () { raf(pump); }, wait);
    else raf(pump);
  };
  var pump = function (ts) {
    pumping = false;
    if (!pending.length) return;
    var t = now();
    if (state === "frozen" && t < frozenUntil) { schedule(); return; }
    asked += Math.max(1, Math.round((t - waitingSince) * DISPLAY / 1000));
    ran++;
    lastRun = t;
    var q = pending; pending = [];
    for (var i = 0; i < q.length; i++) {
      try { timed(q[i].cb, window, [ts]); } catch (e) { setT(function () { throw e; }, 0); }
    }
    waitingSince = now();
    schedule();
  };
  window.requestAnimationFrame = function (cb) {
    var id = ++seq;
    if (!pending.length) waitingSince = now();
    pending.push({ id: id, cb: cb });
    schedule();
    return id;
  };
  window.cancelAnimationFrame = function (id) {
    for (var i = 0; i < pending.length; i++) if (pending[i].id === id) { pending.splice(i, 1); return; }
  };
  var wrapTimer = function (orig) {
    return function (fn, ms) {
      if (typeof fn !== "function") return orig(fn, ms);
      var args = Array.prototype.slice.call(arguments, 2);
      return orig(function () { return timed(fn, this, args); }, ms);
    };
  };
  window.setTimeout = wrapTimer(setT);
  window.setInterval = wrapTimer(setI);

  // Animations: the rate each one moves at, by its own easing.
  var stepsOf = function (easing) {
    var m = /^steps\\((\\d+)/.exec(String(easing || "").trim());
    return m ? Number(m[1]) : 0;
  };
  var rateOf = function (a) {
    var e = a.effect;
    if (!e || !e.getComputedTiming) return 0;
    var d = e.getComputedTiming().duration;
    if (typeof d !== "number" || !(d > 0)) return DISPLAY;
    var own = a.__eveyEasing !== undefined ? a.__eveyEasing : (e.getTiming ? e.getTiming().easing : "linear");
    var n = stepsOf(own);
    if (!n) {
      var kf = e.getKeyframes ? e.getKeyframes() : [];
      for (var i = 0; i < kf.length - 1; i++) {
        var k = stepsOf(kf[i].easing);
        if (!k) return DISPLAY;
        n += k;
      }
      if (!n) return DISPLAY;
    }
    return Math.min(DISPLAY, n * 1000 / d);
  };
  var animations = function () {
    var all = document.getAnimations ? document.getAnimations() : [], out = [];
    for (var i = 0; i < all.length; i++) if (all[i].playState === "running") out.push(all[i]);
    return out;
  };
  var stepped = [];
  var stepDown = function () {
    var all = animations();
    for (var i = 0; i < all.length; i++) {
      var a = all[i];
      if (a.__eveyEasing !== undefined || rateOf(a) <= FPS) continue;
      var d = a.effect.getComputedTiming().duration;
      a.__eveyEasing = a.effect.getTiming().easing;
      try { a.effect.updateTiming({ easing: "steps(" + Math.max(1, Math.round(d / 1000 * FPS)) + ")" }); stepped.push(a); } catch (e) {}
    }
  };
  var stepUp = function () {
    for (var i = 0; i < stepped.length; i++) {
      var a = stepped[i];
      try { a.effect.updateTiming({ easing: a.__eveyEasing }); } catch (e) {}
      delete a.__eveyEasing;
    }
    stepped = [];
  };
  var style = null, paused = [];
  var freeze = function () {
    style = document.createElement("style");
    style.textContent = "*,*::before,*::after{animation-play-state:paused !important;}";
    (document.head || document.documentElement).appendChild(style);
    var all = animations();
    for (var i = 0; i < all.length; i++) { try { all[i].pause(); paused.push(all[i]); } catch (e) {} }
  };
  var thaw = function () {
    if (style && style.parentNode) style.parentNode.removeChild(style);
    style = null;
    for (var i = 0; i < paused.length; i++) { try { paused[i].play(); } catch (e) {} }
    paused = [];
  };

  var samples = [], lastTick = now(), lastAsked = 0, lastRan = 0, lastReport = 0, lastAction = "none";
  var report = function (action, fps, pct) {
    lastReport = now();
    lastAction = action;
    var m = { state: state, fps: Math.round(fps), scriptPct: Math.round(pct), action: action };
    post(m);
    if (state !== "ok" && window.console) console.warn("[evey] plugin over its budget (" + FPS + " frames/s, " + SCRIPT + "% time): " + m.fps + " frames/s, " + m.scriptPct + "% time, " + action);
  };
  var setState = function (next, action, fps, pct) {
    if (next === state) return;
    if (state === "throttled") stepUp();
    if (state === "frozen") thaw();
    state = next;
    if (next === "throttled") stepDown();
    if (next === "frozen") { freeze(); frozenUntil = now() + FREEZE_MS; }
    report(action, fps, pct);
  };

  setI(function () {
    var t = now(), span = t - lastTick;
    lastTick = t;
    var frames = asked - lastAsked;
    lastAsked = asked;
    var got = ran - lastRan;
    lastRan = ran;
    var ms = scriptMs;
    scriptMs = 0;
    if (held() || span <= 0) { samples = []; satSamples = []; slowWindows = 0; return; }
    if (state === "frozen") {
      if (t < frozenUntil) return;
      samples = [];
      setState("throttled", "steps", 0, 0);
      return;
    }
    if (state === "throttled") stepDown();
    // Frames asked for by requestAnimationFrame against frames delivered:
    // what the page was owed, at most its budget, and what it got.
    satSamples.push({ asked: frames * 1000 / span, got: got * 1000 / span });
    if (satSamples.length === WINDOW) {
      var wanted = 0, gotten = 0;
      for (var s = 0; s < satSamples.length; s++) { wanted += satSamples[s].asked; gotten += satSamples[s].got; }
      wanted /= WINDOW; gotten /= WINDOW;
      var owed = Math.min(wanted, FPS);
      slowWindows = owed >= Math.min(FPS, 10) && gotten < owed / 2 ? slowWindows + 1 : 0;
      satSamples = [];
      if (slowWindows >= 2) saturate(wanted, gotten);
    }
    var anim = 0, all = animations();
    for (var i = 0; i < all.length; i++) anim = Math.max(anim, rateOf(all[i]));
    samples.push({ fps: Math.max(frames * 1000 / span, anim), pct: ms * 100 / span });
    if (samples.length > WINDOW) samples.shift();
    if (samples.length < WINDOW) return;
    var fps = 0, pct = 0;
    for (var j = 0; j < samples.length; j++) { fps += samples[j].fps; pct += samples[j].pct; }
    fps /= samples.length; pct /= samples.length;
    if (pct > SCRIPT) { setState("frozen", "freeze", fps, pct); samples = []; saturate(fps, 0); return; }
    if (state === "ok" && fps > FPS * 1.2) { setState("throttled", anim > FPS ? "steps" : "raf", fps, pct); samples = []; return; }
    if (state === "throttled" && fps <= FPS) { setState("ok", "none", fps, pct); samples = []; return; }
    if (state !== "ok" && t - lastReport >= SUMMARY_MS) report(lastAction, fps, pct);
  }, 1000);
})();`;
}
