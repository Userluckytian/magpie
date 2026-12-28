// opencode2api in the import picker: its tab reuses OpenCode's mark, a custom
// provider comes in ticked, one turned off in opencode2api is shown in the
// reader's language and left unticked, and a skipped entry cannot be picked.
// All APIs and keys are fixtures.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const assets = process.env.ASSET_DIR || path.resolve(__dirname, "../assets");
const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
const langs = ["en", "zh", "zh-TW", "ja", "de", "ko"];
const browserOpts = () => (process.env.PLAYWRIGHT_CHANNEL ? { channel: process.env.PLAYWRIGHT_CHANNEL } : { channel: "chromium" });

const sources = () => [{
  id: "opencode2api", name: "opencode2api", path: "/fixture/opencode2api-manager/config.json", found: true,
  items: [
    { ref: "custom/st", from: "opencode2api", fingerprint: "st", status: "new",
      provider: { id: "st", name: "Sense Relay", chat: "https://api.sense.example/v1", key: "sk-…a1", models: ["glm-6.0"] } },
    { ref: "custom/gm", from: "opencode2api", fingerprint: "gm", status: "new", off: "turned off in opencode2api",
      provider: { id: "gm", name: "Gemini Relay", gemini: "https://gem.example/v1beta", key: "sk-…g1" } },
    { ref: "custom/bad", from: "opencode2api", fingerprint: "bad", status: "new", skip: "unsupported protocol",
      provider: { id: "bad", name: "Weird Proto" } },
  ],
}];

for (const engine of engines) {
  for (const lang of langs) {
    for (const width of [900, 390]) {
      test(`${engine} ${lang} ${width}px: opencode2api custom providers are listed and picked`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch(browserOpts()));
        const page = await browser.newPage({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        page.setDefaultTimeout(7000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.stack || e.message));
        await page.route("**/*", async (route) => {
          const req = route.request(), url = new URL(req.url());
          const json = (data) => route.fulfill({ json: data });
          if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs={lang:"${lang}",theme:"light",web:true};` });
          if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
          if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
          if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
          if (url.pathname === "/api/importapps/discovery") return json([]);
          if (url.pathname === "/api/importapps") {
            if (req.method() === "GET") return json(sources());
            posts.push(req.postDataJSON());
            return json({ added: ["Sense Relay"], state: { providers: [], presets: [], excluded: [], gateway: { running: true, window: true } } });
          }
          if (url.pathname === "/api/gateway/trace") return new Promise(() => {});
          if (url.pathname.startsWith("/api/")) return json({});
          const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
          const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
          try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
        });
        t.after(async () => {
          await browser.close();
          assert.deepEqual(errors, []);
        });
        await page.goto("http://magpie.test/?view=providers");
        await page.waitForFunction(() => typeof openImportApps === "function");
        await page.evaluate(() => openImportApps());
        const picker = page.locator("#modal .importapps");
        await picker.locator(".approw").first().waitFor();
        const T = (s, v) => page.evaluate(([s, v]) => t(s, v), [s, v]);

        const logo = picker.locator(".apptab .applogo");
        assert.match(await logo.getAttribute("src"), /icons\/opencode\.svg$/);
        await page.waitForFunction(() => document.querySelector("#modal .apptab .applogo").complete);
        assert((await logo.evaluate((img) => img.naturalWidth)) > 0, "the tab's mark loads");

        const st = picker.locator(".approw", { hasText: "Sense Relay" });
        const gm = picker.locator(".approw", { hasText: "Gemini Relay" });
        const bad = picker.locator(".approw", { hasText: "Weird Proto" });
        assert.equal(await st.locator('input[type="checkbox"]').isChecked(), true);
        assert.equal(await gm.locator('input[type="checkbox"]').isChecked(), false);
        assert.equal(await gm.locator(".sub", { hasText: await T("turned off in opencode2api") }).count(), 1);
        if (lang !== "en") assert.notEqual(await T("turned off in opencode2api"), "turned off in opencode2api");
        assert.equal(await bad.locator('input[type="checkbox"]').isDisabled(), true);
        assert.equal(await bad.locator(".apptag").textContent(), await T("Can't import"));

        const fits = await picker.evaluate((ed) => [...ed.querySelectorAll(".approw")].every((r) => r.scrollWidth <= r.clientWidth + 1) && ed.getBoundingClientRect().right <= innerWidth);
        assert(fits, "rows fit the window");

        await picker.locator(".bar button.primary").click();
        await page.waitForFunction(() => !importingApps);
        assert.deepEqual(posts, [{ picks: [{ source: "opencode2api", ref: "custom/st", mode: "add" }] }]);
      });
    }
  }
}
