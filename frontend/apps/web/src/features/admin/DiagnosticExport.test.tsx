import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import React from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

const api = vi.hoisted(() => ({ fetch: vi.fn() }));
vi.mock("@evey/api", async (orig) => ({ ...(await orig<typeof import("@evey/api")>()), eveyFetch: api.fetch }));
vi.mock("react-i18next", async (orig) => ({
  ...(await orig<typeof import("react-i18next")>()),
  useTranslation: () => ({ t: (k: string) => k }),
}));

import { useDemoStore } from "@evey/store";
import { DiagnosticExport } from "./DiagnosticExport";

const K = "admin.systemHealth.diagnostic.";
const at = new Date(0).toISOString();

function mount() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(React.createElement(QueryClientProvider, { client: qc }, React.createElement(DiagnosticExport)));
}

describe("DiagnosticExport", () => {
  let saved: Blob | undefined;
  let name = "";
  beforeEach(() => {
    saved = undefined;
    api.fetch.mockReset().mockImplementation(({ url }: { url: string }) =>
      Promise.resolve({ generated_at: at, includes_ffmpeg_output: url.includes("ffmpeg=true"), server: { version: "0.1.0" } }),
    );
    vi.spyOn(URL, "createObjectURL").mockImplementation((b) => {
      saved = b as Blob;
      return "blob:x";
    });
    vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => {});
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
      name = this.download;
    });
  });
  afterEach(() => {
    vi.restoreAllMocks();
    useDemoStore.getState().setDemoLocked([]);
  });

  it("reads nothing until opened, then saves exactly what it shows", async () => {
    mount();
    expect(api.fetch).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText(K + "button"));
    const preview = await screen.findByLabelText(K + "preview");
    expect(preview.textContent).toContain('"includes_ffmpeg_output": false');
    const shown = preview.textContent;
    fireEvent.click(screen.getByText(K + "save"));
    expect(name).toBe(`evey-diagnostic-0.1.0-${at.slice(0, 10)}.json`);
    await expect(saved?.text()).resolves.toBe(shown);
    expect(screen.queryByLabelText(K + "preview")).toBeNull();
  });

  it("adds ffmpeg's text only when ticked, with the warning", async () => {
    mount();
    fireEvent.click(screen.getByText(K + "button"));
    await screen.findByLabelText(K + "preview");
    expect(screen.getByText(K + "ffmpegHint")).toBeInTheDocument();
    expect(screen.queryByText(K + "ffmpegWarning")).toBeNull();
    fireEvent.click(screen.getByLabelText(K + "ffmpeg"));
    expect(screen.getByText(K + "ffmpegWarning")).toBeInTheDocument();
    await waitFor(() => expect(screen.getByLabelText(K + "preview").textContent).toContain('"includes_ffmpeg_output": true'));
  });

  it("saves nothing when the server did not answer", async () => {
    api.fetch.mockRejectedValue(new Error("down"));
    mount();
    fireEvent.click(screen.getByText(K + "button"));
    await screen.findByTestId("fetch-error-state");
    expect(screen.getByText(K + "save").closest("button")).toBeDisabled();
  });

  it("reads again on retry", async () => {
    api.fetch.mockRejectedValueOnce(new Error("down"));
    mount();
    fireEvent.click(screen.getByText(K + "button"));
    const failed = await screen.findByTestId("fetch-error-state");
    fireEvent.click(failed.querySelector("button")!);
    expect(await screen.findByLabelText(K + "preview")).toBeInTheDocument();
    expect(api.fetch).toHaveBeenCalledTimes(2);
  });

  it("is locked where the demo refuses the route", () => {
    useDemoStore.getState().setDemoLocked(["GET /api/v1/admin/system/diagnostic"]);
    mount();
    expect(screen.getByText(K + "button").closest("button")).toBeDisabled();
  });
});
