import { describe, it, expect } from "vitest";
import { requestProgressLine } from "./requestProgress";

const t = (key: string, opts?: Record<string, unknown>) => (opts ? `${key}:${JSON.stringify(opts)}` : key);

describe("requestProgressLine", () => {
  it("joins the status, the percent while downloading and the message", () => {
    expect(requestProgressLine({ progressStatus: "downloading", progress: 41.6, progressMessage: "<b>x</b>" }, t)).toBe(
      'requests.progress.downloading · requests.progress.percent:{"percent":42} · <b>x</b>',
    );
  });
  it("is empty for a status a plugin may not report", () => {
    expect(requestProgressLine({ progressStatus: "available", progressMessage: "x" }, t)).toBe("");
    expect(requestProgressLine({}, t)).toBe("");
  });
});
