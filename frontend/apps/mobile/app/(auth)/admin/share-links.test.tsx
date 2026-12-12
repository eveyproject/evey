import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import React from "react";

// Every live share link is listed with its title, expiry and views; a revoke
// is confirmed by title before the call, and a refused one is reported.
const alerts = vi.hoisted(() => ({ last: null as any }));
vi.mock("react-native", () => ({
  View: ({ children }: any) => React.createElement("div", null, children),
  Text: ({ children }: any) => React.createElement("span", null, children),
  ActivityIndicator: () => React.createElement("div", { "data-testid": "spinner" }),
  FlatList: ({ data, renderItem, keyExtractor, ListEmptyComponent, ListHeaderComponent }: any) =>
    React.createElement("div", null, ListHeaderComponent, (data ?? []).length === 0 ? ListEmptyComponent : (data as any[]).map((item) => React.createElement(React.Fragment, { key: keyExtractor(item) }, renderItem({ item })))),
  Pressable: ({ children, onPress, disabled, accessibilityLabel }: any) =>
    React.createElement("button", { onClick: onPress, disabled, "aria-label": accessibilityLabel }, children),
  Alert: { alert: (title: string, message: string, buttons: any[]) => { alerts.last = { title, message, buttons }; } },
  StyleSheet: { create: (s: any) => s },
}));
vi.mock("@expo/vector-icons/Ionicons", () => ({ default: () => null }));
const router = vi.hoisted(() => ({ push: vi.fn() }));
vi.mock("expo-router", () => ({ Stack: { Screen: () => null }, router }));
vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (k: string, o?: { title?: string }) => (o?.title ? `${k}:${o.title}` : k), i18n: { language: "en" } }),
}));
const api = vi.hoisted(() => ({
  list: { data: undefined as unknown, isLoading: false, isError: false, refetch: vi.fn() },
  revokeOpts: null as any, revoke: vi.fn(),
}));
vi.mock("@evey/api", () => ({
  useShareServiceListShareLinks: () => api.list,
  useShareServiceRevokeShareLink: (opts: any) => { api.revokeOpts = opts; return { mutate: api.revoke, isPending: false }; },
  getShareServiceListShareLinksQueryKey: () => ["share-links"],
  apiErrorMessage: (_e: Error, _t: unknown, f: string) => f,
}));
const qc = vi.hoisted(() => ({ invalidateQueries: vi.fn() }));
vi.mock("@tanstack/react-query", () => ({ useQueryClient: () => qc }));
const toast = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn() }));
vi.mock("@evey/store", () => ({ toast }));
vi.mock("../../../src/providers/ThemeProvider", () => ({
  useTheme: () => ({ colors: { bg: "#000", surface: "#111", text: "#fff", textMuted: "#888", accent: "#f00", error: "#f33" }, radii: { md: 8 } }),
}));
vi.mock("../../../src/components/LoadFailed", () => ({ LoadFailed: () => React.createElement("div", null, "load-failed") }));

import AdminShareLinksScreen from "./share-links";

beforeEach(() => {
  vi.clearAllMocks();
  alerts.last = null;
  api.list = { data: undefined, isLoading: false, isError: false, refetch: vi.fn() };
});

describe("admin share links (mobile)", () => {
  it("lists a link with its title and views, and says so when there is none", () => {
    api.list.data = { items: [{ id: "s1", mediaItemId: "m1", mediaTitle: "A film", viewCount: 2, maxViews: 5 }] };
    const { unmount } = render(<AdminShareLinksScreen />);
    expect(screen.getByText("A film")).toBeTruthy();
    expect(screen.getByText(/2 \/ 5/)).toBeTruthy();
    fireEvent.click(screen.getByLabelText("A film"));
    expect(router.push).toHaveBeenCalledWith("/media/m1");
    unmount();

    api.list.data = { items: [] };
    render(<AdminShareLinksScreen />);
    expect(screen.getByText("admin.shareLinks.noLinks")).toBeTruthy();
  });

  it("revokes only once confirmed, then refreshes the list", async () => {
    api.list.data = { items: [{ id: "s1", mediaTitle: "A film", viewCount: 0 }] };
    render(<AdminShareLinksScreen />);
    fireEvent.click(screen.getByLabelText("admin.shareLinks.revoke"));
    expect(api.revoke).not.toHaveBeenCalled();
    expect(alerts.last.message).toBe("admin.shareLinks.revokeConfirm:A film");
    alerts.last.buttons.find((b: any) => b.style === "destructive").onPress();
    expect(api.revoke).toHaveBeenCalledWith({ id: "s1" });
    await api.revokeOpts.mutation.onSuccess();
    expect(qc.invalidateQueries).toHaveBeenCalledWith({ queryKey: ["share-links"] });
    api.revokeOpts.mutation.onError(new Error("nope"));
    expect(toast.error).toHaveBeenCalledWith("admin.shareLinks.failedRevoke");
  });

  it("offers a retry when the list fails to load", () => {
    api.list.isError = true;
    render(<AdminShareLinksScreen />);
    expect(screen.getByText("load-failed")).toBeTruthy();
  });
});
