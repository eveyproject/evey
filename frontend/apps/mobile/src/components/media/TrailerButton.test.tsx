import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import React from "react";

vi.mock("react-native", () => ({
  Text: ({ children }: any) => React.createElement("span", null, children),
  Pressable: ({ children, accessibilityLabel }: any) => React.createElement("button", { "aria-label": accessibilityLabel }, children),
  Linking: { openURL: vi.fn() },
  StyleSheet: { hairlineWidth: 1 },
}));
vi.mock("@expo/vector-icons/Ionicons", () => ({ default: () => null }));
vi.mock("react-i18next", () => ({ useTranslation: () => ({ t: (k: string) => k }) }));
vi.mock("@evey/client", () => ({ trailerUrl: () => "https://example.com/t" }));
vi.mock("../../providers/ThemeProvider", () => ({ useTheme: () => ({ colors: {}, radii: { sm: 4 } }) }));

import { TrailerButton } from "./TrailerButton";

describe("TrailerButton", () => {
  it("numbers itself only when there are several", () => {
    const { rerender } = render(<TrailerButton trailer={{ key: "a" }} />);
    expect(screen.getByLabelText("media.detail.trailer")).toBeTruthy();
    rerender(<TrailerButton trailer={{ key: "a" }} position={2} />);
    expect(screen.getByLabelText("media.detail.trailer 2")).toBeTruthy();
  });
});
