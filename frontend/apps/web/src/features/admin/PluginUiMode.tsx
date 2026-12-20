import { useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { useAdminPluginServiceSetPluginUiMode, type V1Plugin } from "@evey/api";
import { refreshPluginLists } from "@evey/client";
import { toast } from "@evey/store";
import { SegmentedControl } from "@/components/ui/SegmentedControl";
import { useDemoLockFor } from "@/hooks/useDemoMode";

const AUTHOR = "author";

/**
 * For a plugin that provides a screen both as a web module and as a native
 * interface: which of the two is drawn. The plugin's author names a
 * preference, the admin may override it. Not shown for a plugin with no such
 * screen: there is nothing to choose.
 */
export function PluginUiMode({ plugin }: { plugin: V1Plugin }) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const { lock } = useDemoLockFor("/evey.v1.AdminPluginService/SetPluginUiMode");
  const save = useAdminPluginServiceSetPluginUiMode({
    mutation: {
      onSuccess: () => {
        toast.success(t("admin.plugin.uiMode.saved"));
        // The viewer list changes too: it names the kind to draw.
        void refreshPluginLists(queryClient);
      },
      onError: (err: unknown) => {
        const msg = (err as { message?: string })?.message;
        toast.error(msg || t("admin.plugin.uiMode.saveFailed"));
      },
    },
  });

  if (!plugin.id || !plugin.dualSlots?.length) return null;
  const id = plugin.id;
  const preferred = plugin.preferredUi === "webview" || plugin.preferredUi === "auto" ? plugin.preferredUi : "native";

  return (
    <section className="border-t pt-3 mt-1 border-[var(--border)] flex flex-col gap-2" data-testid="plugin-ui-mode">
      <p id={`plugin-ui-mode-${id}`} className="text-xs font-semibold text-[var(--text-muted)]">{t("admin.plugin.uiMode.title")}</p>
      <SegmentedControl
        label={t("admin.plugin.uiMode.title")}
        labelledBy={`plugin-ui-mode-${id}`}
        activation="manual"
        value={plugin.uiMode || AUTHOR}
        onChange={(value) => save.mutate({ pluginId: id, data: { uiMode: value === AUTHOR ? "" : value } })}
        disabled={save.isPending || !!lock.disabled}
        options={[
          { value: AUTHOR, label: t("admin.plugin.uiMode.author", { mode: t(`admin.plugin.uiMode.${preferred}`) }), "data-testid": "plugin-ui-mode-author" },
          { value: "native", label: t("admin.plugin.uiMode.native"), "data-testid": "plugin-ui-mode-native" },
          { value: "webview", label: t("admin.plugin.uiMode.webview"), "data-testid": "plugin-ui-mode-webview" },
          { value: "auto", label: t("admin.plugin.uiMode.auto"), "data-testid": "plugin-ui-mode-auto" },
        ]}
        data-testid="plugin-ui-mode-control"
      />
      <span className="text-xs text-[var(--text-muted)]">{t("admin.plugin.uiMode.hint")}</span>
    </section>
  );
}
