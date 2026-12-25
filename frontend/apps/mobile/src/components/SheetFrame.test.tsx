import { describe, it, expect, vi, beforeEach } from "vitest";
import { act, fireEvent, render, screen } from "@testing-library/react";
import React from "react";

const env = vi.hoisted(() => ({ window: { width: 400, height: 900 }, keyboard: {} as Record<string, (e?: any) => void> }));
function div(testid?: string) {
  return ({ children, style }: any) =>
    React.createElement("div", { "data-testid": testid, "data-style": JSON.stringify(Object.assign({}, ...[style].flat(5).filter(Boolean))) }, children);
}
vi.mock("react-native", () => ({
  Platform: { OS: "android" },
  useWindowDimensions: () => env.window,
  Keyboard: { addListener: (name: string, cb: (e?: any) => void) => { env.keyboard[name] = cb; return { remove: () => {} }; } },
  View: div(),
  Text: div(),
  ScrollView: div("scroll"),
  Pressable: ({ onPress, accessibilityLabel }: any) => React.createElement("button", { onClick: onPress, "aria-label": accessibilityLabel }),
  StyleSheet: { create: (s: any) => s, hairlineWidth: 1, absoluteFill: {} },
}));
vi.mock("react-native-safe-area-context", () => ({ useSafeAreaInsets: () => ({ top: 24, bottom: 16, left: 52, right: 0 }) }));
vi.mock("react-i18next", () => ({ useTranslation: () => ({ t: (k: string, f?: string) => f ?? k }) }));
vi.mock("../providers/ThemeProvider", () => ({ useTheme: () => ({ colors: {} }) }));

import { SheetFrame } from "./SheetFrame";

const Box = div("box");
const show = (props: object = {}) => {
  const onClose = vi.fn();
  const { container } = render(<SheetFrame onClose={onClose} title="Title" footer="Save" Box={Box} {...props}>rows</SheetFrame>);
  const style = (el: Element) => JSON.parse(el.getAttribute("data-style")!);
  return { onClose, frame: () => style(container.firstElementChild!), box: () => style(screen.getByTestId("box")) };
};

describe("SheetFrame", () => {
  beforeEach(() => { env.window = { width: 400, height: 900 }; });

  it("stays inside the insets and gives a landscape window all its height", () => {
    env.window = { width: 900, height: 400 };
    const s = show();
    expect(s.frame()).toMatchObject({ paddingTop: 32, paddingLeft: 52, paddingBottom: 0 });
    expect(s.box()).toMatchObject({ maxHeight: "100%", paddingBottom: 28 });
  });

  it("moves above the keyboard, navigation bar included, and comes back", () => {
    const s = show();
    expect(s.box().maxHeight).toBe("85%");
    act(() => env.keyboard.keyboardDidShow({ endCoordinates: { height: 300 } }));
    expect(s.frame().paddingBottom).toBe(316);
    expect(s.box()).toMatchObject({ maxHeight: "100%", paddingBottom: 12 });
    act(() => env.keyboard.keyboardDidHide());
    expect(s.frame().paddingBottom).toBe(0);
  });

  it("keeps the title and the actions out of the scrolling part", () => {
    show();
    expect(screen.getByTestId("scroll").textContent).toBe("rows");
    expect(screen.getByTestId("box").textContent).toBe("TitlerowsSave");
  });

  it("closes from the backdrop", () => {
    const s = show();
    fireEvent.click(screen.getByLabelText("Close"));
    expect(s.onClose).toHaveBeenCalledOnce();
  });
});
