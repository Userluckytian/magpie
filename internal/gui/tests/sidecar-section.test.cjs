// Browser check of the Sidecar plugins group on Plugins > Installed and its
// actions, using mocked API routes (no backend, no external processes).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const PANEL_URL = "http://127.0.0.1:58123/?gateway=http%3A%2F%2F127.0.0.1%3A13425%2Fv1&plugin=hermes";

function sidecarRows() {
  return [
    { id: "hermes", name: "Hermes", version: "1.0", kind: "chat", state: "running", port: 58123, baseUrl: "http://127.0.0.1:58123", panelUrl: "http://127.0.0.1:58123/", panelAvailable: true, enabledByUser: true, models: ["m1", "m2", "m3", "m4"], modelsDetail: [{ id: "m1", context_window: 128000, max_output_tokens: 16000 }, { id: "m2", context_window: 64000 }], defaultModels: ["m1", "m2", "m3"], configEditable: false, exposedCount: 2, exposedModels: ["m1", "m3"], exposedNoModels: false, exposedMatch: [], providerId: "sp-hermes", providerExists: true, path: "D:/fake-sidecars/hermes", startedAt: "2026-12-29T10:00:00+08:00", restartCount: 2 },
    { id: "viggle", name: "Viggle Farm", version: "1.0", kind: "service", state: "running", port: 58124, baseUrl: "http://127.0.0.1:58124", panelUrl: "http://127.0.0.1:58124/", panelAvailable: true, enabledByUser: true, models: [], defaultModels: [], configEditable: true, exposedCount: 0, exposedModels: [], path: "D:/fake-sidecars/viggle" },
    { id: "off-p", name: "Off Pool", version: "1.0", kind: "chat", state: "stopped", port: 0, panelAvailable: false, enabledByUser: false, models: ["m1"], defaultModels: ["m1"], configEditable: true, exposedCount: 0, exposedModels: [], path: "D:/fake-sidecars/off-p" },
    { id: "nc-p", name: "Need Config P", version: "1.0", kind: "chat", state: "need_config", port: 58125, baseUrl: "http://127.0.0.1:58125", panelUrl: "http://127.0.0.1:58125/", panelAvailable: true, enabledByUser: true, models: ["m1"], defaultModels: ["m1"], configEditable: true, exposedCount: 0, exposedModels: [], path: "D:/fake-sidecars/nc-p" },
  ];
}

const npmPlugin = { spec: "@magpie-community/opencode-alpha-auth", ownName: "Alpha", providers: ["Alpha"], version: "1.0.0", moved: [], off: false };
const npmPagePlugin = { spec: "magpie-bravo-page", ownName: "Bravo", providers: [], version: "0.1.0", moved: [], off: false, isPage: true, page: { title: "Bravo", reads: [] } };

function fixture(lang, webMode, npmList) {
  const rows = sidecarRows();
  const providers = { providers: [{ id: "sp-hermes", name: "Hermes", host: "127.0.0.1:58123", chat: "http://127.0.0.1:58123/v1", key: { set: true, masked: "••••" }, models: [{ id: "m1", on: true }], agents: [], off: false }], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  const calls = [];
  const flags = { unownedNext: false, refreshModels: null };
  const route = async (route) => {
    const request = route.request(), url = new URL(request.url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${webMode}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json({ bun: true, bunVersion: "1.5.0", plugins: npmList, picker: false, movable: [], mirror: false });
    if (url.pathname === "/api/plugins/listings") return json({ listings: [] });
    if (url.pathname === "/api/plugins/npm") return json({ npm: {} });
    if (url.pathname === "/api/plugins/github") return json({ repos: [] });
    if (url.pathname === "/api/plugin-pages") return json([]);
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/sidecars") return json({ pluginsDir: "D:/fake-sidecars", plugins: rows });
    if (url.pathname === "/api/sidecar/models") {
      if (flags.unownedNext) { flags.unownedNext = false; return json({ error: "provider_not_owned", code: "provider_not_owned" }, 409); }
      const body = request.postDataJSON();
      calls.push({ path: "/api/sidecar/models", body });
      const r = rows.find((x) => x.id === body.id);
      if (!r) return json({ error: "unknown_plugin", code: "unknown_plugin" }, 404);
      const chosen = new Set(body.models || []);
      for (const pat of (body.match || [])) {
        if (pat.includes("*")) {
          const needle = pat.replace(/\*/g, "");
          for (const id of r.models) if (id.includes(needle)) chosen.add(id);
        }
      }
      r.exposedModels = body.noModels ? [] : r.models.filter((id) => chosen.has(id));
      r.exposedCount = r.exposedModels.length;
      r.exposedNoModels = !!body.noModels;
      r.exposedMatch = body.match || [];
      return json({ ok: true, exposedModels: r.exposedModels, exposedCount: r.exposedCount });
    }
    if (url.pathname === "/api/sidecar/refresh-models") {
      const body = request.postDataJSON();
      calls.push({ path: "/api/sidecar/refresh-models", body });
      const r = rows.find((x) => x.id === body.id);
      if (!r) return json({ error: "unknown_plugin", code: "unknown_plugin" }, 404);
      if (Array.isArray(flags.refreshModels)) {
        r.models = flags.refreshModels.slice();
        r.defaultModels = (r.defaultModels || []).filter((m) => r.models.includes(m));
        r.exposedModels = (r.exposedModels || []).filter((m) => r.models.includes(m));
        r.exposedCount = r.exposedModels.length;
      }
      return json({ ok: true, plugin: r });
    }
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
      const id = url.searchParams.get("id");
      const r = rows.find((x) => x.id === id);
      if (!r) return json({ error: "unknown_plugin", code: "unknown_plugin" }, 404);
      const doc = { id: r.id, name: r.name, version: r.version, api_version: 1, entry: "app.exe", provider_private_configs: { panel: "sidecar" } };
      return json({ id: r.id, name: r.name, version: r.version, path: r.path || ("D:/fake-sidecars/" + r.id), private: doc.provider_private_configs, providerJson: JSON.stringify(doc, null, 2), editable: r.configEditable !== false });
    }
    if (url.pathname === "/api/sidecar/config" && request.method() === "POST") {
      const body = request.postDataJSON();
      calls.push({ path: "/api/sidecar/config", body });
      const r = rows.find((x) => x.id === body.id);
      if (!r) return json({ error: "unknown_plugin", code: "unknown_plugin" }, 404);
      if (r.configEditable === false) return json({ error: "readonly_dir", code: "readonly_dir" }, 403);
      try {
        const doc = JSON.parse(body.provider_json || "{}");
        if (doc.name) r.name = doc.name;
        r.providerJson = body.provider_json;
      } catch {
        return json({ error: "save_failed", code: "save_failed" }, 400);
      }
      return json({ ok: true, plugin: r });
    }
    if (url.pathname === "/api/sidecar/delete") {
      const body = request.postDataJSON();
      calls.push({ path: "/api/sidecar/delete", body });
      const idx = rows.findIndex((x) => x.id === body.id);
      if (idx < 0) return json({ error: "unknown_plugin", code: "unknown_plugin" }, 404);
      if (rows[idx].configEditable === false) return json({ error: "readonly_dir", code: "readonly_dir" }, 403);
      rows.splice(idx, 1);
      return json({ ok: true });
    }
    if (url.pathname === "/api/open") {
      calls.push({ path: "/api/open", body: request.postDataJSON() });
      return route.fulfill({ status: 204, body: "" });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)] || "application/octet-stream";
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
  return { route, calls, rows, flags };
}

const browserOpts = () => (process.env.PLAYWRIGHT_CHANNEL ? { channel: process.env.PLAYWRIGHT_CHANNEL } : { channel: "chromium" });

test("chromium: Sidecar group mounts on Installed plugins page and globe/actions work in desktop mode", { timeout: 120000 }, async (t) => {
  const browser = await chromium.launch(browserOpts());
  t.after(() => browser.close());
  for (const lang of ["en", "zh"]) {
    await t.test(lang, async () => {
      const ctx = await browser.newContext({ viewport: { width: 1100, height: 900 }, reducedMotion: "reduce" });
      const page = await ctx.newPage(), f = fixture(lang, false, [npmPlugin, npmPagePlugin]), errors = [];
      t.after(() => ctx.close());
      page.setDefaultTimeout(10000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.addInitScript(() => {
        localStorage.setItem("magpie.pluginTab", "installed");
        window.__popupCalls = [];
      });
      await page.route("**/*", f.route);

      // Providers page must no longer mount the old Sidecar card host
      await page.goto("http://magpie.test/?view=providers");
      await page.waitForSelector("#view-providers:not([hidden])");
      assert.equal(await page.locator("#sidecarHost").count(), 0, "legacy #sidecarHost must be removed from index.html");

      // Switch to Plugins > Installed (SPA navigation via global show())
      await page.evaluate(() => window.show("plugins"));
      await page.waitForSelector("#sidecarInstalledHost .sc-dir", { timeout: 10000 });
      assert.equal(await page.locator("#sidecarInstalledHost .sc-row").count(), 4, "four sidecar rows rendered inside Installed group");

      const dirInput = page.locator("#sidecarInstalledHost .sc-dir");
      assert.equal(await dirInput.inputValue(), "D:/fake-sidecars");

      // Typing an unsaved draft survives background poll AND npm filter redraw without node replacement
      await dirInput.fill("D:/draft-inside-installed");
      await page.evaluate(() => { window.__scHostRef = document.getElementById("sidecarInstalledHost"); });
      const filterBtns = page.locator(".pm-bar button.opt, .pm-bar .seg button, .pm-listhead button");
      assert((await filterBtns.count()) > 0, "npm kind filter buttons exist to exercise redraw");
      await filterBtns.first().click();
      await page.waitForTimeout(300);
      assert.equal(await page.evaluate(() => window.__scHostRef === document.getElementById("sidecarInstalledHost")), true, "group container node must survive Installed redraw/filter");
      await page.waitForTimeout(4200);
      assert.equal(await dirInput.inputValue(), "D:/draft-inside-installed", "directory draft survives redraw and background poll");

      // Globe button on running panel-enabled row opens loopback panel
      const globes = page.locator("#sidecarInstalledHost .sc-globe");
      assert.equal(await globes.count(), 4);
      assert.equal(await globes.nth(0).isEnabled(), true, "running panel-enabled row globe enabled");
      assert.equal(await globes.nth(2).isEnabled(), false, "stopped row globe disabled");
      await globes.nth(0).click();
      for (let i = 0; i < 40; i++) {
        if (f.calls.some((c) => c.path === "/api/open")) break;
        await page.waitForTimeout(50);
      }
      const op = f.calls.find((c) => c.path === "/api/sidecar/open-panel");
      const opn = f.calls.find((c) => c.path === "/api/open");
      assert(op && op.body.id === "hermes", "open-panel called with id hermes");
      assert(opn && opn.body.url === PANEL_URL, "api/open called with server-derived loopback URL");

      // Start on stopped row via the opencode2api-style switch
      const offRow = page.locator('#sidecarInstalledHost .sc-row[data-id="off-p"]');
      const startLabel = await page.evaluate(() => t("Start"));
      const stopLabel = await page.evaluate(() => t("Stop"));
      const offSwitch = offRow.locator(".sc-toggle");
      assert.equal(await offSwitch.getAttribute("aria-checked"), "false", "stopped row switch is off");
      assert.equal(await offSwitch.getAttribute("aria-label"), startLabel, "stopped switch is labelled Start");
      await offSwitch.click();
      for (let i = 0; i < 40; i++) {
        if (f.calls.some((c) => c.path === "/api/sidecar/start")) break;
        await page.waitForTimeout(50);
      }
      assert(f.calls.some((c) => c.path === "/api/sidecar/start" && c.body.id === "off-p"), "Start posted for stopped plugin");

      // C4: need_config row switch is on and stops the plugin
      const ncRow = page.locator('#sidecarInstalledHost .sc-row[data-id="nc-p"]');
      const ncSwitch = ncRow.locator(".sc-toggle");
      assert.equal(await ncSwitch.getAttribute("aria-checked"), "true", "need_config switch is on");
      assert.equal(await ncSwitch.getAttribute("aria-label"), stopLabel, "need_config switch is labelled Stop");
      await ncSwitch.click();
      for (let i = 0; i < 40; i++) {
        if (f.calls.some((c) => c.path === "/api/sidecar/stop")) break;
        await page.waitForTimeout(50);
      }
      assert(f.calls.some((c) => c.path === "/api/sidecar/stop" && c.body.id === "nc-p"), "Stop on need_config posts /api/sidecar/stop with id nc-p");


      // Task 3: group fold header, compact Qoder-style cards, readonly config and View provider jump
      const gf = page.locator("#sidecarInstalledHost .sc-group-fold");
      assert.equal(await gf.count(), 1, "group fold header exists");
      assert.equal(await gf.getAttribute("aria-expanded"), "true", "group defaults expanded in Installed");
      await gf.click();
      assert.equal(await gf.getAttribute("aria-expanded"), "false");
      assert.equal(await page.locator("#sidecarInstalledHost .sc-group-body").isVisible(), false, "group body hidden when folded");
      await page.reload();
      await page.waitForSelector("#sidecarInstalledHost .sc-group-fold");
      assert.equal(await page.locator("#sidecarInstalledHost .sc-group-fold").getAttribute("aria-expanded"), "false", "group fold choice survives reload");
      await page.locator("#sidecarInstalledHost .sc-group-fold").click();
      await page.waitForSelector("#sidecarInstalledHost .sc-row");

      const hermesCard = page.locator('#sidecarInstalledHost .sc-row[data-id="hermes"]');
      assert.equal(await hermesCard.count(), 1, "card has data-id");
      assert((await hermesCard.evaluate((el) => el.getBoundingClientRect().height)) <= 160, "C-style card height <= 160px");
      const hermesText = await hermesCard.innerText();
      assert(hermesText.includes("v1.0"), "version rendered on card");
      assert(hermesText.includes("D:/fake-sidecars/hermes"), "plugin folder path rendered on card");
      assert(hermesText.includes(await page.evaluate(() => t("{n} models", { n: 4 }))), "total model count rendered");
      assert(hermesText.includes(await page.evaluate(() => t("{n} exposed", { n: 2 }))), "exposed count rendered");
      assert(hermesText.includes(await page.evaluate(() => t("Context: {n} tokens", { n: "128K" }))), "max context rendered");
      assert(hermesText.includes(await page.evaluate(() => t("Restarted {n} times", { n: 2 }))), "restart count rendered");
      assert.equal(await hermesCard.locator(".sc-delete-btn").isDisabled(), true, "read-only folder delete is disabled");

      // Delete confirmation on a writable row: cancel leaves the row alone
      const viggleCard = page.locator('#sidecarInstalledHost .sc-row[data-id="viggle"]');
      await viggleCard.locator(".sc-delete-btn").click();
      assert.equal(await viggleCard.locator(".sc-delete-confirm").count(), 1, "delete asks for inline confirmation");
      await viggleCard.locator(".sc-delete-no").click();
      assert.equal(await viggleCard.locator(".sc-delete-confirm").count(), 0, "cancel hides confirmation");
      assert(!f.calls.some((c) => c.path === "/api/sidecar/delete"), "cancel does not call delete");

      // Readonly row Edit opens a centered dialog with the full readonly provider.json
      const editLabel = await page.evaluate(() => t("Edit plugin"));
      await hermesCard.locator(".sc-edit").click();
      const edDialog = page.locator(".sc-modal .sc-editor");
      await edDialog.waitFor();
      assert.equal(await edDialog.isVisible(), true, "editor dialog visible");
      assert.equal(await edDialog.getAttribute("role"), "dialog", "editor is a dialog");
      assert.equal(await edDialog.getAttribute("aria-modal"), "true", "editor dialog is modal");
      assert.equal((await edDialog.locator(".sc-ed-title").textContent()).trim(), editLabel + " · hermes", "editor dialog title matches opencode2api's Edit plugin");
      assert.equal(await page.locator("#sidecarInstalledHost .sc-editor").count(), 0, "card no longer holds an inline editor");
      assert.equal(await edDialog.locator(".sc-ed-id").inputValue(), "hermes", "plugin id shown read-only");
      assert.equal(await edDialog.locator(".sc-ed-id").isDisabled(), true, "plugin id input disabled");
      assert.equal((await edDialog.locator(".sc-ed-path").textContent()).trim(), "D:/fake-sidecars/hermes", "plugin path shown read-only");
      assert.equal(await edDialog.locator(".sc-ed-name").isDisabled(), true, "display name disabled in read-only folder");
      assert.equal(await edDialog.locator(".sc-json").evaluate((el) => el.readOnly), true, "readonly provider.json editor is readOnly");
      assert.equal(await edDialog.locator(".sc-ed-save").isDisabled(), true, "readonly provider.json Save disabled");
      assert((await edDialog.locator(".sc-json").inputValue()).includes('"provider_private_configs"'), "editor shows the full provider.json, not just private config");
      await edDialog.locator(".sc-ed-close").click();
      await page.locator(".sc-modal").waitFor({ state: "detached" });

      // Writable row Edit allows the full JSON edit (name input syncs the
      // top-level name), Reset restores disk, polls keep drafts, backdrop
      // does not close and Escape does.
      const offCard = page.locator('#sidecarInstalledHost .sc-row[data-id="off-p"]');
      await offCard.locator(".sc-edit").click();
      await edDialog.waitFor();
      const offDisk = await edDialog.locator(".sc-json").inputValue();
      assert.equal((await edDialog.locator(".sc-ed-title").textContent()).trim(), editLabel + " · off-p", "writable editor dialog title names the plugin");
      assert.equal(await edDialog.locator(".sc-json").evaluate((el) => el.readOnly), false, "writable config editable");
      assert.equal(await edDialog.locator(".sc-ed-save").isDisabled(), false, "writable Save enabled");
      await edDialog.locator(".sc-ed-name").fill("Off Pool Draft");
      assert((await edDialog.locator(".sc-json").inputValue()).includes('"name": "Off Pool Draft"'), "Display name edits the top-level name in the JSON");
      await page.waitForTimeout(4200);
      assert.equal(await edDialog.isVisible(), true, "poll kept the editor dialog open");
      assert((await edDialog.locator(".sc-json").inputValue()).includes('"name": "Off Pool Draft"'), "poll kept the editor draft");
      await page.mouse.click(5, 5);
      assert.equal(await edDialog.isVisible(), true, "clicking the backdrop must not close the editor dialog");
      await edDialog.locator(".sc-ed-reset").click();
      assert.equal(await edDialog.locator(".sc-json").inputValue(), offDisk, "Reset to disk restores the saved JSON");
      await edDialog.locator(".sc-ed-name").fill("Off Pool Saved");
      await edDialog.locator(".sc-ed-save").click();
      await page.locator(".sc-modal").waitFor({ state: "detached" });
      const saveCall = f.calls.filter((c) => c.path === "/api/sidecar/config" && c.body && c.body.provider_json).pop();
      assert(saveCall && saveCall.body.id === "off-p" && saveCall.body.provider_json.includes("Off Pool Saved"), "Save posts the full provider_json");
      await page.waitForFunction(() => (document.querySelector('#sidecarInstalledHost .sc-row[data-id="off-p"] .sc-name')?.textContent || "").includes("Off Pool Saved"));
      await offCard.locator(".sc-edit").click();
      await edDialog.waitFor();
      await edDialog.locator(".sc-json").fill('{"panel":"draft"}');
      await page.keyboard.press("Escape");
      await page.locator(".sc-modal").waitFor({ state: "detached" });

      // View provider jumps to Providers page and highlights sp-hermes row
      await page.locator('#sidecarInstalledHost .sc-row[data-id="hermes"] .sc-goto-provider').click();
      await page.waitForSelector("#view-providers:not([hidden])");
      await page.waitForSelector('.row.provider[data-id="sp-hermes"].sc-flash', { timeout: 5000 });
      assert.equal(await page.locator("#view-providers .sc-row").count(), 0, "no sidecar cards on Providers page");

      // Back to Installed plugins page to leave fixture state clean for remainder assertions
      await page.evaluate(() => window.show("plugins"));
      await page.waitForSelector("#sidecarInstalledHost .sc-row");
      // Providers view has no sidecar card group mounted
      await page.evaluate(() => window.show("providers"));
      await page.waitForSelector("#view-providers:not([hidden])");
      assert.equal(await page.locator("#view-providers .sc-card, #view-providers #sidecarInstalledHost").count(), 0, "Providers page must not show sidecar group cards");

      assert.deepEqual(errors, [], "no page errors");
    });
  }

  await t.test("npm empty list still mounts Sidecar group", async () => {
    const ctx = await browser.newContext({ viewport: { width: 1100, height: 900 } });
    const page = await ctx.newPage();
    t.after(() => ctx.close());
    await page.addInitScript(() => { localStorage.setItem("magpie.pluginTab", "installed"); });
    const f = fixture("en", false, []);
    await page.route("**/*", f.route);
    await page.goto("http://magpie.test/?view=plugins");
    await page.waitForSelector("#sidecarInstalledHost .sc-dir");
    assert.equal(await page.locator("#sidecarInstalledHost .sc-row").count(), 4);
  });
});

test("chromium: Sidecar globe opens a new tab in magpie web mode from Installed group", { timeout: 60000 }, async (t) => {
  const browser = await chromium.launch(browserOpts());
  t.after(() => browser.close());
  const ctx = await browser.newContext({ viewport: { width: 1100, height: 900 } });
  const page = await ctx.newPage(), f = fixture("en", true, []);
  t.after(() => ctx.close());
  page.setDefaultTimeout(10000);
  await page.addInitScript(() => {
    localStorage.setItem("magpie.pluginTab", "installed");
    window.__openedUrls = [];
    window.open = (u) => { window.__openedUrls.push(String(u)); return null; };
  });
  await page.route("**/*", f.route);
  await page.goto("http://magpie.test/?view=plugins");
  await page.locator("#sidecarInstalledHost .sc-globe").nth(0).waitFor();
  await page.locator("#sidecarInstalledHost .sc-globe").nth(0).click();
  await page.waitForFunction(() => (window.__openedUrls || []).length > 0);
  const opened = await page.evaluate(() => window.__openedUrls);
  assert.deepEqual(opened, [PANEL_URL], "web mode opens returned loopback URL in a new tab");
  assert(!f.calls.some((c) => c.path === "/api/open"), "web mode uses window.open instead of backend /api/open");
});

test("chromium: Sidecar exposure panel edits picks, search/draft survive polls and fold, saves modes", { timeout: 90000 }, async (t) => {
  const browser = await chromium.launch(browserOpts());
  t.after(() => browser.close());
  const ctx = await browser.newContext({ viewport: { width: 1100, height: 950 }, reducedMotion: "reduce" });
  const page = await ctx.newPage(), f = fixture("en", false, []), errors = [];
  t.after(() => ctx.close());
  page.setDefaultTimeout(10000);
  page.on("pageerror", (e) => errors.push(e.message));
  await page.addInitScript(() => { localStorage.setItem("magpie.pluginTab", "installed"); });
  await page.route("**/*", f.route);
  await page.goto("http://magpie.test/?view=plugins");

  const hermesRow = page.locator('#sidecarInstalledHost .sc-row[data-id="hermes"]');
  await page.waitForSelector('#sidecarInstalledHost .sc-row[data-id="hermes"] .sc-exp-btn');
  assert((await hermesRow.locator(".sc-sub-text").innerText()).includes("2 exposed"), "initial stats show 2 exposed of all plugin models");
  assert.equal(await page.locator('#sidecarInstalledHost .sc-row[data-id="viggle"] .sc-exp-btn').count(), 0, "service card has no model exposure panel");

  // Open panel: a centered modal dialog, initial checked m1, m3
  await hermesRow.locator(".sc-exp-btn").click();
  const panel = page.locator(".sc-modal .sc-exp-panel");
  await panel.waitFor();
  assert.equal(await panel.isVisible(), true);
  assert.equal(await panel.getAttribute("role"), "dialog", "exposure picker is a dialog");
  assert.equal(await panel.getAttribute("aria-modal"), "true", "exposure dialog is modal");
  assert.equal((await panel.locator(".sc-exp-title").textContent()).trim(), await page.evaluate(() => t("Exposed models")) + " · Hermes", "exposure dialog title matches opencode2api's order");
  assert((await panel.locator(".sc-exp-items").innerText()).includes("128K"), "exposure list shows model context metadata");
  assert.equal(await page.locator("#sidecarInstalledHost .sc-exp-panel").count(), 0, "card no longer holds an inline exposure panel");
  const listMaxH = await panel.locator(".sc-exp-items").evaluate((el) => parseFloat(getComputedStyle(el).maxHeight));
  assert(listMaxH > 220, "exposure list scrolling area is taller than the old 220px cap, got " + listMaxH);
  assert.equal(await panel.locator(".sc-exp-cb").count(), 4);
  const cbOf = (mid) => panel.locator(`.sc-exp-cb[data-mid="${mid}"]`);
  assert.equal(await cbOf("m1").isChecked(), true);
  assert.equal(await cbOf("m2").isChecked(), false);
  assert.equal(await cbOf("m3").isChecked(), true);
  assert.equal(await cbOf("m4").isChecked(), false, "model outside plugin defaults is listed but unchecked");
  assert.equal((await panel.locator(".sc-exp-summary").innerText()).trim(), await page.evaluate(() => t("Selected {n} / {m}", { n: 2, m: 4 })), "summary matches opencode2api's selected count");
  assert.equal(await panel.locator(".sc-exp-label").innerText(), await page.evaluate(() => t("Exposed models")), "exposure label matches opencode2api");
  const exposeAllCb = panel.locator(".sc-exp-expose-all");
  assert.equal(await exposeAllCb.isChecked(), false, "partial picks leave Expose all unchecked");
  await exposeAllCb.check();
  for (const mid of ["m1", "m2", "m3", "m4"]) assert.equal(await cbOf(mid).isChecked(), true, "Expose all checks every plugin model");
  assert.equal((await panel.locator(".sc-exp-summary").innerText()).trim(), await page.evaluate(() => t("Selected {n} / {m}", { n: 4, m: 4 })), "Expose all updates the selected count");
  await exposeAllCb.uncheck();
  for (const mid of ["m1", "m2", "m3", "m4"]) assert.equal(await cbOf(mid).isChecked(), false, "unchecking Expose all clears picks");
  await cbOf("m1").check();
  await cbOf("m3").check();

  // Search filters visible items but keeps hidden picks when toggling
  await panel.locator(".sc-exp-search").fill("m2");
  assert.equal(await panel.locator(".sc-exp-item:visible").count(), 1, "search shows only m2 row");
  await cbOf("m2").check();
  await panel.locator(".sc-exp-search").fill("");
  assert.equal(await cbOf("m1").isChecked() && await cbOf("m2").isChecked() && await cbOf("m3").isChecked(), true, "hidden m1 stayed selected while checking m2");

  // Leave only m1 selected; background poll must not clobber draft
  await cbOf("m2").uncheck();
  await cbOf("m3").uncheck();
  await page.waitForTimeout(4200);
  assert.equal(await panel.isVisible(), true, "poll kept the modal open");
  assert.equal(await cbOf("m1").isChecked(), true, "poll kept m1 draft");
  assert.equal(await cbOf("m2").isChecked() || await cbOf("m3").isChecked(), false, "poll kept m2/m3 unchecked draft");

  // Save subset
  await panel.locator(".sc-exp-save").click();
  await page.locator(".sc-modal").waitFor({ state: "detached" });
  await page.waitForFunction(() => document.querySelector('#sidecarInstalledHost .sc-row[data-id="hermes"] .sc-sub-text')?.textContent.includes("1 exposed"));
  const subsetCall = f.calls.filter((c) => c.path === "/api/sidecar/models").pop().body;
  assert.deepEqual(subsetCall.models, ["m1"]);
  assert.equal(subsetCall.noModels, false);

  // Select none saves noModels:true and keeps row running
  await hermesRow.locator(".sc-exp-btn").click();
  await panel.waitFor();
  await panel.locator(".sc-exp-none").click();
  await panel.locator(".sc-exp-save").click();
  await page.locator(".sc-modal").waitFor({ state: "detached" });
  await page.waitForFunction(() => document.querySelector('#sidecarInstalledHost .sc-row[data-id="hermes"] .sc-sub-text')?.textContent.includes("0 exposed"));
  const noneCall = f.calls.filter((c) => c.path === "/api/sidecar/models").pop().body;
  assert.equal(noneCall.noModels, true);
  assert.equal(noneCall.models.length, 0);
  assert((await hermesRow.locator(".sc-badge-running").innerText()).includes(await page.evaluate(() => t("Running"))), "select none keeps plugin running label");

  // Restore plugin defaults checks only the plugin's default subset and clears match
  await hermesRow.locator(".sc-exp-btn").click();
  await panel.waitFor();
  await panel.locator(".sc-exp-reset").click();
  assert.equal(await cbOf("m1").isChecked() && await cbOf("m2").isChecked() && await cbOf("m3").isChecked(), true, "reset checks plugin default models");
  assert.equal(await cbOf("m4").isChecked(), false, "reset leaves a non-default plugin model unchecked");
  await panel.locator(".sc-exp-save").click();
  await page.locator(".sc-modal").waitFor({ state: "detached" });
  await page.waitForFunction(() => document.querySelector('#sidecarInstalledHost .sc-row[data-id="hermes"] .sc-sub-text')?.textContent.includes("3 exposed"));
  const defCall = f.calls.filter((c) => c.path === "/api/sidecar/models").pop().body;
  assert.deepEqual(defCall.models, ["m1", "m2", "m3"]);
  assert.equal(defCall.noModels, false);

  // A model outside the plugin whitelist can still be exposed to magpie when ticked
  await hermesRow.locator(".sc-exp-btn").click();
  await panel.waitFor();
  await cbOf("m4").check();
  await panel.locator(".sc-exp-save").click();
  await page.locator(".sc-modal").waitFor({ state: "detached" });
  await page.waitForFunction(() => document.querySelector('#sidecarInstalledHost .sc-row[data-id="hermes"] .sc-sub-text')?.textContent.includes("4 exposed"));
  const extraCall = f.calls.filter((c) => c.path === "/api/sidecar/models").pop().body;
  assert.deepEqual(extraCall.models, ["m1", "m2", "m3", "m4"]);

  // Match-only payload (no boxes ticked + match pattern -> noModels false)
  await hermesRow.locator(".sc-exp-btn").click();
  await panel.waitFor();
  await panel.locator(".sc-exp-none").click();
  await panel.locator(".sc-exp-match").fill("m*");
  await panel.locator(".sc-exp-save").click();
  for (let i = 0; i < 40; i++) {
    const last = f.calls.filter((c) => c.path === "/api/sidecar/models").pop();
    if (last && Array.isArray(last.body.match) && last.body.match[0] === "m*") break;
    await page.waitForTimeout(50);
  }
  const matchCall = f.calls.filter((c) => c.path === "/api/sidecar/models").pop().body;
  assert.equal(matchCall.noModels, false, "match-only save must not set noModels");
  assert.deepEqual(matchCall.match, ["m*"]);
  await page.locator(".sc-modal").waitFor({ state: "detached" });

  // N1: 409 provider_not_owned shows ownership message, not Program Files readonly text
  f.flags.unownedNext = true;
  await hermesRow.locator(".sc-exp-btn").click();
  await panel.waitFor();
  await page.locator(".sc-modal .sc-exp-save").click();
  await page.waitForFunction(() => (document.querySelector(".sc-modal .sc-msg")?.textContent || "").length > 0);
  const errMsg = await page.locator(".sc-modal .sc-msg").textContent();
  assert.equal(errMsg, "This model source is no longer owned by this Sidecar plugin; refresh and retry");
  assert(!errMsg.includes("Program Files"), "409 provider_not_owned must never mention Program Files");
  await page.locator(".sc-modal .sc-exp-cancel").click();
  await page.locator(".sc-modal").waitFor({ state: "detached" });

  // Backdrop click keeps the draft; Escape closes the dialog
  await hermesRow.locator(".sc-exp-btn").click();
  await panel.waitFor();
  await page.mouse.click(5, 5);
  assert.equal(await panel.isVisible(), true, "clicking the backdrop must not close the exposure dialog");
  await page.keyboard.press("Escape");
  await page.locator(".sc-modal").waitFor({ state: "detached" });

  assert.deepEqual(errors, [], "no page errors");
});

test("chromium: Sidecar exposure dialog refreshes models and keeps still-available picks", { timeout: 90000 }, async (t) => {
  const browser = await chromium.launch(browserOpts());
  t.after(() => browser.close());
  const ctx = await browser.newContext({ viewport: { width: 1100, height: 950 }, reducedMotion: "reduce" });
  const page = await ctx.newPage(), f = fixture("en", false, []), errors = [];
  t.after(() => ctx.close());
  page.setDefaultTimeout(10000);
  page.on("pageerror", (e) => errors.push(e.message));
  await page.addInitScript(() => { localStorage.setItem("magpie.pluginTab", "installed"); });
  await page.route("**/*", f.route);
  await page.goto("http://magpie.test/?view=plugins");

  const hermesRow = page.locator('#sidecarInstalledHost .sc-row[data-id="hermes"]');
  await hermesRow.locator(".sc-exp-btn").click();
  const panel = page.locator(".sc-modal .sc-exp-panel");
  await panel.waitFor();
  assert.equal(await panel.locator(".sc-exp-cb").count(), 4, "initial plugin list has 4 models");

  f.flags.refreshModels = ["m1", "m2", "m3", "m4", "m5"];
  const refreshBtn = panel.locator(".sc-exp-refresh");
  assert.equal((await refreshBtn.textContent()).trim(), "Refresh models");
  await refreshBtn.click();
  await page.waitForFunction(() => document.querySelectorAll(".sc-modal .sc-exp-cb").length === 5);
  assert.equal(await panel.locator(`.sc-exp-cb[data-mid="m1"]`).isChecked(), true, "existing pick m1 kept");
  assert.equal(await panel.locator(`.sc-exp-cb[data-mid="m3"]`).isChecked(), true, "existing pick m3 kept");
  assert.equal(await panel.locator(`.sc-exp-cb[data-mid="m5"]`).isChecked(), false, "new model listed unchecked");
  assert.equal(await panel.isVisible(), true, "refresh keeps the dialog open");
  assert(f.calls.some((c) => c.path === "/api/sidecar/refresh-models" && c.body.id === "hermes"), "refresh endpoint called for hermes");

  await page.keyboard.press("Escape");
  await page.locator(".sc-modal").waitFor({ state: "detached" });
  assert.deepEqual(errors, [], "no page errors");
});

test("chromium: View provider scrolls off-screen target row into viewport", { timeout: 60000 }, async (t) => {
  const browser = await chromium.launch(browserOpts());
  t.after(() => browser.close());
  const ctx = await browser.newContext({ viewport: { width: 1100, height: 420 }, reducedMotion: "reduce" });
  const page = await ctx.newPage(), f = fixture("en", false, []);
  t.after(() => ctx.close());
  page.setDefaultTimeout(12000);
  // Prepend 10 filler provider rows so target sp-hermes starts well below a 420px viewport
  const fillers = [];
  for (let i = 0; i < 10; i++) fillers.push({ id: "fill-" + i, name: "Fill Provider " + i, host: "127.0.0.1:59" + (100 + i), key: { set: true, masked: "••••" }, models: [{ id: "m1", on: true }], agents: [], off: false });
  const baseProviders = { providers: [...fillers, { id: "sp-hermes", name: "Hermes", host: "127.0.0.1:58123", key: { set: true, masked: "••••" }, models: [{ id: "m1", on: true }], agents: [], off: false }], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] };
  const origRoute = f.route;
  await page.addInitScript(() => { localStorage.setItem("magpie.pluginTab", "installed"); });
  await page.route("**/*", (route) => {
    if (new URL(route.request().url()).pathname === "/api/providers") return route.fulfill({ json: baseProviders });
    return origRoute(route);
  });
  await page.goto("http://magpie.test/?view=plugins");
  await page.waitForSelector('#sidecarInstalledHost .sc-row[data-id="hermes"] .sc-goto-provider');
  await page.locator('#sidecarInstalledHost .sc-row[data-id="hermes"] .sc-goto-provider').click();
  await page.waitForSelector('.row.provider[data-id="sp-hermes"].sc-flash', { timeout: 8000 });
  await page.waitForTimeout(3400); // wait past observer watch window so final live node settled
  const rect = await page.locator('.row.provider[data-id="sp-hermes"]').evaluate((el) => ({ top: el.getBoundingClientRect().top, bottom: el.getBoundingClientRect().bottom, vh: window.innerHeight }));
  assert(rect.top >= -1 && rect.bottom <= rect.vh + 1, "target row must be scrolled inside viewport, got " + JSON.stringify(rect));
});
