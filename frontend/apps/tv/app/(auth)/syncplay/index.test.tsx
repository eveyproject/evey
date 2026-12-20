import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, fireEvent, waitFor } from "@testing-library/react";
import React from "react";

vi.mock("react-native", () => ({
  View: ({ children, testID }: any) => React.createElement("div", { "data-testid": testID }, children),
  Text: ({ children, ...p }: any) => React.createElement("span", p, children),
  Pressable: ({ children, onPress, accessibilityLabel, ...p }: any) =>
    React.createElement("button", { onClick: onPress, "aria-label": accessibilityLabel, ...p }, children),
  ActivityIndicator: (p: any) => React.createElement("div", { "data-testid": "spinner", ...p }),
  StyleSheet: { create: (s: any) => s },
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string, fallback?: string) => fallback ?? key }),
}));

vi.mock("../../../src/providers/ThemeProvider", () => ({
  useTheme: () => ({
    colors: { bg: "#000", text: "#fff", textMuted: "#888", accent: "#f00", surface: "#111", border: "#333", error: "#f33" },
    radii: { sm: 4, md: 8, lg: 12 },
  }),
}));

const replaceMock = vi.fn();
const backMock = vi.fn();
vi.mock("expo-router", () => ({
  router: {
    replace: (...args: unknown[]) => replaceMock(...args),
    back: (...args: unknown[]) => backMock(...args),
  },
}));

const joinMock = vi.fn();
vi.mock("../../../src/hooks/useSyncplay", () => ({
  joinSyncplayRoomByCode: (...args: unknown[]) => joinMock(...args),
}));

import SyncplayJoinScreen from "./index";

function pressKeys(getByLabelText: (l: string) => HTMLElement, keys: string) {
  for (const k of keys) fireEvent.click(getByLabelText(k));
}

beforeEach(() => {
  vi.clearAllMocks();
});

describe("SyncplayJoinScreen", () => {
  it("navigates to the room's media, carrying the roomId, once the whole code is entered", async () => {
    joinMock.mockResolvedValueOnce({ roomId: "room-1", mediaId: "mi-1" });
    const { getByLabelText } = render(<SyncplayJoinScreen />);

    pressKeys(getByLabelText, "AB12CD");

    await waitFor(() => expect(joinMock).toHaveBeenCalledWith("AB12CD"));
    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith("/(auth)/player/mi-1?roomId=room-1"));
  });

  it("shows each character as it is typed", () => {
    const { getByLabelText, getByTestId } = render(<SyncplayJoinScreen />);
    expect(getByTestId("syncplay-code").textContent).toBe("");
    pressKeys(getByLabelText, "A7");
    expect(getByTestId("syncplay-code").textContent).toBe("A7");
    fireEvent.click(getByLabelText("Delete"));
    expect(getByTestId("syncplay-code").textContent).toBe("A");
  });

  it("keeps a refused code on screen with a clear error, without navigating", async () => {
    joinMock.mockRejectedValueOnce(new Error("room not found"));
    const { getByLabelText, getByTestId, findByText } = render(<SyncplayJoinScreen />);

    pressKeys(getByLabelText, "000000");

    await findByText("Could not join - check the code.");
    expect(replaceMock).not.toHaveBeenCalled();
    // The viewer can read what was sent and find the wrong character.
    expect(getByTestId("syncplay-code").textContent).toBe("000000");
  });

  it("starts a new code with the first character typed after a refusal", async () => {
    joinMock.mockRejectedValueOnce(new Error("room not found"));
    joinMock.mockResolvedValueOnce({ roomId: "room-2", mediaId: "mi-2" });
    const { getByLabelText, getByTestId, findByText } = render(<SyncplayJoinScreen />);
    pressKeys(getByLabelText, "000000");
    await findByText("Could not join - check the code.");

    pressKeys(getByLabelText, "1");
    expect(getByTestId("syncplay-code").textContent).toBe("1");
    pressKeys(getByLabelText, "23456");
    await waitFor(() => expect(joinMock).toHaveBeenLastCalledWith("123456"));
    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith("/(auth)/player/mi-2?roomId=room-2"));
  });

  it("corrects a refused code from its end with the delete key", async () => {
    joinMock.mockRejectedValueOnce(new Error("room not found"));
    joinMock.mockResolvedValueOnce({ roomId: "room-3", mediaId: "mi-3" });
    const { getByLabelText, getByTestId, findByText } = render(<SyncplayJoinScreen />);
    pressKeys(getByLabelText, "AB12C0");
    await findByText("Could not join - check the code.");

    fireEvent.click(getByLabelText("Delete"));
    expect(getByTestId("syncplay-code").textContent).toBe("AB12C");
    pressKeys(getByLabelText, "D");
    await waitFor(() => expect(joinMock).toHaveBeenLastCalledWith("AB12CD"));
  });

  it("deletes the last character on the delete key", async () => {
    const { getByLabelText } = render(<SyncplayJoinScreen />);
    pressKeys(getByLabelText, "12A");
    fireEvent.click(getByLabelText("Delete")); // "12A" -> "12"
    pressKeys(getByLabelText, "6BC7");
    await waitFor(() => expect(joinMock).toHaveBeenCalledWith("126BC7"));
  });

  it("goes back without joining when the back button is pressed", () => {
    const { getByLabelText } = render(<SyncplayJoinScreen />);
    fireEvent.click(getByLabelText("Back"));
    expect(backMock).toHaveBeenCalled();
    expect(joinMock).not.toHaveBeenCalled();
  });
});
