import { useState } from "react";
import { X } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Modal } from "@/components/ui/Modal";
import { Button } from "@/components/ui/Button";
import { Input } from "@/components/ui/Input";
import { Textarea } from "@/components/ui/Textarea";
import { Select } from "@/components/ui/Select";
import { toast } from "@evey/store";
import { mediaTypeLabelKey } from "@evey/client";
import { useCreatePlaylist, type PlaylistRule } from "./api";
import { LibraryRuleSelect, RULE_FIELD_KEYS, RULE_MEDIA_TYPES } from "./rules";

interface Props {
  open: boolean;
  onClose: () => void;
  // Told the new playlist's id, so the screen that opened the modal can open
  // the playlist.
  onCreated?: (id: string) => void;
}

const RULE_FIELDS = ["genre", "type", "year", "library_id", "rating_gte"];

const RULE_OPERATORS = [
  { value: "eq", label: "=" },
  { value: "gt", label: ">" },
  { value: "gte", label: ">=" },
  { value: "lt", label: "<" },
  { value: "lte", label: "<=" },
];

const PLACEHOLDER_KEYS: Record<string, string> = {
  genre: "media.playlist.phGenre",
  year: "media.playlist.phYear",
  rating_gte: "media.playlist.phRating",
};

const VALUE_SELECT_CLASS =
  "w-full px-3 py-2 rounded-[var(--radius-md)] bg-[var(--surface-raised)] border border-[var(--border)] text-[var(--text)] text-base sm:text-sm";

export function CreatePlaylistModal({ open, onClose, onCreated }: Props) {
  const { t } = useTranslation();
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [type, setType] = useState<"manual" | "smart">("manual");
  const [rules, setRules] = useState<PlaylistRule[]>([]);
  const create = useCreatePlaylist();

  function addRule() {
    setRules((prev) => [...prev, { field: "genre", operator: "eq", value: "" }]);
  }

  function updateRule(index: number, field: keyof PlaylistRule, value: string) {
    setRules((prev) => prev.map((r, i) => (i === index ? { ...r, [field]: value } : r)));
  }

  // A value only means something for its own field.
  function changeField(index: number, field: string) {
    const value = field === "type" ? RULE_MEDIA_TYPES[0] : "";
    const operator = field === "rating_gte" ? "gte" : "eq";
    setRules((prev) => prev.map((r, i) => (i === index ? { field, operator, value } : r)));
  }

  function removeRule(index: number) {
    setRules((prev) => prev.filter((_, i) => i !== index));
  }

  function reset() {
    setName("");
    setDescription("");
    setType("manual");
    setRules([]);
  }

  // Always reset form state on close (cancel button, backdrop, Escape) so that
  // reopening the modal shows a blank form instead of the previous draft.
  function handleClose() {
    reset();
    onClose();
  }

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    if (!name.trim()) return;
    try {
      const created = await create.mutateAsync({
        name: name.trim(),
        description: description.trim(),
        type,
        rules: type === "smart" ? rules.filter((r) => r.value.trim()) : undefined,
      });
      toast.success(t("media.playlist.createSuccess", { name }));
      reset();
      onClose();
      if (created?.id) onCreated?.(created.id);
    } catch {
      toast.error(t("media.playlist.createError"));
    }
  }

  return (
    <Modal open={open} onClose={handleClose} title={t("media.playlist.createTitle")}>
      <form onSubmit={handleSubmit} className="flex flex-col gap-4">
        <Input label={t("media.playlist.name")} value={name} onChange={(e) => setName(e.target.value)} required />
        <Textarea label={t("media.playlist.description")} value={description} onChange={(e) => setDescription(e.target.value)} rows={2} />
        <Select
          label={t("media.playlist.type")}
          value={type}
          onChange={(v) => setType(v as "manual" | "smart")}
          options={[
            { value: "manual", label: t("media.playlist.manual") },
            { value: "smart", label: t("media.playlist.smart") },
          ]}
        />

        {type === "smart" && (
          <div className="space-y-3">
            <div className="flex items-center justify-between">
              <span className="text-sm font-medium text-[var(--text)]">{t("media.playlist.rules")}</span>
              <Button type="button" variant="secondary" onClick={addRule}>
                {t("media.playlist.addRule")}
              </Button>
            </div>
            {rules.map((rule, i) => (
              <div
                key={i}
                data-testid="playlist-rule"
                className="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] gap-2 items-end"
              >
                <Select
                  label={i === 0 ? t("media.playlist.field") : undefined}
                  aria-label={t("media.playlist.field")}
                  value={rule.field}
                  onChange={(v) => changeField(i, v)}
                  options={RULE_FIELDS.map((f) => ({ value: f, label: t(RULE_FIELD_KEYS[f]) }))}
                />
                <div className="col-span-2">
                  <Select
                    label={i === 0 ? t("media.playlist.op") : undefined}
                    aria-label={t("media.playlist.op")}
                    value={rule.operator}
                    onChange={(v) => updateRule(i, "operator", v)}
                    options={RULE_OPERATORS}
                  />
                </div>
                <div className="col-span-2">
                  {rule.field === "type" ? (
                    <select
                      value={rule.value}
                      onChange={(e) => updateRule(i, "value", e.target.value)}
                      aria-label={t("media.playlist.value")}
                      className={VALUE_SELECT_CLASS}
                    >
                      {RULE_MEDIA_TYPES.map((mt) => (
                        <option key={mt} value={mt}>{t(mediaTypeLabelKey(mt)!)}</option>
                      ))}
                    </select>
                  ) : rule.field === "library_id" ? (
                    <LibraryRuleSelect
                      value={rule.value}
                      onChange={(v) => updateRule(i, "value", v)}
                      aria-label={t("media.playlist.value")}
                      className={VALUE_SELECT_CLASS}
                    />
                  ) : (
                    <Input
                      value={rule.value}
                      onChange={(e) => updateRule(i, "value", e.target.value)}
                      aria-label={t("media.playlist.value")}
                      placeholder={t(PLACEHOLDER_KEYS[rule.field])}
                    />
                  )}
                </div>
                <button
                  type="button"
                  onClick={() => removeRule(i)}
                  className="w-10 h-10 flex items-center justify-center rounded hover:bg-[var(--surface-raised)] transition-colors-fast text-[var(--text-muted)]"
                  aria-label={t("media.playlist.removeRule", "Remove rule")}
                >
                  <X size={16}  aria-hidden="true" />
                </button>
              </div>
            ))}
          </div>
        )}

        <div className="flex gap-2 pt-2">
          <Button type="submit" loading={create.isPending}>{t("common.create")}</Button>
          <Button type="button" variant="secondary" onClick={handleClose}>{t("common.cancel")}</Button>
        </div>
      </form>
    </Modal>
  );
}
