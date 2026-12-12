// E2E for native (server-driven UI) plugin surfaces, on the two reference
// plugins of examples/plugins: sdui-library-stats (read-only) and
// sdui-watch-notes (interactive). Each is uploaded as an administrator would
// upload it, then driven through the real server, the real plugin process and
// the web app:
//
//   - the public plugin list names the surfaces;
//   - the surface endpoint serves a validated document, and follows the
//     contract of docs/api/native-ui-client.md on versions and unknown slots;
//   - the web app draws both in their slots, natively (no frame);
//   - a pressed button reaches the plugin and the panel it answers is drawn.
//
// Build the packages first: make plugin-zips

import { test, expect, request as playwrightRequest } from "@playwright/test";
import type { APIRequestContext } from "@playwright/test";
import * as fs from "node:fs";
import * as path from "node:path";
import { fileURLToPath } from "node:url";
import { getAccessToken, uploadPluginZip } from "./helpers/plugin-helpers";
import { gotoRandomMovie } from "./scenarios/shared/helpers";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const STORAGE_STATE = path.join(__dirname, ".auth-state.json");
const BASE_URL = process.env.BASE_URL ?? "https://evey.test";
const ZIP_DIR = path.join(__dirname, "..", "plugins");
const STATS = "sdui-library-stats";
const NOTES = "sdui-watch-notes";

test.use({ storageState: STORAGE_STATE, ignoreHTTPSErrors: true });

const bearer = (token: string) => ({ Authorization: `Bearer ${token}` });

interface AdminPlugin {
  id: string;
  name: string;
  state?: string;
}

async function adminPlugins(api: APIRequestContext, token: string): Promise<AdminPlugin[]> {
  const res = await api.get(`${BASE_URL}/api/v1/admin/plugins`, { headers: bearer(token) });
  if (!res.ok()) return [];
  return ((await res.json()).plugins ?? []) as AdminPlugin[];
}

async function uninstall(api: APIRequestContext, token: string, name: string) {
  for (const p of await adminPlugins(api, token)) {
    if (p.name === name) await api.delete(`${BASE_URL}/api/v1/admin/plugins/${p.id}`, { headers: bearer(token) });
  }
}

// Uploads one example and waits for its process to run; returns its id.
async function install(api: APIRequestContext, token: string, name: string): Promise<string> {
  await uninstall(api, token, name);
  const zip = path.join(ZIP_DIR, `${name}.zip`);
  const uploaded = await uploadPluginZip(api, token, zip);
  expect(uploaded.status, `upload of ${name} failed: ${JSON.stringify(uploaded.body)}`).toBe(200);
  const id = String(uploaded.body["id"] ?? "");
  expect(id, "the upload answers the plugin's id").not.toBe("");

  let state = "";
  for (let i = 0; i < 40 && state !== "PLUGIN_STATE_RUNNING"; i++) {
    state = (await adminPlugins(api, token)).find((p) => p.id === id)?.state ?? "";
    if (state !== "PLUGIN_STATE_RUNNING") await new Promise((r) => setTimeout(r, 500));
  }
  expect(state, `${name} should reach the running state`).toBe("PLUGIN_STATE_RUNNING");
  return id;
}

test.describe("Native plugin surfaces (server-driven UI)", () => {
  // One browser: the test owns two server-side plugins for its whole length,
  // and three projects installing and uninstalling them against one server
  // would pull them from under each other. Nothing drawn here is specific to
  // an engine: the surfaces are plain elements of the app.
  test.skip(({ browserName }) => browserName !== "chromium", "owns server-side plugins");
  test.skip(
    !fs.existsSync(path.join(ZIP_DIR, `${STATS}.zip`)) || !fs.existsSync(path.join(ZIP_DIR, `${NOTES}.zip`)),
    "example packages missing: run make plugin-zips",
  );
  test.describe.configure({ mode: "serial" });

  let api: APIRequestContext;
  let token = "";
  let statsId = "";
  let notesId = "";

  test.beforeAll(async ({ browser }) => {
    const context = await browser.newContext({ storageState: STORAGE_STATE, ignoreHTTPSErrors: true });
    const page = await context.newPage();
    token = await getAccessToken(page);
    await context.close();
    // Bearer only: the browser's cookies would bring CSRF into every write.
    api = await playwrightRequest.newContext({ ignoreHTTPSErrors: true });
    statsId = await install(api, token, STATS);
    notesId = await install(api, token, NOTES);
  });

  test.afterAll(async () => {
    if (!api) return;
    await uninstall(api, token, STATS);
    await uninstall(api, token, NOTES);
    await api.dispose();
  });

  test("the plugin list names each plugin's surfaces", async () => {
    const res = await api.get(`${BASE_URL}/api/v1/plugins`, { headers: bearer(token) });
    expect(res.ok()).toBeTruthy();
    const plugins = (await res.json()).plugins as { id: string; sdui: { slot: string }[]; frontend: unknown[] }[];
    const stats = plugins.find((p) => p.id === statsId);
    const notes = plugins.find((p) => p.id === notesId);
    expect(stats?.sdui.map((s) => s.slot).sort()).toEqual(["home.section", "library.sidebar"]);
    expect(notes?.sdui.map((s) => s.slot)).toEqual(["media.detail.sidebar"]);
    expect(stats?.frontend).toEqual([]);
  });

  test("the surface endpoint serves a validated document and keeps its contract", async () => {
    const url = `${BASE_URL}/api/v1/plugins/${statsId}/sdui/home.section`;

    const res = await api.get(`${url}?surface=other&version=1`, { headers: bearer(token) });
    expect(res.status()).toBe(200);
    expect(res.headers()["cache-control"]).toBe("no-store");
    const doc = await res.json();
    expect(doc.version).toBe(1);
    expect(["stack", "grid"]).toContain(doc.layout);
    expect(Array.isArray(doc.nodes)).toBe(true);
    expect(doc.nodes.length).toBeGreaterThan(0);
    expect(doc.nodes[0].type).toBe("panel");

    // A client that draws another version is told which one the server speaks.
    const future = await api.get(`${url}?version=2`, { headers: bearer(token) });
    expect(future.status()).toBe(400);
    expect((await future.json()).supported).toEqual([1]);

    // A slot the plugin did not declare, and a signed-out caller.
    const undeclared = await api.get(`${BASE_URL}/api/v1/plugins/${statsId}/sdui/media.detail.sidebar`, { headers: bearer(token) });
    expect(undeclared.status()).toBe(404);
    const anonymous = await api.get(url);
    expect(anonymous.status()).toBe(401);
  });

  test("the home draws the library stats natively", async ({ page }) => {
    await page.goto(`${BASE_URL}/home`, { waitUntil: "domcontentloaded" });
    const surface = page.locator(`[data-testid="sdui-surface"][data-plugin-id="${statsId}"]`);
    await expect(surface).toBeVisible({ timeout: 20_000 });
    // Drawn with the app's own elements: no frame for this plugin.
    await expect(page.locator(`iframe[title*="${statsId}"]`)).toHaveCount(0);
    await expect(surface.locator('[data-sdui-node="panel"]').first()).toBeVisible();
    // An empty library draws one panel with a line of text; a filled one
    // draws the bars, the table and the link.
    const filled = (await surface.locator('[data-sdui-node="statBar"]').count()) > 0;
    if (filled) {
      await expect(surface.getByRole("progressbar").first()).toBeVisible();
      await expect(surface.locator('[data-sdui-node="table"]')).toBeVisible();
      await surface.locator('[data-sdui-node="link"]').click();
      await expect(page).toHaveURL(/\/search/);
    } else {
      await expect(surface.locator('[data-sdui-node="text"]').first()).toBeVisible();
    }
  });

  test("a title's page records a verdict through the plugin", async ({ page }) => {
    const mediaId = await gotoRandomMovie(page);
    test.skip(!mediaId, "No movie in this library");
    const endpoint = `${BASE_URL}/api/v1/plugins/${notesId}/sdui/media.detail.sidebar`;
    const query = `?surface=other&version=1&mediaId=${mediaId}`;

    // The panel as a third-party client reads it. The labels are taken from
    // the document, so the test holds whatever language the account speaks.
    interface Button { type: "button"; label: string; action: { type: string; name?: string; params?: Record<string, string> } | null }
    interface Panel { state: string; score: string; buttons: Button[] }
    const read = (doc: { nodes: { children: ({ type: string; value?: string } | Button)[] }[] }): Panel => {
      const children = doc.nodes[0].children;
      const texts = children.filter((n) => n.type === "text") as { value: string }[];
      return { state: texts[0].value, score: texts[1].value, buttons: children.filter((n) => n.type === "button") as Button[] };
    };
    const fetchPanel = async () => read(await (await api.get(endpoint + query, { headers: bearer(token) })).json());
    const invoke = async (name: string, params: Record<string, string> = {}) => {
      const res = await api.post(`${endpoint}/actions${query}`, { headers: bearer(token), data: { name, params } });
      expect(res.status()).toBe(200);
      return read(await res.json());
    };
    const labelOf = (panel: Panel, match: (b: Button) => boolean) => panel.buttons.find(match)!.label;

    // Start from no verdict, whatever an earlier run left behind.
    const none = await invoke("clear");
    expect(none.buttons.some((b) => b.action?.name === "clear")).toBe(false);
    // The three kinds of action are all offered.
    expect(new Set(none.buttons.map((b) => b.action?.type))).toEqual(new Set(["invoke", "refresh", "navigate"]));

    await page.reload({ waitUntil: "domcontentloaded" });
    const surface = page.locator(`[data-testid="sdui-surface"][data-plugin-id="${notesId}"]`);
    await expect(surface).toBeVisible({ timeout: 20_000 });
    await surface.scrollIntoViewIfNeeded();
    await expect(surface.getByText(none.state).first()).toBeVisible();
    // The node of a later schema version is drawn as its fallback text.
    await expect(surface.getByText(none.score)).toBeVisible();

    // Press "like" in the app: the plugin stores it and answers a new panel.
    const like = labelOf(none, (b) => b.action?.name === "verdict" && b.action.params?.value === "like");
    await surface.getByRole("button", { name: like, exact: true }).click();
    await expect(surface.getByText(none.state)).toHaveCount(0, { timeout: 10_000 });
    const liked = await fetchPanel();
    expect(liked.state).not.toBe(none.state);
    expect(liked.buttons.some((b) => b.action?.name === "clear")).toBe(true);
    await expect(surface.getByText(liked.state).first()).toBeVisible();
    await expect(surface.getByText(liked.score)).toBeVisible();

    // The verdict is kept server-side by the plugin: a reload shows it again.
    await page.reload({ waitUntil: "domcontentloaded" });
    await expect(surface.getByText(liked.state).first()).toBeVisible({ timeout: 20_000 });

    // Clear it over the API, as another client would, then press the refresh
    // button in the app: it asks the plugin again and shows the change.
    await invoke("clear");
    const reload = labelOf(liked, (b) => b.action?.type === "refresh");
    await surface.getByRole("button", { name: reload, exact: true }).click();
    await expect(surface.getByText(none.state).first()).toBeVisible({ timeout: 10_000 });

    // An action the plugin did not offer changes nothing.
    const ignored = await invoke("delete-everything");
    expect(ignored.state).toBe(none.state);
  });
});
