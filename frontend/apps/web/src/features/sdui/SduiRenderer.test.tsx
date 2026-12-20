import { render, fireEvent, screen } from "@testing-library/react";
import { describe, it, expect, vi } from "vitest";
import { sanitizeSduiDocument, SDUI_NODE_TYPES, type SduiAction } from "@evey/client";
import { SduiRenderer } from "./SduiRenderer";

// The pictures are fetched by sduiAssets (SduiRenderer.media.test.tsx); here
// every one is in view and already there.
vi.mock("./sduiAssets", () => ({
  useOnScreen: () => ({ ref: { current: null }, visible: true, seen: true }),
  useSduiAsset: (path: string) => (path ? `blob:${path}` : null),
}));

function renderDoc(input: unknown, busy = false) {
  const onNavigate = vi.fn<(to: string) => void>();
  const onAction = vi.fn<(action: SduiAction | null) => void>();
  const view = render(<SduiRenderer doc={sanitizeSduiDocument(input)} onNavigate={onNavigate} onAction={onAction} assetPath={(src, rev) => `/assets/${src}?v=${rev}`} busy={busy} />);
  return { ...view, onNavigate, onAction };
}

const everyNode = {
  version: 1,
  nodes: [
    {
      type: "layers",
      layers: [
        { anchor: "fill", child: { type: "video", src: "sky/clear-day.mp4", poster: "sky/clear-day.jpg" } },
        { anchor: "fill", child: { type: "overlay", src: "fx/rain.mp4" } },
        { anchor: "top-end", child: { type: "image", src: "sun.png", alt: "Sun" } },
      ],
    },
    { type: "input", name: "q", label: "City", action: { type: "invoke", name: "search" } },
    { type: "options", label: "Unit", items: [{ label: "Celsius", selected: true, action: { type: "invoke", name: "units", params: { value: "celsius" } } }] },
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

describe("SduiRenderer (web)", () => {
  it("draws every node type of the schema", () => {
    const { container } = renderDoc(everyNode);
    for (const type of SDUI_NODE_TYPES) {
      expect(container.querySelector(`[data-sdui-node="${type}"]`), type).not.toBeNull();
    }
    expect(screen.getByText("Library")).toBeTruthy();
    expect(screen.getByText("today")).toBeTruthy();
    expect(screen.getByText("Films")).toBeTruthy();
    expect(screen.getByText("Beta")).toBeTruthy();
    expect(screen.getByRole("progressbar", { name: "Seen" }).getAttribute("aria-valuenow")).toBe("3");
  });

  it("stacks by default and lays a grid out when the document asks", () => {
    const stack = renderDoc({ nodes: [{ type: "text", value: "x" }] });
    expect(stack.container.querySelector("[data-sdui-root]")!.className).toContain("flex-col");
    const grid = renderDoc({ layout: "grid", nodes: [{ type: "text", value: "x" }] });
    expect(grid.container.querySelector("[data-sdui-root] > [data-sdui-row]")!.className).toContain("grid");
  });

  it("keeps a real href on a link and a navigable row, and hands the click to the router", () => {
    const { onNavigate } = renderDoc(everyNode);
    const link = screen.getByText("Open library").closest("a")!;
    const row = screen.getByText("Alpha").closest("a")!;
    expect(link.getAttribute("href")).toBe("/library/lib1");
    expect(row.getAttribute("href")).toBe("/media/m1");
    expect(screen.getByText("Beta").closest("a")).toBeNull();

    fireEvent.click(link);
    fireEvent.click(row);
    expect(onNavigate.mock.calls).toEqual([["/library/lib1"], ["/media/m1"]]);
  });

  it("leaves a modified click to the browser (new tab)", () => {
    const { onNavigate } = renderDoc(everyNode);
    fireEvent.click(screen.getByText("Open library").closest("a")!, { ctrlKey: true });
    fireEvent.click(screen.getByText("Open library").closest("a")!, { metaKey: true });
    expect(onNavigate).not.toHaveBeenCalled();
  });

  it("hands a pressed button's refresh or invoke action to the host", () => {
    const invoke = { type: "invoke", name: "rate", params: { stars: "4" } };
    const { onAction } = renderDoc({ nodes: [{ type: "button", label: "Rate", action: invoke }, { type: "button", label: "Reload", action: { type: "refresh" } }] });
    fireEvent.click(screen.getByRole("button", { name: "Rate" }));
    fireEvent.click(screen.getByRole("button", { name: "Reload" }));
    expect(onAction.mock.calls).toEqual([[invoke], [{ type: "refresh" }]]);
  });

  it("draws a navigate button as a link the router follows", () => {
    const { onNavigate, onAction } = renderDoc({ nodes: [{ type: "button", label: "Details", action: { type: "navigate", to: "/media/m9" } }] });
    const anchor = screen.getByText("Details").closest("a")!;
    expect(anchor.getAttribute("href")).toBe("/media/m9");
    fireEvent.click(anchor);
    expect(onNavigate).toHaveBeenCalledWith("/media/m9");
    expect(onAction).not.toHaveBeenCalled();
  });

  it("draws a button whose action it does not understand, disabled", () => {
    const { onAction } = renderDoc({ nodes: [{ type: "button", label: "Open site", action: { type: "open", url: "https://example.org" } }] });
    const button = screen.getByRole("button", { name: "Open site" }) as HTMLButtonElement;
    expect(button.disabled).toBe(true);
    fireEvent.click(button);
    expect(onAction).not.toHaveBeenCalled();
  });

  it("holds the buttons while an action is on its way", () => {
    const { container } = renderDoc(everyNode, true);
    expect((screen.getByRole("button", { name: "Reload" }) as HTMLButtonElement).disabled).toBe(true);
    expect(container.querySelector("[data-sdui-root]")!.getAttribute("aria-busy")).toBe("true");
  });

  it("replaces an unknown node by its fallback, and drops one without", () => {
    const { container } = renderDoc({
      nodes: [
        { type: "carousel", items: [1, 2], fallback: { type: "text", value: "3 posters" } },
        { type: "hologram" },
        { type: "text", value: "after" },
      ],
    });
    expect(screen.getByText("3 posters")).toBeTruthy();
    expect(screen.getByText("after")).toBeTruthy();
    expect(container.querySelectorAll("[data-sdui-node]")).toHaveLength(2);
  });

  it("draws nothing of a document of another schema version", () => {
    const { container } = renderDoc({ version: 2, nodes: [{ type: "text", value: "from the future" }] });
    expect(container.querySelector("[data-sdui-root]")!.childElementCount).toBe(0);
  });
});

describe("SduiRenderer (web) - adversarial", () => {
  it("renders injected HTML/JS as inert text, never as markup (XSS)", () => {
    const { container } = renderDoc({
      nodes: [
        { type: "text", value: "<script>alert(1)</script>" },
        { type: "table", columns: ["<b>col</b>"], rows: [{ cells: ['<img src=x onerror="alert(1)">', "y"] }] },
        { type: "panel", title: "<svg onload=alert(1)>", children: [{ type: "text", value: "<iframe src=javascript:alert(1)>" }] },
        { type: "button", label: "<a href=javascript:alert(1)>x</a>", action: { type: "refresh" } },
      ],
    });
    expect(container.querySelector("script")).toBeNull();
    expect(container.querySelector("img")).toBeNull();
    expect(container.querySelector("svg")).toBeNull();
    expect(container.querySelector("iframe")).toBeNull();
    expect(container.querySelector("[onerror]")).toBeNull();
    expect(container.querySelector("[onload]")).toBeNull();
    expect(container.querySelector("a")).toBeNull();
    expect(container.textContent).toContain("<script>alert(1)</script>");
    expect(container.textContent).toContain('<img src=x onerror="alert(1)">');
  });

  it("never gives an unsafe target an href", () => {
    const { container, onNavigate } = renderDoc({
      nodes: [
        { type: "link", label: "ext", to: "https://example.org" },
        { type: "link", label: "js", to: "javascript:alert(1)" },
        { type: "link", label: "proto", to: "//example.org/x" },
        { type: "link", label: "trav", to: "/media/../../etc/passwd" },
        { type: "link", label: "admin", to: "/admin/users" },
        { type: "button", label: "btn", action: { type: "navigate", to: "javascript:alert(1)" } },
        { type: "table", columns: ["t"], rows: [{ cells: ["row"], to: "javascript:alert(1)" }] },
      ],
    });
    expect(container.querySelectorAll("a")).toHaveLength(0);
    for (const label of ["ext", "js", "proto", "trav", "admin", "row"]) fireEvent.click(screen.getByText(label));
    expect(onNavigate).not.toHaveBeenCalled();
    expect((screen.getByRole("button", { name: "btn" }) as HTMLButtonElement).disabled).toBe(true);
  });

  it("maps a forged tone to the default class (no CSS injection)", () => {
    renderDoc({ nodes: [{ type: "text", value: "x", tone: "url(javascript:alert(1))" }] });
    const p = screen.getByText("x");
    expect(p.className).toContain("text-[var(--text)]");
    expect(p.getAttribute("style")).toBeNull();
  });

  it("never throws on garbage input", () => {
    const garbage: unknown[] = [null, undefined, 42, "str", [], true, { nodes: "nope" }, { nodes: [null, 1, "x", {}] }];
    for (const g of garbage) expect(() => renderDoc(g)).not.toThrow();
  });
});
