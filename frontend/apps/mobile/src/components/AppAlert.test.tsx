import { describe, it, expect, vi, beforeEach } from "vitest";
import { act, fireEvent, render, screen } from "@testing-library/react";
import React from "react";

const native = vi.hoisted(() => ({ alert: vi.fn() }));
vi.mock("react-native", () => ({
  Platform: { OS: "android" },
  Alert: native,
  Modal: ({ children, onRequestClose }: any) => React.createElement("div", { "data-testid": "dialog", onKeyUp: onRequestClose }, children),
  View: ({ children }: any) => React.createElement("div", null, children),
  Text: ({ children }: any) => React.createElement("span", null, children),
  Pressable: ({ children, onPress, accessibilityLabel }: any) => React.createElement("button", { onClick: onPress, "aria-label": accessibilityLabel }, children),
  StyleSheet: { create: (s: any) => s },
}));
vi.mock("react-i18next", () => ({ useTranslation: () => ({ t: (k: string, f?: string) => f ?? k }) }));
vi.mock("../providers/ThemeProvider", () => ({ useTheme: () => ({ colors: {}, radii: {}, spacing: {} }) }));
vi.mock("./SheetFrame", () => ({ SheetFrame: ({ children, footer }: any) => React.createElement("div", null, children, footer) }));

import { AppAlert, AppAlertHost } from "./AppAlert";

const ask = (title: string, onDelete = vi.fn(), onCancel = vi.fn()) => {
  act(() => AppAlert.alert(title, "sure?", [
    { text: "Cancel", style: "cancel", onPress: onCancel },
    { text: "Delete", style: "destructive", onPress: onDelete },
  ]));
  return { onDelete, onCancel };
};

describe("AppAlert", () => {
  beforeEach(() => native.alert.mockReset());

  it("falls back to the system dialog when nothing is mounted to draw it", () => {
    AppAlert.alert("t", "m");
    expect(native.alert).toHaveBeenCalledWith("t", "m");
  });

  it("runs the pressed button and closes", () => {
    render(<AppAlertHost />);
    const { onDelete, onCancel } = ask("Delete?");
    expect(screen.getByText("sure?")).toBeTruthy();
    fireEvent.click(screen.getByLabelText("Delete"));
    expect(onDelete).toHaveBeenCalledOnce();
    expect(onCancel).not.toHaveBeenCalled();
    expect(screen.queryByTestId("dialog")).toBeNull();
    expect(native.alert).not.toHaveBeenCalled();
  });

  it("back is the cancel button, never the action", () => {
    render(<AppAlertHost />);
    const { onDelete, onCancel } = ask("Delete?");
    fireEvent.keyUp(screen.getByTestId("dialog"));
    expect(onCancel).toHaveBeenCalledOnce();
    expect(onDelete).not.toHaveBeenCalled();
    expect(screen.queryByTestId("dialog")).toBeNull();
  });

  it("shows a second alert once the first is answered, with a button of its own when it has none", () => {
    render(<AppAlertHost />);
    ask("First");
    act(() => AppAlert.alert("Second"));
    expect(screen.queryByText("Second")).toBeNull();
    fireEvent.click(screen.getByLabelText("Cancel"));
    expect(screen.getByText("Second")).toBeTruthy();
    fireEvent.click(screen.getByLabelText("Close"));
    expect(screen.queryByTestId("dialog")).toBeNull();
  });
});
