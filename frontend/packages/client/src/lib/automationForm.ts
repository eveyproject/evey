import type { V1Automation, V1AutomationTargetProbe, V1SaveAutomationRequest } from "@evey/api";

export type AutomationAction = "webhook" | "http";
export type InjectMode = "none" | "header" | "query";

export interface AutomationDraft {
  id?: string;
  name: string;
  enabled: boolean;
  trigger: string;
  filterMediaType: string;
  filterLibraryId: string;
  filterUserId: string;
  action: AutomationAction;
  method: string;
  url: string;
  headersText: string;
  bodyTemplate: string;
  injectMode: InjectMode;
  injectName: string;
  injectValueTemplate: string;
  secret: string;
}

export const HTTP_METHODS = ["POST", "PUT", "PATCH", "GET", "DELETE"];

export function emptyDraft(): AutomationDraft {
  return {
    name: "",
    enabled: true,
    trigger: "media.request.approved",
    filterMediaType: "",
    filterLibraryId: "",
    filterUserId: "",
    action: "http",
    method: "POST",
    url: "",
    headersText: "Content-Type: application/json",
    bodyTemplate: "",
    injectMode: "none",
    injectName: "",
    injectValueTemplate: "{key}",
    secret: "",
  };
}

export function draftFrom(a: V1Automation): AutomationDraft {
  return {
    id: a.id,
    name: a.name ?? "",
    enabled: a.enabled ?? true,
    trigger: a.trigger ?? "",
    filterMediaType: a.filterMediaType ?? "",
    filterLibraryId: a.filterLibraryId ?? "",
    filterUserId: a.filterUserId ?? "",
    action: a.action === "webhook" ? "webhook" : "http",
    method: a.method ?? "POST",
    url: a.url ?? "",
    headersText: headersToText(a.headers),
    bodyTemplate: a.bodyTemplate ?? "",
    injectMode: (a.injectMode as InjectMode) || "none",
    injectName: a.injectName ?? "",
    injectValueTemplate: a.injectValueTemplate || "{key}",
    secret: "",
  };
}

/** One "Name: value" line per header, sorted by name. */
export function headersToText(h?: Record<string, string>): string {
  if (!h) return "";
  return Object.keys(h)
    .sort()
    .map((k) => `${k}: ${h[k]}`)
    .join("\n");
}

/** Parses "Name: value" lines; returns null when a line has no name. */
export function textToHeaders(text: string): Record<string, string> | null {
  const out: Record<string, string> = {};
  for (const raw of text.split("\n")) {
    const line = raw.trim();
    if (!line) continue;
    const i = line.indexOf(":");
    if (i <= 0) return null;
    out[line.slice(0, i).trim()] = line.slice(i + 1).trim();
  }
  return out;
}

/** The host of a typed URL, or "" when it does not parse. */
export function urlOrigin(url: string): string {
  const m = /^([a-z][a-z0-9+.-]*:\/\/[^/?#]+)/i.exec(url.trim());
  return m ? m[1].toLowerCase() : "";
}

/**
 * The save request of a draft. The probe the administrator looked at is what
 * they confirm: its address and, over HTTPS on the local network, its key.
 */
export function buildSaveRequest(d: AutomationDraft, probe?: V1AutomationTargetProbe): V1SaveAutomationRequest | null {
  const headers = textToHeaders(d.headersText);
  if (headers === null) return null;
  const http = d.action === "http";
  return {
    id: d.id || undefined,
    name: d.name.trim(),
    enabled: d.enabled,
    trigger: d.trigger,
    filterMediaType: d.filterMediaType || undefined,
    filterLibraryId: d.filterLibraryId || undefined,
    filterUserId: d.filterUserId || undefined,
    action: d.action,
    method: http ? d.method : "POST",
    url: d.url.trim(),
    headers,
    bodyTemplate: http ? d.bodyTemplate : undefined,
    injectMode: http ? d.injectMode : "none",
    injectName: http && d.injectMode !== "none" ? d.injectName.trim() : undefined,
    injectValueTemplate: http && d.injectMode !== "none" ? d.injectValueTemplate : undefined,
    secret: d.secret || undefined,
    confirmedIp: probe?.resolvedIp || undefined,
    confirmedCertSha256: probe?.certSha256 || undefined,
  };
}

/** Inserts "{{name}}" at the caret of a text value. */
export function insertVariable(value: string, caret: number, name: string): { value: string; caret: number } {
  const token = `{{${name}}}`;
  const at = Math.max(0, Math.min(caret, value.length));
  return { value: value.slice(0, at) + token + value.slice(at), caret: at + token.length };
}

/** A body to start from: the fields a request tool expects, or the event as it is. */
export function exampleBody(trigger: string): string {
  if (trigger.startsWith("media.request.")) {
    return '{\n  "title": {{title}},\n  "tmdbId": {{tmdb_id}},\n  "year": {{year}},\n  "requestedBy": {{requested_by}}\n}';
  }
  return '{\n  "event": {{event}},\n  "at": {{occurred_at}},\n  "data": {{payload}}\n}';
}
