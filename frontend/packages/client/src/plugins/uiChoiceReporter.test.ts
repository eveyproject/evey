import { beforeEach, describe, expect, it, vi } from "vitest";
import { resetDeviceTraitsForTests } from "./autoUiMode";
import type { PluginInfo } from "./slotEntries";
import { jsBundleVersion, reportUiChoices, resetUiChoiceReporterForTests, setUiChoiceHost, uiChoiceOf } from "./uiChoiceReporter";

// The list as usePluginList returns it: the half the device does not draw is held.
const asWeb = (version = "1.2.0"): PluginInfo => ({
  id: "weather",
  version,
  frontend: [{ slot: "home.section", src: "dist/index.js" }],
  held: { frontend: [], sdui: [{ slot: "home.section" }] },
  uiMode: "auto",
});
const asNative = (version = "1.2.0"): PluginInfo => ({
  id: "weather",
  version,
  frontend: [],
  sdui: [{ slot: "home.section" }],
  held: { frontend: [{ slot: "home.section", src: "dist/index.js" }], sdui: [] },
  uiMode: "auto",
});

beforeEach(() => {
  resetUiChoiceReporterForTests();
  resetDeviceTraitsForTests({ profile: null, webgl: true });
  localStorage.clear();
});

describe("jsBundleVersion", () => {
  it("names the app's version, then the update it runs", () => {
    expect(jsBundleVersion("0.2.14", "74e2080c-5d86-4e24-84f8-cab3bcaf9e62")).toBe("0.2.14+74e2080c");
    expect(jsBundleVersion("0.2.14", null)).toBe("0.2.14");
    expect(jsBundleVersion(undefined, undefined)).toBe("");
  });
});

describe("uiChoiceOf", () => {
  it("says what the device draws for a plugin left to it, and why", () => {
    expect(uiChoiceOf(asWeb(), null)).toEqual({ ui: "web", reason: "capable" });
    expect(uiChoiceOf(asNative(), "tv")).toEqual({ ui: "native", reason: "tv" });
    expect(uiChoiceOf(asNative(), "memory")).toEqual({ ui: "native", reason: "memory" });
    expect(uiChoiceOf(asNative(), null)).toEqual({ ui: "native", reason: "saturation" });
  });

  it("says nothing of a plugin whose interface is not the device's choice", () => {
    expect(uiChoiceOf({ ...asWeb(), uiMode: undefined }, null)).toBeNull();
    expect(uiChoiceOf({ id: "notes", uiMode: "auto", frontend: [{ slot: "home.section", src: "a.js" }] }, null)).toBeNull();
  });

  it("says a host that draws frames only draws the web module", () => {
    setUiChoiceHost({ surface: "tv", nativeSurfaces: false });
    expect(uiChoiceOf(asNative(), "memory")).toEqual({ ui: "web", reason: "host" });
  });
});

describe("reportUiChoices", () => {
  it("says the choice once, and again only when it changes", async () => {
    setUiChoiceHost({ surface: "tv", jsVersion: "0.2.14+74e2080c" });
    resetDeviceTraitsForTests({ profile: null, tv: true });
    const send = vi.fn(() => Promise.resolve());
    await reportUiChoices([asNative()], send);
    await reportUiChoices([asNative()], send);
    expect(send).toHaveBeenCalledTimes(1);
    expect(send).toHaveBeenCalledWith("weather", { kind: "ui", surface: "tv", version: "1.2.0", ui: "native", reason: "tv", jsVersion: "0.2.14+74e2080c" });
    await reportUiChoices([asNative("1.3.0")], send);
    expect(send).toHaveBeenCalledTimes(2);
    setUiChoiceHost({ surface: "tv", jsVersion: "0.2.14+aaaaaaaa" });
    await reportUiChoices([asNative("1.3.0")], send);
    expect(send).toHaveBeenCalledTimes(3);
  });

  it("does not say again in a later session what it said in an earlier one", async () => {
    const send = vi.fn(() => Promise.resolve());
    await reportUiChoices([asWeb()], send);
    expect(send).toHaveBeenCalledTimes(1);
    const kept = localStorage.getItem("evey-plugin-ui-reported");
    resetUiChoiceReporterForTests();
    localStorage.setItem("evey-plugin-ui-reported", kept ?? "");
    await reportUiChoices([asWeb()], send);
    expect(send).toHaveBeenCalledTimes(1);
    // The device fell behind since: said.
    await reportUiChoices([asNative()], send);
    expect(send).toHaveBeenLastCalledWith("weather", expect.objectContaining({ ui: "native", reason: "saturation" }));
  });

  it("asks a server that refuses the report once a session, and says it again in the next", async () => {
    const send = vi.fn(() => Promise.reject(new Error("400")));
    await reportUiChoices([asWeb()], send);
    await reportUiChoices([asWeb()], send);
    expect(send).toHaveBeenCalledTimes(1);
    expect(localStorage.getItem("evey-plugin-ui-reported")).toBeNull();
  });

  it("sends nothing for plugins that leave no choice", async () => {
    const send = vi.fn(() => Promise.resolve());
    await reportUiChoices([{ id: "notes", frontend: [{ slot: "home.section", src: "a.js" }] }], send);
    expect(send).not.toHaveBeenCalled();
  });
});
