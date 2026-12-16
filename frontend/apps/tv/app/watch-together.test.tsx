import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, fireEvent, waitFor } from "@testing-library/react";
import React from "react";

// The guest way into a room: the code is exchanged for a stream token scoped
// to the room's media, kept for the guest player, which is then opened; a
// refused code, or an answer with no token, opens nothing and keeps nothing.
vi.mock("react-native", () => ({
  View: ({ children, testID }: any) => React.createElement("div", { "data-testid": testID }, children),
  Text: ({ children }: any) => React.createElement("span", null, children),
  Pressable: ({ children, onPress, accessibilityLabel }: any) =>
    React.createElement("button", { onClick: onPress, "aria-label": accessibilityLabel }, children),
  ActivityIndicator: () => React.createElement("div", { "data-testid": "spinner" }),
  StyleSheet: { create: (s: any) => s },
}));
vi.mock("react-i18next", () => ({ useTranslation: () => ({ t: (key: string, fallback?: string) => fallback ?? key }) }));
vi.mock("../src/providers/ThemeProvider", () => ({
  useTheme: () => ({ colors: { bg: "#000", text: "#fff", textMuted: "#888", accent: "#f00", surface: "#111", border: "#333", error: "#f33" } }),
}));
const router = vi.hoisted(() => ({ replace: vi.fn(), back: vi.fn() }));
vi.mock("expo-router", () => ({ router }));
const api = vi.hoisted(() => ({ fetch: vi.fn() }));
vi.mock("@evey/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@evey/api")>()),
  eveyFetch: (...a: unknown[]) => api.fetch(...a),
}));

import GuestJoinScreen from "./watch-together";
import { readGuestSession, clearGuestSession } from "../src/lib/guestSession";

function pressKeys(getByLabelText: (l: string) => HTMLElement, keys: string) {
  for (const k of keys) fireEvent.click(getByLabelText(k));
}

beforeEach(() => {
  vi.clearAllMocks();
  clearGuestSession();
});

describe("tv guest join screen", () => {
  it("exchanges the code for a guest session and opens the guest player", async () => {
    api.fetch.mockResolvedValueOnce({ token: "gt", roomId: "r1", mediaId: "m1" });
    const { getByLabelText } = render(<GuestJoinScreen />);
    pressKeys(getByLabelText, "AB12CD");
    await waitFor(() => expect(router.replace).toHaveBeenCalledWith("/watch/m1"));
    expect(api.fetch).toHaveBeenCalledWith({ url: "/api/v1/syncplay/join-code", method: "POST", data: { code: "AB12CD" } });
    expect(readGuestSession("m1")).toEqual({ token: "gt", roomId: "r1", mediaId: "m1" });
  });

  it("keeps the refused code on screen and opens nothing", async () => {
    api.fetch.mockRejectedValueOnce(new Error("409"));
    const { getByLabelText, getByTestId, findByText } = render(<GuestJoinScreen />);
    pressKeys(getByLabelText, "000000");
    await findByText("Could not join - check the code.");
    expect(getByTestId("syncplay-code").textContent).toBe("000000");
    expect(router.replace).not.toHaveBeenCalled();
  });

  it("refuses an answer that carries no token", async () => {
    api.fetch.mockResolvedValueOnce({ roomId: "r1", mediaId: "m1" });
    const { getByLabelText, findByText } = render(<GuestJoinScreen />);
    pressKeys(getByLabelText, "AB12CD");
    await findByText("Could not join - check the code.");
    expect(router.replace).not.toHaveBeenCalled();
    expect(readGuestSession("m1")).toBeNull();
  });

  it("goes back to the login without joining", () => {
    const { getByLabelText } = render(<GuestJoinScreen />);
    fireEvent.click(getByLabelText("Back"));
    expect(router.back).toHaveBeenCalled();
    expect(api.fetch).not.toHaveBeenCalled();
  });
});
