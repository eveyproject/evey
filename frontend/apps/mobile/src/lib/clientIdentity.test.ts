import { describe, it, expect } from "vitest";
import { vi } from "vitest";

// The mobile app's API requests used to reach the server as "okhttp/4.12.0":
// unreadable in the admin logs and rendered with a desktop icon on the online
// panel. The app now identifies itself with a product UA the panel and the
// future TV app (EveyTV) share the shape of.
//
// The build version was added because, while chasing a dropped cast, the
// prod logs showed "EveyMobile (Android 13; TestPhone)" without saying WHICH
// build was talking. There was no telling "the fix does not work" from "the
// fix is not installed" without asking the user. A diagnosis must not depend
// on a question being asked.
let platformOS = "android";
let platformVersion: number | string = 34;
let platformConstants: Record<string, string> | undefined = { Release: "14", Model: "SM-G991B" };
let appVersion: string | undefined = "0.0.1-beta.14";

vi.mock("react-native", () => ({
  get Platform() {
    return { OS: platformOS, Version: platformVersion, constants: platformConstants };
  },
}));

// The mock reproduces the REAL SHAPE of expo-constants 55: the version lives
// in expoConfig (embedded as-is in the APK under assets/app.config at build).
// A trap we fell into: `Constants.nativeAppVersion` does not exist in this
// version, and since the type ends in `Record<string, any>`, TypeScript
// accepts it without complaint - the UA went out without a version, silently.
// A mock that invents a field validates any code: this one must expose ONLY
// what the package really exposes.
vi.mock("expo-constants", () => ({
  default: {
    get expoConfig() {
      return appVersion === undefined ? null : { version: appVersion };
    },
  },
}));

import { eveyClientUserAgent } from "./clientIdentity";

describe("eveyClientUserAgent", () => {
  it("builds an EveyMobile UA with build version, Android release and device model", () => {
    platformOS = "android";
    platformConstants = { Release: "14", Model: "SM-G991B" };
    appVersion = "0.0.1-beta.14";
    expect(eveyClientUserAgent()).toBe("EveyMobile/0.0.1-beta.14 (Android 14; SM-G991B)");
  });

  it("degrades gracefully when the platform constants are missing", () => {
    platformOS = "android";
    platformConstants = undefined;
    appVersion = "0.0.1-beta.14";
    expect(eveyClientUserAgent()).toBe("EveyMobile/0.0.1-beta.14 (Android)");
  });

  it("omits the version rather than writing a lie when it is absent", () => {
    platformOS = "android";
    platformConstants = { Release: "14", Model: "SM-G991B" };
    appVersion = undefined;
    expect(eveyClientUserAgent()).toBe("EveyMobile (Android 14; SM-G991B)");
  });

  it("labels iOS with its version", () => {
    platformOS = "ios";
    platformVersion = "17.4";
    appVersion = "0.0.1-beta.14";
    expect(eveyClientUserAgent()).toBe("EveyMobile/0.0.1-beta.14 (iOS 17.4)");
  });

  it("keeps the prefix the admin panel tests (startsWith eveymobile)", () => {
    platformOS = "android";
    platformConstants = { Release: "14", Model: "SM-G991B" };
    appVersion = "0.0.1-beta.14";
    expect(eveyClientUserAgent().toLowerCase().startsWith("eveymobile")).toBe(true);
    // The model is read between "; " and ")" by onlineDevice.ts: the version
    // added before the parenthesis must not shift that lookup.
    expect(/;\s*([^)]+)\)/.exec(eveyClientUserAgent())?.[1]).toBe("SM-G991B");
  });
});
