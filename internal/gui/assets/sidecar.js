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
const LIST_CHECKS_ICON = '<svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m3 7 2 2 4-4"/><path d="m3 17 2 2 4-4"/><path d="M13 6h8"/><path d="M13 12h8"/><path d="M13 18h8"/></svg>';
const PENCIL_ICON = '<svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 20h9"/><path d="M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4Z"/></svg>';
const TRASH_ICON = '<svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3 6h18"/><path d="M8 6V4h8v2"/><path d="M19 6l-1 14H6L5 6"/><path d="M10 11v6"/><path d="M14 11v6"/></svg>';

let lastListJSON = "";
let editingId = "";
let pollerStarted = false;
let expOpenId = "";
let expDraft = null;
let sidecarModal = null;
let rowFilter = "all";
let deleteConfirmId = "";

function fmtTokens(n) {
  if (!n || n <= 0) return "";
  if (n >= 1000000) {
    const m = n / 1000000;
    return Number.isInteger(m) ? m + "M" : m.toFixed(1) + "M";
  }
  if (n >= 1000) return Math.round(n / 1000) + "K";
  return String(n);
}

function fmtTime(iso) {
  if (!iso) return "";
  const d = new Date(iso);
  if (isNaN(d.getTime())) return "";
  return d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}

function detailMap(list) {
  const out = {};
  for (const d of (Array.isArray(list) ? list : [])) {
    if (d && d.id) out[d.id] = d;
  }
  return out;
}

function maxContextOf(list) {
  let max = 0;
  for (const d of (Array.isArray(list) ? list : [])) {
    if ((d.context_window || 0) > max) max = d.context_window || 0;
  }
  return max;
}

function make(tag, cls, text) {
  const d = document.createElement(tag);
  if (cls) d.className = cls;
  if (text !== undefined) d.textContent = text;
  return d;
}

function setMsg(root, text, isErr) {
  const m = root && root.querySelector ? root.querySelector(".sc-msg") : null;
  if (!m) return;
  m.textContent = text || "";
  m.style.color = isErr ? "var(--danger, #c0392b)" : "";
  m.style.display = text ? "" : "none";
}

export function errorTextKey(code) {
  switch (code) {
    case "port_conflict": return "Port conflict: port is already in use (stop the plugin in its other host first)";
    case "external_running": return "Already running under another host (stop it there first)";
    case "readonly_dir": return "provider.json is read-only here (Program Files is never modified)";
    case "provider_not_owned": return "This model source is no longer owned by this Sidecar plugin; refresh and retry";
    case "bad_config": return "Invalid JSON in provider.json";
    case "save_failed": return "Could not save provider.json";
    case "read_failed": return "Could not read provider.json";
    case "delete_failed": return "Could not delete plugin";
    case "refresh_failed": return "Could not refresh models";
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

function closeSidecarModal() {
  const m = sidecarModal;
  sidecarModal = null;
  editingId = "";
  expOpenId = "";
  expDraft = null;
  if (!m) return;
  if (m.keyHandler) document.removeEventListener("keydown", m.keyHandler, true);
  if (m.viewObs) m.viewObs.disconnect();
  if (m.el && m.el.parentNode) m.el.parentNode.removeChild(m.el);
  const op = m.opener;
  if (op && op.isConnected && typeof op.focus === "function") {
    try { op.focus(); } catch {}
  }
}

function showSidecarModal(modal, kind, id, opener) {
  const m = { el: modal, kind, id, opener: opener || null };
  m.keyHandler = (ev) => {
    if (ev.key === "Escape") {
      ev.preventDefault();
      ev.stopPropagation();
      closeSidecarModal();
    }
  };
  document.addEventListener("keydown", m.keyHandler, true);
  const host = document.getElementById("sidecarInstalledHost");
  const view = host && host.closest ? host.closest(".view") : null;
  if (view && typeof MutationObserver === "function") {
    m.viewObs = new MutationObserver(() => { if (view.hidden) closeSidecarModal(); });
    m.viewObs.observe(view, { attributes: true, attributeFilter: ["hidden", "style", "class"] });
  }
  sidecarModal = m;
  document.body.append(modal);
  return modal;
}

function buildExposureDialog(card, p) {
  const modal = make("div", "sc-modal");
  const panel = make("div", "sc-dialog sc-exp-panel");
  panel.setAttribute("role", "dialog");
  panel.setAttribute("aria-modal", "true");
  panel.setAttribute("aria-labelledby", "sc-exp-title");

  const head = make("div", "sc-modal-head sc-exp-head");
  const title = make("span", "sc-modal-title sc-exp-title", t("Exposed models") + " · " + (p.name || p.id));
  title.id = "sc-exp-title";
  const refreshBtn = make("button", "text sc-exp-refresh", t("Refresh models"));
  refreshBtn.type = "button";
  refreshBtn.title = t("Refresh models");
  refreshBtn.style.marginLeft = "auto";
  const closeBtn = make("button", "sc-x sc-exp-close", "×");
  closeBtn.type = "button";
  closeBtn.title = t("Close");
  closeBtn.setAttribute("aria-label", t("Close"));
  closeBtn.onclick = () => closeSidecarModal();
  head.append(title, refreshBtn, closeBtn);

  const body = make("div", "sc-modal-body");
  const top = make("div", "sc-exp-top");
  const topLabel = make("label", "sc-exp-label", t("Exposed models"));
  const allWrap = make("label", "sc-exp-all-wrap");
  const exposeAllCb = make("input", "sc-exp-expose-all");
  exposeAllCb.type = "checkbox";
  allWrap.append(exposeAllCb, make("span", "", t("Expose all")));
  top.append(topLabel, allWrap);
  const summary = make("div", "sub sc-exp-summary", "");
  const bar = make("div", "sc-exp-bar");
  const search = make("input", "sc-exp-search");
  search.type = "text";
  search.placeholder = t("Search models");
  search.setAttribute("aria-label", t("Search models"));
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
  matchInput.setAttribute("aria-label", t("Match models by pattern"));
  matchInput.title = t("Match models by pattern");

  const items = make("div", "sc-exp-items");
  const note = make("div", "sub sc-exp-note", t("Unchecked models do not appear in /v1/models and cannot be called through the gateway."));
  const err = make("div", "sub sc-msg sc-exp-msg");
  err.style.color = "var(--danger, #c0392b)";
  body.append(top, summary, bar, matchInput, items, note, err);

  const foot = make("div", "sc-modal-foot sc-exp-foot");
  const saveBtn = make("button", "text primary sc-exp-save", t("Save"));
  saveBtn.type = "button";
  const cancelBtn = make("button", "text sc-exp-cancel", t("Cancel"));
  cancelBtn.type = "button";
  foot.append(saveBtn, cancelBtn);
  panel.append(head, body, foot);
  modal.append(panel);

  refreshBtn.onclick = async () => {
    if (!expDraft || refreshBtn.disabled) return;
    refreshBtn.disabled = true;
    setMsg(panel, "", false);
    try {
      const d = await api("sidecar/refresh-models", { id: expDraft.id });
      const fresh = d && d.plugin ? d.plugin : null;
      const avail = fresh && Array.isArray(fresh.models) ? fresh.models.slice() : [];
      const defList = fresh && Array.isArray(fresh.defaultModels)
        ? fresh.defaultModels.filter((m) => avail.includes(m))
        : [];
      expDraft.avail = avail;
      expDraft.defaults = defList.length ? defList : avail.slice();
      expDraft.details = detailMap(fresh && fresh.modelsDetail);
      expDraft.selected = new Set([...expDraft.selected].filter((m) => avail.includes(m)));
      expDraft.search = "";
      search.value = "";
      renderExposureItems(panel);
      refreshSidecars(card, false).catch(() => {});
    } catch (errRefresh) {
      setMsg(panel, errorText(errRefresh), true);
    } finally {
      refreshBtn.disabled = false;
    }
  };
  search.oninput = () => {
    if (!expDraft) return;
    expDraft.search = search.value;
    renderExposureItems(panel);
  };
  exposeAllCb.onchange = () => {
    if (!expDraft) return;
    expDraft.selected = exposeAllCb.checked ? new Set(expDraft.avail) : new Set();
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
    expDraft.selected = new Set(expDraft.defaults || expDraft.avail);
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
      closeSidecarModal();
      setMsg(card, "", false);
      await refreshSidecars(card, false);
    } catch (errSave) {
      setMsg(panel, errorText(errSave), true);
      saveBtn.disabled = false;
    }
  };
  cancelBtn.onclick = () => closeSidecarModal();
  return modal;
}

function syncExposureChrome(panel) {
  if (!expDraft) return;
  const sum = panel.querySelector(".sc-exp-summary");
  if (sum) sum.textContent = t("Selected {n} / {m}", { n: expDraft.selected.size, m: expDraft.avail.length });
  const all = panel.querySelector(".sc-exp-expose-all");
  if (all) all.checked = expDraft.avail.length > 0 && expDraft.selected.size === expDraft.avail.length;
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
      syncExposureChrome(panel);
    };
    lab.append(cb, make("span", "", id));
    const d = expDraft.details ? expDraft.details[id] : null;
    const ctx = fmtTokens(d && d.context_window);
    const out = fmtTokens(d && d.max_output_tokens);
    if (ctx || out) {
      const meta = [];
      if (ctx) meta.push(t("Context: {n} tokens", { n: ctx }));
      if (out) meta.push(t("Output: up to {n} tokens", { n: out }));
      lab.append(make("span", "sc-exp-item-meta", meta.join(" · ")));
    }
    wrap.append(lab);
  }
  if (expDraft.avail.length === 0) {
    wrap.append(make("div", "sub sc-exp-empty", t("No models")));
  }
  syncExposureChrome(panel);
}

function toggleExposurePanel(card, p, opener) {
  if (sidecarModal && sidecarModal.kind === "exposure" && sidecarModal.id === p.id) return;
  closeSidecarModal();
  const avail = Array.isArray(p.models) ? p.models.slice() : [];
  const defList = Array.isArray(p.defaultModels) ? p.defaultModels.filter((m) => avail.includes(m)) : [];
  const defaults = defList.length > 0 ? defList : avail.slice();
  const shown = Array.isArray(p.exposedModels) ? p.exposedModels : avail;
  const sel = p.exposedNoModels ? [] : shown.filter((m) => avail.includes(m));
  expOpenId = p.id;
  expDraft = { id: p.id, avail, defaults, details: detailMap(p.modelsDetail), selected: new Set(sel), matchText: Array.isArray(p.exposedMatch) ? p.exposedMatch.join(", ") : "", search: "" };
  const modal = buildExposureDialog(card, p);
  const panel = modal.querySelector(".sc-exp-panel");
  panel.querySelector(".sc-exp-match").value = expDraft.matchText;
  showSidecarModal(modal, "exposure", p.id, opener);
  renderExposureItems(panel);
  const search = panel.querySelector(".sc-exp-search");
  if (search) search.focus();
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
      closeSidecarModal();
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
  const filter = make("select", "sc-filter");
  filter.title = t("Status");
  for (const value of ["all", "running", "need_config", "stopped", "error"]) {
    const opt = make("option", "", "");
    opt.value = value;
    filter.append(opt);
  }
  filter.onchange = () => {
    rowFilter = filter.value;
    deleteConfirmId = "";
    refreshSidecars(card, true).catch((err) => setMsg(card, errorText(err), true));
  };
  dirRow.append(input, filter, rescanBtn, saveDir);

  const msg = make("div", "sub sc-msg");
  msg.style.marginTop = "6px";
  const list = make("div", "sc-list");
  list.style.marginTop = "8px";

  foldBtn.onclick = () => {
    const nextCollapsed = foldBtn.getAttribute("aria-expanded") === "true";
    applyGroupFold(card, nextCollapsed);
    saveGroupCollapsed(nextCollapsed);
  };

  body.append(note, dirRow, msg, list);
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
  const filter = q(".sc-filter");
  if (filter) {
    const labels = { all: t("All"), running: t("Running"), need_config: t("Needs configuration"), stopped: t("Stopped"), error: t("Error") };
    for (const opt of filter.options) opt.textContent = labels[opt.value] || opt.value;
    filter.title = t("Status");
  }
}

function jsonNameOf(json) {
  try {
    const o = JSON.parse(json);
    return typeof o.name === "string" ? o.name : "";
  } catch {
    return "";
  }
}

function applyJsonName(json, name) {
  try {
    const o = JSON.parse(json);
    if (!o || typeof o !== "object" || Array.isArray(o)) return json;
    o.name = name;
    return JSON.stringify(o, null, 2);
  } catch {
    return json;
  }
}

function buildEditorDialog(card, p, d) {
  const ro = d.editable === false || p.configEditable === false;
  const disk = typeof d.providerJson === "string" && d.providerJson.trim() ? d.providerJson : "{}";
  const modal = make("div", "sc-modal");
  const ed = make("div", "sc-dialog sc-editor");
  ed.setAttribute("role", "dialog");
  ed.setAttribute("aria-modal", "true");
  ed.setAttribute("aria-labelledby", "sc-ed-title");

  const head = make("div", "sc-modal-head");
  const edTitle = make("div", "sc-modal-title sc-ed-title", t("Edit plugin") + " · " + p.id);
  edTitle.id = "sc-ed-title";
  const xBtn = make("button", "sc-x sc-ed-close sc-ed-close-x", "×");
  xBtn.type = "button";
  xBtn.title = t("Close");
  xBtn.setAttribute("aria-label", t("Close"));
  xBtn.onclick = () => closeSidecarModal();
  head.append(edTitle, xBtn);

  const body = make("div", "sc-modal-body");
  const edRo = make("div", "sub sc-ed-ro", ro ? t("provider.json is read-only here (Program Files is never modified)") : "");
  edRo.style.display = ro ? "" : "none";

  const nameField = make("div", "sc-ed-field");
  nameField.append(make("label", "sc-ed-label", t("Display name")));
  const nameInput = make("input", "sc-ed-input sc-ed-name");
  nameInput.type = "text";
  nameInput.value = jsonNameOf(disk) || d.name || p.name || p.id;
  nameInput.disabled = ro;
  nameField.append(nameInput, make("div", "sc-ed-hint", t("Writes the top-level name field in provider.json")));

  const idField = make("div", "sc-ed-field");
  idField.append(make("label", "sc-ed-label", t("Plugin ID (read-only)")));
  const idInput = make("input", "sc-ed-input sc-ed-id");
  idInput.type = "text";
  idInput.value = p.id;
  idInput.disabled = true;
  idInput.readOnly = true;
  idField.append(idInput);

  const pathField = make("div", "sc-ed-field");
  pathField.append(make("label", "sc-ed-label", t("Path (read-only)")));
  const pathBox = make("div", "sc-ed-input sc-ed-path", d.path || p.path || "");
  pathBox.title = d.path || p.path || "";
  pathField.append(pathBox);

  const jsonField = make("div", "sc-ed-field");
  jsonField.append(make("label", "sc-ed-label", t("provider.json (full JSON)")));
  const ta = make("textarea", "sc-json");
  ta.rows = 14;
  ta.spellcheck = false;
  ta.value = disk;
  ta.readOnly = ro;
  jsonField.append(ta, make("div", "sc-ed-hint", t("Top-level id and entry are managed by the system; provider_private_configs is validated by the plugin.")));

  const err = make("div", "sub sc-msg sc-ed-msg");
  err.style.color = "var(--danger, #c0392b)";
  body.append(edRo, nameField, idField, pathField, jsonField, err);

  const foot = make("div", "sc-modal-foot sc-ed-btns");
  const resetBtn = make("button", "text sc-ed-reset", t("Reset to disk"));
  resetBtn.type = "button";
  resetBtn.disabled = ro;
  const spacer = make("div");
  spacer.style.flex = "1";
  const edSave = make("button", "text primary sc-ed-save", t("Save"));
  edSave.type = "button";
  edSave.disabled = ro;
  foot.append(resetBtn, spacer, edSave);
  ed.append(head, body, foot);
  modal.append(ed);

  nameInput.oninput = () => {
    if (ro) return;
    const next = applyJsonName(ta.value, nameInput.value);
    if (next !== ta.value) ta.value = next;
  };
  resetBtn.onclick = () => {
    ta.value = disk;
    nameInput.value = jsonNameOf(disk) || d.name || p.name || p.id;
    setMsg(ed, "", false);
  };
  edSave.onclick = async () => {
    if (edSave.disabled || ro) return;
    let parsed;
    try {
      parsed = JSON.parse(ta.value);
    } catch {
      setMsg(ed, t("Invalid JSON in provider.json"), true);
      return;
    }
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
      setMsg(ed, t("Invalid JSON in provider.json"), true);
      return;
    }
    if (parsed.id !== p.id) {
      setMsg(ed, t("The plugin id must stay {id}", { id: p.id }), true);
      return;
    }
    edSave.disabled = true;
    try {
      await api("sidecar/config", { id: p.id, provider_json: ta.value });
      closeSidecarModal();
      setMsg(card, "", false);
      await refreshSidecars(card, true);
    } catch (errSave) {
      setMsg(ed, errorText(errSave), true);
      edSave.disabled = false;
    }
  };
  return modal;
}

async function openConfigEditor(card, p, opener) {
  try {
    const d = await api("sidecar/config?id=" + encodeURIComponent(p.id));
    closeSidecarModal();
    editingId = p.id;
    const modal = buildEditorDialog(card, p, d);
    showSidecarModal(modal, "config", p.id, opener);
    const ta = modal.querySelector(".sc-json");
    if (ta) ta.focus();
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

  const matches = (p) => {
    switch (rowFilter) {
      case "running": return p.state === "running";
      case "need_config": return p.state === "need_config";
      case "stopped": return p.state === "stopped";
      case "error": return p.state === "error" || p.state === "conflict";
      default: return true;
    }
  };
  const visible = plugins.filter(matches);
  if (visible.length === 0) {
    const text = plugins.length === 0 ? t("No sidecar plugins found in this folder") : t("No plugins match this filter");
    list.append(make("div", "sc-list-empty", text));
    return;
  }

  for (const p of visible) {
    const row = make("div", "sc-row" + (p.state === "stopped" ? " sc-row-off" : ""));
    row.dataset.id = p.id;

    const main = make("div", "sc-row-main");
    const left = make("div", "sc-row-left");

    const title = make("div", "sc-row-title");
    title.append(make("span", "sc-name", p.name || p.id));
    title.append(make("span", "sc-chip sc-chip-mono", p.id));
    const badgeState = ["running", "starting", "need_config", "stopped", "conflict", "error"].includes(p.state) ? p.state : "error";
    title.append(make("span", "sc-badge sc-badge-" + badgeState, stateText(p.state)));
    if (p.version) title.append(make("span", "sc-chip", "v" + p.version));
    if (p.kind === "service") title.append(make("span", "sc-chip", t("Service")));
    left.append(title);

    if (p.path) {
      const pathEl = make("div", "sc-row-path", p.path);
      pathEl.title = p.path;
      left.append(pathEl);
    }

    const stats = make("div", "sc-row-stats sc-sub-text");
    const total = Array.isArray(p.models) ? p.models.length : 0;
    const exposed = typeof p.exposedCount === "number" ? p.exposedCount : total;
    const parts = [t("{n} models", { n: total })];
    if (p.kind === "chat") parts.push(t("{n} exposed", { n: exposed }));
    if (Array.isArray(p.defaultModels) && p.defaultModels.length > 0 && p.defaultModels.length < total) {
      parts.push(t("Whitelist {n}", { n: p.defaultModels.length }));
    }
    const maxCtx = maxContextOf(p.modelsDetail);
    if (maxCtx > 0) parts.push(t("Context: {n} tokens", { n: fmtTokens(maxCtx) }));
    if (p.startedAt) parts.push(t("Started {time}", { time: fmtTime(p.startedAt) }));
    if (p.restartCount > 0) parts.push(t("Restarted {n} times", { n: p.restartCount }));
    stats.append(document.createTextNode(parts.join(" · ")));
    const errText = p.modelsError || ((p.state === "error" || p.state === "conflict") ? (p.detail || p.errorCode) : "");
    if (errText) stats.append(make("span", "sc-row-err", " · " + errText));
    if (p.detail || p.modelsError) stats.title = p.modelsError || p.detail;
    left.append(stats);

    if (p.kind === "chat" && p.providerId && p.providerExists) {
      const bGo = make("button", "text sc-goto-provider", t("View provider") + " →");
      bGo.type = "button";
      bGo.style.alignSelf = "flex-start";
      bGo.onclick = async (ev) => {
        ev.stopPropagation();
        bGo.disabled = true;
        try { await gotoSidecarProvider(p, ev); } finally { bGo.disabled = false; }
      };
      left.append(bGo);
    }

    const acts = make("div", "sc-row-acts");
    const active = isActiveState(p.state);
    const sw = make("button", "sc-toggle");
    sw.type = "button";
    sw.setAttribute("role", "switch");
    sw.setAttribute("aria-checked", active ? "true" : "false");
    sw.title = active ? t("Stop") : t("Start");
    sw.setAttribute("aria-label", sw.title);
    sw.onclick = async (ev) => {
      ev.stopPropagation();
      sw.disabled = true;
      try {
        if (active) await api("sidecar/stop", { id: p.id });
        else {
          await api("sidecar/start", { id: p.id });
          setMsg(card, "", false);
        }
        await refreshSidecars(card, true);
      } catch (err) {
        setMsg(card, errorText(err), true);
      } finally {
        sw.disabled = false;
      }
    };
    acts.append(sw);

    const bGlobe = make("button", "sc-globe sc-icon-btn");
    bGlobe.type = "button";
    bGlobe.innerHTML = GLOBE_ICON;
    bGlobe.title = t("Open sidecar panel");
    bGlobe.setAttribute("aria-label", t("Open sidecar panel"));
    bGlobe.disabled = !canOpenPanel(p);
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
        bGlobe.disabled = !canOpenPanel(p);
      }
    };
    acts.append(bGlobe);

    if (p.kind === "chat" && p.providerId) {
      const bExp = make("button", "sc-exp-btn sc-icon-btn");
      bExp.type = "button";
      bExp.innerHTML = LIST_CHECKS_ICON;
      bExp.title = t("Exposed models");
      bExp.setAttribute("aria-label", t("Exposed models"));
      bExp.disabled = p.state !== "running";
      bExp.onclick = (ev) => {
        ev.stopPropagation();
        if (bExp.disabled) return;
        toggleExposurePanel(card, p, bExp);
      };
      acts.append(bExp);
    }

    const bCfg = make("button", "sc-edit sc-icon-btn");
    bCfg.type = "button";
    bCfg.innerHTML = PENCIL_ICON;
    bCfg.title = t("Edit");
    bCfg.setAttribute("aria-label", t("Edit"));
    bCfg.onclick = async (ev) => {
      ev.stopPropagation();
      await openConfigEditor(card, p, bCfg);
    };
    acts.append(bCfg);

    const bDel = make("button", "sc-delete-btn sc-icon-btn");
    bDel.type = "button";
    bDel.innerHTML = TRASH_ICON;
    bDel.disabled = !p.configEditable;
    bDel.title = bDel.disabled ? t("Delete is unavailable in a read-only folder") : t("Delete");
    bDel.setAttribute("aria-label", bDel.title);
    bDel.onclick = (ev) => {
      ev.stopPropagation();
      if (bDel.disabled) return;
      deleteConfirmId = deleteConfirmId === p.id ? "" : p.id;
      drawRows(card, plugins, true);
    };
    acts.append(bDel);

    main.append(left, acts);
    row.append(main);

    if (deleteConfirmId === p.id) {
      const confirm = make("div", "sc-delete-confirm");
      confirm.append(make("span", "sc-delete-text", t("Delete plugin {id}? This stops it and deletes the whole folder (provider.json, the app and data). It cannot be undone.", { id: p.id })));
      const btns = make("div", "sc-delete-actions");
      const yes = make("button", "sc-delete-yes", t("Delete"));
      yes.type = "button";
      yes.onclick = async () => {
        yes.disabled = true;
        try {
          await api("sidecar/delete", { id: p.id });
          deleteConfirmId = "";
          setMsg(card, "", false);
          await refreshSidecars(card, true);
        } catch (err) {
          setMsg(card, errorText(err), true);
          yes.disabled = false;
        }
      };
      const no = make("button", "sc-delete-no", t("Cancel"));
      no.type = "button";
      no.onclick = () => { deleteConfirmId = ""; drawRows(card, plugins, true); };
      btns.append(yes, no);
      confirm.append(btns);
      row.append(confirm);
    }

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
  if (sidecarModal && sidecarModal.id && !plugins.some((p) => p.id === sidecarModal.id)) closeSidecarModal();
  drawRows(card, plugins, force);
}

export function mountSidecarGroup(host) {
  if (!host) return;
  if (host.dataset.scMounted !== "1") {
    closeSidecarModal();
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
      if (!h || !h.isConnected) { if (sidecarModal) closeSidecarModal(); return; }
      if (document.hidden || !h.querySelector(".sc-card")) return;
      refreshSidecars(h.querySelector(".sc-card"), false).catch(() => {});
    }, 4000);
  }
  const card = host.querySelector(".sc-card");
  if (card) refreshSidecars(card, false).catch((err) => setMsg(card, errorText(err), true));
}
