import { useState } from "react";
import { useTranslation } from "react-i18next";
import { FileDown } from "lucide-react";
import { DIAGNOSTIC_LOCK_KEY, diagnosticFilename, diagnosticText, useDiagnosticReport } from "@evey/client";
import { Button } from "@/components/ui/Button";
import { Callout } from "@/components/ui/Callout";
import { Checkbox } from "@/components/ui/Checkbox";
import { FetchErrorState } from "@/components/ui/FetchErrorState";
import { Modal } from "@/components/ui/Modal";
import { Spinner } from "@/components/ui/Spinner";
import { ICON } from "@/constants/iconSizes";
import { useDemoLockFor } from "@/hooks/useDemoMode";

// The file to attach to a bug report (mobile twin: DiagnosticExportModal). The
// whole file is shown before it is saved: the administrator sees what leaves.
export function DiagnosticExport() {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const { lock } = useDemoLockFor(DIAGNOSTIC_LOCK_KEY);
  return (
    <>
      <Button variant="secondary" onClick={() => setOpen(true)} {...lock}>
        <FileDown size={ICON.sm} />
        {t("admin.systemHealth.diagnostic.button")}
      </Button>
      <Modal open={open} onClose={() => setOpen(false)} title={t("admin.systemHealth.diagnostic.title")} size="3xl">
        <DiagnosticPreview onClose={() => setOpen(false)} />
      </Modal>
    </>
  );
}

function DiagnosticPreview({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation();
  const [withFFmpeg, setWithFFmpeg] = useState(false);
  const { data, error, isError, refetch } = useDiagnosticReport(withFFmpeg);
  return (
    <div className="space-y-4">
      <p className="text-sm text-[var(--text-muted)]">{t("admin.systemHealth.diagnostic.intro")}</p>
      <Checkbox checked={withFFmpeg} onChange={setWithFFmpeg} label={t("admin.systemHealth.diagnostic.ffmpeg")} />
      {withFFmpeg && <Callout variant="warning">{t("admin.systemHealth.diagnostic.ffmpegWarning")}</Callout>}
      {isError ? (
        <FetchErrorState error={error} onRetry={() => void refetch()} />
      ) : data ? (
        <pre
          tabIndex={0}
          aria-label={t("admin.systemHealth.diagnostic.preview")}
          className="max-h-[45dvh] overflow-auto rounded-[var(--radius-md)] border border-[var(--border)] bg-[var(--surface-raised)] p-3 text-xs text-[var(--text)]"
        >
          {diagnosticText(data)}
        </pre>
      ) : (
        <Spinner />
      )}
      <div className="flex justify-end gap-2">
        <Button variant="ghost" onClick={onClose}>{t("common.close")}</Button>
        <Button disabled={!data || isError} onClick={() => data && saveJSON(diagnosticText(data), diagnosticFilename(data))}>
          {t("admin.systemHealth.diagnostic.save")}
        </Button>
      </div>
    </div>
  );
}

function saveJSON(text: string, filename: string) {
  const url = URL.createObjectURL(new Blob([text], { type: "application/json" }));
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  a.click();
  URL.revokeObjectURL(url);
}
