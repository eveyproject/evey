import { afterEach, describe, expect, it, vi } from "vitest";
import { catalogPosterUrl, createPluginRpc, fetchCatalogPoster, MAX_CATALOG_POSTER_BYTES } from "./pluginRpc";

function okResponse(body: unknown): Response {
  return new Response(JSON.stringify(body), { status: 200, headers: { "content-type": "application/json" } });
}

describe("createPluginRpc token issue", () => {
  it("issues one token for concurrent calls, and reuses it afterwards", async () => {
    let resolveIssue: (t: string) => void = () => {};
    const issueToken = vi.fn(() => new Promise<string>((r) => { resolveIssue = r; }));
    const request = vi.fn(async () => okResponse({ ok: true }));
    const rpc = createPluginRpc("plg-1", { issueToken, request });
    const calls = Promise.all([
      rpc.call("prefs.get", { key: "a" }),
      rpc.call("prefs.get", { key: "b" }),
      rpc.call("prefs.get", { key: "c" }),
    ]);
    expect(issueToken).toHaveBeenCalledTimes(1);
    resolveIssue("tok-1");
    await calls;
    await rpc.call("prefs.get", { key: "d" });
    expect(issueToken).toHaveBeenCalledTimes(1);
    expect(request).toHaveBeenCalledTimes(4);
  });

  it("a failed issue does not stick: the next call tries again", async () => {
    const issueToken = vi.fn()
      .mockRejectedValueOnce(new Error("down"))
      .mockResolvedValueOnce("tok-2");
    const request = vi.fn(async () => okResponse({ ok: true }));
    const rpc = createPluginRpc("plg-1", { issueToken, request });
    await expect(rpc.call("prefs.get", { key: "a" })).rejects.toThrow("plugin token unavailable");
    await rpc.call("prefs.get", { key: "a" });
    expect(issueToken).toHaveBeenCalledTimes(2);
  });
});

describe("createPluginRpc config.save", () => {
  const configPath = "/api/v1/admin/plugins/plg-1/config";

  it("is refused outside the admin config slot, without touching the server", async () => {
    const request = vi.fn(async () => okResponse({}));
    const rpc = createPluginRpc("plg-1", { issueToken: async () => "tok", request });
    await expect(rpc.call("config.save", { values: { city: "Brest" } })).rejects.toThrow("method not permitted: config.save");
    expect(request).not.toHaveBeenCalled();
  });

  it("merges the given keys into the stored config, on the viewer's session", async () => {
    const issueToken = vi.fn(async () => "tok");
    const request = vi.fn(async (req: { method: string }) =>
      req.method === "GET"
        ? okResponse({ values: { city: "Paris", units: "celsius", apiKey: "********" } })
        : okResponse({ values: { city: "Brest", units: "celsius", lat: "48.39", apiKey: "********" } }),
    );
    const onConfigSaved = vi.fn();
    const rpc = createPluginRpc("plg-1", { issueToken, request }, { configWrite: true, onConfigSaved });
    const out = await rpc.call("config.save", { values: { city: "Brest", lat: 48.39 } });

    expect(request).toHaveBeenCalledTimes(2);
    expect(request.mock.calls[0][0]).toEqual({ path: configPath, method: "GET" });
    const put = request.mock.calls[1][0] as { path: string; method: string; body: string; authToken?: string };
    expect(put.path).toBe(configPath);
    expect(put.method).toBe("PUT");
    expect(put.authToken).toBeUndefined();
    expect(JSON.parse(put.body)).toEqual({ values: { city: "Brest", units: "celsius", lat: "48.39", apiKey: "********" } });
    expect(out).toEqual({ values: { city: "Brest", units: "celsius", lat: "48.39", apiKey: "********" } });
    expect(onConfigSaved).toHaveBeenCalledTimes(1);
    expect(issueToken).not.toHaveBeenCalled();
  });

  it("rejects with the server's message when the schema refuses the values", async () => {
    const request = vi.fn(async (req: { method: string }) =>
      req.method === "GET"
        ? okResponse({ values: { city: "Paris" } })
        : new Response(JSON.stringify({ message: "city is required" }), { status: 400 }),
    );
    const onConfigSaved = vi.fn();
    const rpc = createPluginRpc("plg-1", { issueToken: async () => "tok", request }, { configWrite: true, onConfigSaved });
    await expect(rpc.call("config.save", { values: { city: "" } })).rejects.toThrow("city is required");
    expect(onConfigSaved).not.toHaveBeenCalled();
  });

  it("refuses values that are not an object", async () => {
    const request = vi.fn(async () => okResponse({}));
    const rpc = createPluginRpc("plg-1", { issueToken: async () => "tok", request }, { configWrite: true });
    await expect(rpc.call("config.save", { values: ["city"] })).rejects.toThrow("config.save needs an object of values");
    expect(request).not.toHaveBeenCalled();
  });
});

describe("createPluginRpc media.trash", () => {
  const transport = { issueToken: vi.fn(async () => "tok"), request: vi.fn(async () => okResponse({})) };

  it("is refused where the host gave no trash handler", async () => {
    const rpc = createPluginRpc("plg-1", transport);
    await expect(rpc.call("media.trash", { ids: ["m1"] })).rejects.toThrow("method not permitted: media.trash");
  });

  it("hands the host the ids, once each, and never touches the network itself", async () => {
    const trash = vi.fn(async () => ({ trashed: [], failed: [] }));
    const request = vi.fn(async () => okResponse({}));
    const rpc = createPluginRpc("plg-1", { issueToken: vi.fn(async () => "tok"), request }, { trash });
    await rpc.call("media.trash", { ids: ["m1", "m2", "m1"] });
    expect(trash).toHaveBeenCalledWith(["m1", "m2"], {});
    expect(request).not.toHaveBeenCalled();
  });

  it("refuses a malformed or oversized list before asking anyone", async () => {
    const trash = vi.fn(async () => ({}));
    const rpc = createPluginRpc("plg-1", transport, { trash });
    await expect(rpc.call("media.trash", { ids: [] })).rejects.toThrow();
    await expect(rpc.call("media.trash", { ids: "m1" })).rejects.toThrow();
    await expect(rpc.call("media.trash", { ids: [42] })).rejects.toThrow();
    await expect(rpc.call("media.trash", { ids: Array.from({ length: 201 }, (_, i) => `m${i}`) })).rejects.toThrow("media.trash needs 1 to 200 media ids");
    expect(trash).not.toHaveBeenCalled();
  });

  it("takes a bulk request of 200 ids", async () => {
    const trash = vi.fn(async () => ({}));
    const rpc = createPluginRpc("plg-1", transport, { trash });
    const ids = Array.from({ length: 200 }, (_, i) => `m${i}`);
    await rpc.call("media.trash", { ids });
    expect(trash).toHaveBeenCalledWith(ids, {});
  });

  it("hands the host the reason and the kept copies, checked against the ids", async () => {
    const trash = vi.fn(async () => ({}));
    const rpc = createPluginRpc("plg-1", transport, { trash });
    await rpc.call("media.trash", { ids: ["m1", "m2"], options: { reason: "duplicate", kept: { m1: "m9" }, title: "ignored" } });
    expect(trash).toHaveBeenLastCalledWith(["m1", "m2"], { reason: "duplicate", kept: { m1: "m9" } });
    await rpc.call("media.trash", { ids: ["m1"], options: { reason: "duplicate_episode" } });
    expect(trash).toHaveBeenLastCalledWith(["m1"], { reason: "duplicate_episode" });
    await rpc.call("media.trash", { ids: ["m1"], options: { reason: "manual", kept: {} } });
    expect(trash).toHaveBeenLastCalledWith(["m1"], { reason: "manual" });
    // No options, or none that say anything: the call of before.
    for (const options of [undefined, null, {}]) {
      await rpc.call("media.trash", { ids: ["m1"], options });
      expect(trash).toHaveBeenLastCalledWith(["m1"], {});
    }
  });

  it("refuses options it cannot read before asking anyone", async () => {
    const trash = vi.fn(async () => ({}));
    const rpc = createPluginRpc("plg-1", transport, { trash });
    for (const options of [
      "duplicate",
      42,
      ["duplicate"],
      { reason: "because" },
      { reason: "" },
      { reason: null },
      { reason: ["duplicate"] },
      { kept: "m9" },
      { kept: ["m9"] },
      { kept: null },
      { kept: { m3: "m9" } }, // not an id of this call
      { kept: { m1: "" } },
      { kept: { m1: 9 } },
      { kept: { m1: "m1" } }, // kept instead of itself
      { kept: { m1: "x".repeat(65) } },
      { reason: "duplicate", kept: { m1: "m9", m2: { id: "m8" } } },
    ]) {
      await expect(rpc.call("media.trash", { ids: ["m1", "m2"], options }), JSON.stringify(options)).rejects.toThrow("media.trash options are");
    }
    expect(trash).not.toHaveBeenCalled();
  });
});

describe("createPluginRpc media.trashedPoster", () => {
  const request = vi.fn(async () => okResponse({}));
  const t = { issueToken: vi.fn(async () => "tok"), request, posterToDataUrl: vi.fn(async (b: Blob) => `data:${b.type};base64,POSTER`) };
  const path = "/m/.evey-trash/Dune (2021)/Dune.mkv";

  it("is refused where the host gave no handler, as on the mobile and TV hosts", async () => {
    await expect(createPluginRpc("plg-1", t).call("media.trashedPoster", { path })).rejects.toThrow("method not permitted: media.trashedPoster");
    await expect(createPluginRpc("plg-1", t, { trash: vi.fn(), trashed: vi.fn() }).call("media.trashedPoster", { path })).rejects.toThrow("method not permitted: media.trashedPoster");
    expect(request).not.toHaveBeenCalled();
  });

  it("hands the host the path and answers the image as a data: URL", async () => {
    const blob = new Blob(["x"], { type: "image/webp" });
    const trashedPoster = vi.fn(async () => blob);
    const rpc = createPluginRpc("plg-1", t, { trashedPoster });
    await expect(rpc.call("media.trashedPoster", { path, w: 4000 })).resolves.toBe("data:image/webp;base64,POSTER");
    expect(trashedPoster).toHaveBeenCalledWith(path);
    expect(t.posterToDataUrl).toHaveBeenCalledWith(blob);
    expect(request).not.toHaveBeenCalled(); // never the plugin's own token
  });

  it("passes the host's refusal on, a missing poster included", async () => {
    const rpc = createPluginRpc("plg-1", t, { trashedPoster: vi.fn(async () => { throw new Error("no poster"); }) });
    await expect(rpc.call("media.trashedPoster", { path })).rejects.toThrow("no poster");
  });

  it("refuses anything but one path of a sane length", async () => {
    const trashedPoster = vi.fn(async () => new Blob());
    const rpc = createPluginRpc("plg-1", t, { trashedPoster });
    for (const p of [undefined, null, "", 42, [path], { path }, "x".repeat(4097)]) {
      await expect(rpc.call("media.trashedPoster", { path: p })).rejects.toThrow("media.trashedPoster needs one trashed path");
    }
    expect(trashedPoster).not.toHaveBeenCalled();
    await rpc.call("media.trashedPoster", { path: "x".repeat(4096) });
    expect(trashedPoster).toHaveBeenCalledTimes(1);
  });
});

describe("catalogPosterUrl", () => {
  const usage = "media.catalogPoster needs a https://image.tmdb.org/t/p/<size>/<file> poster URL";

  it("builds the 342 px URL of a poster file, whatever size was named", () => {
    for (const [given, built] of [
      ["https://image.tmdb.org/t/p/w500/vOnTvcSsxdJWL9xgauljHHmFSN4.jpg", "https://image.tmdb.org/t/p/w342/vOnTvcSsxdJWL9xgauljHHmFSN4.jpg"],
      ["https://image.tmdb.org/t/p/original/a_b-C9.png", "https://image.tmdb.org/t/p/w342/a_b-C9.png"],
      ["https://image.tmdb.org/t/p/w92/abc.webp", "https://image.tmdb.org/t/p/w342/abc.webp"],
      ["https://image.tmdb.org/t/p/w342/abc.jpeg", "https://image.tmdb.org/t/p/w342/abc.jpeg"],
    ]) {
      expect(catalogPosterUrl(given)).toBe(built);
    }
  });

  it.each([
    ["another host", "https://evil.test/t/p/w342/a.jpg"],
    ["a host that only ends like it", "https://image.tmdb.org.evil.test/t/p/w342/a.jpg"],
    ["a host that only starts like it", "https://eviimage.tmdb.org/t/p/w342/a.jpg"],
    ["a subdomain", "https://x.image.tmdb.org/t/p/w342/a.jpg"],
    ["userinfo", "https://user:pass@image.tmdb.org/t/p/w342/a.jpg"],
    ["the host as userinfo of another", "https://image.tmdb.org@evil.test/t/p/w342/a.jpg"],
    ["the host as userinfo, scheme-relative", "//image.tmdb.org@evil.test/t/p/w342/a.jpg"],
    ["a scheme-relative URL", "//image.tmdb.org/t/p/w342/a.jpg"],
    ["a port", "https://image.tmdb.org:8443/t/p/w342/a.jpg"],
    ["the default port spelled out", "https://image.tmdb.org:443/t/p/w342/a.jpg"],
    ["a trailing dot on the host", "https://image.tmdb.org./t/p/w342/a.jpg"],
    ["an uppercase host", "https://IMAGE.TMDB.ORG/t/p/w342/a.jpg"],
    ["an uppercase scheme", "HTTPS://image.tmdb.org/t/p/w342/a.jpg"],
    ["http", "http://image.tmdb.org/t/p/w342/a.jpg"],
    ["a backslash for a slash", "https:\\\\image.tmdb.org\\t\\p\\w342\\a.jpg"],
    ["a path traversal", "https://image.tmdb.org/t/p/w342/../../x.jpg"],
    ["an encoded traversal", "https://image.tmdb.org/t/p/w342/%2e%2e/x.jpg"],
    ["an encoded slash", "https://image.tmdb.org/t/p/w342/a%2Fb.jpg"],
    ["a deeper path", "https://image.tmdb.org/t/p/w342/a/b.jpg"],
    ["another path", "https://image.tmdb.org/3/movie/603.jpg"],
    ["an unknown size", "https://image.tmdb.org/t/p/h632/a.jpg"],
    ["a size with no digits", "https://image.tmdb.org/t/p/w/a.jpg"],
    ["a query", "https://image.tmdb.org/t/p/w342/a.jpg?x=1"],
    ["an empty query", "https://image.tmdb.org/t/p/w342/a.jpg?"],
    ["a hash", "https://image.tmdb.org/t/p/w342/a.jpg#x"],
    ["an empty hash", "https://image.tmdb.org/t/p/w342/a.jpg#"],
    ["another extension", "https://image.tmdb.org/t/p/w342/a.svg"],
    ["no extension", "https://image.tmdb.org/t/p/w342/a"],
    ["two extensions", "https://image.tmdb.org/t/p/w342/a.jpg.html"],
    ["a space", "https://image.tmdb.org/t/p/w342/a b.jpg"],
    ["a leading space", " https://image.tmdb.org/t/p/w342/a.jpg"],
    ["a trailing newline", "https://image.tmdb.org/t/p/w342/a.jpg\n"],
    ["a tab inside the scheme", "ht\ttps://image.tmdb.org/t/p/w342/a.jpg"],
    ["a NUL", "https://image.tmdb.org/t/p/w342/a\u0000.jpg"],
    ["a data: URL", "data:image/png;base64,AAAA"],
    ["a javascript: URL", "javascript:alert(1)//image.tmdb.org/t/p/w342/a.jpg"],
    ["a blob: URL", "blob:https://image.tmdb.org/t/p/w342/a.jpg"],
    ["a file: URL", "file:///t/p/w342/a.jpg"],
    ["a server path", "/api/v1/admin/media/trash"],
    ["a very long file name", `https://image.tmdb.org/t/p/w342/${"a".repeat(129)}.jpg`],
    ["a very long string", `https://image.tmdb.org/t/p/w342/a.jpg${"#".repeat(100000)}`],
    ["nothing", ""],
  ])("refuses %s", (_what, url) => {
    expect(() => catalogPosterUrl(url)).toThrow(usage);
  });

  it("refuses what is not a string", () => {
    for (const v of [undefined, null, 42, {}, ["https://image.tmdb.org/t/p/w342/a.jpg"], { toString: () => "https://image.tmdb.org/t/p/w342/a.jpg" }]) {
      expect(() => catalogPosterUrl(v)).toThrow(usage);
    }
  });
});

describe("createPluginRpc media.catalogPoster", () => {
  const request = vi.fn(async () => okResponse({}));
  const t = { issueToken: vi.fn(async () => "tok"), request, posterToDataUrl: vi.fn(async () => "data:image/jpeg;base64,POSTER") };
  const url = "https://image.tmdb.org/t/p/w500/abc.jpg";

  it("is refused where the host gave no handler, as on the mobile and TV hosts", async () => {
    await expect(createPluginRpc("plg-1", t).call("media.catalogPoster", { url })).rejects.toThrow("method not permitted: media.catalogPoster");
    // media.trash does not carry it.
    await expect(createPluginRpc("plg-1", t, { trash: vi.fn(), trashedPoster: vi.fn() }).call("media.catalogPoster", { url })).rejects.toThrow("method not permitted: media.catalogPoster");
    expect(request).not.toHaveBeenCalled();
  });

  it("hands the host the URL it built, never the plugin's string", async () => {
    const catalogPoster = vi.fn(async () => new Blob(["x"], { type: "image/jpeg" }));
    const rpc = createPluginRpc("plg-1", t, { catalogPoster });
    await expect(rpc.call("media.catalogPoster", { url })).resolves.toBe("data:image/jpeg;base64,POSTER");
    expect(catalogPoster).toHaveBeenCalledWith("https://image.tmdb.org/t/p/w342/abc.jpg");
    expect(request).not.toHaveBeenCalled();
  });

  it("refuses a URL outside the allowlist before the host fetches anything", async () => {
    const catalogPoster = vi.fn(async () => new Blob());
    const rpc = createPluginRpc("plg-1", t, { catalogPoster });
    for (const bad of ["https://evil.test/t/p/w342/a.jpg", "https://image.tmdb.org@evil.test/t/p/w342/a.jpg", "http://localhost:9091/api/v1/admin/users", undefined, 7]) {
      await expect(rpc.call("media.catalogPoster", { url: bad })).rejects.toThrow("media.catalogPoster needs a https://image.tmdb.org/t/p/<size>/<file> poster URL");
    }
    expect(catalogPoster).not.toHaveBeenCalled();
  });
});

describe("fetchCatalogPoster", () => {
  const url = "https://image.tmdb.org/t/p/w342/abc.jpg";
  const image = (body: BlobPart, headers: Record<string, string> = { "content-type": "image/jpeg" }, status = 200) =>
    new Response(new Blob([body]), { status, headers });
  afterEach(() => vi.unstubAllGlobals());

  it("fetches without cookies, referrer or redirects, and answers the image", async () => {
    const fetchMock = vi.fn(async () => image("JPEG"));
    vi.stubGlobal("fetch", fetchMock);
    const blob = await fetchCatalogPoster(url);
    expect(blob.size).toBe(4);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(fetchMock).toHaveBeenCalledWith(url, { method: "GET", mode: "cors", credentials: "omit", referrerPolicy: "no-referrer", redirect: "error" });
  });

  it("answers no poster on a 404, and names any other status", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => image("", {}, 404)));
    await expect(fetchCatalogPoster(url)).rejects.toThrow("no poster");
    vi.stubGlobal("fetch", vi.fn(async () => image("", {}, 503)));
    await expect(fetchCatalogPoster(url)).rejects.toThrow("catalog poster unavailable: 503");
  });

  it("refuses what is not an image", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => image("<html>", { "content-type": "text/html" })));
    await expect(fetchCatalogPoster(url)).rejects.toThrow("catalog poster is not an image");
    vi.stubGlobal("fetch", vi.fn(async () => new Response("x", { status: 200, headers: {} })));
    await expect(fetchCatalogPoster(url)).rejects.toThrow("catalog poster is not an image");
  });

  it("refuses a body over the cap, announced or not", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => image("x", { "content-type": "image/jpeg", "content-length": String(MAX_CATALOG_POSTER_BYTES + 1) })));
    await expect(fetchCatalogPoster(url)).rejects.toThrow("catalog poster is too large");
    vi.stubGlobal("fetch", vi.fn(async () => image(new Uint8Array(MAX_CATALOG_POSTER_BYTES + 1))));
    await expect(fetchCatalogPoster(url)).rejects.toThrow("catalog poster is too large");
  });

  it("passes on a network or redirect failure", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => { throw new TypeError("Failed to fetch"); }));
    await expect(fetchCatalogPoster(url)).rejects.toThrow("Failed to fetch");
  });
});

describe("createPluginRpc media.restore", () => {
  it("is refused without a restore handler, and hands the host the paths once each", async () => {
    const t = { issueToken: vi.fn(async () => "tok"), request: vi.fn(async () => okResponse({})) };
    await expect(createPluginRpc("plg-1", t).call("media.restore", { paths: ["/m/.evey-trash/a.mkv"] })).rejects.toThrow("method not permitted: media.restore");
    const restore = vi.fn(async () => ({ restored: [], failed: [] }));
    const rpc = createPluginRpc("plg-1", t, { restore });
    await rpc.call("media.restore", { paths: ["/m/.evey-trash/a.mkv", "/m/.evey-trash/a.mkv"] });
    expect(restore).toHaveBeenCalledWith(["/m/.evey-trash/a.mkv"]);
    await expect(rpc.call("media.restore", { paths: [] })).rejects.toThrow();
    expect(t.request).not.toHaveBeenCalled();
  });

  it("takes 200 paths and refuses 201", async () => {
    const t = { issueToken: vi.fn(async () => "tok"), request: vi.fn(async () => okResponse({})) };
    const restore = vi.fn(async () => ({ restored: [], failed: [] }));
    const rpc = createPluginRpc("plg-1", t, { restore });
    const paths = Array.from({ length: 201 }, (_, i) => `/m/.evey-trash/${i}.mkv`);
    await expect(rpc.call("media.restore", { paths })).rejects.toThrow("media.restore needs 1 to 200 trashed paths");
    expect(restore).not.toHaveBeenCalled();
    await rpc.call("media.restore", { paths: paths.slice(0, 200) });
    expect(restore).toHaveBeenCalledWith(paths.slice(0, 200));
  });
});

describe("createPluginRpc media.trashed", () => {
  const request = vi.fn(async () => okResponse({}));
  const t = { issueToken: vi.fn(async () => "tok"), request };

  it("is refused where the host gave no handler, without touching the server", async () => {
    await expect(createPluginRpc("plg-1", t).call("media.trashed", {})).rejects.toThrow("method not permitted: media.trashed");
    // A trash handler alone does not open the listing.
    await expect(createPluginRpc("plg-1", t, { trash: vi.fn() }).call("media.trashed", {})).rejects.toThrow("method not permitted: media.trashed");
    expect(request).not.toHaveBeenCalled();
  });

  it("returns what the host's handler read, and never touches the network itself", async () => {
    const list = { items: [{ trashedPath: "/m/.evey-trash/a.mkv", size: 10 }], totalSize: 10 };
    const trashed = vi.fn(async () => list);
    const rpc = createPluginRpc("plg-1", t, { trashed });
    await expect(rpc.call("media.trashed", { anything: "ignored" })).resolves.toEqual(list);
    expect(trashed).toHaveBeenCalledWith();
    expect(request).not.toHaveBeenCalled();
  });
});

describe("createPluginRpc media.purge", () => {
  const request = vi.fn(async () => okResponse({}));
  const t = { issueToken: vi.fn(async () => "tok"), request };
  const path = (i: number) => `/m/.evey-trash/${i}.mkv`;

  it("is refused where the host gave no purge handler, without touching the server", async () => {
    await expect(createPluginRpc("plg-1", t).call("media.purge", { paths: [path(1)] })).rejects.toThrow("method not permitted: media.purge");
    await expect(createPluginRpc("plg-1", t).call("media.purge", { all: true })).rejects.toThrow("method not permitted: media.purge");
    await expect(createPluginRpc("plg-1", t, { trash: vi.fn(), trashed: vi.fn() }).call("media.purge", { all: true })).rejects.toThrow("method not permitted: media.purge");
    expect(request).not.toHaveBeenCalled();
  });

  it("hands the host the paths, once each, and never touches the network itself", async () => {
    const purge = vi.fn(async () => ({ purged: [], freedBytes: 0, failed: [] }));
    const rpc = createPluginRpc("plg-1", t, { purge });
    await rpc.call("media.purge", { paths: [path(1), path(2), path(1)] });
    expect(purge).toHaveBeenCalledWith([path(1), path(2)]);
    expect(request).not.toHaveBeenCalled();
  });

  it("hands the host { all: true } for the whole trash", async () => {
    const purge = vi.fn(async () => ({}));
    const rpc = createPluginRpc("plg-1", t, { purge });
    await rpc.call("media.purge", { all: true });
    expect(purge).toHaveBeenCalledWith({ all: true });
  });

  it("takes 500 paths and refuses 501", async () => {
    const purge = vi.fn(async () => ({}));
    const rpc = createPluginRpc("plg-1", t, { purge });
    const paths = Array.from({ length: 501 }, (_, i) => path(i));
    await expect(rpc.call("media.purge", { paths })).rejects.toThrow("media.purge needs 1 to 500 trashed paths");
    expect(purge).not.toHaveBeenCalled();
    await rpc.call("media.purge", { paths: paths.slice(0, 500) });
    expect(purge).toHaveBeenCalledWith(paths.slice(0, 500));
  });

  it("refuses a malformed or ambiguous request before asking anyone", async () => {
    const purge = vi.fn(async () => ({}));
    const rpc = createPluginRpc("plg-1", t, { purge });
    await expect(rpc.call("media.purge", {})).rejects.toThrow();
    await expect(rpc.call("media.purge", { paths: [] })).rejects.toThrow();
    await expect(rpc.call("media.purge", { paths: "/m/.evey-trash/a.mkv" })).rejects.toThrow();
    await expect(rpc.call("media.purge", { paths: [42] })).rejects.toThrow();
    await expect(rpc.call("media.purge", { paths: ["x".repeat(4097)] })).rejects.toThrow();
    // all must be the boolean true, and never comes with a list.
    await expect(rpc.call("media.purge", { all: "true" })).rejects.toThrow();
    await expect(rpc.call("media.purge", { all: false })).rejects.toThrow();
    await expect(rpc.call("media.purge", { all: true, paths: [path(1)] })).rejects.toThrow();
    expect(purge).not.toHaveBeenCalled();
  });
});

describe("createPluginRpc media.request", () => {
  const t = { issueToken: vi.fn(async () => "tok"), request: vi.fn(async () => okResponse({})) };
  const movie = (tmdbId: number) => ({ type: "movie", tmdbId });

  it("is refused where the host does not offer it, a trash page included", async () => {
    await expect(createPluginRpc("plg-1", t).call("media.request", { items: [movie(603)] })).rejects.toThrow("method not permitted: media.request");
    await expect(createPluginRpc("plg-1", t, { trash: vi.fn(), purge: vi.fn() }).call("media.request", { items: [movie(603)] })).rejects.toThrow("method not permitted: media.request");
    expect(t.request).not.toHaveBeenCalled();
  });

  it("hands the host the films, repeats dropped and nothing else of what the plugin sent", async () => {
    const request = vi.fn(async () => ({ requested: [] }));
    const rpc = createPluginRpc("plg-1", t, { request });
    await expect(rpc.call("media.request", { items: [movie(603), { type: "movie", tmdbId: 604, title: "Forged title", posterUrl: "https://evil.test/p.jpg" }, movie(603)] })).resolves.toEqual({ requested: [] });
    expect(request).toHaveBeenCalledTimes(1);
    expect(request).toHaveBeenCalledWith([{ type: "movie", tmdbId: 603 }, { type: "movie", tmdbId: 604 }]);
    expect(t.issueToken).not.toHaveBeenCalled(); // the viewer's session, never the plugin token
  });

  it("takes 50 films a call and refuses the 51st", async () => {
    const request = vi.fn(async () => ({}));
    const rpc = createPluginRpc("plg-1", t, { request });
    const items = Array.from({ length: 51 }, (_, i) => movie(i + 1));
    await expect(rpc.call("media.request", { items })).rejects.toThrow("media.request needs 1 to 50 items");
    expect(request).not.toHaveBeenCalled();
    await rpc.call("media.request", { items: items.slice(0, 50) });
    expect(request).toHaveBeenCalledTimes(1);
  });

  it("refuses a series by name, and the film sent beside it", async () => {
    const request = vi.fn(async () => ({}));
    const rpc = createPluginRpc("plg-1", t, { request });
    await expect(rpc.call("media.request", { items: [movie(603), { type: "tv", tmdbId: 1399 }] })).rejects.toThrow("series are not supported yet");
    expect(request).not.toHaveBeenCalled();
  });

  it("refuses anything that is not a list of films with a TMDB id", async () => {
    const request = vi.fn(async () => ({}));
    const rpc = createPluginRpc("plg-1", t, { request });
    for (const items of [undefined, [], "603", [603], [null], [{ tmdbId: 603 }], [{ type: "music", tmdbId: 603 }], [movie(0)], [movie(-1)], [movie(1.5)], [{ type: "movie", tmdbId: "603" }], [movie(2 ** 31)]]) {
      await expect(rpc.call("media.request", { items })).rejects.toThrow("media.request needs 1 to 50 items");
    }
    expect(request).not.toHaveBeenCalled();
  });
});

describe("createPluginRpc media.mergeSeries", () => {
  const request = vi.fn(async () => okResponse({}));
  const t = { issueToken: vi.fn(async () => "tok"), request };

  it("is refused where the host gave no merge handler, without touching the server", async () => {
    const args = { from: "s1", into: "s2" };
    await expect(createPluginRpc("plg-1", t).call("media.mergeSeries", args)).rejects.toThrow("method not permitted: media.mergeSeries");
    // Neither media.trash nor media.request carries it.
    await expect(createPluginRpc("plg-1", t, { trash: vi.fn(), purge: vi.fn(), request: vi.fn() }).call("media.mergeSeries", args)).rejects.toThrow("method not permitted: media.mergeSeries");
    expect(request).not.toHaveBeenCalled();
  });

  it("hands the host the two ids alone, and never touches the network itself", async () => {
    const mergeSeries = vi.fn(async () => ({ moved: [] }));
    const rpc = createPluginRpc("plg-1", t, { mergeSeries });
    await expect(rpc.call("media.mergeSeries", { from: "s1", into: "s2", title: "Forged title", folder: "/etc" })).resolves.toEqual({ moved: [] });
    expect(mergeSeries).toHaveBeenCalledWith({ from: "s1", into: "s2" });
    expect(request).not.toHaveBeenCalled();
  });

  it("refuses anything but two different ids of a sane length before asking anyone", async () => {
    const mergeSeries = vi.fn(async () => ({}));
    const rpc = createPluginRpc("plg-1", t, { mergeSeries });
    const usage = "media.mergeSeries needs { from, into }: two different series ids";
    for (const args of [
      {},
      { from: "s1" },
      { into: "s2" },
      { from: "", into: "s2" },
      { from: "s1", into: "" },
      { from: "s1", into: "s1" },
      { from: 1, into: 2 },
      { from: ["s1"], into: "s2" },
      { from: "s1", into: { id: "s2" } },
      { from: "x".repeat(65), into: "s2" },
      { from: "s1", into: "x".repeat(65) },
    ]) {
      await expect(rpc.call("media.mergeSeries", args as Record<string, unknown>)).rejects.toThrow(usage);
    }
    expect(mergeSeries).not.toHaveBeenCalled();
    await rpc.call("media.mergeSeries", { from: "x".repeat(64), into: "s2" });
    expect(mergeSeries).toHaveBeenCalledTimes(1);
  });
});
