// Browser checks for Sidecar-managed provider editor lock + jump back to
// plugin card on Plugins > Installed, with mocked API routes only (no backend
// or real child processes started).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const browserOpts = () => (process.env.PLAYWRIGHT_CHANNEL ? { channel: process.env.PLAYWRIGHT_CHANNEL } : { channel: "chromium" });

function provDto(id, name, extra = {}) {
  return { id, name, host: "127.0.0.1:58130", chat: "http://127.0.0.1:58130/v1", key: { set: true, masked: "••••" }, models: [{ id: "m1", on: true }], agents: [], off: false, ...extra };
}

function makeRoute(lang) {
  const providers = {
    providers: [
      provDto("sp-hermes", "Hermes", { sidecar: true, sidecarId: "hermes" }),
      provDto("plain-custom", "Plain Custom", { chat: "http://127.0.0.1:59999/v1" }),
    ],
    presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [],
  };
  const sidecars = [
    { id: "hermes", name: "Hermes", version: "1.0", kind: "chat", state: "running", port: 58130, baseUrl: "http://127.0.0.1:58130", panelUrl: "http://127.0.0.1:58130/", panelAvailable: true, enabledByUser: true, models: ["m1"], configEditable: false, exposedCount: 1, exposedModels: ["m1"], exposedNoModels: false, exposedMatch: [], providerId: "sp-hermes", providerExists: true },
    { id: "off-b", name: "Stopped Pool", version: "1.0", kind: "chat", state: "stopped", port: 0, panelAvailable: false, enabledByUser: false, models: ["m1"], configEditable: true, exposedCount: 0, exposedModels: [], providerId: "sp-off-b", providerExists: false },
  ];
  const route = async (route) => {
    const request = route.request(), url = new URL(request.url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json({ bun: true, bunVersion: "1.5.0", plugins: [], picker: false, movable: [], mirror: false });
    if (url.pathname === "/api/plugins/listings") return json({ listings: [] });
    if (url.pathname === "/api/plugins/npm") return json({ npm: {} });
    if (url.pathname === "/api/plugins/github") return json({ repos: [] });
    if (url.pathname === "/api/plugin-pages") return json([]);
    if (url.pathname === "/api/sidecars") return json({ pluginsDir: "D:/fake-sidecars", plugins: sidecars });
    if (url.pathname === "/api/sidecar/models") return json({ ok: true, exposedModels: ["m1"], exposedCount: 1 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml" }[path.extname(file)] || "application/octet-stream";
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
  return route;
}

test("chromium: Sidecar-managed provider editor locks URL/Key and jumps back to plugin card", { timeout: 90000 }, async (t) => {
  const browser = await chromium.launch(browserOpts());
  t.after(() => browser.close());
  for (const lang of ["en", "zh"]) {
    await t.test(lang, async () => {
      const ctx = await browser.newContext({ viewport: { width: 1100, height: 650 }, reducedMotion: "reduce" });
      const page = await ctx.newPage(), errors = [];
      t.after(() => ctx.close());
          page.on("pageerror", (e) => errors.push(e.message));
      await page.addInitScript(() => {
        localStorage.setItem("magpie.pluginTab", "installed");
        localStorage.setItem("magpie.sidecarGroupCollapsed", "1"); // group starts folded
      });
      await page.route("**/*", makeRoute(lang));
      await page.goto("http://magpie.test/?view=providers");

      // Stopped unbridged sidecar cards must not show empty-jump View provider button
      await page.evaluate(() => window.show("plugins"));
      await page.waitForSelector("#sidecarInstalledHost .sc-row", { state: "attached" });
      assert.equal(await page.locator('#sidecarInstalledHost .sc-row[data-id="off-b"] .sc-goto-provider').count(), 0, "unbridged stopped card has no View provider button");
      // Group was folded initially: open it so hermes row actions clickable later
      await page.evaluate(() => window.show("providers"));
      await page.waitForSelector('.row.provider[data-id="sp-hermes"]');

      // Open bridge-owned provider editor
      await page.locator('.row.provider[data-id="sp-hermes"]').click();
      const box = page.locator(".sc-managed-box");
      await box.waitFor({ state: "visible" });
      const layout = await page.evaluate(() => {
        const body = document.querySelector(".modal .dialog.roomy .ebody");
        const banner = body.querySelector(".sc-managed-box");
        const label = [...body.children].find((el) => el.tagName === "LABEL");
        const control = label && label.nextElementSibling;
        const dialog = document.querySelector(".modal .dialog.roomy");
        return {
          dialogWidth: dialog.getBoundingClientRect().width,
          bodyWidth: body.getBoundingClientRect().width,
          bannerWidth: banner.getBoundingClientRect().width,
          labelX: label.getBoundingClientRect().x,
          controlX: control.getBoundingClientRect().x,
        };
      });
      assert(layout.dialogWidth > 800, "roomy provider dialog adapts to the wide viewport: " + JSON.stringify(layout));
      assert(layout.bannerWidth > layout.bodyWidth * 0.8, "sidecar banner spans both editor columns: " + JSON.stringify(layout));
      assert(layout.labelX < layout.controlX, "editor labels stay in the left column, controls in the right: " + JSON.stringify(layout));
      assert.equal(await box.locator(".sc-goto-plugin").count(), 1, "manage-plugin button present");
      assert.equal(await page.locator("input.base-url").evaluate((el) => el.readOnly), true, "base-url input readOnly");
      const keyInput = page.locator('input[type="password"]').first();
      assert(await keyInput.count() === 1, "key password input visible in editor");
      assert.equal(await keyInput.evaluate((el) => el.readOnly), true, "key input itself readOnly on Sidecar-managed provider");

      // Clicking Manage plugin navigates back to Installed, unfolds group and highlights target card
      await box.locator(".sc-goto-plugin").click();
      await page.waitForSelector('#sidecarInstalledHost .sc-row[data-id="hermes"].sc-flash', { timeout: 10000 });
      assert.equal(await page.locator("#sidecarInstalledHost .sc-group-fold").getAttribute("aria-expanded"), "true", "folded group auto-expands on reverse jump");
      await page.waitForTimeout(3400);
      const rect = await page.locator('#sidecarInstalledHost .sc-row[data-id="hermes"]').evaluate((el) => ({ top: el.getBoundingClientRect().top, bottom: el.getBoundingClientRect().bottom, vh: window.innerHeight }));
      assert(rect.top >= -1 && rect.bottom <= rect.vh + 1, "highlighted plugin card scrolled into viewport: " + JSON.stringify(rect));
      assert.equal(await page.locator("#sidecarInstalledHost .sc-row[data-id='hermes'] .sc-goto-provider").count(), 1, "bridged providerExists row shows View provider");

      // Open ordinary custom provider editor: URL must remain editable, no sidecar box
      await page.evaluate(() => window.show("providers"));
      await page.waitForSelector('.row.provider[data-id="plain-custom"]');
      await page.locator('.row.provider[data-id="plain-custom"]').click();
      await page.waitForSelector("input.base-url");
      assert.equal(await page.locator("input.base-url").evaluate((el) => el.readOnly), false, "plain custom URL stays editable");
      assert.equal(await page.locator(".sc-managed-box").count(), 0, "plain custom has no sidecar managed box");
      assert.equal(await page.locator('input[type="password"]').first().evaluate((el) => el.readOnly), false, "plain custom key input stays editable");

      assert.deepEqual(errors, [], "no page errors");
    });
  }
});
