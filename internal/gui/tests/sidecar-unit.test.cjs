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
  assert.equal(typeof globalThis.window.renderSidecarHost, "function");
});

test("sidecar collapsed preference defaults to collapsed unless explicitly expanded", async () => {
  const m = await import("../assets/sidecar.js");
  assert.equal(m.collapsedFromStored(null), true, "first visit defaults to collapsed");
  assert.equal(m.collapsedFromStored(undefined), true, "no storage entry defaults to collapsed");
  assert.equal(m.collapsedFromStored("1"), true, "stored collapsed stays collapsed");
  assert.equal(m.collapsedFromStored("0"), false, "explicitly expanded stays expanded");
  assert.equal(m.collapsedFromStored("unexpected"), true, "unknown stored value safely defaults to collapsed");
});
