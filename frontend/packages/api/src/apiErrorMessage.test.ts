import { describe, it, expect } from "vitest";
import { apiErrorMessage } from "./apiErrorMessage";

// Stands in for i18next: resolves the two keys it knows, echoes the default
// otherwise - exactly how t(key, {defaultValue}) behaves on a missing key.
const t = (key: string, options?: Record<string, unknown>) =>
  key === "errors.auth.invalid_pin"
    ? "Incorrect PIN code"
    : key === "errors.auth.too_many_attempts"
      ? "Too many attempts"
      : key === "errors.general.rate_limited"
        ? `Too many requests. Retry in ${String(options?.wait)}.`
        : key === "auth.rateLimit.seconds"
          ? `${String(options?.count)} s`
          : key === "auth.rateLimit.minutes"
            ? `${String(options?.count)} min`
            : String(options?.defaultValue ?? key);

describe("apiErrorMessage", () => {
  it("translates a message that IS a catalog key", () => {
    expect(apiErrorMessage({ message: "errors.auth.invalid_pin" }, t, "Failed")).toBe("Incorrect PIN code");
  });

  it("translates the machine code in priority over the prose", () => {
    expect(apiErrorMessage({ message: "invalid pin", errorCode: "errors.auth.invalid_pin" }, t, "Failed"))
      .toBe("Incorrect PIN code");
  });

  it("lets a real server sentence through as-is", () => {
    expect(apiErrorMessage({ message: "disk full" }, t, "Failed")).toBe("disk full");
  });

  it("NEVER shows a raw key on screen when it is unknown", () => {
    // The beta.38 regression: "errors.auth.too_many_attempts" displayed as-is.
    expect(apiErrorMessage({ message: "errors.auth.unknown_key" }, t, "Failed")).toBe("Failed");
  });

  it("falls back to the caller's fallback when there is nothing", () => {
    expect(apiErrorMessage({}, t, "Failed")).toBe("Failed");
    expect(apiErrorMessage(null, t, "Failed")).toBe("Failed");
    expect(apiErrorMessage(undefined, t, "Failed")).toBe("Failed");
  });

  it("resolves the key the server has been sending for months and that mobile displayed raw", () => {
    expect(apiErrorMessage({ message: "errors.auth.too_many_attempts" }, t, "Failed")).toBe("Too many attempts");
  });

  // A 429 without a delay is not actionable: the fetcher attaches
  // retryAfterSeconds to every error, and the display must use it everywhere,
  // not only on the mobile login screen.
  it("names the wait of a 429 whatever the message", () => {
    expect(apiErrorMessage({ message: "errors.auth.too_many_attempts", httpStatus: 429, retryAfterSeconds: 42 }, t, "Failed"))
      .toBe("Too many requests. Retry in 42 s.");
    expect(apiErrorMessage({ message: "rate limited", httpStatus: 429, retryAfterSeconds: 90 }, t, "Failed"))
      .toBe("Too many requests. Retry in 2 min.");
  });

  it("keeps the normal message when the 429 announces no delay", () => {
    expect(apiErrorMessage({ message: "errors.auth.too_many_attempts", httpStatus: 429 }, t, "Failed"))
      .toBe("Too many attempts");
  });
});
