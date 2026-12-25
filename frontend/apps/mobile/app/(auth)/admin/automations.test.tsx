import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import React from "react";

// An automation is listed with its route, switched on and off in place, tried
// on demand, deleted only once confirmed, and edited in the shared form.
const alerts = vi.hoisted(() => ({ last: null as any }));
vi.mock("react-native", () => ({
  View: ({ children }: any) => React.createElement("div", null, children),
  ScrollView: ({ children }: any) => React.createElement("div", null, children),
  Text: ({ children }: any) => React.createElement("span", null, children),
  ActivityIndicator: () => React.createElement("div", { "data-testid": "spinner" }),
  Modal: ({ visible, children }: any) => (visible ? React.createElement("div", { "data-testid": "modal" }, children) : null),
  FlatList: ({ data, renderItem, keyExtractor, ListEmptyComponent, ListHeaderComponent }: any) =>
    React.createElement("div", null, ListHeaderComponent, (data ?? []).length === 0 ? ListEmptyComponent : (data as any[]).map((item) => React.createElement(React.Fragment, { key: keyExtractor(item) }, renderItem({ item })))),
  Pressable: ({ children, onPress, disabled, accessibilityLabel }: any) =>
    React.createElement("button", { onClick: onPress, disabled, "aria-label": accessibilityLabel }, children),
  Switch: ({ value, onValueChange, accessibilityLabel, disabled }: any) =>
    React.createElement("input", { type: "checkbox", checked: value, disabled, "aria-label": accessibilityLabel, onChange: () => onValueChange(!value) }),
  Alert: { alert: (title: string, message: string, buttons: any[]) => { alerts.last = { title, message, buttons }; } },
  StyleSheet: { create: (s: any) => s },
}));
vi.mock("@expo/vector-icons/Ionicons", () => ({ default: () => null }));
vi.mock("expo-router", () => ({ Stack: { Screen: ({ options }: any) => React.createElement("div", null, options.headerRight?.()) } }));
vi.mock("react-i18next", () => ({ useTranslation: () => ({ t: (k: string) => k }) }));
const api = vi.hoisted(() => ({
  list: { data: undefined as unknown, isLoading: false, isError: false, refetch: vi.fn() },
  enable: vi.fn(), del: vi.fn(), test: vi.fn(),
}));
vi.mock("@evey/api", () => ({
  useAutomationServiceListAutomations: () => api.list,
  useAutomationServiceDeleteAutomation: () => ({ mutate: api.del, isPending: false }),
  useAutomationServiceSetAutomationEnabled: () => ({ mutate: api.enable, isPending: false }),
  useAutomationServiceTestAutomation: () => ({ mutate: api.test, isPending: false }),
  useAutomationServiceListAutomationDeliveries: () => ({ data: { deliveries: [{ id: "d1", statusCode: 200, event: "media.added" }] }, isLoading: false }),
  useAutomationServiceResendAutomationDelivery: () => ({ mutate: vi.fn(), isPending: false }),
  getAutomationServiceListAutomationsQueryKey: () => ["automations"],
  getAutomationServiceListAutomationDeliveriesQueryKey: (id: string) => ["deliveries", id],
  apiErrorMessage: (_e: Error, _t: unknown, f: string) => f,
}));
vi.mock("@tanstack/react-query", () => ({ useQueryClient: () => ({ invalidateQueries: vi.fn() }) }));
vi.mock("@evey/store", () => ({ toast: { success: vi.fn(), error: vi.fn() }, useDemoStore: (sel: (s: unknown) => unknown) => sel({}), demoLocks: () => false }));
vi.mock("../../../src/hooks/useKeyboardHeight", () => ({ useKeyboardHeight: () => 0 }));
vi.mock("react-native-safe-area-context", () => ({ useSafeAreaInsets: () => ({ top: 0, bottom: 0, left: 0, right: 0 }) }));
vi.mock("../../../src/providers/ThemeProvider", () => ({
  useTheme: () => ({ colors: { bg: "#000", surface: "#111", surfaceRaised: "#222", text: "#fff", textMuted: "#888", accent: "#f00", onAccent: "#000", border: "#333", error: "#f33", warning: "#fa0", success: "#0f0" }, radii: { md: 8 } }),
}));
vi.mock("../../../src/components/LoadFailed", () => ({ LoadFailed: () => React.createElement("div", null, "load-failed") }));
vi.mock("../../../src/components/admin/automations/AutomationForm", () => ({
  AutomationForm: ({ existing }: any) => React.createElement("div", null, `form:${existing?.id ?? "new"}`),
}));

import AdminAutomationsScreen from "./automations";

const ROW = { id: "a1", name: "Radarr", enabled: true, network: "lan", action: "http", trigger: "media.request.approved", method: "POST", url: "http://10.0.0.20/api" };

beforeEach(() => {
  vi.clearAllMocks();
  alerts.last = null;
  api.list = { data: { automations: [ROW] }, isLoading: false, isError: false, refetch: vi.fn() };
});

describe("admin automations (mobile)", () => {
  it("lists an automation and acts on it", () => {
    render(<AdminAutomationsScreen />);
    expect(screen.getByText("Radarr")).toBeTruthy();
    expect(screen.getByText(/media\.request\.approved → POST http:\/\/10\.0\.0\.20\/api/)).toBeTruthy();

    fireEvent.click(screen.getByLabelText("common.disable"));
    expect(api.enable).toHaveBeenCalledWith({ id: "a1", data: { enabled: false } });

    fireEvent.click(screen.getByLabelText("common.test"));
    expect(api.test).toHaveBeenCalledWith({ id: "a1", data: {} });

    fireEvent.click(screen.getByLabelText("admin.automations.history"));
    expect(screen.getByText(/HTTP 200/)).toBeTruthy();

    fireEvent.click(screen.getByLabelText("common.delete"));
    expect(api.del).not.toHaveBeenCalled();
    alerts.last.buttons.find((b: any) => b.style === "destructive").onPress();
    expect(api.del).toHaveBeenCalledWith({ id: "a1" });
  });

  it("opens the form for a new automation and for an existing one", () => {
    render(<AdminAutomationsScreen />);
    fireEvent.click(screen.getByLabelText("admin.automations.create"));
    expect(screen.getByText("form:new")).toBeTruthy();
    fireEvent.click(screen.getByLabelText("common.close"));
    fireEvent.click(screen.getByLabelText("common.edit"));
    expect(screen.getByText("form:a1")).toBeTruthy();
  });

  it("says so when there is none yet", () => {
    api.list.data = { automations: [] };
    render(<AdminAutomationsScreen />);
    expect(screen.getByText("admin.automations.empty")).toBeTruthy();
  });
});
