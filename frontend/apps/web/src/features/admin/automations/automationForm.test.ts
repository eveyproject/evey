import { describe, expect, it } from "vitest";
import { buildSaveRequest, draftFrom, emptyDraft, exampleBody, headersToText, insertVariable, textToHeaders, urlOrigin } from "./automationForm";

describe("automation form helpers", () => {
  it("round-trips headers through their text form", () => {
    const h = { "X-Note": "a: b", Accept: "application/json" };
    expect(textToHeaders(headersToText(h))).toEqual(h);
    expect(textToHeaders("\n  \n")).toEqual({});
    expect(textToHeaders("no colon here")).toBeNull();
    expect(textToHeaders(": value")).toBeNull();
  });

  it("confirms the address and key of the probe the admin looked at", () => {
    const d = { ...emptyDraft(), name: " Movies ", url: "http://192.168.1.20:7878/api/v3/movie", injectMode: "header" as const, injectName: "X-Api-Key", secret: "k" };
    const req = buildSaveRequest(d, { resolvedIp: "192.168.1.20", certSha256: "" });
    expect(req).toMatchObject({
      name: "Movies",
      action: "http",
      method: "POST",
      confirmedIp: "192.168.1.20",
      confirmedCertSha256: undefined,
      injectMode: "header",
      injectName: "X-Api-Key",
      headers: { "Content-Type": "application/json" },
    });
  });

  it("sends no body, method or key injection for a webhook action", () => {
    const d = { ...emptyDraft(), action: "webhook" as const, method: "GET", bodyTemplate: "{}", injectMode: "header" as const, injectName: "X" };
    const req = buildSaveRequest(d);
    expect(req?.method).toBe("POST");
    expect(req?.bodyTemplate).toBeUndefined();
    expect(req?.injectMode).toBe("none");
    expect(req?.injectName).toBeUndefined();
  });

  it("refuses to build a request from a malformed header line", () => {
    expect(buildSaveRequest({ ...emptyDraft(), headersText: "broken" })).toBeNull();
  });

  it("never prefills the stored key when editing", () => {
    const d = draftFrom({ id: "aut-1", name: "x", hasSecret: true, headers: { A: "1" }, injectMode: "query" });
    expect(d.secret).toBe("");
    expect(d.injectMode).toBe("query");
    expect(d.headersText).toBe("A: 1");
  });

  it("inserts a variable at the caret", () => {
    expect(insertVariable('{"t":""}', 6, "title")).toEqual({ value: '{"t":"{{title}}"}', caret: 15 });
    expect(insertVariable("", 99, "year")).toEqual({ value: "{{year}}", caret: 8 });
  });

  it("reads the origin of a typed URL", () => {
    expect(urlOrigin("HTTP://Radarr:7878/api?x=1")).toBe("http://radarr:7878");
    expect(urlOrigin("radarr:7878")).toBe("");
  });

  it("offers a starter body with the variables its trigger fills in", () => {
    const request = exampleBody("media.request.approved");
    expect(request).toContain('"tmdbId": {{tmdb_id}}');
    const other = exampleBody("library.scan.completed");
    expect(other).toContain("{{payload}}");
    expect(other).not.toContain("{{title}}");
  });
});
