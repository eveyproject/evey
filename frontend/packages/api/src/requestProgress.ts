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

const resendableStates = new Set(["uncertain", "refused", "failed", "cancelled"]);

/**
 * What the administrator may do on the hand-over of a request to the plugin
 * that takes the approved requests: send it (again) and, when the call may
 * have reached the tool, record that it did. A request the plugin reported
 * failed in its tool can be sent again, as after a refusal. The server is
 * the authority; this only decides which buttons show.
 */
export function handOverActions(
  r: { status?: string; fulfillmentState?: string; progressStatus?: string },
  designated: boolean,
): { resend: boolean; confirm: boolean } {
  const state = r.fulfillmentState ?? "";
  const failedInTool = state === "accepted" && r.progressStatus === "failed";
  const resend = designated && r.status === "approved" && (state === "" || resendableStates.has(state) || failedInTool);
  return { resend, confirm: resend && state === "uncertain" };
}
