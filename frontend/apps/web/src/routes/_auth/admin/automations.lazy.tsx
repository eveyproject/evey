import { useState } from "react";
import { createLazyFileRoute } from "@tanstack/react-router";
import { useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import {
  useAutomationServiceListAutomations,
  useAutomationServiceDeleteAutomation,
  useAutomationServiceSetAutomationEnabled,
  useAutomationServiceTestAutomation,
  useAutomationServiceListAutomationDeliveries,
  useAutomationServiceResendAutomationDelivery,
  getAutomationServiceListAutomationsQueryKey,
  getAutomationServiceListAutomationDeliveriesQueryKey,
  apiErrorMessage,
  type V1Automation,
} from "@evey/api";
import { toast } from "@evey/store";
import { Spinner } from "@/components/ui/Spinner";
import { Button } from "@/components/ui/Button";
import { Badge } from "@/components/ui/Badge";
import { Card } from "@/components/ui/Card";
import { Modal } from "@/components/ui/Modal";
import { Switch } from "@/components/ui/Switch";
import { SecretReentryBadge } from "@/features/admin/SecretsReentry";
import { AutomationForm } from "@/features/admin/automations/AutomationForm";
import { useDemoLockFor } from "@/hooks/useDemoMode";
import { uiLocale } from "@/utils/uiLocale";

export const Route = createLazyFileRoute("/_auth/admin/automations")({
  component: AutomationsPage,
});

function statusVariant(code?: number, error?: string, outcome?: string): "success" | "error" | "warning" | "default" {
  if (outcome === "uncertain") return "warning";
  if (!code && !error) return "default";
  return code && code >= 200 && code < 300 && !error ? "success" : "error";
}

function Deliveries({ id }: { id: string }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const { data, isLoading } = useAutomationServiceListAutomationDeliveries(id, { limit: 20 });
  const { lock: resendLock } = useDemoLockFor("/evey.v1.AutomationService/ResendAutomationDelivery");
  const resend = useAutomationServiceResendAutomationDelivery({
    mutation: {
      onSuccess: () => {
        toast.success(t("admin.automations.resendQueued"));
        void qc.invalidateQueries({ queryKey: getAutomationServiceListAutomationDeliveriesQueryKey(id) });
      },
      onError: (e: Error) => toast.error(apiErrorMessage(e, t, t("admin.automations.resendFailed"))),
    },
  });
  if (isLoading) return <Spinner />;
  const rows = data?.deliveries ?? [];
  if (rows.length === 0) return <p className="text-xs text-[var(--text-muted)]">{t("admin.automations.noDeliveries")}</p>;
  return (
    <ul className="flex flex-col gap-1 text-xs" data-testid="automation-deliveries">
      {rows.map((d) => (
        <li key={d.id} className="flex gap-2 items-center flex-wrap">
          <Badge variant={statusVariant(d.statusCode, d.error, d.outcome)}>{d.statusCode ? `HTTP ${d.statusCode}` : t("admin.automations.noAnswer")}</Badge>
          {d.outcome === "uncertain" && <Badge variant="warning">{t("admin.automations.outcomeUncertain")}</Badge>}
          <span className="font-mono text-[var(--text-muted)]">{d.event}</span>
          {(d.attempts ?? 0) > 1 && <span className="text-[var(--text-muted)]">{t("admin.automations.attempts", { count: d.attempts })}</span>}
          {d.test && <span className="text-[var(--text-muted)]">{t("admin.automations.testSend")}</span>}
          {d.requestId && <span className="font-mono text-[var(--text-muted)]">{d.requestId}</span>}
          {d.error && <span className="text-[var(--color-danger)]">{d.error}</span>}
          <span className="text-[var(--text-muted)] ml-auto">{d.sentAt ? new Date(d.sentAt).toLocaleString(uiLocale()) : ""}</span>
          {d.resendable && d.id && (
            <Button
              variant="secondary"
              size="sm"
              loading={resend.isPending && resend.variables?.deliveryId === d.id}
              onClick={() => d.id && resend.mutate({ automationId: id, deliveryId: d.id, data: {} })}
              title={d.outcome === "uncertain" ? t("admin.automations.resendUncertainHint") : undefined}
              {...resendLock}
            >
              {t("admin.automations.resend")}
            </Button>
          )}
        </li>
      ))}
    </ul>
  );
}

function AutomationRow({ a, onEdit }: { a: V1Automation; onEdit: (a: V1Automation) => void }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const [history, setHistory] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const { locked: enableLocked } = useDemoLockFor("/evey.v1.AutomationService/SetAutomationEnabled");
  const { lock: testLock } = useDemoLockFor("/evey.v1.AutomationService/TestAutomation");
  const { lock: deleteLock } = useDemoLockFor("/evey.v1.AutomationService/DeleteAutomation");
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: getAutomationServiceListAutomationsQueryKey() });
    if (a.id) void qc.invalidateQueries({ queryKey: getAutomationServiceListAutomationDeliveriesQueryKey(a.id) });
  };
  const enable = useAutomationServiceSetAutomationEnabled({ mutation: { onSuccess: refresh } });
  const del = useAutomationServiceDeleteAutomation({
    mutation: { onSuccess: refresh, onError: (e: Error) => toast.error(apiErrorMessage(e, t, t("admin.automations.deleteFailed"))) },
  });
  const test = useAutomationServiceTestAutomation({
    mutation: {
      onSuccess: (res) => {
        refresh();
        const code = res.statusCode ?? 0;
        if (code >= 200 && code < 300 && !res.error) toast.success(t("admin.automations.testOk", { code }));
        else toast.error(t("admin.automations.testFailed", { reason: res.error || `HTTP ${code}` }));
      },
      onError: (e: Error) => toast.error(apiErrorMessage(e, t, t("admin.automations.testFailed", { reason: "" }))),
    },
  });

  return (
    <Card className="flex flex-col gap-2" data-testid="automation-row">
      <div className="flex items-start gap-3 flex-wrap">
        <Switch
          checked={!!a.enabled}
          disabled={enableLocked || enable.isPending}
          onChange={() => a.id && enable.mutate({ id: a.id, data: { enabled: !a.enabled } })}
          label={a.enabled ? t("common.disable") : t("common.enable")}
        />
        <div className="flex-1 min-w-0 phone:basis-64">
          <div className="font-medium text-[var(--text)] flex items-center gap-2 flex-wrap">
            {a.name}
            <Badge variant={a.network === "lan" ? "warning" : "default"}>
              {a.network === "lan" ? t("admin.automations.networkLan") : t("admin.automations.networkPublic")}
            </Badge>
            <Badge>{t(`admin.automations.action_${a.action === "webhook" ? "webhook" : "http"}`)}</Badge>
            {a.secretNeedsReentry && <SecretReentryBadge />}
          </div>
          <div className="text-xs text-[var(--text-muted)] font-mono truncate phone:whitespace-normal phone:break-all">
            {a.trigger} → {a.method} {a.url}
          </div>
          {a.plainHttpLan && <p className="text-xs text-[var(--color-warning)]">{t("admin.automations.plainHttpWarning")}</p>}
          {(a.lastStatusCode || a.lastError) && (
            <div className="text-xs mt-1 flex gap-2 items-center phone:flex-wrap">
              <span className="text-[var(--text-muted)]">{t("admin.automations.lastSend")}</span>
              <Badge variant={statusVariant(a.lastStatusCode, a.lastError, a.lastOutcome)}>{a.lastStatusCode ? `HTTP ${a.lastStatusCode}` : t("admin.automations.noAnswer")}</Badge>
              {a.lastError && <span className="text-[var(--color-danger)]">{a.lastError}</span>}
            </div>
          )}
        </div>
        <div className="flex gap-2 flex-wrap">
          <Button variant="secondary" loading={test.isPending} onClick={() => a.id && test.mutate({ id: a.id, data: {} })} {...testLock}>
            {t("common.test")}
          </Button>
          <Button variant="secondary" onClick={() => setHistory((h) => !h)} aria-expanded={history}>
            {t("admin.automations.history")}
          </Button>
          <Button variant="secondary" onClick={() => onEdit(a)}>
            {t("common.edit")}
          </Button>
          <Button variant="danger" loading={del.isPending} onClick={() => setConfirmDelete(true)} {...deleteLock}>
            {t("common.delete")}
          </Button>
        </div>
      </div>
      {history && a.id && <Deliveries id={a.id} />}
      <Modal open={confirmDelete} onClose={() => setConfirmDelete(false)} title={t("admin.automations.deleteTitle")}>
        <p className="text-sm mb-4 text-[var(--text-muted)]">{t("admin.automations.deleteConfirm", { name: a.name })}</p>
        <div className="flex justify-end gap-2">
          <Button variant="ghost" onClick={() => setConfirmDelete(false)}>
            {t("common.cancel")}
          </Button>
          <Button
            variant="danger"
            onClick={() => {
              if (a.id) del.mutate({ id: a.id });
              setConfirmDelete(false);
            }}
          >
            {t("common.delete")}
          </Button>
        </div>
      </Modal>
    </Card>
  );
}

function AutomationsPage() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const { lock } = useDemoLockFor("/evey.v1.AutomationService/SaveAutomation");
  const [editing, setEditing] = useState<V1Automation | "new" | null>(null);
  const { data, isLoading } = useAutomationServiceListAutomations();
  const list = data?.automations ?? [];

  function onSaved() {
    void qc.invalidateQueries({ queryKey: getAutomationServiceListAutomationsQueryKey() });
    setEditing(null);
  }

  return (
    <div className="flex flex-col gap-6">
      <div className="flex items-center justify-between gap-4 flex-wrap">
        <div>
          <h2 className="text-xl font-semibold text-[var(--text)]">{t("admin.automations.title")}</h2>
          <p className="text-sm text-[var(--text-muted)]">{t("admin.automations.subtitle")}</p>
        </div>
        <Button onClick={() => setEditing("new")} data-testid="add-automation-btn" {...lock}>
          {t("admin.automations.create")}
        </Button>
      </div>
      {isLoading ? (
        <div className="flex justify-center py-16">
          <Spinner size="lg" />
        </div>
      ) : list.length === 0 ? (
        <p className="text-sm text-[var(--text-muted)] text-center py-8">{t("admin.automations.empty")}</p>
      ) : (
        <div className="flex flex-col gap-2">
          {list.map((a) => (
            <AutomationRow key={a.id} a={a} onEdit={setEditing} />
          ))}
        </div>
      )}
      <Modal
        open={editing !== null}
        onClose={() => setEditing(null)}
        size="4xl"
        title={editing === "new" ? t("admin.automations.create") : t("admin.automations.edit")}
      >
        {editing !== null && <AutomationForm existing={editing === "new" ? undefined : editing} onSaved={onSaved} />}
      </Modal>
    </div>
  );
}
