import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, cleanup, fireEvent, render, waitFor } from "@testing-library/react";
import React from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

// A remembered login belongs to one server: shown, or used by the fingerprint,
// on another server's screen, one tap hands that server the password.

const keystore = vi.hoisted(() => new Map<string, string>());
vi.mock("expo-secure-store", () => ({
  isAvailableAsync: async () => true,
  getItemAsync: async (k: string) => keystore.get(k) ?? null,
  setItemAsync: async (k: string, v: string) => { keystore.set(k, v); },
  deleteItemAsync: async (k: string) => { keystore.delete(k); },
}));

vi.mock("react-native", async (importOriginal) => ({
  ...(await importOriginal<typeof import("react-native")>()),
  View: ({ children }: any) => React.createElement("div", null, children),
  Text: ({ children }: any) => React.createElement("span", null, children),
  TextInput: ({ value, onChangeText, accessibilityLabel }: any) =>
    React.createElement("input", { value, "aria-label": accessibilityLabel, onChange: (e: any) => onChangeText(e.target.value) }),
  Pressable: ({ children, onPress, disabled, accessibilityLabel }: any) =>
    React.createElement("button", { onClick: onPress, disabled, "aria-label": accessibilityLabel }, children),
  ActivityIndicator: () => null,
  Alert: { alert: vi.fn() },
  Linking: { openURL: vi.fn() },
  ScrollView: ({ children }: any) => React.createElement("div", null, children),
  Platform: { OS: "android" },
  Keyboard: { addListener: () => ({ remove: () => {} }) },
  useWindowDimensions: () => ({ width: 400, height: 900 }),
  StyleSheet: { create: (s: any) => s },
}));
vi.mock("@expo/vector-icons/Ionicons", () => ({ default: () => null }));
const routerMock = vi.hoisted(() => ({ push: vi.fn(), replace: vi.fn(), back: vi.fn() }));
vi.mock("expo-router", () => ({
  router: routerMock,
  useFocusEffect: (cb: () => void | (() => void)) => React.useEffect(cb, [cb]),
}));
vi.mock("../lib/auth-refresh", () => ({ isAccessExpired: () => true, renewOnSignInScreen: async () => false }));
vi.mock("../lib/refresh-token", () => ({ setRefreshToken: vi.fn(async () => {}) }));
vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string, fallback?: unknown) => (typeof fallback === "string" ? fallback : key) }),
}));

const loginCall = vi.hoisted(() => ({ mutate: vi.fn(), options: undefined as any }));
vi.mock("@evey/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@evey/api")>()),
  useUserServiceLogin: (o: any) => { loginCall.options = o.mutation; return { mutate: loginCall.mutate, isPending: false }; },
  useAdminSystemServiceGetSetupStatus: () => ({ data: undefined }),
  eveyFetch: vi.fn(async () => ({ enabled: false })),
}));

const theme = vi.hoisted(() => ({ colors: {}, radii: {}, spacing: {} }));
vi.mock("../providers/ThemeProvider", () => ({ useTheme: () => theme }));
vi.mock("../hooks/useServerUrl", () => ({ useServerUrl: () => "http://test-server" }));
const biometric = vi.hoisted(() => ({ on: false, ask: vi.fn(async () => true) }));
vi.mock("../hooks/useBiometric", () => ({
  useBiometricAvailable: () => ({ available: biometric.on, biometricType: "fingerprint" }),
  useBiometricEnabled: () => ({ enabled: biometric.on }),
  authenticateBiometric: () => biometric.ask(),
}));
vi.mock("../components/PasswordInput", () => ({
  PasswordInput: ({ value, onChangeText, accessibilityLabel }: any) =>
    React.createElement("input", { value, "aria-label": accessibilityLabel, onChange: (e: any) => onChangeText(e.target.value) }),
}));

import { useServerListStore } from "@evey/store";
import { getSavedCredentials, saveCredentials } from "../lib/saved-credentials";
import Login from "../../app/login";

function openLogin() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const ui = render(<QueryClientProvider client={qc}><Login /></QueryClientProvider>);
  const field = (label: string) => ui.getByLabelText(label) as HTMLInputElement;
  return { ...ui, user: () => field("auth.login.username").value, pass: () => field("auth.login.password").value, field };
}
const settle = () => act(async () => { await new Promise((r) => setTimeout(r, 10)); });
const goTo = (id: string) => act(async () => { useServerListStore.getState().setActiveServer(id); });

describe("Login screen - remembered login", () => {
  beforeEach(async () => {
    keystore.clear();
    biometric.on = false;
    biometric.ask.mockReset().mockResolvedValue(true);
    loginCall.mutate.mockReset();
    useServerListStore.setState({
      servers: { a: { id: "a", url: "http://a", lastUsedAt: 0 }, b: { id: "b", url: "http://b", lastUsedAt: 0 } },
      activeServerId: "a",
    });
    await saveCredentials("a", "alice", "for-a");
  });
  afterEach(cleanup);

  it("fills the form of the server the login was saved on", async () => {
    const ui = openLogin();
    await waitFor(() => expect([ui.user(), ui.pass()]).toEqual(["alice", "for-a"]));
  });

  it("leaves the form of another server empty", async () => {
    useServerListStore.setState({ activeServerId: "b" });
    const ui = openLogin();
    await settle();
    expect([ui.user(), ui.pass()]).toEqual(["", ""]);
  });

  it("empties the form when the server changes under it, and fills it again on the way back", async () => {
    const ui = openLogin();
    await waitFor(() => expect(ui.pass()).toBe("for-a"));
    await goTo("b");
    await settle();
    expect([ui.user(), ui.pass()]).toEqual(["", ""]);
    await goTo("a");
    await waitFor(() => expect(ui.pass()).toBe("for-a"));
  });

  it("signs in by fingerprint only on the server that owns the login", async () => {
    biometric.on = true;
    useServerListStore.setState({ activeServerId: "b" });
    openLogin();
    await settle();
    expect(biometric.ask).not.toHaveBeenCalled();
    await goTo("a");
    await waitFor(() => expect(loginCall.mutate).toHaveBeenCalledWith({ data: { username: "alice", password: "for-a" } }));
  });

  it("sends nothing when the server changed while the fingerprint was asked", async () => {
    biometric.on = true;
    let answer: (ok: boolean) => void = () => {};
    biometric.ask.mockReturnValue(new Promise<boolean>((r) => { answer = r; }));
    openLogin();
    await waitFor(() => expect(biometric.ask).toHaveBeenCalled());
    await goTo("b");
    await act(async () => { answer(true); });
    await settle();
    expect(loginCall.mutate).not.toHaveBeenCalled();
  });

  it("replaces or clears the login of the server signed in to, and no other", async () => {
    useServerListStore.setState({ activeServerId: "b" });
    const ui = openLogin();
    await settle();
    fireEvent.change(ui.field("auth.login.username"), { target: { value: "bob" } });
    fireEvent.change(ui.field("auth.login.password"), { target: { value: "for-b" } });
    fireEvent.click(ui.getByLabelText("auth.login.signIn"));
    await act(() => loginCall.options.onSuccess({ accessToken: "t" }, { data: { username: "bob", password: "for-b" } }));
    expect(await getSavedCredentials("a")).toEqual({ username: "alice", password: "for-a" });
    expect(await getSavedCredentials("b")).toBeNull();
    fireEvent.click(ui.getByLabelText("Remember me"));
    fireEvent.click(ui.getByLabelText("auth.login.signIn"));
    await act(() => loginCall.options.onSuccess({ accessToken: "t" }, { data: { username: "bob", password: "for-b" } }));
    expect(await getSavedCredentials("a")).toEqual({ username: "alice", password: "for-a" });
    expect(await getSavedCredentials("b")).toEqual({ username: "bob", password: "for-b" });
  });

  it("ignores an answer that arrives after the server changed", async () => {
    const ui = openLogin();
    await waitFor(() => expect(ui.pass()).toBe("for-a"));
    fireEvent.click(ui.getByLabelText("auth.login.signIn"));
    const { onSuccess } = loginCall.options;
    routerMock.replace.mockClear();
    await goTo("b");
    await act(() => onSuccess({ accessToken: "t" }, { data: { username: "alice", password: "for-a" } }));
    expect(routerMock.replace).not.toHaveBeenCalled();
    expect(await getSavedCredentials("b")).toBeNull();
  });
});
