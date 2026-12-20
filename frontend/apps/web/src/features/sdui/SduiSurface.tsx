import { useNavigate } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { sduiAssetPath, slotHidesErrors, useSduiSurface } from "@evey/client";
import { suggestedSlotHeight } from "@evey/client/web";
import { SduiRenderer } from "./SduiRenderer";

interface SduiSurfaceProps {
  pluginId: string;
  slot: string;
  context?: Record<string, unknown>;
}

/**
 * One plugin's server-driven UI surface in a slot: the document its backend
 * answers, drawn with the app's own components. No frame, no plugin script.
 * A surface with nothing to show takes no room.
 */
export function SduiSurface({ pluginId, slot, context }: SduiSurfaceProps) {
  const navigate = useNavigate();
  const { t } = useTranslation();
  const { doc, isError, notice, busy, runAction, navigate: follow } = useSduiSurface({
    pluginId,
    slot,
    context,
    surface: "web",
    onNavigate: (to) => void navigate({ to }),
  });

  if (isError) {
    if (slotHidesErrors(slot)) return null;
    return (
      <p className="text-xs text-[var(--text-muted)] px-3 py-2" data-testid="sdui-surface-error">
        {t("admin.plugin.frontLoadError")}
      </p>
    );
  }
  if (!doc || doc.nodes.length === 0) return null;
  return (
    <div data-testid="sdui-surface" data-plugin-id={pluginId} data-slot={slot}>
      <SduiRenderer
        doc={doc}
        onNavigate={follow}
        onAction={runAction}
        assetPath={(src, rev) => sduiAssetPath(pluginId, src, rev)}
        busy={busy}
        frameHeight={suggestedSlotHeight(slot, window.innerWidth)}
      />
      {/* The last document stays; one quiet line says what did not happen. */}
      {notice && (
        <p role="status" className="text-xs text-[var(--text-muted)] px-3 pt-1" data-testid="sdui-surface-notice" data-notice={notice}>
          {t(notice === "action" ? "admin.plugin.sduiActionFailed" : "admin.plugin.sduiStale")}
        </p>
      )}
    </div>
  );
}
