import { describe, it, expect } from "vitest";
import { handOverActions, requestProgressLine } from "./requestProgress";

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

describe("handOverActions", () => {
  it("offers send again after a refusal, an uncertain end or a failure the plugin reported", () => {
    expect(handOverActions({ status: "approved", fulfillmentState: "uncertain" }, true)).toEqual({ resend: true, confirm: true });
    expect(handOverActions({ status: "approved", fulfillmentState: "refused" }, true)).toEqual({ resend: true, confirm: false });
    expect(handOverActions({ status: "approved", fulfillmentState: "accepted", progressStatus: "failed" }, true)).toEqual({ resend: true, confirm: false });
    expect(handOverActions({ status: "approved", fulfillmentState: "", }, true)).toEqual({ resend: true, confirm: false });
  });
  it("offers nothing while the plugin works, without a designated plugin, or on a request not approved", () => {
    expect(handOverActions({ status: "approved", fulfillmentState: "accepted", progressStatus: "downloading" }, true).resend).toBe(false);
    expect(handOverActions({ status: "approved", fulfillmentState: "uncertain" }, false).resend).toBe(false);
    expect(handOverActions({ status: "rejected", fulfillmentState: "refused" }, true).resend).toBe(false);
  });
});
