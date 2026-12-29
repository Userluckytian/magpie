// Pure logic checks for the lazily loaded sidecar section (no browser).
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { strings } = require("./strings.cjs");

globalThis.window = globalThis;

test("sidecar state keys and globe panel availability", async () => {
  const m = await import("../assets/sidecar.js");
  assert.equal(m.stateKeyOf("running"), "Running");
  assert.equal(m.stateKeyOf("starting"), "Starting");
  assert.equal(m.stateKeyOf("need_config"), "Needs configuration");
  assert.equal(m.stateKeyOf("conflict"), "Conflict");
  assert.equal(m.stateKeyOf("stopped"), "Stopped");
  assert.equal(m.stateKeyOf("unknown"), "Error");

  assert.equal(m.isActiveState("running"), true);
  assert.equal(m.isActiveState("starting"), true);
  assert.equal(m.isActiveState("need_config"), true, "need_config keeps child alive and must be stoppable");
  assert.equal(m.isActiveState("stopped"), false);
  assert.equal(m.isActiveState("conflict"), false);
  assert.equal(m.isActiveState("error"), false);

  assert.equal(m.canOpenPanel({ state: "running", panelAvailable: true }), true);
  assert.equal(m.canOpenPanel({ state: "running", panelAvailable: false }), false);
  assert.equal(m.canOpenPanel({ state: "stopped", panelAvailable: true }), false);
  assert.equal(m.canOpenPanel(null), false);
  assert.equal(typeof m.mountSidecarGroup, "function");
});

test("sidecar group fold defaults to expanded and exposure pair is consistent", async () => {
  const m = await import("../assets/sidecar.js");
  assert.equal(m.groupCollapsedFromStored(null), false, "first visit opens compact group");
  assert.equal(m.groupCollapsedFromStored(undefined), false);
  assert.equal(m.groupCollapsedFromStored("1"), true, "explicit fold persisted");
  assert.equal(m.groupCollapsedFromStored("0"), false, "explicit open persisted");

  assert.deepEqual(m.exposurePair({ exposedCount: 2, models: ["a", "b", "c"] }), { exposed: 2, total: 3 });
  assert.deepEqual(m.exposurePair({ models: ["a"] }), { exposed: 1, total: 1 }, "falls back to total when count absent");
  assert.deepEqual(m.exposurePair({}), { exposed: 0, total: 0 });
  assert.deepEqual(m.exposurePair(null), { exposed: 0, total: 0 });
});

test("buildExposurePayload covers subset, select-none, match-only and token cleanup", async () => {
  const m = await import("../assets/sidecar.js");
  assert.deepEqual(m.buildExposurePayload("h", [" m2 ", "m1", "m2", ""], ""), { id: "h", models: ["m2", "m1"], noModels: false, match: [] });
  assert.deepEqual(m.buildExposurePayload("h", [], ""), { id: "h", models: [], noModels: true, match: [] }, "empty picks with no pattern means NoModels");
  assert.deepEqual(m.buildExposurePayload("h", [], " m*,  gpt-*  "), { id: "h", models: [], noModels: false, match: ["m*", "gpt-*"] }, "match-only is not select-none");
  assert.deepEqual(m.buildExposurePayload("h", ["a"], "m*,m*"), { id: "h", models: ["a"], noModels: false, match: ["m*"] }, "match deduped");
});

test("errorTextKey maps provider_not_owned to ownership message, not Program Files readonly", async () => {
  const m = await import("../assets/sidecar.js");
  assert.equal(typeof m.errorTextKey, "function");
  const k = m.errorTextKey("provider_not_owned");
  assert.equal(k, "This model source is no longer owned by this Sidecar plugin; refresh and retry");
  assert.notEqual(k, m.errorTextKey("readonly_dir"), "provider_not_owned must not share Program Files readonly text");
  assert.equal(m.errorTextKey("readonly_dir"), "provider.json is read-only here (Program Files is never modified)");
  assert.equal(m.errorTextKey("port_conflict"), "Port conflict: port is already in use (stop the plugin in its other host first)");
  assert.equal(m.errorTextKey("refresh_failed"), "Could not refresh models");
  assert.equal(m.errorTextKey("bad_config"), "Invalid JSON in provider.json");
  assert.equal(m.errorTextKey("save_failed"), "Could not save provider.json");
  assert.equal(m.errorTextKey("read_failed"), "Could not read provider.json");
  assert.equal(m.errorTextKey("delete_failed"), "Could not delete plugin");
  assert.equal(m.errorTextKey("unknown-code"), "");
});

test("all Sidecar i18n keys exist in each of the 5 core language dictionaries", () => {
  const core = strings().files[0].dict;
  const keys = [
    "View provider",
    "Exposed models",
    "Restore plugin defaults",
    "Refresh models",
    "Could not refresh models",
    "Match models by pattern",
    "This model source is no longer owned by this Sidecar plugin; refresh and retry",
    "Manage sidecar plugin",
    "Connection managed by Sidecar plugin",
    "No sidecar plugins found in this folder",
    "No plugins match this filter",
    "{n} exposed",
    "Whitelist {n}",
    "Started {time}",
    "Restarted {n} times",
    "Delete is unavailable in a read-only folder",
    "Delete plugin {id}? This stops it and deletes the whole folder (provider.json, the app and data). It cannot be undone.",
    "Edit plugin",
    "Writes the top-level name field in provider.json",
    "Plugin ID (read-only)",
    "Path (read-only)",
    "provider.json (full JSON)",
    "Top-level id and entry are managed by the system; provider_private_configs is validated by the plugin.",
    "Reset to disk",
    "Invalid JSON in provider.json",
    "The plugin id must stay {id}",
    "Could not save provider.json",
    "Could not read provider.json",
    "Could not delete plugin",
    "Expose all",
    "Selected {n} / {m}",
    "Unchecked models do not appear in /v1/models and cannot be called through the gateway.",
  ];
  for (const lang of ["zh", "zh-TW", "ja", "de", "ko"]) {
    assert(core && typeof core[lang] === "object", "core i18n dictionary missing language block " + lang);
    for (const k of keys) {
      const v = core[lang][k];
      assert(typeof v === "string" && v.length > 0, lang + " is missing Sidecar translation key: " + k);
    }
  }
});

test("jumpToSidecarPlugin respects window.show returning false without touching DOM", async () => {
  const m = await import("../assets/sidecar.js");
  const savedShow = window.show, savedScroll = window.scrollOnPurpose, savedLS = window.localStorage;
  const hadDoc = Object.prototype.hasOwnProperty.call(globalThis, "document");
  const savedDoc = globalThis.document;
  let domTouched = false;
  try {
    window.scrollOnPurpose = () => true;
    window.localStorage = { setItem() {} };
    window.show = async () => false;
    globalThis.document = { querySelector() { domTouched = true; return null; } };
    const r = await m.jumpToSidecarPlugin(null, "hermes");
    assert.equal(r, false, "cancelled show must return false");
    assert.equal(domTouched, false, "cancelled show must not query/click hidden DOM");
  } finally {
    window.show = savedShow;
    window.scrollOnPurpose = savedScroll;
    window.localStorage = savedLS;
    if (hadDoc) globalThis.document = savedDoc; else delete globalThis.document;
  }
});
