// Sidecar plugins (magpie's third plugin kind): managed --provider-serve
// processes with their own Web panels. Loaded lazily from plugininstalled.js
// into the singleton #sidecarInstalledHost on Plugins > Installed. UI strings
// all use t(); runtime tokens never reach this page.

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

export function groupCollapsedFromStored(raw) {
  return raw === "1";
}

export function exposurePair(row) {
  const total = row && Array.isArray(row.models) ? row.models.length : 0;
  const exposed = row && typeof row.exposedCount === "number" ? row.exposedCount : total;
  return { exposed, total };
}

export async function jumpToSidecarPlugin(ev, sidecarId) {
  if (ev && typeof window.scrollOnPurpose === "function") window.scrollOnPurpose(ev, 3000);
  if (!sidecarId || typeof window.show !== "function") return false;
  try { window.localStorage.setItem("magpie.pluginTab", "installed"); } catch {}
  const shown = await window.show("plugins");
  if (shown === false) return false;
  const tabBtn = document.querySelector('.opt[data-sub="installed"]');
  if (tabBtn && !tabBtn.classList.contains("on")) tabBtn.click();

  return new Promise((resolve) => {
    let lastNode = null;
    const paint = () => {
      const r = document.querySelector('#sidecarInstalledHost .sc-row[data-id="' + CSS.escape(sidecarId) + '"]');
      if (r) {
        const gf = document.querySelector("#sidecarInstalledHost .sc-group-fold");
        if (gf && gf.getAttribute("aria-expanded") === "false") gf.click();
        if (!r.classList.contains("sc-flash")) flashStyle(r);
        r.scrollIntoView({ block: "nearest" });
        lastNode = r;
      }
    };
    paint();
    const iv = setInterval(paint, 400);
    const target = document.getElementById("sidecarInstalledHost") || document.body;
    const obs = new MutationObserver(paint);
    obs.observe(target, { childList: true, subtree: true });
    setTimeout(() => {
      clearInterval(iv);
      obs.disconnect();
      paint();
      const keep = lastNode;
      setTimeout(() => { if (keep) clearFlash(keep); }, 5000);
      resolve(!!lastNode);
    }, 3000);
  });
}

export function buildExposurePayload(id, selectedIds, matchText) {
  const models = [...new Set((selectedIds || []).map((x) => String(x).trim()).filter(Boolean))];
  const match = [...new Set(String(matchText || "").split(/[,\s]+/).map((x) => x.trim()).filter(Boolean))];
  const none = models.length === 0 && match.length === 0;
  return { id, models: none ? [] : models, noModels: none, match };
}

const GROUP_FOLD_KEY = "magpie.sidecarGroupCollapsed";

const GLOBE_ICON = '<svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" aria-hidden="true"><circle cx="12" cy="12" r="9"/><path d="M3 12h18"/><path d="M12 3c3 3 3 15 0 18-3-3-3-15 0-18z"/></svg>';

let lastListJSON = "";
let editingId = "";
let pollerStarted = false;
let expOpenId = "";
let expDraft = null;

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

export function errorTextKey(code) {
  switch (code) {
    case "port_conflict": return "Port conflict: port is already in use (stop the plugin in its other host first)";
    case "external_running": return "Already running under another host (stop it there first)";
    case "readonly_dir": return "provider.json is read-only here (Program Files is never modified)";
    case "provider_not_owned": return "This model source is no longer owned by this Sidecar plugin; refresh and retry";
    case "bad_config": return "Invalid JSON in private config";
    default: return "";
  }
}

function errorText(err) {
  const code = (err && err.message) || "";
  const key = errorTextKey(code);
  return key ? t(key) : t("Error") + (code ? ": " + code : "");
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

function dotColor(s) {
  switch (s) {
    case "running": return "#1f9d55";
    case "need_config": return "#d9930d";
    case "conflict":
    case "error": return "#d64545";
    case "starting": return "#4f7cff";
    default: return "#8a8f98";
  }
}

function loadGroupCollapsed() {
  try { return groupCollapsedFromStored(window.localStorage.getItem(GROUP_FOLD_KEY)); } catch { return false; }
}

function saveGroupCollapsed(collapsed) {
  try { window.localStorage.setItem(GROUP_FOLD_KEY, collapsed ? "1" : "0"); } catch {}
}

function applyGroupFold(card, collapsed) {
  const btn = card.querySelector(".sc-group-fold");
  const body = card.querySelector(".sc-group-body");
  if (!btn || !body) return;
  btn.setAttribute("aria-expanded", String(!collapsed));
  body.hidden = collapsed;
  body.style.display = collapsed ? "none" : "";
  const arrow = card.querySelector(".sc-arrow");
  if (arrow) arrow.style.transform = collapsed ? "" : "rotate(90deg)";
}

function buildExposurePanelShell(card) {
  const panel = make("div", "sc-exp-panel");
  panel.hidden = true;
  panel.style.marginTop = "8px";
  panel.style.padding = "10px";
  panel.style.border = "1px solid var(--border, rgba(128,128,128,.28))";
  panel.style.borderRadius = "8px";

  const head = make("div", "sc-exp-head");
  head.style.display = "flex";
  head.style.alignItems = "center";
  head.style.justifyContent = "space-between";
  const title = make("span", "sc-exp-title", "");
  title.style.fontWeight = "600";
  const closeBtn = make("button", "text sc-exp-close", t("Close"));
  closeBtn.type = "button";
  closeBtn.onclick = () => closeExposurePanel(card);
  head.append(title, closeBtn);

  const summary = make("div", "sub sc-exp-summary", "");
  summary.style.marginTop = "4px";

  const bar = make("div", "sc-exp-bar");
  bar.style.display = "flex";
  bar.style.flexWrap = "wrap";
  bar.style.gap = "6px";
  bar.style.alignItems = "center";
  bar.style.marginTop = "6px";
  const search = make("input", "sc-exp-search");
  search.type = "text";
  search.placeholder = t("Search models");
  search.style.flex = "1";
  search.style.minWidth = "140px";
  const allBtn = make("button", "text sc-exp-all", t("Select all"));
  allBtn.type = "button";
  const noneBtn = make("button", "text sc-exp-none", t("Select none"));
  noneBtn.type = "button";
  const resetBtn = make("button", "text sc-exp-reset", t("Restore plugin defaults"));
  resetBtn.type = "button";
  bar.append(search, allBtn, noneBtn, resetBtn);

  const matchInput = make("input", "sc-exp-match");
  matchInput.type = "text";
  matchInput.placeholder = "gpt-*, claude-*";
  matchInput.style.width = "100%";
  matchInput.style.marginTop = "8px";
  matchInput.setAttribute("aria-label", t("Match models by pattern"));
  matchInput.title = t("Match models by pattern");

  const items = make("div", "sc-exp-items");
  items.style.maxHeight = "220px";
  items.style.overflowY = "auto";
  items.style.marginTop = "8px";

  const foot = make("div", "sc-exp-foot");
  foot.style.display = "flex";
  foot.style.gap = "8px";
  foot.style.marginTop = "8px";
  const saveBtn = make("button", "text primary sc-exp-save", t("Save"));
  saveBtn.type = "button";
  const cancelBtn = make("button", "text sc-exp-cancel", t("Cancel"));
  cancelBtn.type = "button";
  foot.append(saveBtn, cancelBtn);

  search.oninput = () => {
    if (!expDraft) return;
    expDraft.search = search.value;
    renderExposureItems(panel);
  };
  allBtn.onclick = () => {
    if (!expDraft) return;
    expDraft.selected = new Set(expDraft.avail);
    renderExposureItems(panel);
  };
  noneBtn.onclick = () => {
    if (!expDraft) return;
    expDraft.selected = new Set();
    renderExposureItems(panel);
  };
  resetBtn.onclick = () => {
    if (!expDraft) return;
    expDraft.selected = new Set(expDraft.avail);
    expDraft.matchText = "";
    matchInput.value = "";
    expDraft.search = "";
    search.value = "";
    renderExposureItems(panel);
  };
  matchInput.oninput = () => {
    if (!expDraft) return;
    expDraft.matchText = matchInput.value;
  };
  saveBtn.onclick = async () => {
    if (!expDraft || saveBtn.disabled) return;
    const payload = buildExposurePayload(expDraft.id, Array.from(expDraft.selected), expDraft.matchText);
    saveBtn.disabled = true;
    try {
      await api("sidecar/models", payload);
      closeExposurePanel(card);
      setMsg(card, "", false);
      await refreshSidecars(card, false);
    } catch (err) {
      setMsg(card, errorText(err), true);
      saveBtn.disabled = false;
    }
  };
  cancelBtn.onclick = () => closeExposurePanel(card);

  panel.append(head, summary, bar, matchInput, items, foot);
  return panel;
}

function renderExposureItems(panel) {
  if (!expDraft) return;
  const q = (expDraft.search || "").trim().toLowerCase();
  const wrap = panel.querySelector(".sc-exp-items");
  wrap.replaceChildren();
  for (const id of expDraft.avail) {
    if (q && !id.toLowerCase().includes(q)) continue;
    const lab = make("label", "sc-exp-item");
    lab.style.display = "flex";
    lab.style.alignItems = "center";
    lab.style.gap = "8px";
    lab.style.padding = "3px 0";
    const cb = make("input", "sc-exp-cb");
    cb.type = "checkbox";
    cb.dataset.mid = id;
    cb.checked = expDraft.selected.has(id);
    cb.onchange = () => {
      if (!expDraft) return;
      if (cb.checked) expDraft.selected.add(id); else expDraft.selected.delete(id);
      const sum = panel.querySelector(".sc-exp-summary");
      if (sum) sum.textContent = expDraft.selected.size + "/" + expDraft.avail.length;
    };
    lab.append(cb, make("span", "", id));
    wrap.append(lab);
  }
  const sum = panel.querySelector(".sc-exp-summary");
  if (sum) sum.textContent = expDraft.selected.size + "/" + expDraft.avail.length;
}

function toggleExposurePanel(card, p) {
  const panel = card.querySelector(".sc-exp-panel");
  if (expOpenId === p.id && !panel.hidden) {
    closeExposurePanel(card);
    return;
  }
  const avail = Array.isArray(p.models) ? p.models.slice() : [];
  const shown = Array.isArray(p.exposedModels) ? p.exposedModels : avail;
  const sel = p.exposedNoModels ? [] : shown.filter((m) => avail.includes(m));
  expOpenId = p.id;
  expDraft = { id: p.id, avail, selected: new Set(sel), matchText: Array.isArray(p.exposedMatch) ? p.exposedMatch.join(", ") : "", search: "" };
  panel.querySelector(".sc-exp-title").textContent = (p.name || p.id) + " · " + t("Exposed models");
  panel.querySelector(".sc-exp-search").placeholder = t("Search models");
  panel.querySelector(".sc-exp-search").value = "";
  panel.querySelector(".sc-exp-all").textContent = t("Select all");
  panel.querySelector(".sc-exp-none").textContent = t("Select none");
  panel.querySelector(".sc-exp-reset").textContent = t("Restore plugin defaults");
  panel.querySelector(".sc-exp-match").value = expDraft.matchText;
  panel.querySelector(".sc-exp-save").textContent = t("Save");
  panel.querySelector(".sc-exp-save").disabled = false;
  panel.querySelector(".sc-exp-cancel").textContent = t("Cancel");
  panel.hidden = false;
  renderExposureItems(panel);
}

function closeExposurePanel(card) {
  expOpenId = "";
  expDraft = null;
  const panel = card && card.querySelector(".sc-exp-panel");
  if (panel) panel.hidden = true;
}

function buildSkeleton(host) {
  host.replaceChildren();
  host.style.marginTop = "16px";
  host.style.marginBottom = "8px";

  const card = make("div", "card sc-card sc-group-card");
  card.style.padding = "10px 12px";
  card.style.border = "1px solid var(--border, rgba(128,128,128,.25))";
  card.style.borderRadius = "10px";

  const foldBtn = make("button", "fold sc-group-fold");
  foldBtn.type = "button";
  foldBtn.style.display = "flex";
  foldBtn.style.width = "100%";
  foldBtn.style.alignItems = "center";
  foldBtn.style.justifyContent = "space-between";
  foldBtn.style.gap = "8px";
  foldBtn.style.padding = "0";
  foldBtn.style.margin = "0";
  foldBtn.style.background = "transparent";
  foldBtn.style.border = "0";
  foldBtn.style.cursor = "pointer";
  foldBtn.style.textAlign = "left";
  foldBtn.setAttribute("aria-controls", "sidecarGroupBody");

  const label = make("span", "label sc-group-label", t("Sidecar plugins"));
  label.style.fontWeight = "600";
  const meta = make("span", "sub sc-head-meta");
  meta.style.display = "inline-flex";
  meta.style.alignItems = "center";
  meta.style.gap = "8px";
  const countSpan = make("span", "note sc-group-count", "0");
  const arrow = make("span", "sc-arrow", "▸");
  arrow.style.display = "inline-block";
  arrow.setAttribute("aria-hidden", "true");
  meta.append(countSpan, arrow);
  foldBtn.append(label, meta);

  const body = make("div", "sc-body sc-group-body");
  body.id = "sidecarGroupBody";

  const note = make("div", "sub sc-note", t("Sidecar plugins run only when you click Start. Same plugin in opencode2api must be stopped first."));
  note.style.marginTop = "8px";
  note.style.marginBottom = "10px";

  const dirRow = make("div", "sc-dir-row");
  dirRow.style.display = "flex";
  dirRow.style.gap = "8px";
  dirRow.style.alignItems = "center";
  dirRow.style.marginBottom = "4px";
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
      closeExposurePanel(card);
      card.querySelector(".sc-editor").hidden = true;
      setMsg(card, "", false);
      await refreshSidecars(card, true);
    } catch (err) {
      setMsg(card, errorText(err), true);
    } finally {
      saveDir.disabled = false;
    }
  };
  const rescanBtn = make("button", "text sc-rescan", t("Refresh"));
  rescanBtn.type = "button";
  rescanBtn.onclick = async () => {
    const target = (input.dataset.lastSaved || "").trim();
    if (!target) { setMsg(card, t("Folder of provider-serve plugins (empty to turn off)"), true); return; }
    rescanBtn.disabled = true;
    try {
      await api("sidecar/dir", { dir: target });
      input.value = target;
      input.dataset.dirty = "";
      setMsg(card, "", false);
      await refreshSidecars(card, true);
    } catch (err) {
      setMsg(card, errorText(err), true);
    } finally {
      rescanBtn.disabled = false;
    }
  };
  dirRow.append(input, rescanBtn, saveDir);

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
  const edRo = make("div", "sub sc-ed-ro");
  edRo.style.color = "var(--muted, #777)";
  edRo.style.margin = "4px 0";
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
  ed.append(edTitle, edRo, ta, edBtns);

  foldBtn.onclick = () => {
    const nextCollapsed = foldBtn.getAttribute("aria-expanded") === "true";
    applyGroupFold(card, nextCollapsed);
    saveGroupCollapsed(nextCollapsed);
  };
  edClose.onclick = () => { editingId = ""; ed.hidden = true; };
  edSave.onclick = async () => {
    if (edSave.disabled || !editingId) return;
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
      edSave.disabled = false;
    }
  };

  const expPanel = buildExposurePanelShell(card);
  body.append(note, dirRow, msg, list, expPanel, ed);
  card.append(foldBtn, body);
  host.append(card);
  applyGroupFold(card, loadGroupCollapsed());
}

function paintSkeletonLabels(host) {
  const q = (s) => host.querySelector(s);
  if (q(".sc-group-label")) q(".sc-group-label").textContent = t("Sidecar plugins");
  if (q(".sc-note")) q(".sc-note").textContent = t("Sidecar plugins run only when you click Start. Same plugin in opencode2api must be stopped first.");
  const dir = q(".sc-dir");
  if (dir) dir.placeholder = t("Folder of provider-serve plugins (empty to turn off)");
  if (q(".sc-dir-save")) q(".sc-dir-save").textContent = t("Save");
  if (q(".sc-rescan")) q(".sc-rescan").textContent = t("Refresh");
  if (q(".sc-ed-save")) q(".sc-ed-save").textContent = t("Save");
  if (q(".sc-ed-close")) q(".sc-ed-close").textContent = t("Close");
}

async function openPrivateEditor(card, p) {
  try {
    const d = await api("sidecar/config?id=" + encodeURIComponent(p.id));
    const ed = card.querySelector(".sc-editor");
    const ta = card.querySelector(".sc-json");
    const ro = p.configEditable === false;
    editingId = p.id;
    ta.value = JSON.stringify(d.private || {}, null, 2);
    ta.readOnly = ro;
    card.querySelector(".sc-ed-save").disabled = ro;
    card.querySelector(".sc-ed-title").textContent = (p.name || p.id) + " · provider_private_configs";
    const roNote = card.querySelector(".sc-ed-ro");
    roNote.textContent = ro ? t("provider.json is read-only here (Program Files is never modified)") : "";
    roNote.hidden = !ro;
    ed.hidden = false;
    setMsg(card, "", false);
  } catch (err) {
    setMsg(card, errorText(err), true);
  }
}

function flashStyle(row) {
  row.classList.add("sc-flash");
  row.style.outline = "2px solid var(--accent, #4f6ef7)";
  row.style.outlineOffset = "2px";
}

function clearFlash(row) {
  row.classList.remove("sc-flash");
  row.style.outline = "";
  row.style.outlineOffset = "";
}

// Providers redraws several passes on first entry (each replaceChildren'ing
// rows), so keep applying the highlight to the live row across a short watch
// window and then let the final live node clear its own class.
function gotoSidecarProvider(p, ev) {
  const pid = p.providerId;
  const findRow = () => {
    try { return document.querySelector('#providers .row.provider[data-id="' + CSS.escape(pid) + '"]'); } catch { return null; }
  };
  const nav = typeof window.show === "function" ? Promise.resolve(window.show("providers")).catch(() => {}) : Promise.resolve();
  if (ev && typeof window.scrollOnPurpose === "function") window.scrollOnPurpose(ev, 3000);
  return nav.then(() => new Promise((resolve) => {
    let lastNode = null;
    const paint = () => {
      const r = findRow();
      if (r) {
        if (!r.classList.contains("sc-flash")) flashStyle(r);
        r.scrollIntoView({ block: "nearest" });
        lastNode = r;
      }
      return !!r;
    };
    paint();
    const iv = setInterval(() => paint(), 400);
    const target = document.getElementById("providers") || document.body;
    const obs = new MutationObserver(() => paint());
    obs.observe(target, { childList: true, subtree: true });
    setTimeout(() => {
      clearInterval(iv);
      obs.disconnect();
      paint();
      const keep = lastNode;
      setTimeout(() => { if (keep) clearFlash(keep); }, 5000);
      resolve(!!lastNode);
    }, 3000);
  }));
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
    row.dataset.id = p.id;
    row.style.display = "flex";
    row.style.alignItems = "center";
    row.style.justifyContent = "space-between";
    row.style.gap = "10px";
    row.style.padding = "8px 10px";
    row.style.marginBottom = "6px";
    row.style.border = "1px solid var(--border, rgba(128,128,128,.22))";
    row.style.borderRadius = "10px";

    const icon = make("span", "sc-ic", ((p.name || p.id || "?").trim().charAt(0) || "?").toUpperCase());
    icon.style.flexShrink = "0";
    icon.style.width = "30px";
    icon.style.height = "30px";
    icon.style.borderRadius = "8px";
    icon.style.display = "inline-flex";
    icon.style.alignItems = "center";
    icon.style.justifyContent = "center";
    icon.style.fontWeight = "600";
    icon.style.background = "var(--soft-bg, rgba(128,128,128,.14))";
    icon.style.color = "var(--muted, #555)";

    const who = make("div", "who");
    who.style.flex = "1";
    who.style.minWidth = "0";
    const name = make("div", "name", p.name || p.id);
    if (p.version) name.append(" ", make("span", "sub sc-ver", "v" + p.version));
    name.append(" ", make("span", "badge", p.kind === "service" ? t("Service") : t("Chat")));

    const subWrap = make("div", "sub sc-sub");
    subWrap.style.display = "flex";
    subWrap.style.alignItems = "center";
    subWrap.style.gap = "6px";
    const dot = make("span", "sc-dot");
    dot.style.width = "7px";
    dot.style.height = "7px";
    dot.style.borderRadius = "50%";
    dot.style.flexShrink = "0";
    dot.style.background = dotColor(p.state);
    const pair = exposurePair(p);
    let sub = stateText(p.state);
    if (p.state === "running" && p.kind === "chat") sub += " · " + pair.exposed + "/" + pair.total;
    else if (p.modelsError) sub += " · " + t("Error") + ": " + p.modelsError;
    const subText = make("span", "sc-sub-text", sub);
    subWrap.append(dot, subText);
    if (p.detail) subWrap.title = p.detail;
    else if (p.state === "running" && p.kind === "chat") subWrap.title = pair.exposed + " / " + pair.total;
    who.append(name, subWrap);

    const acts = make("div", "sc-acts");
    acts.style.display = "flex";
    acts.style.gap = "6px";
    acts.style.alignItems = "center";
    acts.style.flexShrink = "0";

    if (!isActiveState(p.state)) {
      const bStart = make("button", "text sc-start", t("Start"));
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
      const bStop = make("button", "text sc-stop", t("Stop"));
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

    if (p.kind === "chat" && p.providerId && p.providerExists) {
      const bGo = make("button", "text sc-goto-provider", t("View provider") + " →");
      bGo.type = "button";
      bGo.onclick = async (ev) => {
        ev.stopPropagation();
        bGo.disabled = true;
        try { await gotoSidecarProvider(p, ev); } finally { bGo.disabled = false; }
      };
      acts.append(bGo);
    }

    if (p.kind === "chat" && p.state === "running" && p.providerId && Array.isArray(p.models) && p.models.length > 0) {
      const bExp = make("button", "text sc-exp-btn", t("Exposed models"));
      bExp.type = "button";
      bExp.onclick = (ev) => {
        ev.stopPropagation();
        toggleExposurePanel(card, p);
      };
      acts.append(bExp);
    }

    const bCfg = make("button", "text sc-edit", t("Edit"));
    bCfg.type = "button";
    bCfg.onclick = async (ev) => {
      ev.stopPropagation();
      await openPrivateEditor(card, p);
    };
    acts.append(bCfg);

    const bGlobe = make("button", "sc-globe");
    bGlobe.type = "button";
    bGlobe.innerHTML = GLOBE_ICON;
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

    row.append(icon, who, acts);
    list.append(row);
  }
}

async function refreshSidecars(card, force) {
  if (!card) return;
  const data = await api("sidecars");
  const plugins = Array.isArray(data.plugins) ? data.plugins : [];
  const dir = data.pluginsDir || "";
  const input = card.querySelector(".sc-dir");
  if (input) {
    input.dataset.lastSaved = dir;
    if ((!input.dataset.dirty || force) && document.activeElement !== input) input.value = dir;
  }
  const count = card.querySelector(".sc-group-count");
  if (count) count.textContent = String(plugins.length);
  drawRows(card, plugins, force);
}

export function mountSidecarGroup(host) {
  if (!host) return;
  if (host.dataset.scMounted !== "1") {
    host.dataset.scMounted = "1";
    lastListJSON = "";
    editingId = "";
    buildSkeleton(host);
    paintSkeletonLabels(host);
  }

  if (!pollerStarted) {
    pollerStarted = true;
    setInterval(() => {
      const h = document.getElementById("sidecarInstalledHost");
      if (!h || !h.isConnected || document.hidden || !h.querySelector(".sc-card")) return;
      refreshSidecars(h.querySelector(".sc-card"), false).catch(() => {});
    }, 4000);
  }
  const card = host.querySelector(".sc-card");
  if (card) refreshSidecars(card, false).catch((err) => setMsg(card, errorText(err), true));
}
