import { describe, it, expect } from "vitest";
import type { TFunction } from "i18next";
import { timeAgo } from "./timeAgo";

const t = ((k: string, o?: { count: number }) => (o ? `${k}:${o.count}` : k)) as unknown as TFunction;
const ago = (ms: number) => new Date(Date.now() - ms).toISOString();

describe("timeAgo", () => {
  it("says how long ago through the translations, in the largest whole unit", () => {
    expect(timeAgo(t, ago(5_000))).toBe("common.notifications.justNow");
    expect(timeAgo(t, ago(5 * 60_000))).toBe("common.notifications.minutesAgo:5");
    expect(timeAgo(t, ago(3 * 3_600_000))).toBe("common.notifications.hoursAgo:3");
    expect(timeAgo(t, ago(50 * 3_600_000))).toBe("common.notifications.daysAgo:2");
  });

  it("shows a dash for a missing or unreadable date", () => {
    expect(timeAgo(t)).toBe("-");
    expect(timeAgo(t, "soon")).toBe("-");
  });
});
