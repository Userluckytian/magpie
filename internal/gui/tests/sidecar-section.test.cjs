// Browser check of the Providers page's Sidecar block and its globe button,
// using mocked API routes (no backend, no external processes).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const PANEL_URL = "http://127.0.0.1:58123/?gateway=http%3A%2F%2F127.0.0.1%3A3425%2Fv1&plugin=hermes";

function fixture(lang, webMode) {
  const rows = [
    { id: "hermes", name: "Hermes", version: "1.0", kind: "chat", state: "running", port: 58123, baseUrl: "http://127.0.0.1:58123", panelUrl: "http://127.0.0.1:58123/", panelAvailable: true, enabledByUser: true, models: ["m1"] },
    { id: "viggle", name: "Viggle Farm", version: "1.0", kind: "service", state: "running", port: 58124, baseUrl: "http://127.0.0.1:58124", panelUrl: "http://127.0.0.1:58124/", panelAvailable: true, enabledByUser: true },
    { id: "off-p", name: "Off Pool", version: "1.0", kind: "chat", state: "stopped", port: 0, panelAvailable: false, enabledByUser: false },
    { id: "nc-p", name: "Need Config P", version: "1.0", kind: "chat", state: "need_config", port: 58125, baseUrl: "http://127.0.0.1:58125", panelUrl: "http://127.0.0.1:58125/", panelAvailable: true, enabledByUser: true },
  ];
  const providers = { providers: [], presets: [], excluded: [], gateway: { running: true, window: true } };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  const calls = [];
  const route = async (route) => {
    const request = route.request(), url = new URL(request.url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${webMode}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/sidecars") return json({ pluginsDir: "D:/fake-sidecars", plugins: rows });
    if (url.pathname === "/api/sidecar/open-panel") {
      const body = request.postDataJSON();
      calls.push({ path: "/api/sidecar/open-panel", body });
      if (!body || body.id !== "hermes") return json({ error: "panel_unavailable", code: "panel_unavailable" }, 409);
      return json({ url: PANEL_URL });
    }
    if (url.pathname === "/api/sidecar/start") {
      const body = request.postDataJSON();
      calls.push({ path: "/api/sidecar/start", body });
      const r = rows.find((x) => x.id === body.id);
      if (r) r.state = "starting";
      return json({ ok: true });
    }
    if (url.pathname === "/api/sidecar/stop") {
      const body = request.postDataJSON();
      calls.push({ path: "/api/sidecar/stop", body });
      const r = rows.find((x) => x.id === body.id);
      if (r) { r.state = "stopped"; r.enabledByUser = false; }
      return json({ ok: true });
    }
    if (url.pathname === "/api/sidecar/config" && request.method() === "GET") {
      return json({ id: "hermes", private: { panel: "sidecar" } });
    }
    if (url.pathname === "/api/open") {
      calls.push({ path: "/api/open", body: request.postDataJSON() });
      return route.fulfill({ status: 204, body: "" });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)] || "application/octet-stream";
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
  return { route, calls };
}

const browserOpts = () => (process.env.PLAYWRIGHT_CHANNEL ? { channel: process.env.PLAYWRIGHT_CHANNEL } : { channel: "chromium" });

test("chromium: Sidecar block renders and globe opens loopback panel in desktop mode", { timeout: 120000 }, async (t) => {
  const browser = await chromium.launch(browserOpts());
  t.after(() => browser.close());
  for (const lang of ["en", "zh"]) {
    await t.test(lang, async () => {
      const ctx = await browser.newContext({ viewport: { width: 1100, height: 900 }, reducedMotion: "reduce" });
      const page = await ctx.newPage(), f = fixture(lang, false), errors = [];
      t.after(() => ctx.close());
      page.setDefaultTimeout(10000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.addInitScript(() => { window.__popupCalls = []; });
      await page.route("**/*", f.route);
      await page.goto("http://magpie.test/?view=providers");

      // Default collapsed: compact header bar shows count without rows taking space
      await page.waitForFunction(() => document.querySelector("#sidecarHost .sc-count")?.textContent === "4");
      const foldBtn = page.locator("#sidecarHost .sc-fold");
      assert.equal(await foldBtn.count(), 1, "Sidecar card has a fold header button");
      assert.equal(await foldBtn.getAttribute("aria-expanded"), "false", "first visit starts collapsed");
      assert.equal(await page.locator("#sidecarHost .sc-body").isVisible(), false, "body hidden while collapsed");
      assert(await page.locator("#sidecarHost .sc-card").evaluate((el) => el.getBoundingClientRect().height) < 100, "collapsed card stays under 100px tall");

      // Expand via header click
      await foldBtn.click();
      assert.equal(await foldBtn.getAttribute("aria-expanded"), "true");
      assert.equal(await page.locator("#sidecarHost .sc-body").isVisible(), true, "body visible after expand");

      await page.locator("#sidecarHost .sc-row").nth(3).waitFor();
      assert.equal(await page.locator("#sidecarHost .sc-row").count(), 4);
      const globes = page.locator("#sidecarHost .sc-globe");
      assert.equal(await globes.count(), 4);
      assert.equal(await globes.nth(0).isEnabled(), true, "running panel-enabled row globe enabled");
      assert.equal(await globes.nth(2).isEnabled(), false, "stopped row globe disabled");

      const label = await page.evaluate(() => t("Open sidecar panel"));
      assert.equal(await globes.nth(0).getAttribute("aria-label"), label);
      if (lang === "zh") assert.equal(label, "打开 Sidecar 面板", "zh translation for globe label");

      await globes.nth(0).click();
      for (let i = 0; i < 40; i++) {
        if (f.calls.some((c) => c.path === "/api/open")) break;
        await page.waitForTimeout(50);
      }
      const op = f.calls.find((c) => c.path === "/api/sidecar/open-panel");
      const opn = f.calls.find((c) => c.path === "/api/open");
      assert(op && op.body.id === "hermes", "open-panel called with id hermes");
      assert(opn && opn.body.url === PANEL_URL, "api/open called with server-derived loopback URL");

      // Start button posts start for stopped plugin
      const offRow = page.locator("#sidecarHost .sc-row").nth(2);
      await offRow.locator("button", { hasText: await page.evaluate(() => t("Start")) }).click();
      for (let i = 0; i < 40; i++) {
        if (f.calls.some((c) => c.path === "/api/sidecar/start")) break;
        await page.waitForTimeout(50);
      }
      assert(f.calls.some((c) => c.path === "/api/sidecar/start" && c.body.id === "off-p"), "Start posted for stopped plugin");

      // C4: need_config row must show Stop (process is alive), not Start
      const stopLabel = await page.evaluate(() => t("Stop"));
      const startLabel = await page.evaluate(() => t("Start"));
      const ncRow = page.locator("#sidecarHost .sc-row").nth(3);
      const ncStop = ncRow.locator("button", { hasText: stopLabel });
      assert.equal(await ncStop.count(), 1, "need_config row must render Stop button");
      assert.equal(await ncRow.locator("button", { hasText: startLabel }).count(), 0, "need_config row must NOT render Start button");
      assert.equal(await globes.nth(3).isEnabled(), false, "need_config row globe stays disabled until running");
      await ncStop.first().click();
      for (let i = 0; i < 40; i++) {
        if (f.calls.some((c) => c.path === "/api/sidecar/stop")) break;
        await page.waitForTimeout(50);
      }
      assert(f.calls.some((c) => c.path === "/api/sidecar/stop" && c.body.id === "nc-p"), "Stop on need_config posts /api/sidecar/stop with id nc-p");

      if (lang === "en") {
        // unsaved directory draft survives 4s background poll
        const dirInput = page.locator("#sidecarHost .sc-dir");
        await dirInput.fill("D:/user-draft-not-saved");
        await page.waitForTimeout(4500);
        assert.equal(await dirInput.inputValue(), "D:/user-draft-not-saved", "background poll must not overwrite typed draft");

        // Folding keeps drafts and persists collapsed state across reloads
        await foldBtn.click();
        assert.equal(await foldBtn.getAttribute("aria-expanded"), "false");
        await foldBtn.click();
        assert.equal(await dirInput.inputValue(), "D:/user-draft-not-saved", "collapse/expand must preserve unsaved input draft");

        await foldBtn.click(); // collapse and reload to check persistence
        await page.reload();
        await page.waitForFunction(() => document.querySelector("#sidecarHost .sc-count")?.textContent === "4");
        const foldAfterReload = page.locator("#sidecarHost .sc-fold");
        assert.equal(await foldAfterReload.getAttribute("aria-expanded"), "false", "explicit collapse persists across reload");
        await foldAfterReload.click();
        assert.equal(await foldAfterReload.getAttribute("aria-expanded"), "true", "explicit expand persists and expands");
        await page.reload();
        await page.waitForFunction(() => document.querySelector("#sidecarHost .sc-count")?.textContent === "4");
        assert.equal(await page.locator("#sidecarHost .sc-fold").getAttribute("aria-expanded"), "true", "explicit expand persists across reload");
      }

      assert.equal(await page.evaluate(() => window.__popupCalls.length), 0);
      assert.deepEqual(errors, [], "no page errors");
    });
  }
});

test("chromium: Sidecar globe opens a new tab in magpie web mode", { timeout: 60000 }, async (t) => {
  const browser = await chromium.launch(browserOpts());
  t.after(() => browser.close());
  const ctx = await browser.newContext({ viewport: { width: 1100, height: 900 } });
  const page = await ctx.newPage(), f = fixture("en", true);
  t.after(() => ctx.close());
  page.setDefaultTimeout(10000);
  page.setDefaultNavigationTimeout(60000);
  await page.addInitScript(() => {
    const orig = window.open;
    window.__openedUrls = [];
    window.open = (u, target, features) => { window.__openedUrls.push(String(u)); return null; };
    void orig;
  });
  await page.route("**/*", f.route);
  await page.goto("http://magpie.test/?view=providers");
  await page.waitForFunction(() => document.querySelector("#sidecarHost .sc-count")?.textContent === "4");
  assert.equal(await page.locator("#sidecarHost .sc-fold").getAttribute("aria-expanded"), "false", "web mode also defaults to collapsed");
  await page.locator("#sidecarHost .sc-fold").click();
  await page.locator("#sidecarHost .sc-globe").nth(0).waitFor();
  await page.locator("#sidecarHost .sc-globe").nth(0).click();
  await page.waitForFunction(() => (window.__openedUrls || []).length > 0);
  const opened = await page.evaluate(() => window.__openedUrls);
  assert.deepEqual(opened, [PANEL_URL], "web mode opens returned loopback URL in a new tab");
  assert(!f.calls.some((c) => c.path === "/api/open"), "web mode uses window.open instead of backend /api/open");
});
