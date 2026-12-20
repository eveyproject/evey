import React from "react";
import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";

function flat(style: unknown): Record<string, unknown> {
  if (Array.isArray(style)) return Object.assign({}, ...style.map(flat));
  return style && typeof style === "object" ? (style as Record<string, unknown>) : {};
}

// DOM doubles of the two primitives the renderer draws with. Anything else
// it imported from react-native would be undefined here and fail the render.
const platform = vi.hoisted(() => ({ OS: "android", Version: 36 as number }));
vi.mock("react-native", () => ({
  Platform: platform,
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
        "data-ratio": flat(style).aspectRatio,
        "data-height": flat(style).height,
        "data-justify": flat(style).justifyContent,
        "data-align": flat(style).alignItems,
        "data-fill": flat(style).position === "absolute" ? "yes" : undefined,
        "data-blend": flat(style).mixBlendMode,
      },
      children,
    ),
  Image: ({ testID, source, accessibilityLabel, resizeMode, style }: any) =>
    React.createElement("img", { "data-testid": testID, src: source?.uri, "data-auth": source?.headers?.Authorization, "data-fit": resizeMode, "data-width": flat(style).width, "data-fill": flat(style).position === "absolute" ? "yes" : undefined, alt: accessibilityLabel ?? "" }),
  TextInput: ({ testID, value, onChangeText, onSubmitEditing, editable, placeholder, accessibilityLabel, maxLength }: any) =>
    React.createElement("input", {
      "data-testid": testID,
      "aria-label": accessibilityLabel,
      value,
      placeholder,
      maxLength,
      disabled: editable === false,
      onChange: (e: any) => onChangeText?.(e.target.value),
      onKeyDown: (e: any) => (e.key === "Enter" ? onSubmitEditing?.() : undefined),
    }),
  Text: ({ children, testID, style, accessibilityRole }: any) =>
    React.createElement("span", { "data-testid": testID, role: accessibilityRole === "header" ? "heading" : undefined, "data-color": flat(style).color, "data-size": flat(style).fontSize, "data-weight": flat(style).fontWeight }, children),
  StyleSheet: { create: (s: any) => s, hairlineWidth: 1, absoluteFill: { position: "absolute", top: 0, right: 0, bottom: 0, left: 0 } },
}));

import { sanitizeSduiDocument, type SduiAction } from "../sdui/schema";
import { SduiView, type SduiColors, type SduiPressableProps, type SduiVideoProps } from "./SduiView";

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
function pressable({ kind, label, selected, disabled, onPress, children }: SduiPressableProps) {
  return (
    <button type="button" data-kind={kind} data-selected={selected === undefined ? undefined : String(selected)} aria-label={label} disabled={disabled} onClick={onPress}>
      {children}
    </button>
  );
}

// The app's video player and its way to a plugin's file.
function video({ source, poster, alt }: SduiVideoProps) {
  return <div data-testid="app-video" data-src={source.uri} data-auth={source.headers?.Authorization} data-poster={poster?.uri} aria-label={alt} />;
}
const resolveAsset = (src: string, rev: string) => ({ uri: `http://evey.test/assets/${src}${rev ? `?v=${rev}` : ""}`, headers: { Authorization: "Bearer token" } });

function mount(input: unknown, busy = false, wide = false, frameHeight?: number) {
  const onNavigate = vi.fn<(to: string) => void>();
  const onAction = vi.fn<(action: SduiAction | null, values?: Record<string, string>) => void>();
  const view = render(
    <SduiView
      doc={sanitizeSduiDocument(input)}
      colors={colors}
      fontSizes={{ body: 18, small: 16 }}
      busy={busy}
      onNavigate={onNavigate}
      onAction={onAction}
      resolveAsset={resolveAsset}
      renderVideo={video}
      renderPressable={pressable}
      wide={wide}
      frameHeight={frameHeight}
    />,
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

const sky = {
  nodes: [
    {
      type: "layers",
      ratio: "3:1",
      layers: [
        { anchor: "fill", child: { type: "video", src: "sky/clear-day.mp4", poster: "sky/clear-day.jpg", alt: "Clear" } },
        { anchor: "top-end", child: { type: "image", src: "sun.png", alt: "Sun", size: "lg" } },
        { anchor: "start", child: { type: "text", value: "7 °C", size: "xl", weight: "regular" } },
        { anchor: "bottom-start", child: { type: "text", value: "Clear", tone: "warn" } },
      ],
    },
  ],
};

describe("SduiView - pictures and layers", () => {
  it("hands the video to the app's player, with where to fetch it and its poster", () => {
    mount(sky);
    const player = screen.getByTestId("app-video");
    expect(player.getAttribute("data-src")).toBe("http://evey.test/assets/sky/clear-day.mp4");
    expect(player.getAttribute("data-poster")).toBe("http://evey.test/assets/sky/clear-day.jpg");
    expect(player.getAttribute("data-auth")).toBe("Bearer token");
    expect(player.getAttribute("aria-label")).toBe("Clear");
  });

  it("hands an overlay to the app's player in screen, without a poster, and draws none outside a picture", () => {
    mount({ nodes: [
      { type: "layers", ratio: "32:9", layers: [
        { anchor: "fill", child: { type: "video", src: "sky/rain-day.mp4", poster: "sky/rain-day.jpg" } },
        { anchor: "fill", child: { type: "overlay", src: "fx/rain.mp4" } },
      ] },
    ] });
    const overlay = screen.getByTestId("sdui-overlay");
    expect(overlay.getAttribute("data-blend")).toBe("screen");
    const player = overlay.querySelector('[data-testid="app-video"]')!;
    expect([player.getAttribute("data-src"), player.getAttribute("data-poster")]).toEqual(["http://evey.test/assets/fx/rain.mp4", null]);
  });

  it("draws no overlay on an Android that cannot blend a view, the picture shows alone", () => {
    platform.Version = 28;
    try {
      mount({
        nodes: [{ type: "layers", ratio: "32:9", layers: [
          { anchor: "fill", child: { type: "video", src: "sky/rain-day.mp4", poster: "sky/rain-day.jpg" } },
          { anchor: "fill", child: { type: "overlay", src: "fx/rain.mp4" } },
        ] }],
      });
      expect(screen.queryByTestId("sdui-overlay")).toBeNull();
      expect(screen.getAllByTestId("app-video")).toHaveLength(1);
    } finally {
      platform.Version = 36;
    }
  });

  it("draws nothing for an overlay outside a picture", () => {
    mount({ nodes: [{ type: "overlay", src: "fx/rain.mp4" }] });
    expect(screen.queryByTestId("sdui-overlay")).toBeNull();
  });

  it("draws an image from the Evey server as the viewer, never from an address", () => {
    mount({
      nodes: [
        { type: "image", src: "moon/8.png", alt: "Full moon", rev: "r2", fit: "cover", size: "md" },
        { type: "image", src: "https://example.org/track.png" },
        { type: "image", src: "../secrets.png" },
        { type: "video", src: "https://example.org/film.mp4" },
      ],
    });
    const images = screen.getAllByTestId("sdui-image");
    expect(images).toHaveLength(1);
    expect(images[0].getAttribute("src")).toBe("http://evey.test/assets/moon/8.png?v=r2");
    expect(images[0].getAttribute("data-auth")).toBe("Bearer token");
    expect(images[0].getAttribute("data-fit")).toBe("cover");
    expect(images[0].getAttribute("alt")).toBe("Full moon");
    // md is six body font sizes wide.
    expect(images[0].getAttribute("data-width")).toBe("108");
    expect(screen.queryByTestId("app-video")).toBeNull();
  });

  it("frames the layers in the asked ratio, the background filling it", () => {
    mount(sky);
    const frame = screen.getByTestId("sdui-layers");
    expect(Number(frame.getAttribute("data-ratio"))).toBe(3);
    expect(frame.children).toHaveLength(4);
    expect(screen.getByTestId("sdui-video").getAttribute("data-fill")).toBe("yes");
  });

  it("gives a frame the height its slot gives a plugin, whatever its ratio", () => {
    mount(sky, false, false, 216);
    const frame = screen.getByTestId("sdui-layers");
    expect([frame.getAttribute("data-height"), frame.getAttribute("data-ratio")]).toEqual(["216", null]);
  });

  it("places each layer by its anchor", () => {
    mount(sky);
    const layers = [...screen.getByTestId("sdui-layers").children].slice(1);
    expect(layers.map((l) => [l.getAttribute("data-justify"), l.getAttribute("data-align")])).toEqual([
      ["flex-start", "flex-end"], // top-end
      ["center", "flex-start"], // start
      ["flex-end", "flex-start"], // bottom-start
    ]);
  });

  it("stands the layers sharing an anchor one under the other, and draws a bold text bold", () => {
    mount({ version: 1, nodes: [{ type: "layers", ratio: "32:9", layers: [
      { anchor: "fill", child: { type: "image", src: "sky.jpg" } },
      { anchor: "top-end", child: { type: "text", value: "10°C", size: "xl", weight: "bold" } },
      { anchor: "top-end", child: { type: "text", value: "PARIS · CLEAR", size: "sm" } },
    ] }] });
    const corners = [...screen.getByTestId("sdui-layers").children].slice(1);
    expect(corners).toHaveLength(1);
    expect([...corners[0].children].map((t) => [t.textContent, t.getAttribute("data-weight")])).toEqual([
      ["10°C", "600"],
      ["PARIS · CLEAR", null],
    ]);
  });

  it("draws text over a picture light, in its size, and keeps a tone the plugin asked for", () => {
    mount(sky);
    const temp = screen.getByText("7 °C");
    expect(temp.getAttribute("data-color")).toBe("#ffffff");
    expect(Number(temp.getAttribute("data-size"))).toBeCloseTo(18 * 2.6);
    expect(screen.getByText("Clear").getAttribute("data-color")).toBe("warning");
  });

  it("sizes a text by the app's font, a forged size ignored", () => {
    mount({ nodes: [{ type: "text", value: "small", size: "sm", weight: "regular" }, { type: "text", value: "large", size: "lg", weight: "regular" }, { type: "text", value: "forged", size: "999px" }] });
    expect(Number(screen.getByText("small").getAttribute("data-size"))).toBeCloseTo(15.3);
    expect(Number(screen.getByText("large").getAttribute("data-size"))).toBe(27);
    expect(Number(screen.getByText("forged").getAttribute("data-size"))).toBe(18);
  });
});

const picker = {
  nodes: [
    { type: "input", name: "q", label: "Change city", placeholder: "City name", value: "Par", submit: "Search", action: { type: "invoke", name: "search" } },
    {
      type: "options",
      label: "Choose a city",
      items: [
        { label: "Springfield", detail: "Missouri, United States", action: { type: "invoke", name: "city", params: { lat: "37.2" } } },
        { label: "Springfield", detail: "Illinois, United States", selected: true, action: { type: "invoke", name: "city", params: { lat: "39.8" } } },
        { label: "Elsewhere", action: { type: "open", url: "https://example.org" } },
      ],
    },
  ],
};

describe("SduiView - a grid on a wide screen", () => {
  const panel = (title: string) => ({ type: "panel", title, children: [] });
  const shape = () => [...screen.getByTestId("sdui-root").children].map((c) => (c.getAttribute("data-testid") === "sdui-row" ? `row:${c.children.length}` : "node"));

  it("stacks a grid on a narrow screen, like any document", () => {
    mount({ layout: "grid", nodes: [...sky.nodes, panel("a"), panel("b")] });
    expect(screen.queryByTestId("sdui-row")).toBeNull();
    expect(screen.getByTestId("sdui-root").childElementCount).toBe(3);
  });

  it("puts the nodes side by side on a wide one, the frame on a row of its own", () => {
    mount({ layout: "grid", nodes: [panel("before"), ...sky.nodes, panel("a"), panel("b")] }, false, true);
    expect(shape()).toEqual(["row:1", "node", "row:2"]);
  });

  it("starts a new row past three columns", () => {
    mount({ layout: "grid", nodes: [panel("a"), panel("b"), panel("c"), panel("d")] }, false, true);
    expect(shape()).toEqual(["row:3", "row:1"]);
  });

  it("stacks a document that did not ask for a grid, however wide the screen", () => {
    mount({ nodes: [panel("a"), panel("b")] }, false, true);
    expect(screen.queryByTestId("sdui-row")).toBeNull();
  });
});

describe("SduiView - typing and choosing", () => {
  it("sends what was typed with the input's action, under the input's name", () => {
    const { onAction } = mount(picker);
    const field = screen.getByTestId("sdui-input-field") as HTMLInputElement;
    expect(field.value).toBe("Par");
    expect(field.getAttribute("aria-label")).toBe("Change city");
    expect(field.maxLength).toBe(100);
    fireEvent.change(field, { target: { value: "Paris" } });
    fireEvent.click(screen.getByRole("button", { name: "Search" }));
    expect(onAction.mock.calls).toEqual([[{ type: "invoke", name: "search", params: {} }, { q: "Paris" }]]);
  });

  it("submits from the keyboard's own key too", () => {
    const { onAction } = mount(picker);
    const field = screen.getByTestId("sdui-input-field");
    fireEvent.change(field, { target: { value: "Lyon" } });
    fireEvent.keyDown(field, { key: "Enter" });
    expect(onAction).toHaveBeenCalledWith({ type: "invoke", name: "search", params: {} }, { q: "Lyon" });
  });

  it("makes the submit a stop for the app's pressable", () => {
    mount(picker);
    expect(screen.getByRole("button", { name: "Search" }).getAttribute("data-kind")).toBe("button");
  });

  it("draws an input without a usable action disabled, and holds it while an action is on its way", () => {
    const dead = mount({ nodes: [{ type: "input", name: "q", label: "City", submit: "Go", action: { type: "navigate", to: "/search" } }] });
    expect((screen.getByTestId("sdui-input-field") as HTMLInputElement).disabled).toBe(true);
    expect((screen.getByRole("button", { name: "Go" }) as HTMLButtonElement).disabled).toBe(true);
    dead.unmount();

    const busy = mount(picker, true);
    const field = screen.getByTestId("sdui-input-field") as HTMLInputElement;
    expect(field.disabled).toBe(true);
    fireEvent.keyDown(field, { key: "Enter" });
    expect(busy.onAction).not.toHaveBeenCalled();
  });

  it("makes each option a stop that says its detail and whether it is the chosen one", () => {
    mount(picker);
    const options = screen.getAllByRole("button").filter((b) => b.getAttribute("data-kind") === "option");
    expect(options.map((o) => [o.getAttribute("aria-label"), o.getAttribute("data-selected")])).toEqual([
      ["Springfield, Missouri, United States", "false"],
      ["Springfield, Illinois, United States", "true"],
      ["Elsewhere", "false"],
    ]);
    expect(screen.getByRole("radiogroup").getAttribute("aria-label")).toBe("Choose a city");
  });

  it("runs the action of the option that is pressed, and none for one it does not understand", () => {
    const { onAction } = mount(picker);
    fireEvent.click(screen.getByLabelText("Springfield, Missouri, United States"));
    expect(onAction.mock.calls).toEqual([[{ type: "invoke", name: "city", params: { lat: "37.2" } }]]);
    expect((screen.getByLabelText("Elsewhere") as HTMLButtonElement).disabled).toBe(true);
  });
});
