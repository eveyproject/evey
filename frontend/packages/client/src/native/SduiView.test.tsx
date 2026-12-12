import React from "react";
import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";

function flat(style: unknown): Record<string, unknown> {
  if (Array.isArray(style)) return Object.assign({}, ...style.map(flat));
  return style && typeof style === "object" ? (style as Record<string, unknown>) : {};
}

// DOM doubles of the two primitives the renderer draws with. Anything else
// it imported from react-native would be undefined here and fail the render.
vi.mock("react-native", () => ({
  View: ({ children, testID, style, accessibilityRole, accessibilityLabel, accessibilityValue }: any) =>
    React.createElement(
      "div",
      {
        "data-testid": testID,
        role: accessibilityRole,
        "aria-label": accessibilityLabel,
        "aria-valuenow": accessibilityValue?.now,
        "aria-valuemax": accessibilityValue?.max,
        "data-width": flat(style).width,
        "data-opacity": flat(style).opacity,
      },
      children,
    ),
  Text: ({ children, testID, style, accessibilityRole }: any) =>
    React.createElement("span", { "data-testid": testID, role: accessibilityRole === "header" ? "heading" : undefined, "data-color": flat(style).color, "data-size": flat(style).fontSize }, children),
  StyleSheet: { create: (s: any) => s, hairlineWidth: 1 },
}));

import { sanitizeSduiDocument, type SduiAction } from "../sdui/schema";
import { SduiView, type SduiColors, type SduiPressableProps } from "./SduiView";

const colors: SduiColors = {
  text: "text",
  textMuted: "muted",
  accent: "accent",
  success: "success",
  warning: "warning",
  surface: "surface",
  surfaceRaised: "raised",
  border: "border",
};

// The app's pressable, as the phone and the television each provide one.
function pressable({ kind, label, disabled, onPress, children }: SduiPressableProps) {
  return (
    <button type="button" data-kind={kind} aria-label={label} disabled={disabled} onClick={onPress}>
      {children}
    </button>
  );
}

function mount(input: unknown, busy = false) {
  const onNavigate = vi.fn<(to: string) => void>();
  const onAction = vi.fn<(action: SduiAction | null) => void>();
  const view = render(
    <SduiView doc={sanitizeSduiDocument(input)} colors={colors} fontSizes={{ body: 18, small: 16 }} busy={busy} onNavigate={onNavigate} onAction={onAction} renderPressable={pressable} />,
  );
  return { ...view, onNavigate, onAction };
}

const everyNode = {
  version: 1,
  nodes: [
    {
      type: "panel",
      title: "Library",
      subtitle: "today",
      children: [
        { type: "text", value: "Hello", tone: "accent" },
        { type: "kv", pairs: [{ k: "Films", v: "12", tone: "ok" }] },
        { type: "table", columns: ["Title", "Year"], rows: [{ cells: ["Alpha", "2020"], tone: "warn", to: "/media/m1" }, { cells: ["Beta", "2021"] }] },
        { type: "statBar", items: [{ label: "Seen", value: 3, max: 12 }] },
        { type: "link", label: "Open library", to: "/library/lib1", tone: "muted" },
        { type: "button", label: "Reload", action: { type: "refresh" } },
      ],
    },
  ],
};

describe("SduiView (React Native renderer)", () => {
  it("draws every node type of the schema", () => {
    mount(everyNode);
    for (const id of ["sdui-root", "sdui-panel", "sdui-text", "sdui-kv", "sdui-table", "sdui-statBar", "sdui-link", "sdui-button"]) {
      expect(screen.getByTestId(id)).toBeTruthy();
    }
    expect(screen.getByRole("heading").textContent).toBe("Library");
    expect(screen.getByText("today")).toBeTruthy();
    expect(screen.getByText("Films")).toBeTruthy();
    expect(screen.getByText("12").getAttribute("data-color")).toBe("success");
    expect(screen.getByText("Year")).toBeTruthy();
    expect(screen.getByText("Beta")).toBeTruthy();
  });

  it("paints a tone with the theme's colour, never one the plugin names", () => {
    mount({ nodes: [{ type: "text", value: "a", tone: "accent" }, { type: "text", value: "b", tone: "warn" }, { type: "text", value: "c", tone: "#ff0000" }] });
    expect(screen.getByText("a").getAttribute("data-color")).toBe("accent");
    expect(screen.getByText("b").getAttribute("data-color")).toBe("warning");
    expect(screen.getByText("c").getAttribute("data-color")).toBe("text");
  });

  it("uses the font sizes the app gives it", () => {
    mount({ nodes: [{ type: "text", value: "body" }, { type: "kv", pairs: [{ k: "small", v: "v" }] }] });
    expect(screen.getByText("body").getAttribute("data-size")).toBe("18");
    expect(screen.getByText("small").getAttribute("data-size")).toBe("16");
  });

  it("makes a link, a navigable row and a button pressable, and nothing else", () => {
    mount(everyNode);
    const pressables = screen.getAllByRole("button");
    expect(pressables.map((b) => [b.getAttribute("data-kind"), b.getAttribute("aria-label")])).toEqual([
      ["row", "Alpha, 2020"],
      ["link", "Open library"],
      ["button", "Reload"],
    ]);
  });

  it("gives the app nothing to focus in a document with nothing to press", () => {
    mount({ nodes: [{ type: "panel", title: "Read only", children: [{ type: "text", value: "x" }, { type: "table", columns: ["a"], rows: [{ cells: ["b"] }] }, { type: "link", label: "dead", to: "https://example.org" }] }] });
    expect(screen.queryAllByRole("button")).toEqual([]);
    expect(screen.getByText("dead")).toBeTruthy();
  });

  it("follows a link and a row through the app's router", () => {
    const { onNavigate } = mount(everyNode);
    fireEvent.click(screen.getByLabelText("Open library"));
    fireEvent.click(screen.getByLabelText("Alpha, 2020"));
    expect(onNavigate.mock.calls).toEqual([["/library/lib1"], ["/media/m1"]]);
  });

  it("hands a pressed button's action to the app", () => {
    const invoke = { type: "invoke", name: "rate", params: { stars: "4" } };
    const { onAction } = mount({ nodes: [{ type: "button", label: "Rate", action: invoke }, { type: "button", label: "Go", action: { type: "navigate", to: "/media/m1" } }] });
    fireEvent.click(screen.getByLabelText("Rate"));
    fireEvent.click(screen.getByLabelText("Go"));
    expect(onAction.mock.calls).toEqual([[invoke], [{ type: "navigate", to: "/media/m1" }]]);
  });

  it("draws a button whose action it does not understand, disabled", () => {
    const { onAction } = mount({ nodes: [{ type: "button", label: "Open site", action: { type: "open", url: "https://example.org" } }] });
    const button = screen.getByLabelText("Open site") as HTMLButtonElement;
    expect(button.disabled).toBe(true);
    fireEvent.click(button);
    expect(onAction).not.toHaveBeenCalled();
  });

  it("holds the buttons while an action is on its way, not the links", () => {
    mount(everyNode, true);
    expect((screen.getByLabelText("Reload") as HTMLButtonElement).disabled).toBe(true);
    expect((screen.getByLabelText("Open library") as HTMLButtonElement).disabled).toBe(false);
  });

  it("fills a stat bar in proportion, and no further than full", () => {
    mount({ nodes: [{ type: "statBar", items: [{ label: "Quarter", value: 3, max: 12 }, { label: "Over", value: 30, max: 12 }, { label: "Under", value: -4, max: 12 }] }] });
    const bars = screen.getAllByRole("progressbar");
    expect(bars.map((b) => b.getAttribute("aria-valuenow"))).toEqual(["3", "12", "0"]);
    const fills = bars.map((b) => (b.firstElementChild as HTMLElement).getAttribute("data-width"));
    expect(fills).toEqual(["25%", "100%", "0%"]);
  });

  it("draws markup a plugin sends as text", () => {
    const { container } = mount({ nodes: [{ type: "text", value: "<script>alert(1)</script>" }, { type: "panel", title: "<img src=x onerror=alert(1)>" }] });
    expect(container.querySelector("script")).toBeNull();
    expect(container.querySelector("img")).toBeNull();
    expect(container.textContent).toContain("<script>alert(1)</script>");
  });

  it("draws nothing for an empty document", () => {
    mount({ version: 2, nodes: [{ type: "text", value: "from the future" }] });
    expect(screen.getByTestId("sdui-root").childElementCount).toBe(0);
  });
});
