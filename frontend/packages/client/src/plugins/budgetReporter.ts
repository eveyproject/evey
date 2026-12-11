// The host side of a plugin's frame budget (see frameBudget.ts): what it
// does with the reports the page sends.

import { eveyFetch } from "@evey/api";
import { clientLogger } from "../log";
import { BUDGET_WINDOW_SEC, type BudgetReport, type BudgetState, type FrameBudget } from "./frameBudget";

const log = clientLogger("plugin");

export interface BudgetReporterOptions {
  pluginId: string;
  version?: string;
  slot: string;
  surface: string;
  budget: FrameBudget;
  /** Sends the report to the server; the default posts it to the plugin's client-report route. */
  send?: (pluginId: string, body: Record<string, unknown>) => Promise<unknown>;
}

/** A report reaches the server at most this often, a change of state excepted. */
const SERVER_SUMMARY_MS = 5 * 60_000;

const defaultSend = (pluginId: string, body: Record<string, unknown>) =>
  eveyFetch({ url: `/api/v1/plugins/${encodeURIComponent(pluginId)}/client-report`, method: "POST", data: body });

/**
 * The host side: one per mounted plugin. Logs each change of state and sends
 * it to the server, and while a plugin stays over its budget, a summary now
 * and then. A server that predates the route answers 404: nothing more.
 */
export function createBudgetReporter(opts: BudgetReporterOptions): (report: BudgetReport) => void {
  const send = opts.send ?? defaultSend;
  let lastState: BudgetState = "ok";
  let lastSent = -Infinity;
  return (report) => {
    const changed = report.state !== lastState;
    lastState = report.state;
    const line = `${opts.pluginId}${opts.version ? `@${opts.version}` : ""} ${opts.slot} ${opts.surface}: ${report.state}, ${report.fps} frames/s for ${opts.budget.fps}, ${report.scriptPct}% time for ${opts.budget.scriptPct}%, ${report.action}`;
    if (report.state === "ok") log.info(`budget: ${line}`);
    else log.warn(`budget: ${line}`);
    const at = Date.now();
    if (!changed && at - lastSent < SERVER_SUMMARY_MS) return;
    lastSent = at;
    send(opts.pluginId, {
      kind: "budget",
      surface: opts.surface,
      slot: opts.slot,
      version: opts.version ?? "",
      state: report.state,
      fps: report.fps,
      budgetFps: opts.budget.fps,
      scriptPct: report.scriptPct,
      budgetScriptPct: opts.budget.scriptPct,
      action: report.action,
      windowSec: BUDGET_WINDOW_SEC,
    }).catch(() => {});
  };
}

export interface RendererGoneReport {
  pluginId: string;
  version?: string;
  slot: string;
  surface: string;
  /** True when the page's renderer crashed, false when the system killed it (memory). */
  didCrash: boolean;
  send?: (pluginId: string, body: Record<string, unknown>) => Promise<unknown>;
}

/**
 * A plugin page's browser engine died under it: crashed, or killed by the
 * system for its memory. On a television that is the trace of a memory-hungry
 * widget next to the video, and the only one: nothing else on the server sees
 * it. Logged here and sent to the plugin's log.
 */
export function reportRendererGone(r: RendererGoneReport): void {
  log.warn(`renderer gone: ${r.pluginId}${r.version ? `@${r.version}` : ""} ${r.slot} ${r.surface}: ${r.didCrash ? "crashed" : "killed by the system"}`);
  (r.send ?? defaultSend)(r.pluginId, {
    kind: "renderer_gone",
    surface: r.surface,
    slot: r.slot,
    version: r.version ?? "",
    didCrash: r.didCrash,
  }).catch(() => {});
}
