import type { TFunction } from "i18next";

export function timeAgo(t: TFunction, iso?: string): string {
  const then = iso ? new Date(iso).getTime() : NaN;
  if (!Number.isFinite(then)) return "-";
  const mins = Math.floor((Date.now() - then) / 60_000);
  if (mins < 1) return t("common.notifications.justNow");
  if (mins < 60) return t("common.notifications.minutesAgo", { count: mins });
  const hours = Math.floor(mins / 60);
  if (hours < 24) return t("common.notifications.hoursAgo", { count: hours });
  return t("common.notifications.daysAgo", { count: Math.floor(hours / 24) });
}
