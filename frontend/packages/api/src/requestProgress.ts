/**
 * What the plugin that took a media request reports of it, as one line of
 * text: the status word, the percent while downloading, and the plugin's
 * message. Every client renders it as text, never as markup: the message
 * is the plugin's.
 */
const reportable = new Set(["queued", "searching", "downloading", "imported", "failed"]);

export function requestProgressLine(
  r: { progressStatus?: string; progress?: number; progressMessage?: string },
  t: (key: string, opts?: Record<string, unknown>) => string,
): string {
  const status = r.progressStatus ?? "";
  if (!reportable.has(status)) return "";
  const parts = [t(`requests.progress.${status}`)];
  const percent = Math.min(100, Math.max(0, Math.round(r.progress ?? 0)));
  if (status === "downloading" && percent > 0) parts.push(t("requests.progress.percent", { percent }));
  if (r.progressMessage) parts.push(r.progressMessage);
  return parts.join(" · ");
}
