import { describe, it, expect, vi } from "vitest";
import { render, fireEvent, screen } from "@testing-library/react";
import React from "react";

let tvHandler: ((event: { eventType: string }) => void) | null = null;
vi.mock("react-native", () => ({
  useTVEventHandler: (handler: (event: { eventType: string }) => void) => {
    tvHandler = handler;
  },
  View: ({ children, ...p }: any) => React.createElement("div", p, children),
  Pressable: ({ children, onPress, accessibilityLabel, hasTVPreferredFocus, ...p }: any) =>
    React.createElement(
      "button",
      {
        onClick: onPress,
        "aria-label": accessibilityLabel,
        "data-tv-preferred-focus": hasTVPreferredFocus ? "true" : undefined,
        ...p,
      },
      children,
    ),
  StyleSheet: { create: (s: any) => s },
}));

vi.mock("@expo/vector-icons/Ionicons", () => ({
  default: (props: any) => React.createElement("span", { "data-testid": `icon-${props.name}` }),
}));

vi.mock("../providers/ThemeProvider", () => ({
  useTheme: () => ({
    colors: { surface: "#111", border: "#333", accent: "#f00" },
  }),
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

const refocusMock = vi.fn();
const ORIGIN = { requestTVFocus: () => {} };
vi.mock("../lib/focusMemory", () => ({
  rememberedFocus: () => ORIGIN,
  refocus: (target: unknown) => refocusMock(target),
}));

import { HomeShortcutButton } from "./HomeShortcutButton";

describe("HomeShortcutButton", () => {
  it("calls onPress when activated", () => {
    const onPress = vi.fn();
    render(<HomeShortcutButton onPress={onPress} />);
    fireEvent.click(screen.getByLabelText("common.nav.home"));
    expect(onPress).toHaveBeenCalledTimes(1);
  });

  it("never claims the initial TV focus - the underlying screen owns it", () => {
    render(<HomeShortcutButton onPress={vi.fn()} />);
    const button = screen.getByLabelText("common.nav.home");
    expect(button.getAttribute("data-tv-preferred-focus")).not.toBe("true");
  });

  it("sends UP and RIGHT back to the element left, while it holds the focus and only then", () => {
    render(<HomeShortcutButton onPress={vi.fn()} />);
    tvHandler?.({ eventType: "right" });
    expect(refocusMock).not.toHaveBeenCalled();
    fireEvent.focus(screen.getByLabelText("common.nav.home"));
    tvHandler?.({ eventType: "left" });
    expect(refocusMock).not.toHaveBeenCalled();
    tvHandler?.({ eventType: "right" });
    tvHandler?.({ eventType: "up" });
    expect(refocusMock).toHaveBeenCalledTimes(2);
    expect(refocusMock).toHaveBeenLastCalledWith(ORIGIN);
    fireEvent.blur(screen.getByLabelText("common.nav.home"));
    tvHandler?.({ eventType: "right" });
    expect(refocusMock).toHaveBeenCalledTimes(2);
  });
});
