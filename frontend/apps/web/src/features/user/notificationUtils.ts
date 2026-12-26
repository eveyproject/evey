import { useTranslation } from "react-i18next";
import { notificationLabel, notificationMessage, type NotificationLabelInput } from "@evey/api";
import { uiLocale } from "@/utils/uiLocale";

// Kept as this module's entry point; the wording lives in @evey/api so the
// three apps share one implementation. Pass the whole notification: the
// subject and counts are what let the sentence be built in the viewer's
// language instead of copying the server's English through.
export function translateNotificationTitle(
  t: (k: string, opts?: Record<string, unknown>) => string,
  n: NotificationLabelInput | string | undefined,
): string {
  return notificationLabel(t, typeof n === "string" ? { title: n } : (n ?? {}));
}

// The second line. Media request notifications store a machine value there
// ("movie", "Status: approved - note"); it is worded here, in the viewer's
// language, like the title above it.
export function translateNotificationMessage(
  t: (k: string, opts?: Record<string, unknown>) => string,
  n: { type?: string; message?: string },
): string {
  return notificationMessage(t, n);
}

export function useRelativeTime() {
  const { t } = useTranslation();
  return (iso: string | undefined): string => {
    if (!iso) return "";
    const diff = Date.now() - new Date(iso).getTime();
    const mins = Math.floor(diff / 60000);
    if (mins < 1) return t("common.notifications.justNow");
    if (mins < 60) return t("common.notifications.minutesAgo", { count: mins });
    const hours = Math.floor(mins / 60);
    if (hours < 24) return t("common.notifications.hoursAgo", { count: hours });
    const days = Math.floor(hours / 24);
    if (days < 7) return t("common.notifications.daysAgo", { count: days });
    return new Date(iso).toLocaleDateString(uiLocale(), { month: "short", day: "numeric" });
  };
}

// notificationUrl is where a notification leads: a media request pages an
// admin, so the actionable place is the moderation queue (those never carry a
// mediaItemId - the title is not in the library yet, that is the whole point);
// anything about a title opens it.
export function notificationUrl(n: { type?: string; mediaItemId?: string }): string | undefined {
  if (n.type === "media_request") return "/admin/media-requests";
  // A plugin release that did not install on its own waits on the plugins page.
  if (n.type === "plugin_update_held" || n.type === "plugin_update_refused") return "/admin/plugins";
  // The answer to a request leads to the requester's own list, where the
  // operator's full note and the request's details are.
  if (n.type === "request_answered") return "/requests";
  if (n.mediaItemId) return `/media/${n.mediaItemId}`;
  return undefined;
}
