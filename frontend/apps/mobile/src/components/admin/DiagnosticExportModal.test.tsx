import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import React from "react";

const h = vi.hoisted(() => ({ toast: { success: vi.fn(), error: vi.fn() }, save: vi.fn(), query: vi.fn(), share: vi.fn() }));
vi.mock("react-native", () => ({
  View: ({ children }: any) => React.createElement("div", null, children),
  Text: ({ children }: any) => React.createElement("span", null, children),
  ScrollView: ({ children }: any) => React.createElement("div", null, children),
  Pressable: ({ children, onPress, disabled }: any) => React.createElement("button", { onClick: onPress, disabled }, children),
  Switch: ({ value, onValueChange }: any) => React.createElement("input", { type: "checkbox", checked: value, onChange: () => onValueChange(!value) }),
  ActivityIndicator: () => React.createElement("div", { "data-testid": "spinner" }),
  StyleSheet: { create: (s: any) => s },
  Share: { share: h.share },
}));
vi.mock("../BottomSheet", () => ({
  BottomSheet: ({ children, title }: any) => React.createElement("section", { "aria-label": title }, children),
}));
vi.mock("react-i18next", () => ({ useTranslation: () => ({ t: (k: string) => k }) }));
vi.mock("../../providers/ThemeProvider", () => ({ useTheme: () => ({ colors: {}, radii: {} }) }));
vi.mock("../LoadFailed", () => ({ LoadFailed: () => React.createElement("div", { "data-testid": "load-failed" }) }));
vi.mock("@evey/store", () => ({ toast: h.toast }));
vi.mock("./diagnosticFile", () => ({ saveDiagnosticFile: h.save }));
vi.mock("@evey/client", () => ({
  useDiagnosticReport: h.query,
  diagnosticText: (r: unknown) => JSON.stringify(r),
  diagnosticFilename: () => "d.json",
}));

import { DiagnosticExportModal } from "./DiagnosticExportModal";

const K = "admin.systemHealth.diagnostic.";
const onClose = vi.fn();
const saveButton = () => screen.getByText(K + "save").closest("button")!;
const shareButton = () => screen.getByText(K + "share").closest("button")!;

beforeEach(() => {
  vi.clearAllMocks();
  h.query.mockImplementation((ffmpeg: boolean) => ({ data: { ffmpeg }, isError: false, refetch: vi.fn() }));
  h.save.mockResolvedValue(true);
});

describe("DiagnosticExportModal (mobile)", () => {
  it("saves exactly what it shows, then closes", async () => {
    render(<DiagnosticExportModal onClose={onClose} />);
    expect(screen.getByText('{"ffmpeg":false}')).toBeTruthy();
    fireEvent.click(saveButton());
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(h.save).toHaveBeenCalledWith("d.json", '{"ffmpeg":false}');
    expect(h.toast.success).toHaveBeenCalledWith(K + "saved");
  });

  it("shares the same text as it shows, and stays open", async () => {
    h.share.mockResolvedValue({ action: "sharedAction" });
    render(<DiagnosticExportModal onClose={onClose} />);
    fireEvent.click(shareButton());
    await waitFor(() => expect(h.share).toHaveBeenCalledWith({ title: "d.json", message: '{"ffmpeg":false}' }));
    expect(onClose).not.toHaveBeenCalled();
  });

  it("adds ffmpeg's text only when switched on, with the warning, and says what it holds before", () => {
    render(<DiagnosticExportModal onClose={onClose} />);
    expect(screen.getByText(K + "ffmpegHint")).toBeTruthy();
    expect(screen.queryByText(K + "ffmpegWarning")).toBeNull();
    fireEvent.click(screen.getByRole("checkbox"));
    expect(screen.getByText(K + "ffmpegWarning")).toBeTruthy();
    expect(h.query).toHaveBeenLastCalledWith(true);
  });

  it("stays open and silent when the folder picker is closed, and says when the save fails", async () => {
    h.save.mockResolvedValueOnce(false);
    render(<DiagnosticExportModal onClose={onClose} />);
    fireEvent.click(saveButton());
    await waitFor(() => expect(saveButton().disabled).toBe(false));
    expect(h.toast.success).not.toHaveBeenCalled();
    h.save.mockRejectedValueOnce(new Error("refused"));
    fireEvent.click(saveButton());
    await waitFor(() => expect(h.toast.error).toHaveBeenCalledWith(K + "saveFailed"));
    expect(onClose).not.toHaveBeenCalled();
  });

  it("offers a retry and no save when the server did not answer", () => {
    h.query.mockReturnValue({ data: undefined, isError: true, refetch: vi.fn() });
    render(<DiagnosticExportModal onClose={onClose} />);
    expect(screen.getByTestId("load-failed")).toBeTruthy();
    expect(saveButton().disabled).toBe(true);
    expect(shareButton().disabled).toBe(true);
  });
});
