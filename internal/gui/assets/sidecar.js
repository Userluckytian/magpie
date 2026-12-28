// Sidecar plugins (magpie's third plugin kind): managed --provider-serve
// processes with their own Web panels. Loaded lazily from renderProviders
// via import("./sidecar.js") so it stays out of the core script budget.
// UI strings all use t(); runtime tokens never reach this page.

export function stateKeyOf(state) {
  switch (state) {
    case "running": return "Running";
    case "starting": return "Starting";
    case "need_config": return "Needs configuration";
    case "conflict": return "Conflict";
    case "stopped": return "Stopped";
    default: return "Error";
  }
}

export function canOpenPanel(row) {
  return !!row && row.state === "running" && !!row.panelAvailable;
}

export function isActiveState(state) {
  return state === "running" || state === "starting" || state === "need_config";
}

const GLOBE_SVG = '<svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" aria-hidden="true"><circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c2.4 2.5 3.6 5.5 3.6 9s-1.2 6.5-3.6 9c-2.4-2.5-3.6-5.5-3.6-9s1.2-6.5 3.6-9z"/></svg>';

let lastListJSON = "";
let editingId = "";
let pollerStarted = false;

function make(tag, cls, text) {
  const d = document.createElement(tag);
  if (cls) d.className = cls;
  if (text !== undefined) d.textContent = text;
  return d;
}

function setMsg(root, text, isErr) {
  const m = root.querySelector(".sc-msg");
  if (!m) return;
  m.textContent = text || "";
  m.style.color = isErr ? "var(--danger, #c0392b)" : "";
}

function errorText(err) {
  const code = (err && err.message) || "";
  switch (code) {
    case "port_conflict": return t("Port conflict: port is already in use (stop the plugin in its other host first)");
    case "external_running": return t("Already running under another host (stop it there first)");
    case "readonly_dir": return t("provider.json is read-only here (Program Files is never modified)");
    case "bad_config": return t("Invalid JSON in private config");
    default: return t("Error") + (code ? ": " + code : "");
  }
}

function stateText(s) {
  switch (s) {
    case "running": return t("Running");
    case "starting": return t("Starting");
    case "need_config": return t("Needs configuration");
    case "conflict": return t("Conflict");
    case "stopped": return t("Stopped");
    default: return t("Error");
  }
}

function buildSkeleton(host) {
  host.replaceChildren();
  host.style.marginTop = "18px";

  const card = make("div", "card sc-card");
  card.style.padding = "12px";
  card.style.marginBottom = "12px";
  card.style.border = "1px solid var(--border, rgba(128,128,128,.25))";
  card.style.borderRadius = "10px";

  const head = make("div", "sc-title", t("Sidecar plugins"));
  head.style.fontWeight = "600";
  head.style.marginBottom = "6px";
  const note = make("div", "sub sc-note", t("Sidecar plugins run only when you click Start. Same plugin in opencode2api must be stopped first."));
  note.style.marginBottom = "10px";

  const dirRow = make("div", "sc-dir-row");
  dirRow.style.display = "flex";
  dirRow.style.gap = "8px";
  dirRow.style.alignItems = "center";
  const input = make("input", "sc-dir");
  input.type = "text";
  input.spellcheck = false;
  input.autocomplete = "off";
  input.style.flex = "1";
  input.placeholder = t("Folder of provider-serve plugins (empty to turn off)");
  input.oninput = () => { input.dataset.dirty = "1"; };
  const saveDir = make("button", "text sc-dir-save", t("Save"));
  saveDir.type = "button";
  saveDir.onclick = async () => {
    saveDir.disabled = true;
    try {
      await api("sidecar/dir", { dir: input.value.trim() });
      input.dataset.dirty = "";
      editingId = "";
      card.querySelector(".sc-editor").hidden = true;
      setMsg(card, "", false);
      await refreshSidecars(card, true);
    } catch (err) {
      setMsg(card, errorText(err), true);
    } finally {
      saveDir.disabled = false;
    }
  };
  dirRow.append(input, saveDir);

  const msg = make("div", "sub sc-msg");
  msg.style.marginTop = "6px";
  const list = make("div", "sc-list");
  list.style.marginTop = "8px";

  const ed = make("div", "sc-editor");
  ed.hidden = true;
  ed.style.marginTop = "10px";
  ed.style.borderTop = "1px solid var(--border, rgba(128,128,128,.25))";
  ed.style.paddingTop = "10px";
  const edTitle = make("div", "sub sc-ed-title");
  edTitle.style.marginBottom = "6px";
  const ta = make("textarea", "sc-json");
  ta.rows = 10;
  ta.spellcheck = false;
  ta.style.width = "100%";
  ta.style.fontFamily = "monospace";
  const edBtns = make("div", "sc-ed-btns");
  edBtns.style.display = "flex";
  edBtns.style.gap = "8px";
  edBtns.style.marginTop = "8px";
  const edSave = make("button", "text primary sc-ed-save", t("Save"));
  edSave.type = "button";
  const edClose = make("button", "text sc-ed-close", t("Close"));
  edClose.type = "button";
  edBtns.append(edSave, edClose);
  ed.append(edTitle, ta, edBtns);

  edClose.onclick = () => { editingId = ""; ed.hidden = true; };
  edSave.onclick = async () => {
    let parsed;
    try { parsed = JSON.parse(ta.value); } catch { setMsg(card, t("Invalid JSON in private config"), true); return; }
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
      setMsg(card, t("Invalid JSON in private config"), true);
      return;
    }
    edSave.disabled = true;
    try {
      await api("sidecar/config", { id: editingId, private: parsed });
      editingId = "";
      ed.hidden = true;
      setMsg(card, "", false);
      await refreshSidecars(card, true);
    } catch (err) {
      setMsg(card, errorText(err), true);
    } finally {
      edSave.disabled = false;
    }
  };

  card.append(head, note, dirRow, msg, list, ed);
  host.append(card);
  host.hidden = false;
}

function paintSkeletonLabels(host) {
  const q = (s) => host.querySelector(s);
  if (q(".sc-title")) q(".sc-title").textContent = t("Sidecar plugins");
  if (q(".sc-note")) q(".sc-note").textContent = t("Sidecar plugins run only when you click Start. Same plugin in opencode2api must be stopped first.");
  const dir = q(".sc-dir");
  if (dir) dir.placeholder = t("Folder of provider-serve plugins (empty to turn off)");
  if (q(".sc-dir-save")) q(".sc-dir-save").textContent = t("Save");
  if (q(".sc-ed-save")) q(".sc-ed-save").textContent = t("Save");
  if (q(".sc-ed-close")) q(".sc-ed-close").textContent = t("Close");
}

function drawRows(card, plugins, force) {
  const key = JSON.stringify(plugins);
  if (!force && key === lastListJSON) return;
  lastListJSON = key;
  const list = card.querySelector(".sc-list");
  if (!list) return;
  list.replaceChildren();

  for (const p of plugins) {
    const row = make("div", "sc-row");
    row.style.display = "flex";
    row.style.alignItems = "center";
    row.style.justifyContent = "space-between";
    row.style.gap = "10px";
    row.style.padding = "8px 0";
    row.style.borderTop = "1px solid var(--border, rgba(128,128,128,.14))";

    const who = make("div", "who");
    who.style.flex = "1";
    who.style.minWidth = "0";
    const name = make("div", "name", p.name || p.id);
    name.append(" ", make("span", "badge", p.kind === "service" ? t("Service") : t("Chat")));
    let sub = stateText(p.state);
    if (p.state === "running" && Array.isArray(p.models)) sub += " · " + t("{n} models", { n: p.models.length });
    if (p.errorCode === "port_conflict") sub = t("Conflict") + ": " + t("Port conflict: port is already in use (stop the plugin in its other host first)");
    else if (p.errorCode === "external_running") sub = t("Already running under another host (stop it there first)");
    else if (p.modelsError) sub += " · " + t("Error") + ": " + p.modelsError;
    const subEl = make("div", "sub", sub);
    if (p.detail) subEl.title = p.detail;
    who.append(name, subEl);

    const acts = make("div", "sc-acts");
    acts.style.display = "flex";
    acts.style.gap = "6px";
    acts.style.alignItems = "center";
    acts.style.flexShrink = "0";

    if (!isActiveState(p.state)) {
      const bStart = make("button", "text", t("Start"));
      bStart.type = "button";
      bStart.onclick = async (ev) => {
        ev.stopPropagation();
        bStart.disabled = true;
        try {
          await api("sidecar/start", { id: p.id });
          setMsg(card, "", false);
          await refreshSidecars(card, true);
        } catch (err) {
          setMsg(card, errorText(err), true);
        } finally {
          bStart.disabled = false;
        }
      };
      acts.append(bStart);
    } else {
      const bStop = make("button", "text", t("Stop"));
      bStop.type = "button";
      bStop.onclick = async (ev) => {
        ev.stopPropagation();
        bStop.disabled = true;
        try {
          await api("sidecar/stop", { id: p.id });
          await refreshSidecars(card, true);
        } catch (err) {
          setMsg(card, errorText(err), true);
        } finally {
          bStop.disabled = false;
        }
      };
      acts.append(bStop);
    }

    const bCfg = make("button", "text", t("Edit"));
    bCfg.type = "button";
    bCfg.onclick = async (ev) => {
      ev.stopPropagation();
      try {
        const d = await api("sidecar/config?id=" + encodeURIComponent(p.id));
        const ed = card.querySelector(".sc-editor");
        const ta = card.querySelector(".sc-json");
        editingId = p.id;
        ta.value = JSON.stringify(d.private || {}, null, 2);
        card.querySelector(".sc-ed-title").textContent = (p.name || p.id) + " · provider_private_configs";
        ed.hidden = false;
      } catch (err) {
        setMsg(card, errorText(err), true);
      }
    };
    acts.append(bCfg);

    const bGlobe = make("button", "sc-globe");
    bGlobe.type = "button";
    bGlobe.innerHTML = GLOBE_SVG;
    bGlobe.style.width = "28px";
    bGlobe.style.height = "28px";
    bGlobe.style.padding = "0";
    bGlobe.style.borderRadius = "50%";
    bGlobe.style.border = "1px solid var(--border, rgba(128,128,128,.35))";
    bGlobe.style.background = "transparent";
    bGlobe.style.display = "inline-flex";
    bGlobe.style.alignItems = "center";
    bGlobe.style.justifyContent = "center";
    bGlobe.style.cursor = "pointer";
    bGlobe.title = t("Open sidecar panel");
    bGlobe.setAttribute("aria-label", t("Open sidecar panel"));
    bGlobe.disabled = !canOpenPanel(p);
    bGlobe.style.opacity = bGlobe.disabled ? "0.45" : "1";
    bGlobe.onclick = async (ev) => {
      ev.stopPropagation();
      if (!canOpenPanel(p)) return;
      bGlobe.disabled = true;
      try {
        const d = await api("sidecar/open-panel", { id: p.id });
        if (!d || !d.url) throw new Error("panel_unavailable");
        await api("open", { url: d.url });
      } catch (err) {
        setMsg(card, errorText(err), true);
      } finally {
        bGlobe.disabled = false;
      }
    };
    acts.append(bGlobe);

    row.append(who, acts);
    list.append(row);
  }
}

async function refreshSidecars(card, force) {
  const data = await api("sidecars");
  const dir = data.pluginsDir || "";
  const input = card.querySelector(".sc-dir");
  if (input && (!input.dataset.dirty || force) && document.activeElement !== input) input.value = dir;
  drawRows(card, Array.isArray(data.plugins) ? data.plugins : [], force);
}

window.renderSidecarHost = function renderSidecarHost() {
  const host = document.getElementById("sidecarHost");
  if (!host) return;
  buildSkeleton(host);
  paintSkeletonLabels(host);
  lastListJSON = "";

  if (!pollerStarted) {
    pollerStarted = true;
    setInterval(() => {
      const h = document.getElementById("sidecarHost");
      if (!h || !h.isConnected || document.hidden || !h.querySelector(".sc-card")) return;
      refreshSidecars(h, false).catch(() => {});
    }, 4000);
  }
  refreshSidecars(host.querySelector(".sc-card"), true).catch((err) => {
    setMsg(host.querySelector(".sc-card"), errorText(err), true);
  });
};
