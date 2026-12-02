import { describe, it, expect } from "vitest";
import { uploadRefusalMessage } from "./uploadRefusal";

function res(ok: boolean, body: unknown, broken = false) {
  return { ok, json: () => (broken ? Promise.reject(new Error("not json")) : Promise.resolve(body)) };
}

describe("uploadRefusalMessage", () => {
  it("surfaces the server's reason and falls back otherwise", async () => {
    expect(await uploadRefusalMessage(res(false, { message: "invalid manifest: name is required" }), "Install failed")).toBe("invalid manifest: name is required");
    expect(await uploadRefusalMessage(res(false, { message: "   " }), "Install failed")).toBe("Install failed");
    expect(await uploadRefusalMessage(res(false, { message: 42 }), "Install failed")).toBe("Install failed");
    expect(await uploadRefusalMessage(res(false, null, true), "Install failed")).toBe("Install failed");
    expect(await uploadRefusalMessage(res(true, { message: "ignored" }), "Install failed")).toBe("Install failed");
  });

  // What the upload route answers in 409 for an archive that is not newer.
  const t = (key: string, opts?: Record<string, unknown>) => `${key}|${String(opts?.installed)}|${String(opts?.uploaded)}`;
  const refusal = (code: string, uploaded: string) => ({
    message: "plugin already installed at version 1.0.0, new version must be higher",
    code,
    installed_version: "1.0.0",
    uploaded_version: uploaded,
  });

  it("says an archive of the installed version in the admin's language", async () => {
    expect(await uploadRefusalMessage(res(false, refusal("plugin_version_installed", "1.0.0")), "Install failed", t))
      .toBe("admin.plugins.versionInstalled|1.0.0|1.0.0");
  });

  it("says an archive older than the installed version in the admin's language", async () => {
    expect(await uploadRefusalMessage(res(false, refusal("plugin_version_older", "0.9.0")), "Install failed", t))
      .toBe("admin.plugins.versionOlder|1.0.0|0.9.0");
  });

  it("keeps the server's reason for a code it does not know, or without a translator", async () => {
    expect(await uploadRefusalMessage(res(false, refusal("something_else", "0.9.0")), "Install failed", t))
      .toBe("plugin already installed at version 1.0.0, new version must be higher");
    expect(await uploadRefusalMessage(res(false, refusal("plugin_version_older", "0.9.0")), "Install failed"))
      .toBe("plugin already installed at version 1.0.0, new version must be higher");
  });
});
