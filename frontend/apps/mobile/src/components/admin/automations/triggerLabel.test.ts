import { describe, it, expect } from "vitest";
import type { TFunction } from "i18next";
import { groupTriggers } from "./triggerLabel";

const LABELS: Record<string, string> = {
  "admin.automations.triggerLabel.media_item_added": "Média : ajouté",
  "admin.automations.triggerLabel.media_item_removed": "Média : retiré",
  "admin.automations.triggerLabel.backup_created": "备份：已创建",
};
const t = ((k: string, o?: { defaultValue?: string }) => LABELS[k] ?? o?.defaultValue ?? k) as unknown as TFunction;
const ALL = ["media.item.added", "backup.created", "media.item.removed", "plugin.custom"];

describe("groupTriggers", () => {
  it("groups by the first half of the translated label, and by the id when there is no label", () => {
    expect(groupTriggers(t, ALL)).toEqual([
      { title: "Média", items: [{ value: "media.item.added", label: "Ajouté" }, { value: "media.item.removed", label: "Retiré" }] },
      { title: "备份", items: [{ value: "backup.created", label: "已创建" }] },
      { title: "plugin", items: [{ value: "plugin.custom", label: "plugin.custom" }] },
    ]);
  });

  it("searches the label and the id", () => {
    expect(groupTriggers(t, ALL, "retir").flatMap((g) => g.items.map((i) => i.value))).toEqual(["media.item.removed"]);
    expect(groupTriggers(t, ALL, "BACKUP.").flatMap((g) => g.items.map((i) => i.value))).toEqual(["backup.created"]);
    expect(groupTriggers(t, ALL, "nothing")).toEqual([]);
  });
});
