import { View, Text, Pressable } from "react-native";
import { useTranslation } from "react-i18next";
import { useQueryClient } from "@tanstack/react-query";
import {
  useAdminMediaRequestServiceConfirmFulfillment,
  useAdminMediaRequestServiceResendFulfillment,
  getAdminMediaRequestServiceListRequestsQueryKey,
  handOverActions,
  requestProgressLine,
} from "@evey/api";
import type { V1MediaRequestProto } from "@evey/api";
import { toast } from "@evey/store";
import { useTheme } from "../../providers/ThemeProvider";
import { DEMO_LOCKED_OPACITY, useDemoLock } from "../../hooks/useDemoLock";

/**
 * The hand-over of an approved request to the plugin that takes them, as
 * the web's admin queue shows it: the plugin's answer, what it reports, and
 * the administrator's decisions (send again, mark as received). Every text
 * from the plugin is rendered as text.
 */
export function RequestHandOver({ request, designated }: { request: V1MediaRequestProto; designated: boolean }) {
  const { t } = useTranslation();
  const theme = useTheme();
  const { demo, lock } = useDemoLock();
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
    mutation: { onSuccess: refresh, onError: () => toast.error(t("admin.mediaRequests.handOver.confirmFailed")) },
  });

  const state = request.fulfillmentState ?? "";
  const actions = handOverActions(request, designated);
  if (!state && !actions.resend) return null;
  const progress = requestProgressLine(request, t);
  const muted = { color: theme.colors.textMuted, fontSize: 12, marginTop: 4 };
  const busy = resend.isPending || confirm.isPending;

  return (
    <View testID="request-hand-over" style={{ marginTop: 6 }}>
      {state ? (
        <Text style={muted}>
          {t("admin.mediaRequests.handOver.plugin", { name: request.fulfillmentPluginName })}
          {" · "}
          {t(`admin.mediaRequests.handOver.state.${state}`, state)}
          {request.fulfillmentExternalRef ? ` · ${t("admin.mediaRequests.handOver.ref", { ref: request.fulfillmentExternalRef })}` : ""}
        </Text>
      ) : null}
      {request.fulfillmentMessage ? (
        <Text style={muted}>{t("admin.mediaRequests.handOver.answer", { message: request.fulfillmentMessage })}</Text>
      ) : null}
      {request.fulfillmentError && state !== "accepted" && state !== "done" ? (
        <Text style={{ color: theme.colors.error, fontSize: 12, marginTop: 4 }}>{request.fulfillmentError}</Text>
      ) : null}
      {state === "uncertain" ? <Text style={muted}>{t("admin.mediaRequests.handOver.uncertainHelp")}</Text> : null}
      {progress ? <Text style={muted} testID="request-hand-over-progress">{progress}</Text> : null}
      {actions.resend && request.id ? (
        <View style={{ flexDirection: "row", gap: 8, marginTop: 8 }}>
          <Pressable
            onPress={() => resend.mutate({ id: request.id ?? "", data: {} })}
            style={{ paddingHorizontal: 12, paddingVertical: 8, borderRadius: theme.radii.sm, backgroundColor: theme.colors.surfaceRaised, opacity: demo || busy ? DEMO_LOCKED_OPACITY : 1 }}
            accessibilityRole="button"
            disabled={busy}
            {...lock}
          >
            <Text style={{ color: theme.colors.text, fontSize: 13, fontWeight: "600" }}>
              {state ? t("admin.mediaRequests.handOver.resend") : t("admin.mediaRequests.handOver.send")}
            </Text>
          </Pressable>
          {actions.confirm ? (
            <Pressable
              onPress={() => confirm.mutate({ id: request.id ?? "", data: {} })}
              style={{ paddingHorizontal: 12, paddingVertical: 8, borderRadius: theme.radii.sm, opacity: demo || busy ? DEMO_LOCKED_OPACITY : 1 }}
              accessibilityRole="button"
              disabled={busy}
              {...lock}
            >
              <Text style={{ color: theme.colors.textMuted, fontSize: 13, fontWeight: "600" }}>{t("admin.mediaRequests.handOver.confirm")}</Text>
            </Pressable>
          ) : null}
        </View>
      ) : null}
    </View>
  );
}
