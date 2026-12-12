import { describe, it, expect, vi } from "vitest";

vi.mock("@evey/api", () => ({ eveyFetch: vi.fn(() => Promise.resolve()) }));

import { reportRendererGone } from "./budgetReporter";

describe("reportRendererGone", () => {
  it("sends the plugin's log what killed its page, crash or system", async () => {
    const send = vi.fn(() => Promise.resolve());
    reportRendererGone({ pluginId: "plg-1", version: "1.1.0", slot: "home.section", surface: "tv", didCrash: false, send });
    reportRendererGone({ pluginId: "plg-1", slot: "home.section", surface: "tv", didCrash: true, send });
    expect(send).toHaveBeenNthCalledWith(1, "plg-1", { kind: "renderer_gone", surface: "tv", slot: "home.section", version: "1.1.0", didCrash: false });
    expect(send).toHaveBeenNthCalledWith(2, "plg-1", { kind: "renderer_gone", surface: "tv", slot: "home.section", version: "", didCrash: true });
  });

  it("does not throw when the server cannot be told", async () => {
    const send = vi.fn(() => Promise.reject(new Error("offline")));
    expect(() => reportRendererGone({ pluginId: "plg-1", slot: "home.section", surface: "tv", didCrash: true, send })).not.toThrow();
    await Promise.resolve();
  });
});
