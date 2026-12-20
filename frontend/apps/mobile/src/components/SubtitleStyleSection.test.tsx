import React from "react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

vi.mock("react-native", () => ({
  View: ({ children, ...p }: any) => React.createElement("div", p, children),
  Text: ({ children, testID, ...p }: any) => React.createElement("span", { "data-testid": testID, ...p }, children),
  Pressable: ({ children, onPress, accessibilityLabel, accessibilityState, disabled }: any) =>
    React.createElement(
      "button",
      { onClick: disabled ? undefined : onPress, "aria-label": accessibilityLabel, "aria-pressed": !!accessibilityState?.selected, disabled },
      children,
    ),
  Switch: ({ value, onValueChange, disabled, accessibilityLabel }: any) =>
    React.createElement("button", {
      role: "switch", "aria-checked": !!value, "aria-label": accessibilityLabel, disabled,
      onClick: disabled ? undefined : () => onValueChange?.(!value),
    }),
  StyleSheet: { create: (s: any) => s },
  Platform: { OS: "android" },
}));
const store = vi.hoisted(() => ({ get: vi.fn(), set: vi.fn() }));
vi.mock("expo-secure-store", () => ({ getItemAsync: store.get, setItemAsync: store.set }));
vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string, fallback?: unknown) => (typeof fallback === "string" ? fallback : key) }),
}));
vi.mock("../providers/ThemeProvider", () => ({
  useTheme: () => ({
    colors: { accent: "#f00", border: "#333", surface: "#111", surfaceRaised: "#222", text: "#fff", textMuted: "#999" },
    radii: { md: 8 },
    spacing: { md: 16 },
  }),
}));

import { SubtitleStyleSection } from "./SubtitleStyleSection";

const DEFAULTS = { fontSize: 100, color: "#ffffff", bgColor: "#000000", bgOpacity: 75, position: "bottom" as const, shadow: false };

describe("SubtitleStyleSection (mobile)", () => {
  const onChange = vi.fn();
  beforeEach(() => {
    onChange.mockClear();
    store.get.mockReset().mockResolvedValue(null);
    store.set.mockReset().mockResolvedValue(undefined);
  });

  it("reports only the picked field", () => {
    const stored = { fontSize: 150, color: "#fde047", bgColor: "#1e3a5f", bgOpacity: 50, position: "top" as const, shadow: true };
    render(<SubtitleStyleSection style={stored} onChange={onChange} />);
    fireEvent.click(screen.getByLabelText("player.colors.cyan"));
    expect(onChange).toHaveBeenLastCalledWith({ color: "#22d3ee" });
  });

  it("shows the style it is given and flips the shadow", () => {
    render(<SubtitleStyleSection style={DEFAULTS} onChange={onChange} />);
    expect(screen.getByLabelText("100 %").getAttribute("aria-pressed")).toBe("true");
    fireEvent.click(screen.getByRole("switch"));
    expect(onChange).toHaveBeenLastCalledWith({ shadow: true });
  });

  it("does nothing while disabled", () => {
    render(<SubtitleStyleSection style={DEFAULTS} onChange={onChange} disabled />);
    fireEvent.click(screen.getByLabelText("200 %"));
    fireEvent.click(screen.getByRole("switch"));
    expect(onChange).not.toHaveBeenCalled();
  });

  it("marks only None when the background is fully transparent", () => {
    render(<SubtitleStyleSection style={{ ...DEFAULTS, bgOpacity: 0 }} onChange={onChange} />);
    expect(screen.getByLabelText("player.bgColors.none").getAttribute("aria-pressed")).toBe("true");
    expect(screen.getByLabelText("player.bgColors.black").getAttribute("aria-pressed")).toBe("false");
  });

  // The typeface is the phone's own: kept in its keystore, not sent to the profile.
  it("keeps the typeface on the device and shows it in the preview", async () => {
    store.get.mockResolvedValue("monospace");
    render(<SubtitleStyleSection style={DEFAULTS} onChange={onChange} />);
    await waitFor(() => expect(screen.getByLabelText("player.fonts.monospace").getAttribute("aria-pressed")).toBe("true"));
    fireEvent.click(screen.getByLabelText("player.fonts.serif"));
    expect(store.set).toHaveBeenCalledWith("evey-subtitle-font", "serif");
    expect(onChange).not.toHaveBeenCalled();
    expect(screen.getByTestId("subtitle-style-preview").getAttribute("style") ?? "").toContain("serif");
  });
});
