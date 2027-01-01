import { useMemo, useState } from "react";
import { createLazyFileRoute } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { useQueryClient } from "@tanstack/react-query";
import { Inbox } from "lucide-react";
import {
  useAdminMediaRequestServiceListRequests,
  useAdminMediaRequestServiceAnswerRequest,
  useAdminMediaRequestServiceGetAccessSettings,
  useAdminMediaRequestServiceSetAccessDefault,
  useAdminMediaRequestServiceSetUserAccess,
  useAdminMediaRequestServiceGetFulfillerSettings,
  useAdminMediaRequestServiceSetFulfiller,
  getAdminMediaRequestServiceListRequestsQueryKey,
  getAdminMediaRequestServiceGetAccessSettingsQueryKey,
  getAdminMediaRequestServiceGetFulfillerSettingsQueryKey,
  useUserServiceListUsers,
  V1AccessMode,
  type V1MediaRequestProto,
} from "@evey/api";
import { toast } from "@evey/store";
import { Card } from "@/components/ui/Card";
import { Button } from "@/components/ui/Button";
import { Badge } from "@/components/ui/Badge";
import { Textarea } from "@/components/ui/Textarea";
import { Select } from "@/components/ui/Select";
import { Switch } from "@/components/ui/Switch";
import { Spinner } from "@/components/ui/Spinner";
import { EmptyState } from "@/components/ui/EmptyState";
import { FetchErrorState } from "@/components/ui/FetchErrorState";
import { RequestPoster } from "@/features/requests/RequestPoster";
import { ExternalTitleLink, RequestFacts, RequestOverview } from "@/features/requests/RequestDetails";
import { RequestHandOver } from "@/features/requests/RequestFulfillment";
import { useDemoLock } from "@/hooks/useDemoMode";

export const Route = createLazyFileRoute("/_auth/admin/media-requests")({
  component: AdminMediaRequestsPage,
});

type AdminTab = "queue" | "access" | "plugin";
type StatusFilter = "all" | "pending" | "approved" | "rejected" | "later" | "available";

const statusVariant: Record<string, "default" | "success" | "warning" | "error"> = {
  pending: "default",
  approved: "success",
  rejected: "error",
  later: "warning",
  available: "success",
};

function capitalize(s?: string) {
  if (!s) return "Pending";
  return s.charAt(0).toUpperCase() + s.slice(1);
}

/** Which automation the request was last sent to, and what came back. */
function AutomationOutcome({ request }: { request: V1MediaRequestProto }) {
  const { t } = useTranslation();
  if (!request.automationName && !request.automationSentAt) return null;
  const code = request.automationStatusCode ?? 0;
  const ok = code >= 200 && code < 300 && !request.automationError;
  return (
    <p className="text-xs flex gap-2 items-center flex-wrap" data-testid="request-automation">
      <span className="text-[var(--text-muted)]">{t("admin.mediaRequests.sentTo", { name: request.automationName })}</span>
      <Badge variant={ok ? "success" : "error"}>{code ? `HTTP ${code}` : t("admin.automations.noAnswer")}</Badge>
      {request.automationError && <span className="text-[var(--color-danger)]">{request.automationError}</span>}
    </p>
  );
}

function RequestRow({ request, designated }: { request: V1MediaRequestProto; designated: boolean }) {
  const { t } = useTranslation();
  const { lock } = useDemoLock();
  const queryClient = useQueryClient();
  const [note, setNote] = useState("");

  const answer = useAdminMediaRequestServiceAnswerRequest({
    mutation: {
      onSuccess: () => {
        void queryClient.invalidateQueries({ queryKey: getAdminMediaRequestServiceListRequestsQueryKey() });
      },
      onError: (_err, vars) => {
        const key = vars.data.status === "approved" ? "approveFailed" : vars.data.status === "rejected" ? "rejectFailed" : "laterFailed";
        toast.error(t(`admin.mediaRequests.${key}`));
      },
    },
  });

  function handleAnswer(status: "approved" | "rejected" | "later") {
    if (!request.id) return;
    answer.mutate({ id: request.id, data: { status, note: note.trim() || undefined } });
  }

  const isPending = request.status === "pending";

  return (
    <Card className="grid grid-cols-[auto_minmax(0,1fr)] grid-rows-[auto_1fr] gap-x-4 items-start">
      {/* The operator judges from this card: a poster large enough to read,
          a link to the provider's page in their language, the date, the
          rating and the synopsis the requester saw. */}
      <div className="w-28 aspect-[2/3] rounded-[var(--radius-sm)] overflow-hidden row-span-2 max-sm:row-span-1">
        <ExternalTitleLink title={request} className="block w-full h-full [&>svg]:hidden">
          <RequestPoster posterUrl={request.posterUrl} title={request.title} mediaType={request.mediaType} />
        </ExternalTitleLink>
      </div>
      <div className="min-w-0 flex flex-col gap-2">
        <div className="flex items-center gap-2 flex-wrap">
          <ExternalTitleLink title={request} className="font-medium text-[var(--text)]">
            {request.title}
            {request.year != null && request.year > 0 && (
              <span className="text-xs text-[var(--text-muted)] ml-1">({request.year})</span>
            )}
          </ExternalTitleLink>
          <Badge variant={statusVariant[request.status ?? "pending"] ?? "default"}>
            {t(`requests.status${capitalize(request.status)}`)}
          </Badge>
        </div>
        <RequestFacts releaseDate={request.releaseDate} rating={request.rating} />
        <RequestOverview overview={request.overview} lines={4} />
        {request.requesterName && (
          <p className="text-base font-bold text-[var(--accent)]">
            {t("admin.mediaRequests.requestedBy", { name: request.requesterName })}
          </p>
        )}
        <AutomationOutcome request={request} />
        <RequestHandOver request={request} designated={designated} />
        {!isPending && request.adminNote && (
          <p className="text-xs text-[var(--text-muted)]">{t("admin.mediaRequests.answeredNote", { note: request.adminNote })}</p>
        )}
      </div>
      {isPending && (
        <div className="col-start-2 max-sm:col-span-2 max-sm:col-start-1 mt-2 flex flex-col gap-2 pt-1">
          <Textarea
            value={note}
            onChange={(e) => setNote(e.target.value)}
            placeholder={t("admin.mediaRequests.notePlaceholder")}
            rows={2}
          />
          <div className="flex flex-wrap gap-2">
            <Button variant="primary" className="max-sm:flex-1 whitespace-nowrap" loading={answer.isPending} onClick={() => handleAnswer("approved")} {...lock}>
              {t("admin.mediaRequests.approve")}
            </Button>
            <Button variant="danger" className="max-sm:flex-1 whitespace-nowrap" loading={answer.isPending} onClick={() => handleAnswer("rejected")} {...lock}>
              {t("admin.mediaRequests.reject")}
            </Button>
            <Button variant="secondary" className="max-sm:flex-1 whitespace-nowrap" loading={answer.isPending} onClick={() => handleAnswer("later")} {...lock}>
              {t("admin.mediaRequests.later")}
            </Button>
          </div>
        </div>
      )}
    </Card>
  );
}

function QueueTab() {
  const { t } = useTranslation();
  const [filter, setFilter] = useState<StatusFilter>("pending");

  const { data, isLoading, isError, error, refetch } = useAdminMediaRequestServiceListRequests(
    filter === "all" ? {} : { statuses: [filter] },
  );
  const items = data?.items ?? [];
  const { data: fulfiller } = useAdminMediaRequestServiceGetFulfillerSettings();
  const designated = !!fulfiller?.pluginId && !fulfiller?.demo;

  const filters: StatusFilter[] = ["all", "pending", "approved", "available", "rejected", "later"];

  return (
    <div className="flex flex-col gap-4">
      <div className="flex gap-2 flex-wrap">
        {filters.map((f) => (
          <button
            key={f}
            type="button"
            onClick={() => setFilter(f)}
            className="px-3 py-1.5 rounded-[var(--radius-md)] text-sm font-medium transition-colors-fast"
            style={{
              backgroundColor: filter === f ? "var(--accent)" : "var(--surface-raised)",
              color: filter === f ? "var(--filter-active-text)" : "var(--text-muted)",
            }}
            aria-pressed={filter === f}
          >
            {t(`admin.mediaRequests.filter${capitalize(f)}`)}
          </button>
        ))}
      </div>

      {isLoading ? (
        <div className="flex justify-center py-10">
          <Spinner />
        </div>
      ) : isError ? (
        <FetchErrorState error={error} onRetry={() => void refetch()} />
      ) : items.length === 0 ? (
        <EmptyState icon={<Inbox size={48} strokeWidth={1.5} />} title={t("admin.mediaRequests.empty")} />
      ) : (
        <div className="flex flex-col gap-2">
          {items.map((r) => (
            <RequestRow key={r.id} request={r} designated={designated} />
          ))}
        </div>
      )}
    </div>
  );
}

function AccessTab() {
  const { t } = useTranslation();
  const { demo, lock } = useDemoLock();
  const queryClient = useQueryClient();
  const { data: settings, isLoading } = useAdminMediaRequestServiceGetAccessSettings();
  const { data: usersData } = useUserServiceListUsers();
  const [addUserId, setAddUserId] = useState("");
  const [addMode, setAddMode] = useState<string>(V1AccessMode.ACCESS_MODE_ENABLED);

  const setDefault = useAdminMediaRequestServiceSetAccessDefault({
    mutation: {
      onSuccess: () => {
        toast.success(t("admin.mediaRequests.accessDefaultUpdated"));
        void queryClient.invalidateQueries({ queryKey: getAdminMediaRequestServiceGetAccessSettingsQueryKey() });
      },
      onError: () => toast.error(t("admin.mediaRequests.accessDefaultFailed")),
    },
  });

  const setUserAccess = useAdminMediaRequestServiceSetUserAccess({
    mutation: {
      onSuccess: (_data, vars) => {
        const name = usersData?.users?.find((u) => u.id === vars.userId)?.username ?? vars.userId;
        toast.success(t("admin.mediaRequests.accessOverrideUpdated", { name }));
        void queryClient.invalidateQueries({ queryKey: getAdminMediaRequestServiceGetAccessSettingsQueryKey() });
        setAddUserId("");
      },
      onError: () => toast.error(t("admin.mediaRequests.accessOverrideFailed")),
    },
  });

  const overrides = useMemo(() => settings?.overrides ?? [], [settings?.overrides]);
  const overriddenIds = useMemo(() => new Set(overrides.map((o) => o.userId)), [overrides]);
  const availableUsers = (usersData?.users ?? []).filter((u) => u.id && !overriddenIds.has(u.id));

  const modeOptions = [
    { value: V1AccessMode.ACCESS_MODE_ENABLED, label: t("admin.mediaRequests.accessModeEnabled") },
    { value: V1AccessMode.ACCESS_MODE_DISABLED, label: t("admin.mediaRequests.accessModeDisabled") },
  ];

  if (isLoading) {
    return (
      <div className="flex justify-center py-10">
        <Spinner />
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-4">
      <Card className="flex items-center justify-between gap-4">
        <div>
          <p className="text-sm font-medium text-[var(--text)]">{t("admin.mediaRequests.accessDefaultLabel")}</p>
          <p className="text-xs text-[var(--text-muted)] mt-0.5">{t("admin.mediaRequests.accessDefaultDesc")}</p>
        </div>
        <Switch
          checked={settings?.defaultEnabled ?? false}
          onChange={() => setDefault.mutate({ data: { enabled: !(settings?.defaultEnabled ?? false) } })}
          label={t("admin.mediaRequests.accessDefaultLabel")}
          disabled={setDefault.isPending || demo}
        />
      </Card>

      <Card className="flex flex-col gap-3">
        <p className="text-sm font-medium text-[var(--text)]">{t("admin.mediaRequests.accessOverridesTitle")}</p>

        {overrides.length === 0 ? (
          <p className="text-xs text-[var(--text-muted)]">{t("admin.mediaRequests.noOverrides")}</p>
        ) : (
          <div className="flex flex-col gap-2">
            {overrides.map((o) => (
              <div key={o.userId} className="flex items-center gap-3">
                <span className="flex-1 text-sm text-[var(--text)]">{o.username}</span>
                <Select
                  value={o.enabled ? V1AccessMode.ACCESS_MODE_ENABLED : V1AccessMode.ACCESS_MODE_DISABLED}
                  onChange={(mode) => {
                    if (!o.userId) return;
                    setUserAccess.mutate({ userId: o.userId, data: { mode: mode as V1AccessMode } });
                  }}
                  options={[
                    ...modeOptions,
                    { value: V1AccessMode.ACCESS_MODE_DEFAULT, label: t("admin.mediaRequests.accessModeDefault") },
                  ]}
                  className="w-40"
                />
              </div>
            ))}
          </div>
        )}

        {availableUsers.length > 0 && (
          <div className="flex flex-col items-stretch gap-2 pt-2 border-t border-[var(--border)] mt-1 sm:flex-row sm:items-end">
            <div className="min-w-0 sm:flex-1">
              <Select
                label={t("admin.mediaRequests.addOverride")}
                value={addUserId}
                onChange={setAddUserId}
                placeholder={t("admin.mediaRequests.selectUser")}
                options={availableUsers.map((u) => ({ value: u.id ?? "", label: u.username ?? u.id ?? "" }))}
              />
            </div>
            <Select value={addMode} onChange={setAddMode} options={modeOptions} className="sm:w-32" />
            <Button
              type="button"
              disabled={!addUserId || setUserAccess.isPending}
              onClick={() => setUserAccess.mutate({ userId: addUserId, data: { mode: addMode as V1AccessMode } })}
              {...lock}
            >
              {t("admin.mediaRequests.addOverride")}
            </Button>
          </div>
        )}
      </Card>
    </div>
  );
}

/**
 * The plugin that takes the approved requests (capability
 * request.fulfiller): one at a time, or none.
 */
function PluginTab() {
  const { t } = useTranslation();
  const { demo, lock } = useDemoLock();
  const queryClient = useQueryClient();
  const { data, isLoading, isError, error, refetch } = useAdminMediaRequestServiceGetFulfillerSettings();
  const setFulfiller = useAdminMediaRequestServiceSetFulfiller({
    mutation: {
      onSuccess: (next) => {
        queryClient.setQueryData(getAdminMediaRequestServiceGetFulfillerSettingsQueryKey(), next);
        toast.success(t("admin.mediaRequests.fulfiller.saved"));
      },
      onError: () => toast.error(t("admin.mediaRequests.fulfiller.saveFailed")),
    },
  });

  if (isLoading) {
    return (
      <div className="flex justify-center py-10">
        <Spinner />
      </div>
    );
  }
  if (isError) return <FetchErrorState error={error} onRetry={() => void refetch()} />;

  const candidates = data?.candidates ?? [];
  const options = [
    { value: "", label: t("admin.mediaRequests.fulfiller.none") },
    ...candidates.map((c) => ({
      value: c.id ?? "",
      label: c.enabled ? (c.name ?? c.id ?? "") : t("admin.mediaRequests.fulfiller.disabledPlugin", { name: c.name ?? c.id }),
    })),
  ];
  const locked = demo || !!data?.demo;

  return (
    <div className="flex flex-col gap-4">
      <Card className="flex flex-col gap-3">
        <div>
          <p className="text-sm font-medium text-[var(--text)]">{t("admin.mediaRequests.fulfiller.label")}</p>
          <p className="text-xs text-[var(--text-muted)] mt-0.5">{t("admin.mediaRequests.fulfiller.desc")}</p>
        </div>
        {candidates.length === 0 ? (
          <p className="text-xs text-[var(--text-muted)]" data-testid="fulfiller-none-installed">
            {t("admin.mediaRequests.fulfiller.noCandidate")}
          </p>
        ) : (
          <div className="max-w-sm">
          <Select
            value={data?.pluginId ?? ""}
            onChange={(pluginId) => setFulfiller.mutate({ data: { pluginId } })}
            options={options}
            disabled={locked || setFulfiller.isPending}
            title={lock.title}
            aria-label={t("admin.mediaRequests.fulfiller.label")}
          />
          </div>
        )}
        <p className="text-xs text-[var(--text-muted)]">{t("admin.mediaRequests.fulfiller.howItWorks")}</p>
      </Card>
    </div>
  );
}

function AdminMediaRequestsPage() {
  const { t } = useTranslation();
  const [tab, setTab] = useState<AdminTab>("queue");

  return (
    <div className="flex flex-col gap-6">
      <div>
        <h2 className="text-xl font-semibold text-[var(--text)]">{t("admin.mediaRequests.title")}</h2>
        <p className="text-sm text-[var(--text-muted)] mt-1">{t("admin.mediaRequests.subtitle")}</p>
      </div>

      <div className="flex gap-1 border-b border-[var(--border)]">
        {(["queue", "access", "plugin"] as AdminTab[]).map((tb) => (
          <button
            key={tb}
            onClick={() => setTab(tb)}
            className={`px-4 py-2 text-sm transition-colors-fast border-b-2 -mb-px ${
              tab === tb
                ? "border-[var(--accent)] text-[var(--accent)]"
                : "border-transparent text-[var(--text-muted)] hover:text-[var(--text)]"
            }`}
          >
            {t(tb === "queue" ? "admin.mediaRequests.tabQueue" : tb === "access" ? "admin.mediaRequests.tabAccess" : "admin.mediaRequests.tabPlugin")}
          </button>
        ))}
      </div>

      {tab === "queue" ? <QueueTab /> : tab === "access" ? <AccessTab /> : <PluginTab />}
    </div>
  );
}
