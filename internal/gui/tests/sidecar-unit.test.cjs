// Pure logic checks for the lazily loaded sidecar section (no browser).
const assert = require("node:assert/strict");
const { test } = require("node:test");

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
  assert.equal(m.errorTextKey("unknown-code"), "");
});