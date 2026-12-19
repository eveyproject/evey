import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { sanitizeSduiDocument, sduiAssetPath, type SduiAction, type SduiNode } from "@evey/client";

vi.mock("@evey/api", () => ({ eveyFetchRaw: vi.fn() }));

import { eveyFetchRaw } from "@evey/api";
import { useAuthStore } from "@evey/store";
import { SduiRenderer } from "./SduiRenderer";
import { _resetSduiAssets } from "./sduiAssets";

const fetchMock = eveyFetchRaw as unknown as ReturnType<typeof vi.fn>;

// A viewport the test moves: every observed element is out of view until
// scrollIntoView(), and leaves again with scrollAway().
let observers: { cb: IntersectionObserverCallback; els: Element[] }[] = [];
function intersect(on: boolean) {
  act(() => {
    for (const o of observers) o.cb(o.els.map((target) => ({ isIntersecting: on, target }) as IntersectionObserverEntry), {} as IntersectionObserver);
  });
}
const scrollIntoView = () => intersect(true);
const scrollAway = () => intersect(false);

let reducedMotion = false;
const play = vi.fn(() => Promise.resolve());
const pause = vi.fn();

beforeEach(() => {
  observers = [];
  reducedMotion = false;
  _resetSduiAssets();
  fetchMock.mockReset();
  fetchMock.mockImplementation(async () => new Response(new Blob(["bytes"]), { status: 200 }));
  play.mockClear();
  pause.mockClear();
  vi.stubGlobal(
    "IntersectionObserver",
    class {
      private entry: { cb: IntersectionObserverCallback; els: Element[] };
      constructor(cb: IntersectionObserverCallback) {
        this.entry = { cb, els: [] };
        observers.push(this.entry);
      }
      observe(el: Element) {
        this.entry.els.push(el);
      }
      disconnect() {
        observers = observers.filter((o) => o !== this.entry);
      }
    },
  );
  let made = 0;
  vi.spyOn(URL, "createObjectURL").mockImplementation(() => `blob:picture-${++made}`);
  vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => undefined);
  vi.spyOn(HTMLMediaElement.prototype, "play").mockImplementation(play);
  vi.spyOn(HTMLMediaElement.prototype, "pause").mockImplementation(pause);
  window.matchMedia = ((query: string) => ({ matches: reducedMotion && query.includes("reduce"), media: query, addEventListener: () => undefined, removeEventListener: () => undefined })) as unknown as typeof window.matchMedia;
});

/** Signs in as the given account and profile. */
function viewAs(sub: string, profile: string) {
  act(() => useAuthStore.setState({ accessToken: `h.${btoa(JSON.stringify({ sub, profile_id: profile }))}.s` }));
}

afterEach(() => {
  act(() => useAuthStore.setState({ accessToken: null }));
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

function renderDoc(input: unknown, busy = false) {
  const onAction = vi.fn<(action: SduiAction | null, values?: Record<string, string>) => void>();
  const doc = sanitizeSduiDocument(input);
  const view = render(<SduiRenderer doc={doc} onNavigate={() => undefined} onAction={onAction} assetPath={(src, rev) => sduiAssetPath("plg-1", src, rev)} busy={busy} />);
  return { ...view, onAction, doc };
}
const fetched = () => fetchMock.mock.calls.map((c) => (c[0] as { url: string }).url);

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

describe("SduiRenderer (web) - pictures", () => {
  it("fetches nothing while the surface is out of view", () => {
    const { container } = renderDoc(sky);
    expect(fetchMock).not.toHaveBeenCalled();
    expect(container.querySelector("video")).toBeNull();
    expect(container.querySelector("img")).toBeNull();
  });

  it("fetches a picture from the Evey server as the viewer, once it is in view", async () => {
    const { container } = renderDoc({ nodes: [{ type: "image", src: "moon/8.png", alt: "Full moon", rev: "r2" }] });
    scrollIntoView();
    await waitFor(() => expect(container.querySelector("img")).not.toBeNull());
    expect(fetchMock.mock.calls[0][0]).toEqual({ url: "/api/v1/plugins/plg-1/assets/moon/8.png?v=r2", method: "GET", raw: true });
    const img = container.querySelector("img")!;
    expect(img.getAttribute("src")).toBe("blob:picture-1");
    expect(img.getAttribute("alt")).toBe("Full moon");
  });

  it("plays the video muted, looping, without controls and out of the tab order", async () => {
    const { container } = renderDoc(sky);
    scrollIntoView();
    await waitFor(() => expect(container.querySelector("video")).not.toBeNull());
    const video = container.querySelector("video")!;
    expect(video.muted).toBe(true);
    expect(video.loop).toBe(true);
    expect(video.controls).toBe(false);
    expect(video.tabIndex).toBe(-1);
    expect(video.getAttribute("src")).toMatch(/^blob:/);
    expect(video.getAttribute("aria-label")).toBe("Clear");
    await waitFor(() => expect(play).toHaveBeenCalled());
    // The poster stands under it until the first frame.
    expect(container.querySelector('[data-sdui-node="video"] img')).not.toBeNull();
  });

  it("plays an overlay over the sky in screen, muted and looping, without a poster, and nothing for one outside a picture", async () => {
    const { container } = renderDoc({
      nodes: [
        { type: "layers", ratio: "32:9", layers: [
          { anchor: "fill", child: { type: "video", src: "sky/rain-day.mp4", poster: "sky/rain-day.jpg" } },
          { anchor: "fill", child: { type: "overlay", src: "fx/rain.mp4" } },
        ] },
      ],
    });
    scrollIntoView();
    const overlay = container.querySelector('[data-sdui-node="overlay"]') as HTMLElement;
    expect(overlay.className).toContain("mix-blend-screen");
    await waitFor(() => expect(overlay.querySelector("video")).not.toBeNull());
    const video = overlay.querySelector("video")!;
    expect([video.muted, video.loop, video.controls]).toEqual([true, true, false]);
    expect(overlay.querySelector("img")).toBeNull();
    await waitFor(() => expect(fetched()).toContain("/api/v1/plugins/plg-1/assets/fx/rain.mp4"));
    // The frame is isolated: the blend reaches the sky, not the page.
    expect((container.querySelector('[data-sdui-node="layers"]') as HTMLElement).className).toContain("isolate");
  });

  it("draws nothing for an overlay outside a picture", () => {
    const { container } = renderDoc({ nodes: [{ type: "overlay", src: "fx/rain.mp4" }] });
    expect(container.querySelector('[data-sdui-node="overlay"]')).toBeNull();
  });

  it("downloads the one video the document names, and no other", async () => {
    renderDoc(sky);
    scrollIntoView();
    await waitFor(() => expect(fetched()).toHaveLength(3));
    expect(fetched().filter((u) => u.includes(".mp4"))).toEqual(["/api/v1/plugins/plg-1/assets/sky/clear-day.mp4"]);
    expect(fetched().sort()).toEqual(["/api/v1/plugins/plg-1/assets/sky/clear-day.jpg", "/api/v1/plugins/plg-1/assets/sky/clear-day.mp4", "/api/v1/plugins/plg-1/assets/sun.png"]);
  });

  it("keeps what it downloaded: a document drawn again fetches nothing", async () => {
    const first = renderDoc(sky);
    scrollIntoView();
    await waitFor(() => expect(first.container.querySelector("video")).not.toBeNull());
    expect(fetched()).toHaveLength(3);
    first.unmount();

    const again = renderDoc(sky);
    scrollIntoView();
    await waitFor(() => expect(again.container.querySelector("video")).not.toBeNull());
    expect(fetched()).toHaveLength(3);
  });

  it("fetches a picture again for another viewer, and lets go of the one fetched as the viewer before", async () => {
    const picture = { nodes: [{ type: "image", src: "moon.png", alt: "Moon" }] };
    viewAs("usr-1", "prf-a");
    const asA = renderDoc(picture);
    scrollIntoView();
    await waitFor(() => expect(asA.container.querySelector("img")?.getAttribute("src")).toBe("blob:picture-1"));
    asA.unmount();

    viewAs("usr-1", "prf-b");
    const asB = renderDoc(picture);
    scrollIntoView();
    await waitFor(() => expect(asB.container.querySelector("img")?.getAttribute("src")).toBe("blob:picture-2"));
    expect(fetched()).toHaveLength(2);
    await waitFor(() => expect(URL.revokeObjectURL).toHaveBeenCalledWith("blob:picture-1"));
    expect(URL.revokeObjectURL).not.toHaveBeenCalledWith("blob:picture-2");
  });

  it("never shows a viewer the picture fetched as the one before, even while their own is on its way", async () => {
    const picture = { nodes: [{ type: "image", src: "moon.png", alt: "Moon" }] };
    viewAs("usr-1", "prf-a");
    const view = renderDoc(picture);
    scrollIntoView();
    await waitFor(() => expect(view.container.querySelector("img")?.getAttribute("src")).toBe("blob:picture-1"));

    // The profile changes under a surface that stays on screen.
    let answer!: (r: unknown) => void;
    fetchMock.mockImplementationOnce(() => new Promise((resolve) => (answer = resolve)));
    viewAs("usr-1", "prf-b");
    await waitFor(() => expect(fetched()).toHaveLength(2));
    expect(view.container.querySelector("img")?.getAttribute("src") ?? null).not.toBe("blob:picture-1");

    await act(async () => {
      answer({ ok: true, blob: async () => new Blob(["b"]) });
      await new Promise((r) => setTimeout(r, 20));
    });
    expect(view.container.querySelector("img")?.getAttribute("src")).toBe("blob:picture-2");
  });

  it("fetches a picture again when its revision changes", async () => {
    const one = renderDoc({ nodes: [{ type: "image", src: "live/sun.jpg", rev: "t1" }] });
    scrollIntoView();
    await waitFor(() => expect(one.container.querySelector("img")).not.toBeNull());
    one.unmount();
    const two = renderDoc({ nodes: [{ type: "image", src: "live/sun.jpg", rev: "t2" }] });
    scrollIntoView();
    await waitFor(() => expect(two.container.querySelector("img")).not.toBeNull());
    expect(fetched()).toEqual(["/api/v1/plugins/plg-1/assets/live/sun.jpg?v=t1", "/api/v1/plugins/plg-1/assets/live/sun.jpg?v=t2"]);
  });

  it("pauses the video when the surface leaves the view, and resumes it", async () => {
    const { container } = renderDoc(sky);
    scrollIntoView();
    await waitFor(() => expect(container.querySelector("video")).not.toBeNull());
    await waitFor(() => expect(play).toHaveBeenCalled());
    play.mockClear();
    scrollAway();
    expect(pause).toHaveBeenCalled();
    scrollIntoView();
    expect(play).toHaveBeenCalled();
    // Coming back downloads nothing.
    expect(fetched()).toHaveLength(3);
  });

  it("shows the poster alone to a viewer who asked for less motion", async () => {
    reducedMotion = true;
    const { container } = renderDoc(sky);
    scrollIntoView();
    await waitFor(() => expect(container.querySelector('[data-sdui-node="video"] img')).not.toBeNull());
    expect(container.querySelector("video")).toBeNull();
    expect(fetched().some((u) => u.includes(".mp4"))).toBe(false);
  });

  it("draws no picture the server refuses, and tries again the next time", async () => {
    fetchMock.mockImplementationOnce(async () => new Response("", { status: 404 }));
    const one = renderDoc({ nodes: [{ type: "image", src: "sun.png" }, { type: "text", value: "after" }] });
    scrollIntoView();
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1));
    expect(one.container.querySelector("img")).toBeNull();
    expect(screen.getByText("after")).toBeTruthy();
    one.unmount();

    const two = renderDoc({ nodes: [{ type: "image", src: "sun.png" }] });
    scrollIntoView();
    await waitFor(() => expect(two.container.querySelector("img")).not.toBeNull());
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it("never fetches an address: a picture is a file of the plugin", () => {
    const { container } = renderDoc({
      nodes: [
        { type: "image", src: "https://example.org/track.png" },
        { type: "image", src: "//example.org/track.png" },
        { type: "image", src: "../../secrets.png" },
        { type: "image", src: "data:image/png;base64,AAAA" },
        { type: "video", src: "https://example.org/film.mp4" },
        { type: "video", src: "sky/clear-day.mp4", poster: "https://example.org/poster.jpg" },
      ],
    });
    scrollIntoView();
    expect(container.querySelectorAll('[data-sdui-node="image"]')).toHaveLength(0);
    expect(container.querySelectorAll('[data-sdui-node="video"]')).toHaveLength(1);
    expect(fetched().every((u) => u.startsWith("/api/v1/plugins/plg-1/assets/"))).toBe(true);
    expect(fetched().some((u) => u.includes("example.org"))).toBe(false);
  });
});

describe("SduiRenderer (web) - layers", () => {
  it("gives a frame a row of its own in a grid document: the panels around it share the other rows", () => {
    const panel = (title: string): SduiNode => ({ type: "panel", title, subtitle: "", children: [] });
    const { container } = renderDoc({ version: 1, layout: "grid", refresh: 0, nodes: [panel("before"), ...sky.nodes, panel("one"), panel("two")] });
    const root = container.querySelector("[data-sdui-root]") as HTMLElement;
    expect(root.className).not.toContain("grid");
    expect([...root.children].map((c) => (c.hasAttribute("data-sdui-row") ? `row:${c.children.length}` : c.getAttribute("data-sdui-node")))).toEqual(["row:1", "layers", "row:2"]);
    expect((root.children[2] as HTMLElement).className).toContain("grid");
  });

  it("frames the layers in the asked ratio and places each by its anchor", () => {
    const { container } = renderDoc(sky);
    const frame = container.querySelector('[data-sdui-node="layers"]') as HTMLElement;
    expect(frame.style.aspectRatio).toBe("3 / 1");
    expect([...frame.children].map((c) => c.getAttribute("data-sdui-anchor"))).toEqual(["fill", "top-end", "start", "bottom-start"]);
    expect(frame.children[1].className).toContain("justify-start items-end");
    expect(frame.children[2].className).toContain("justify-center items-start");
    expect(frame.children[3].className).toContain("justify-end items-start");
  });

  it("gives a frame the height its slot gives a plugin, whatever its ratio", () => {
    const banded = render(<SduiRenderer doc={sanitizeSduiDocument(sky)} onNavigate={() => undefined} frameHeight={280} />);
    const frame = banded.container.querySelector('[data-sdui-node="layers"]') as HTMLElement;
    expect([frame.style.height, frame.style.aspectRatio]).toEqual(["280px", ""]);
    banded.unmount();
    const { container } = renderDoc(sky);
    expect((container.querySelector('[data-sdui-node="layers"]') as HTMLElement).style.height).toBe("");
  });

  it("stands the layers sharing an anchor one under the other, and draws a bold text bold", () => {
    const { container } = renderDoc({
      version: 1,
      nodes: [{ type: "layers", ratio: "32:9", layers: [
        { anchor: "fill", child: { type: "image", src: "sky.jpg" } },
        { anchor: "top-end", child: { type: "text", value: "10°C", size: "xl", weight: "bold" } },
        { anchor: "top-end", child: { type: "text", value: "PARIS · CLEAR", size: "sm" } },
      ] }],
    });
    const corners = container.querySelectorAll('[data-sdui-anchor="top-end"]');
    expect(corners).toHaveLength(1);
    expect([...corners[0].querySelectorAll("p")].map((t) => [t.textContent, t.className.includes("font-semibold")])).toEqual([
      ["10°C", true],
      ["PARIS · CLEAR", false],
    ]);
  });

  it("draws text over a picture light and shadowed, its size and its tone kept", () => {
    renderDoc(sky);
    const temp = screen.getByText("7 °C");
    expect(temp.className).toContain("text-5xl");
    expect(temp.className).toContain("text-white");
    expect(temp.className).toContain("text-shadow");
    expect(screen.getByText("Clear").className).toContain("text-[var(--color-warning)]");
  });

  it("sizes a text outside a picture by the theme", () => {
    renderDoc({ nodes: [{ type: "text", value: "small", size: "sm", weight: "regular" }, { type: "text", value: "plain" }, { type: "text", value: "forged", size: "999px" }] });
    expect(screen.getByText("small").className).toContain("text-xs");
    expect(screen.getByText("plain").className).toContain("text-sm");
    expect(screen.getByText("forged").className).toContain("text-sm");
    expect(screen.getByText("forged").getAttribute("style")).toBeNull();
  });
});

const picker = {
  nodes: [
    { type: "input", name: "q", label: "Change city", placeholder: "City name", value: "Par", submit: "Search", action: { type: "invoke", name: "search" } },
    {
      type: "options",
      label: "Choose a city",
      items: [
        { label: "Springfield", detail: "Missouri, United States", action: { type: "invoke", name: "city", params: { lat: "37.2", lon: "-93.3" } } },
        { label: "Springfield", detail: "Illinois, United States", selected: true, action: { type: "invoke", name: "city", params: { lat: "39.8", lon: "-89.6" } } },
        { label: "Elsewhere", action: { type: "open", url: "https://example.org" } },
      ],
    },
  ],
};

describe("SduiRenderer (web) - typing and choosing", () => {
  it("sends what was typed with the input's action, under the input's name", () => {
    const { onAction } = renderDoc(picker);
    const field = screen.getByLabelText("Change city") as HTMLInputElement;
    expect(field.value).toBe("Par");
    expect(field.placeholder).toBe("City name");
    fireEvent.change(field, { target: { value: "Paris" } });
    fireEvent.click(screen.getByRole("button", { name: "Search" }));
    expect(onAction.mock.calls).toEqual([[{ type: "invoke", name: "search", params: {} }, { q: "Paris" }]]);
  });

  it("submits on Enter too", () => {
    const { onAction, container } = renderDoc(picker);
    fireEvent.change(screen.getByLabelText("Change city"), { target: { value: "Lyon" } });
    fireEvent.submit(container.querySelector("form")!);
    expect(onAction).toHaveBeenCalledWith({ type: "invoke", name: "search", params: {} }, { q: "Lyon" });
  });

  it("takes the value the document carries when it changes", () => {
    const { rerender, doc } = renderDoc(picker);
    fireEvent.change(screen.getByLabelText("Change city"), { target: { value: "typed" } });
    const next = sanitizeSduiDocument({ nodes: [{ ...picker.nodes[0], value: "Springfield" }] });
    rerender(<SduiRenderer doc={next} onNavigate={() => undefined} />);
    expect((screen.getByLabelText("Change city") as HTMLInputElement).value).toBe("Springfield");
    expect(doc.nodes).toHaveLength(2);
  });

  it("draws an input without a usable action disabled, and holds it while an action is on its way", () => {
    const dead = renderDoc({ nodes: [{ type: "input", name: "q", label: "City", submit: "Go", action: { type: "navigate", to: "/search" } }] });
    expect((screen.getByLabelText("City") as HTMLInputElement).disabled).toBe(true);
    fireEvent.submit(dead.container.querySelector("form")!);
    expect(dead.onAction).not.toHaveBeenCalled();
    dead.unmount();

    const busy = renderDoc(picker, true);
    expect((screen.getByLabelText("Change city") as HTMLInputElement).disabled).toBe(true);
    expect((screen.getByRole("button", { name: "Search" }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.submit(busy.container.querySelector("form")!);
    expect(busy.onAction).not.toHaveBeenCalled();
  });

  it("lists the options as one choice, the chosen one marked, each telling its detail", () => {
    renderDoc(picker);
    expect(screen.getByRole("radiogroup", { name: "Choose a city" })).toBeTruthy();
    const options = screen.getAllByRole("radio");
    expect(options.map((o) => o.getAttribute("aria-checked"))).toEqual(["false", "true", "false"]);
    expect(options[0].textContent).toContain("Missouri, United States");
    expect(options[1].textContent).toContain("Illinois, United States");
  });

  it("runs the action of the option that is pressed, and none for one it does not understand", () => {
    const { onAction } = renderDoc(picker);
    const options = screen.getAllByRole("radio") as HTMLButtonElement[];
    fireEvent.click(options[0]);
    expect(onAction.mock.calls).toEqual([[{ type: "invoke", name: "city", params: { lat: "37.2", lon: "-93.3" } }]]);
    expect(options[2].disabled).toBe(true);
    fireEvent.click(options[2]);
    expect(onAction).toHaveBeenCalledTimes(1);
  });

  it("renders what was typed into a label or a detail as inert text", () => {
    const { container } = renderDoc({
      nodes: [
        { type: "input", name: "q", label: "<img src=x onerror=alert(1)>", placeholder: '"><script>alert(1)</script>', action: { type: "invoke", name: "search" } },
        { type: "options", label: "<b>x</b>", items: [{ label: "<svg onload=alert(1)>", detail: "<iframe>", action: { type: "refresh" } }] },
      ],
    });
    expect(container.querySelector("script, img, svg, iframe, b")).toBeNull();
    expect(container.textContent).toContain("<svg onload=alert(1)>");
  });
});
