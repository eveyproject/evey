import type { TFunction } from "i18next";

export function triggerLabel(t: TFunction, trigger: string): string {
  return t(`admin.automations.triggerLabel.${trigger.replaceAll(".", "_")}`, { defaultValue: trigger });
}

export interface TriggerGroup {
  title: string;
  items: { value: string; label: string }[];
}

// Every label reads "Group: what happened", in each language with its own
// colon; an event without a label is grouped by the first part of its id.
export function groupTriggers(t: TFunction, triggers: string[], query = ""): TriggerGroup[] {
  const needle = query.trim().toLowerCase();
  const groups = new Map<string, TriggerGroup>();
  for (const value of triggers) {
    const label = triggerLabel(t, value);
    if (needle && !label.toLowerCase().includes(needle) && !value.toLowerCase().includes(needle)) continue;
    const [, head, tail] = /^([^:：]+?)\s*[:：]\s*(.+)$/.exec(label) ?? [];
    const title = head ?? value.split(".")[0];
    const text = tail ? tail.charAt(0).toUpperCase() + tail.slice(1) : label;
    const group = groups.get(title) ?? { title, items: [] };
    group.items.push({ value, label: text });
    groups.set(title, group);
  }
  return [...groups.values()];
}
