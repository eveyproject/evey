import { useQuery } from "@tanstack/react-query";
import { eveyFetch } from "@evey/api";

// The diagnostic an administrator attaches to a bug report. The server decides
// what is in it (diagnostic_report.go); the apps show it and save it as it is.

/** The route as the demo's lock list names it. */
export const DIAGNOSTIC_LOCK_KEY = "GET /api/v1/admin/system/diagnostic";

export type DiagnosticReport = Record<string, unknown> & {
  generated_at?: string;
  server?: { version?: string };
};

/** evey-diagnostic-<version>-<date>.json, the name the server gives the file. */
export function diagnosticFilename(report: DiagnosticReport): string {
  const version = (report.server?.version || "unknown").replace(/[^A-Za-z0-9._-]/gu, "-");
  return `evey-diagnostic-${version}-${(report.generated_at ?? "").slice(0, 10)}.json`;
}

/** The exact text that is previewed, then saved. */
export function diagnosticText(report: DiagnosticReport): string {
  return JSON.stringify(report, null, 2);
}

/** Reads the report. withFFmpeg adds ffmpeg's raw text, which can name files. */
export function useDiagnosticReport(withFFmpeg: boolean) {
  return useQuery<DiagnosticReport>({
    queryKey: ["/api/v1/admin/system/diagnostic", withFFmpeg],
    queryFn: () =>
      eveyFetch<DiagnosticReport>({
        url: `/api/v1/admin/system/diagnostic${withFFmpeg ? "?ffmpeg=true" : ""}`,
        method: "GET",
      }),
    // A report is kept a minute: ticking ffmpeg off and on again, or opening
    // the panel twice, does not read the server again (a rate-limited route).
    staleTime: 60_000,
    gcTime: 60_000,
    refetchOnWindowFocus: false,
  });
}
