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
