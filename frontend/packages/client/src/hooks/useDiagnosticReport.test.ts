import React from "react";
import { renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { describe, it, expect, vi, beforeEach } from "vitest";

const fetchFn = vi.hoisted(() => vi.fn());
vi.mock("@evey/api", () => ({ eveyFetch: fetchFn }));

import { diagnosticFilename, diagnosticText, useDiagnosticReport } from "./useDiagnosticReport";

function wrapper({ children }: { children: React.ReactNode }) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return React.createElement(QueryClientProvider, { client: qc }, children);
}

describe("useDiagnosticReport", () => {
  beforeEach(() => {
    fetchFn.mockReset().mockResolvedValue({ schema: 1 });
  });

  it("asks for ffmpeg's text only when told to", async () => {
    const { result, rerender } = renderHook(({ on }) => useDiagnosticReport(on), { wrapper, initialProps: { on: false } });
    await waitFor(() => expect(result.current.data).toEqual({ schema: 1 }));
    expect(fetchFn).toHaveBeenLastCalledWith({ url: "/api/v1/admin/system/diagnostic", method: "GET" });
    rerender({ on: true });
    await waitFor(() => expect(fetchFn).toHaveBeenLastCalledWith({ url: "/api/v1/admin/system/diagnostic?ffmpeg=true", method: "GET" }));
  });
});

describe("the diagnostic file", () => {
  it("is named after the version and the day", () => {
    const at = new Date(0).toISOString();
    expect(diagnosticFilename({ generated_at: at, server: { version: "0.1.0" } })).toBe(`evey-diagnostic-0.1.0-${at.slice(0, 10)}.json`);
    expect(diagnosticFilename({ generated_at: "", server: { version: "feat/x y" } })).toBe("evey-diagnostic-feat-x-y-.json");
    expect(diagnosticFilename({})).toBe("evey-diagnostic-unknown-.json");
  });

  it("is readable JSON", () => {
    expect(diagnosticText({ schema: 1 })).toBe('{\n  "schema": 1\n}');
  });
});
