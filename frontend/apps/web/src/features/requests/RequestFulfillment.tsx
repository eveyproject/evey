import { useTranslation } from "react-i18next";
import { useQueryClient } from "@tanstack/react-query";
import {
  useAdminMediaRequestServiceConfirmFulfillment,
  useAdminMediaRequestServiceResendFulfillment,
  getAdminMediaRequestServiceListRequestsQueryKey,
  type V1MediaRequestProto,
} from "@evey/api";
import { toast } from "@evey/store";
import { Badge } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import { useDemoLock } from "@/hooks/useDemoMode";

/** The statuses a plugin may report; anything else is not shown. */
const progressStatuses = ["queued", "searching", "downloading", "imported", "failed"] as const;
type ProgressStatus = (typeof progressStatuses)[number];

const progressVariant: Record<ProgressStatus, "default" | "info" | "success" | "error"> = {
  queued: "default",
  searching: "info",
  downloading: "info",
  imported: "success",
  failed: "error",
};

function isProgressStatus(s?: string): s is ProgressStatus {
  return !!s && (progressStatuses as readonly string[]).includes(s);
}

/**
 * What the plugin that took the request reports of it in its tool. The
 * message is the plugin's text: rendered as text, never as markup.
 */
export function RequestProgress({ request }: { request: V1MediaRequestProto }) {
  const { t } = useTranslation();
  const status = request.progressStatus;
  if (!isProgressStatus(status)) return null;
  const percent = Math.min(100, Math.max(0, Math.round(request.progress ?? 0)));
  return (
    <div className="flex flex-col gap-1" data-testid="request-progress">
      <div className="flex items-center gap-2 flex-wrap">
        <Badge variant={progressVariant[status]}>{t(`requests.progress.${status}`)}</Badge>
        {status === "downloading" && percent > 0 && (
          <span className="text-xs text-[var(--text-muted)]">{t("requests.progress.percent", { percent })}</span>
        )}
      </div>
      {status === "downloading" && percent > 0 && (
        <div
          className="h-1.5 w-full max-w-xs rounded-full bg-[var(--surface-raised)] overflow-hidden"
          role="progressbar"
          aria-valuemin={0}
          aria-valuemax={100}
          aria-valuenow={percent}
          aria-label={t("requests.progress.downloading")}
        >
          <div className="h-full bg-[var(--accent)]" style={{ width: `${percent}%` }} />
        </div>
      )}
      {request.progressMessage && (
        <p className="text-xs text-[var(--text-muted)] break-words" data-testid="request-progress-message">
          {request.progressMessage}
        </p>
      )}
    </div>
  );
}

const handOverVariant: Record<string, "default" | "info" | "success" | "warning" | "error"> = {
  pending: "default",
  sending: "info",
  accepted: "success",
  refused: "error",
  uncertain: "warning",
  failed: "error",
  cancelled: "default",
  done: "success",
};

const resendable = new Set(["uncertain", "refused", "failed", "cancelled"]);

/**
 * The hand-over of an approved request to the plugin that takes them, for
 * the administrator: its state, the plugin's answer, and the decisions only
 * the administrator makes (send again, or record that it reached the tool).
 */
export function RequestHandOver({ request, designated }: { request: V1MediaRequestProto; designated: boolean }) {
  const { t } = useTranslation();
  const { lock } = useDemoLock();
  const queryClient = useQueryClient();
  const refresh = () => void queryClient.invalidateQueries({ queryKey: getAdminMediaRequestServiceListRequestsQueryKey() });
  const resend = useAdminMediaRequestServiceResendFulfillment({
    mutation: {
      onSuccess: () => {
        toast.success(t("admin.mediaRequests.handOver.resent"));
        refresh();
      },
      onError: () => toast.error(t("admin.mediaRequests.handOver.resendFailed")),
    },
  });
  const confirm = useAdminMediaRequestServiceConfirmFulfillment({
    mutation: {
      onSuccess: refresh,
      onError: () => toast.error(t("admin.mediaRequests.handOver.confirmFailed")),
    },
  });

  const state = request.fulfillmentState ?? "";
  const approved = request.status === "approved";
  // A request approved before any plugin was designated can be handed over
  // by hand; without a designated plugin there is nobody to send it to.
  const canResend = designated && approved && (state === "" || resendable.has(state));
  if (!state && !canResend) return null;

  return (
    <div className="flex flex-col gap-1.5" data-testid="request-hand-over">
      {state ? (
        <p className="text-xs flex gap-2 items-center flex-wrap">
          <span className="text-[var(--text-muted)]">
            {t("admin.mediaRequests.handOver.plugin", { name: request.fulfillmentPluginName })}
          </span>
          <Badge variant={handOverVariant[state] ?? "default"}>{t(`admin.mediaRequests.handOver.state.${state}`, state)}</Badge>
          {request.fulfillmentExternalRef && (
            <span className="text-[var(--text-muted)]">
              {t("admin.mediaRequests.handOver.ref", { ref: request.fulfillmentExternalRef })}
            </span>
          )}
        </p>
      ) : null}
      {request.fulfillmentMessage && (
        <p className="text-xs text-[var(--text-muted)] break-words">
          {t("admin.mediaRequests.handOver.answer", { message: request.fulfillmentMessage })}
        </p>
      )}
      {request.fulfillmentError && state !== "accepted" && state !== "done" && (
        <p className="text-xs text-[var(--color-danger)] break-words">{request.fulfillmentError}</p>
      )}
      {state === "uncertain" && (
        <p className="text-xs text-[var(--text-muted)]">{t("admin.mediaRequests.handOver.uncertainHelp")}</p>
      )}
      <RequestProgress request={request} />
      {canResend && request.id && (
        <div className="flex gap-2 flex-wrap">
          <Button
            size="sm"
            variant="secondary"
            loading={resend.isPending}
            onClick={() => resend.mutate({ id: request.id ?? "", data: {} })}
            {...lock}
          >
            {state ? t("admin.mediaRequests.handOver.resend") : t("admin.mediaRequests.handOver.send")}
          </Button>
          {state === "uncertain" && (
            <Button
              size="sm"
              variant="ghost"
              loading={confirm.isPending}
              onClick={() => confirm.mutate({ id: request.id ?? "", data: {} })}
              {...lock}
            >
              {t("admin.mediaRequests.handOver.confirm")}
            </Button>
          )}
        </div>
      )}
    </div>
  );
}
