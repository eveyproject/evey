import { createRequire } from "node:module";
import { describe, it, expect } from "vitest";
import { DEFAULT_UI_SCALE, UI_SCALE_OPTIONS, effectiveUiScale, isUiScaleOption } from "./uiScale";
import appJson from "../../app.json";

describe("uiScale", () => {
  it("the default matches the native plugin's defaultPercent (one number, two sides)", () => {
    const plugin = (appJson.expo.plugins as unknown[]).find((p) => Array.isArray(p) && p[0] === "./plugins/withUiScale") as [string, { defaultPercent: number }];
    expect(plugin[1].defaultPercent).toBe(DEFAULT_UI_SCALE);
    expect(isUiScaleOption(DEFAULT_UI_SCALE)).toBe(true);
  });

  it("never set is the default; a stored value is itself, even outside the picker", () => {
    expect(effectiveUiScale(null)).toBe(DEFAULT_UI_SCALE);
    expect(effectiveUiScale(undefined)).toBe(DEFAULT_UI_SCALE);
    expect(effectiveUiScale(0)).toBe(DEFAULT_UI_SCALE);
    expect(effectiveUiScale(NaN)).toBe(DEFAULT_UI_SCALE);
    expect(effectiveUiScale(90)).toBe(90);
    expect(effectiveUiScale(85.4)).toBe(85);
    expect(isUiScaleOption(85)).toBe(false);
    expect(UI_SCALE_OPTIONS).toEqual([70, 80, 90, 100]);
  });
  it("the application is attached to scaled resources, which no later configuration resets", () => {
    const plugin = createRequire(import.meta.url)("../../plugins/withUiScale.js") as {
      applyUiScaleToMainApplication: (src: string, percent: number) => string;
    };
    const application = [
      "class MainApplication : Application(), ReactApplication {",
      "  override fun onCreate() {",
      "    super.onCreate()",
      "  }",
      "",
      "  override fun onConfigurationChanged(newConfig: Configuration) {",
      "    super.onConfigurationChanged(newConfig)",
      "  }",
      "}",
      "",
    ].join("\n");
    const patched = plugin.applyUiScaleToMainApplication(application, 80);
    // React Native reads the window size it hands to JavaScript from these
    // resources: a DisplayMetrics changed in place is rewritten by Android, and
    // the player then drew every film at the scale's size.
    expect(patched).toContain("super.attachBaseContext(base.createConfigurationContext(override))");
    expect(patched).not.toMatch(/scale\(resources\.displayMetrics\)/);
    expect(plugin.applyUiScaleToMainApplication(patched, 80)).toBe(patched);
  });

  it("the activity scales again when the root view becomes its content, which can happen after onCreate", () => {
    const plugin = createRequire(import.meta.url)("../../plugins/withUiScale.js") as {
      applyUiScaleToMainActivity: (src: string) => string;
    };
    const activity = [
      "class MainActivity : ReactActivity() {",
      "  override fun onCreate(savedInstanceState: Bundle?) {",
      "    super.onCreate(null)",
      "  }",
      "}",
      "",
    ].join("\n");
    const patched = plugin.applyUiScaleToMainActivity(activity);
    expect(patched).toMatch(
      /override fun onContentChanged\(\) \{\n\s*super\.onContentChanged\(\)\n\s*\(application as\? MainApplication\)\?\.applyUiScale\(\)/,
    );
    expect(plugin.applyUiScaleToMainActivity(patched)).toBe(patched);
  });
});
