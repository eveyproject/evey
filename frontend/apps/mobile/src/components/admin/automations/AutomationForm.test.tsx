import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import React from "react";

// The phone's automation form keeps the web's rule: nothing is saved before
// the target address was checked, an address edited after its check has to
// be checked again, and the request sent is the shared draft's.
vi.mock("react-native", () => ({
  View: ({ children, accessibilityLabel }: any) => React.createElement("div", { "aria-label": accessibilityLabel }, children),
  Text: ({ children }: any) => React.createElement("span", null, children),
  Modal: ({ children }: any) => React.createElement("div", null, children),
  ScrollView: ({ children }: any) => React.createElement("div", null, children),
  ActivityIndicator: () => React.createElement("div", { "data-testid": "spinner" }),
  TextInput: ({ value, onChangeText, accessibilityLabel }: any) =>
    React.createElement("input", { value, "aria-label": accessibilityLabel, onChange: (e: any) => onChangeText(e.target.value) }),
  Pressable: ({ children, onPress, disabled, accessibilityLabel }: any) =>
    React.createElement("button", { onClick: onPress, disabled, "aria-label": accessibilityLabel }, children),
  Switch: ({ value, onValueChange, accessibilityLabel }: any) =>
    React.createElement("input", { type: "checkbox", checked: value, "aria-label": accessibilityLabel, onChange: () => onValueChange(!value) }),
  StyleSheet: { create: (s: any) => s },
}));
vi.mock("react-i18next", () => ({ useTranslation: () => ({ t: (k: string, o?: { defaultValue?: string }) => o?.defaultValue ?? k }) }));
const api = vi.hoisted(() => ({
  probeOpts: null as any, probe: vi.fn(),
  previewOpts: null as any, preview: vi.fn(),
  saveOpts: null as any, save: vi.fn(),
}));
vi.mock("@evey/api", () => ({
  useAutomationServiceProbeAutomationTarget: (o: any) => { api.probeOpts = o; return { mutate: api.probe, isPending: false }; },
  useAutomationServicePreviewAutomation: (o: any) => { api.previewOpts = o; return { mutate: api.preview, isPending: false }; },
  useAutomationServiceSaveAutomation: (o: any) => { api.saveOpts = o; return { mutate: api.save, isPending: false }; },
  useAutomationServiceListAutomationTriggers: () => ({ data: { triggers: ["media.added", "media.request.created"], commonVariables: ["title"], requestVariables: [] } }),
  useLibraryServiceListLibraries: () => ({ data: { libraries: [] } }),
  useUserServiceListUsers: () => ({ data: { users: [] } }),
  apiErrorMessage: (_e: Error, _t: unknown, f: string) => f,
}));
const store = vi.hoisted(() => ({ locked: false, toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("@evey/store", () => ({
  toast: store.toast,
  useDemoStore: (sel: (s: unknown) => unknown) => sel({}),
  demoLocks: () => store.locked,
}));
vi.mock("../../SheetFrame", () => ({ SheetFrame: ({ title, children }: any) => React.createElement("div", { role: "dialog" }, title, children) }));
vi.mock("@expo/vector-icons/Ionicons", () => ({ default: () => null }));
vi.mock("../../../providers/ThemeProvider", () => ({
  useTheme: () => ({ colors: { bg: "#000", surface: "#111", surfaceRaised: "#222", text: "#fff", textMuted: "#888", accent: "#f00", onAccent: "#000", border: "#333", error: "#f33", warning: "#fa0", success: "#0f0" }, radii: { md: 8 } }),
}));

import { AutomationForm } from "./AutomationForm";

const save = () => screen.getByLabelText("admin.automations.create") as HTMLButtonElement;
const url = () => screen.getByLabelText("admin.automations.url") as HTMLInputElement;

beforeEach(() => {
  vi.clearAllMocks();
  store.locked = false;
});

describe("AutomationForm (mobile)", () => {
  it("saves only a checked address, and asks again once the address moved", () => {
    const onSaved = vi.fn();
    render(<AutomationForm onSaved={onSaved} />);
    fireEvent.change(screen.getByLabelText("admin.automations.name"), { target: { value: "Radarr" } });
    fireEvent.change(url(), { target: { value: "http://10.0.0.20:7878/api" } });
    expect(save().disabled).toBe(true);

    fireEvent.click(screen.getByLabelText("admin.automations.check"));
    expect(api.probe).toHaveBeenCalledWith({ data: { url: "http://10.0.0.20:7878/api" } });
    React.act(() => api.probeOpts.mutation.onSuccess({ network: "lan", resolvedIp: "10.0.0.20", reachable: true }, { data: { url: "http://10.0.0.20:7878/api" } }));
    expect(screen.getByText(/10\.0\.0\.20/)).toBeTruthy();
    expect(save().disabled).toBe(false);

    fireEvent.change(url(), { target: { value: "http://10.0.0.21:7878/api" } });
    expect(save().disabled).toBe(true);
    fireEvent.change(url(), { target: { value: "http://10.0.0.20:7878/other" } });
    expect(save().disabled).toBe(false);

    fireEvent.click(save());
    expect(api.save).toHaveBeenCalledTimes(1);
    const req = api.save.mock.calls[0][0].data;
    expect(req.name).toBe("Radarr");
    expect(req.url).toBe("http://10.0.0.20:7878/other");
    React.act(() => api.saveOpts.mutation.onSuccess());
    expect(onSaved).toHaveBeenCalled();
  });

  it("picks the trigger in a searchable sheet", () => {
    render(<AutomationForm onSaved={vi.fn()} />);
    expect(screen.queryByRole("dialog")).toBeNull();
    fireEvent.click(screen.getByLabelText(/^admin\.automations\.trigger: /));
    fireEvent.change(screen.getByLabelText("common.search"), { target: { value: "added" } });
    expect(screen.queryByLabelText("media.request.created")).toBeNull();
    fireEvent.click(screen.getByLabelText("media.added"));
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.getByLabelText("admin.automations.trigger: media.added")).toBeTruthy();
  });

  it("adds a variable to the body and keeps the demo from saving", () => {
    store.locked = true;
    render(<AutomationForm onSaved={vi.fn()} />);
    fireEvent.click(screen.getByLabelText("{{title}}"));
    expect((screen.getByLabelText("admin.automations.body") as HTMLInputElement).value).toContain("{{title}}");
    expect((screen.getByLabelText("admin.automations.check") as HTMLButtonElement).disabled).toBe(true);
    expect(save().disabled).toBe(true);
  });
});
