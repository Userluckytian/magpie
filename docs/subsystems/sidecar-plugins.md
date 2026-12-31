# Sidecar plugins (external provider-serve processes)

Sidecar plugins are magpie's third kind of plugin runtime, alongside built-in
`pluginrt` plugins ([plugin runtime](plugin-runtime.md)) and OpenCode/Bun
community plugins ([provider and plugin ownership](provider-plugins.md)).
A sidecar plugin is an external directory `<pluginsDir>/<id>/` holding a
`provider.json` manifest and an executable that speaks the `--provider-serve`
contract. magpie starts and supervises those processes, exposes their
OpenAI-compatible chat endpoints as ordinary custom providers, and offers a
per-plugin globe button that opens each plugin's own web control panel.

Nothing in this subsystem is registered in `plugins.json`, `plugins.yml`,
`pluginrt`, or `internal/plugin`, and no `provider.Provider` fields are added.
`main` syncs official code while local sidecar work lives on the custom branch.

## Responsibilities, boundaries and sources of truth

| Part | Responsibility | Source of truth / code |
| --- | --- | --- |
| Manifest & loopback URL rules | Parse `<id>/provider.json`; validate `id == directory name`, `api_version == 1`, `filepath.IsLocal(entry)` and existing non-directory entry file; strip UTF-8 BOM on read; `expose_all` defaults to `true` when omitted; compute loopback panel base URL | [`manifest.go`](../../internal/sidecarhost/manifest.go) (`LoadManifest`, `Manifest.PanelBaseURL`, `PrivatePorts`, `IsLauncher`, `IsSafeLoopbackURL`) |
| Atomic state and plugin config writes | Read/write magpie's own `sidecar.json` (`PluginsDir` defaults to `""`); atomically write a validated full `provider.json` (`SaveConfigJSON`, used by the C-style Edit dialog) or replace just `provider_private_configs` (`SavePrivateConfig`), both with a `.bak-sidecar` backup, UTF-8 without BOM, mode 0600; refuse `Program Files` / `readOnlyRoots` paths with `ErrReadOnlyDir`; corrupt JSON is never overwritten | [`store.go`](../../internal/sidecarhost/store.go) (`LoadConfig`, `SaveConfig`, `SavePrivateConfig`, `SaveConfigJSON`, `writeAtomic`, `isProgramFilesPath`) |
| Process supervision | Spawn `entry --provider-serve --port 0` with `PROVIDER_DIR`, `PROVIDER_CONFIG`, `PLUGIN_AUTH_TOKEN`; parse stdout JSON status lines; drain stderr; enforce ready timeout and backoff; precheck fixed ports and external `--provider-serve` processes; kill owned trees on `Stop`/`Close` | [`manager.go`](../../internal/sidecarhost/manager.go) (`Manager`, `NewManager`, `Start`, `Stop`, `Close`, `SetDir`, `Rescan`, `supervise`, `runChildOnce`), [`env.go`](../../internal/sidecarhost/env.go), built on `proc.StartTree` in [`tree.go`](../../internal/proc/tree.go) |
| External process matching | Detect another host's `--provider-serve` process whose command line references this plugin directory (path boundary on directory prefix, exact `--provider-serve` field token); list processes via `proc.List` (Windows native Toolhelp, no PowerShell child process) | [`external.go`](../../internal/sidecarhost/external.go) (`findExternal`, `matchExternal`), [`list.go`](../../internal/proc/list.go) |
| Provider bridge | Classify `chat` vs `service`; fetch `/v1/models` through a `Proxy: nil` transport whose dial is wrapped with `netguard.Dial` and whose client uses `redirect.Keep` (`redirect.Keyed` for injected clients, so Bearer tokens never follow cross-port redirects); apply C-compatible model whitelist filtering; upsert custom OpenAI `Provider` rows with `sp-` IDs; track `autoOff` state in a dedicated state file; never touch unowned user providers | [`bridge.go`](../../internal/sidecarbridge/bridge.go) (`Bridge`, `New`, `Reconcile`, `Run`, `FilterModels`, `BridgeProviderID`) |
| GUI API, lifecycle and panel URL | Own the GUI singleton manager/bridge (resolved lazily on the first sidecar API request so route registration starts no goroutines), register the `/api/sidecar*` routes on `providerRoutes`' mux, close owned processes in `OnShutdown` before version-handover return, derive safe loopback panel URLs server-side | [`sidecar.go`](../../internal/gui/sidecar.go) (`sidecarController`, `sidecarRoutes`, `globalSidecarController`, `shutdownSidecars`, `buildSidecarPanelURL`), [`providers.go`](../../internal/gui/providers.go), [`app.go`](../../internal/gui/app.go) |
| Plugins › Installed Sidecar group | `plugininstalled.js` mounts singleton `<div id="sidecarInstalledHost">` into `out` for `replaceKeeping` on all Installed branches (error/skeleton/empty npm/normal npm) and lazy `import("./sidecar.js")` calls `mountSidecarGroup`; foldable group header, directory Save/Refresh, status filter, opencode2api-style cards (name/id/state/version badges, path, model/context/start/restart stats, switch + globe/list-check/pencil/trash icons), full `provider.json` editor (read-only when `configEditable=false`), model exposure dialog and delete confirmation; single 4s interval paused while `document.hidden` | [`plugininstalled.js`](../../internal/gui/assets/plugininstalled.js), [`sidecar.js`](../../internal/gui/assets/sidecar.js) |

State files in `appdir.Config()`:

- `sidecar.json` (`Config`): `pluginsDir` (default `""` = disabled) and per-id
  `plugins` (`enabledByUser`, optional `forceKind` of `"chat"` or `"service"`).
  It never holds `PLUGIN_AUTH_TOKEN`. `NewManager` fails if an existing file
  is corrupt and never rewrites it.
- `sidecar-bridge.json` (`bridgeState`): `owned` map from sidecar id to
  `{providerId, autoOff}`. `sidecarbridge.New` fails on corrupt JSON rather
  than resetting ownership and potentially taking over or enabling an
  unrelated provider.

## Process contract and state machine

Spawn arguments, environment and `cwd` match opencode2api's plugin contract:

- `argv`: `<entry absolute path> --provider-serve --port 0`
- `cwd`: plugin directory absolute path
- environment (merged over parent env, case-insensitive key replace in
  `mergeEnv`): `PROVIDER_DIR`, `PROVIDER_CONFIG` (absolute `provider.json`
  path), and `PLUGIN_AUTH_TOKEN` (32 random bytes base64url per spawn, from
  `crypto/rand` in `newToken`).

stdout is read line by line (scanner buffer up to 1 MiB):

- `ready`: accepted only when `auth == token` (and non-empty token), `id` is
  empty or equals manifest `id`, and `port` is in 1..65535. Sets `running`,
  `port`, `baseURL = http://127.0.0.1:<port>` and in-memory `token`, and
  disarms the ready timeout. Later `ready` lines from the same process update
  port and token again.
- `need_config`: sets state `need_config` with `hint` in `detail`, disarms the
  ready timeout and **keeps the process alive**; a later `ready` on the same
  process transitions it to `running` (same PID).
- `fatal`: records `fatal` detail, kills the process tree and returns for
  backoff restart (only while the user still wants it running).
- Any non-JSON line or JSON `state` outside those three values is ignored and
  never restarts or perturbs the instance (`TestManagerNoisyStderrAndNonStatusLines`).

stderr is continuously drained into a 64 KiB `ringTail` so large log bursts
cannot fill an OS pipe and stall the child. Error `detail` strings run through
`cleanDetail` which replaces occurrences of the runtime token with `***` and
caps output at 500 runes. `Snapshot` (`types.go`) has no token field and
serializes without it (`TestManagerSavePrivateConfigLiveAndSnapshotNoToken`).

| State | Meaning | Typical transitions |
| --- | --- | --- |
| `stopped` | Not running (also after `Stop` or `Close`) | `Start` → `starting` |
| `starting` | Spawned or restarting, before `ready` / `need_config` | `ready` → `running`; `need_config` → `need_config`; timeout/exit/`fatal` → `error` (then backoff → `starting`) |
| `running` | Live HTTP base URL known and token verified | `need_config` (state reported when not running) or exit → `error` / backoff → `starting`; `Stop` → `stopped` |
| `need_config` | Plugin asked for configuration and stays alive | later `ready` → `running`; `Stop` → `stopped` |
| `conflict` | Refused before spawn: fixed port busy (`port_conflict`) or external `--provider-serve` process found (`external_running`) | user clicks `Start` again after resolving conflict → `starting` |
| `error` | Last attempt failed/timed out or child exited unexpectedly; auto-restart pending if `wantRun` | backoff timer fires → `starting` (new attempt); `Stop` → `stopped` |

Backoff and timing (defaults in `NewManager`, overridable in tests):

- Ready timeout before first `ready`/`need_config`: 15 s (`ReadyTimeout`).
- Crash/failure backoff: `BackoffBase` (1 s) doubling up to `BackoffMax`
  (60 s); uptime at least `MinStable` (30 s) resets backoff to base.
- `Stop` persists `enabledByUser: false` first, clears `wantRun`, cancels the
  cycle context and kills `proc.Tree` outside the lock, then waits on the
  cycle's `done` channel (bounded by caller `ctx` and 8 s). An intentional
  `Stop` never triggers a crash respawn.
- `Close` marks the manager closed, stops the background scan ticker and
  closes all remaining owned cycles. `Close` stops owned process trees **without**
  clearing the saved `enabledByUser` (an app exit or version handover keeps the
  user's intent to auto-start next launch; only the user's `Stop` saves false:
  `TestManagerCloseKeepsEnabledSettingForNextLaunch`). `Stop`/`Close` only ever
  act on PIDs and process trees owned by this `Manager`.

Locking and concurrency rules:

- `m.opMu` serializes `Start`, `Stop`, `SetDir` and `Close`.
- `m.mu` guards runtime `items`, `settings` and `closed`; it is never held
  across process `Wait`, `Kill`, network calls, sleeps or disk `SaveConfig`.
- `m.cfgMu` serializes `sidecar.json` read-modify-write and is **never**
  acquired while holding `m.mu`; `persistSetting` releases `cfgMu` before
  taking `m.mu`.
- `lineQueue` uses a slice mutex plus a cap-1 signal channel, so the stdout
  reader goroutine never blocks on a full notification channel and never
  drops queued lines.
- `OnChange` (`Deps.OnChange`) is always invoked outside `m.mu`. In the GUI
  singleton it calls `bridge.Notify()`, which does a non-blocking send into a
  cap-1 channel consumed by `bridge.Run(ctx)`; bridge reconciliation never
  runs inside the manager's lock.

## Coexistence, exclusivity and safety constraints

- **Launch auto-start is explicit and delayed**: `NewManager` and `SetDir`
  never spawn processes themselves — even if `sidecar.json` previously saved
  `enabledByUser: true` (`TestManagerDoesNotAutoStartOnNewOrSetDir`). The
  desktop app calls `Manager.AutoStart` once, two seconds after startup
  settles (`autoStartSidecars`), which calls `Start` for every plugin saved as
  enabled. A plugin already held by another host stays in `conflict` with
  `errorCode = "external_running"` and detail
  `already running under another host (pid N)`, spawns nothing, and keeps its
  saved `enabledByUser: true` so the next launch tries again. `SetDir`
  requires an absolute existing directory (or `""` to clear) and does not
  launch what it scans.
- **Conflict refusal without touching external processes**: before spawning,
  `Start` probes every `PrivatePorts` port (`panel_port`, any explicit port in a valid loopback `panel_url`, and `require_ports`)
  on `127.0.0.1` with a temporary TCP `net.Listen`; a busy port produces
  `StateConflict`, `errorCode = "port_conflict"`, sentinel `ErrPortConflict`,
  and zero spawns. `FindExternal` (default `findExternal`, matching via
  `matchExternal`) reports another process running `--provider-serve` from
  the same plugin directory (`external_running` / `ErrExternalRun`). Neither
  case kills or stops any external PID. Consequence: to run a plugin in
  magpie, stop that plugin in opencode2api (or its other host) first.
- **`Program Files` read-only rule**: `SavePrivateConfig`, `SaveConfigJSON`
  (full Edit dialog) and `Manager.Delete` all refuse any target path
  containing a `Program Files` or `Program Files (x86)` segment
  (case-insensitive) and any configured `readOnlyRoots` path with
  `ErrReadOnlyDir` (surfaced as HTTP 403 code `readonly_dir`). They also
  refuse to parse or write corrupt `provider.json` files and leave their
  bytes untouched. Private-config saves only replace
  `provider_private_configs` as a whole object (removed keys stay removed).
  Full saves validate `api_version == 1`, `id == directory name`, and a safe
  existing `entry` before writing, so top-level `name`/`version`/`expose_all`/
  `exposed_models`/`provider_private_configs` are editable exactly like
  opencode2api while `id` and `entry` remain system-managed. Delete removes
  only writable plugin directories and never touches Program Files or
  `readOnlyRoots`.
- **Runtime tokens stay in memory**: `BridgeToken` is used only by
  server-side bridge HTTP calls. `/api/sidecars` returns neither tokens nor
  `provider_private_configs` (`TestSidecarRoutesListOmitsTokensAndPrivate`).
  A panel URL carries only the gateway's fixed loopback token (`gateway.Token`,
  `"magpie"`), never a stored gateway key or a plugin runtime token.

## Provider bridge behavior (`internal/sidecarbridge`)

`Bridge` classifies and synchronizes on `Reconcile(ctx)`, triggered by
`Run(ctx)` on start, on `Notify()` and every 15 s. In tests `Reconcile` is
called directly without starting `Run`.

Classification (`kind`):

1. `Snapshot.ForceKind == "service"` → `service`; `ForceKind == "chat"` forces
   chat candidacy.
2. Without a `ForceKind` override, a launcher manifest (`command` non-empty
   in private config, i.e. `sidecar-launcher.exe`) is always `service` — no
   `/v1/models` call is made and no chat provider is created or kept on.
3. For other running sidecars, fetch `GET <baseURL>/v1/models` with
   `Authorization: Bearer <PLUGIN_AUTH_TOKEN>` using a transport with
   `Proxy: nil` (never proxied through env/system proxy) and `ModelsTimeout`
   (default 5 s). Non-200, network error or missing `data` array is an
   **unknown** read: record `Status.ModelsError`, keep prior kind and leave
   provider state untouched (`TestBridgeModelsFetchFailureIsUnknownNotService`).
   A present `data: []` array is a genuine empty model list → `service`.
4. Apply `FilterModels` (C's `filterAllowed` semantics): when `ExposeAll` or
   `len(ExposedModels) == 0`, expose all returned models; otherwise intersect
   with `ExposedModels`, matching and stripping the `<id>/` prefix so stored
   `Provider.Models` are bare upstream model IDs. This filtered list only
   seeds a new bridge provider's initial `Provider.Models` defaults and the
   exposure dialog's `defaultModels`; it no longer classifies the plugin.
   Classification uses the full normalized `/v1/models` list (prefix stripped,
   deduplicated, blanks dropped): a present empty list or sole model `"echo"`
   (unless `ForceKind == "chat"`) → `service`; otherwise the plugin is `chat`,
   even when a stale upstream whitelist matches none of the models it
   currently lists. The full list is stored in `Status.Models` for the
   exposure dialog. A user can later tick any model from the full list in the
   `Exposed models` dialog and expose it to magpie.

For `chat` plugins:

- Provider ID is `BridgeProviderID(sidecarID)` — canonical lowercase slug
  `"sp-" + sidecarID` (hash-suffixed `sp-…` fallback for IDs with no ASCII
  alphanumeric content), satisfying `provider.Save`'s slug rule.
- If a provider with that exact `ID` already exists (`provider.All()` scan)
  and is not in bridge `owned` for this sidecar, the bridge refuses to modify
  it and reports `Status.ErrorCode = "provider_id_conflict"`
  (`TestBridgeDoesNotHijackUserProviderWithSameID`).
- First creation writes `provider.Provider{ID, Name: bridgeDisplayName(snap)
  (plugin name (no suffix added), falling back to snap.ID when
  empty), Chat: baseURL + "/v1", Key: token, BaseAPI: "chat", Models: models,
  Off: false, Website: panelURL}` via `provider.Save`, and records ownership in
  `owned`.
- Later reconciles on a bridge-owned provider update `Chat`, `Key`, `Website`,
  legacy exact default names equal to `bridgeDisplayName(snap)+" (Sidecar)"` or `snap.ID+" (Sidecar)"` (upgraded to
  `bridgeDisplayName(snap)`; user names — even ones merely ending in `" (Sidecar)"` — left untouched) and (when
  `autoOff` is set) `Off = false`. User-set `Models`, `Proxy`, `Routing`,
  `Fallback` and manual `Off = true` are left intact.
- Editor/connection protection (`sidecar-plugins.md` provider rows):
  `/api/providers` rows (`providerJSON`) get `sidecar: true` and `sidecarId` for
  bridge-owned providers via `markSidecarProviderJSON` from a non-initializing
  `sidecarOwnedProvidersSnapshot()` (never calls `globalSidecarController()`,
  so opening Providers never spawns the sidecar host; `Bridge.OwnedProviderMap`
  returns a defensive copy). In `POST /api/provider/save` (`case "save":`),
  bridge-owned `old.ID` forces `in.Chat/Responses/Anthropic/Gemini/Key/Headers`, key metadata (`KeyName`/`KeyProtocol`/weights/plan) and `BaseAPI`
  back to `old` right before `provider.SavePicks(in)` so a form or forged POST
  cannot overwrite the dynamic loopback URL or per-spawn token; model picks,
  Proxy/Routing and ordinary custom providers' URL/Key edits are unaffected.
  In `renderEditor`, rows with `p.sidecar` set both `url` and `key` `readOnly`
  with class `sc-locked` and prepend a `.sc-managed-box` notice plus a
  `管理所属插件` (`.sc-goto-plugin`) button that lazy-imports `./sidecar.js`
  and calls `jumpToSidecarPlugin(ev, sidecarId)` — which first checks `window.show("plugins")` (if it returns `false` on cancelled draft-leave it stops immediately without touching DOM) and otherwise switches to Plugins ›
  Installed (activating `installed` tab), auto-expands the Sidecar group if
  folded, applies `.sc-flash` and `scrollOnPurpose`/`scrollIntoView` across a 3 s
  watch window. On plugin cards, `查看供应商 →` only renders when
  `kind=="chat" && providerId && providerExists` , never empty-jumping from
  unbridged stopped cards. Covered by `sidecar-editor-lock.test.cjs`,
  `bridge_name_test.go` and `sidecar_phase2_test.go`.
- When a sidecar stops, changes classification to `service`, or disappears
  from `List()` (directory cleared or switched), `turnOffOwned` sets `Off =
  true` on bridge-owned providers that were on and marks `autoOff = true` in
  `sidecar-bridge.json`. A provider the user had already turned off keeps
  `autoOff = false` and stays off after restart. After saves `provider.Changed()`
  invalidates held caches (`TestBridgePreservesUserEditsOnTokenRotationAndClearsDir`).

Verified end-to-end with a real fake sidecar child process and magpie's real
`gateway.New().Handler()` in
[`e2e_test.go`](../../internal/sidecarbridge/e2e_test.go): requests to
`sp-…/m1` reach the sidecar with the current Bearer token and bare model
`"m1"` before and after stopping/restarting the sidecar with a new port and a
new random token, while user `Proxy` and `Models` picks survive.

## GUI API routes and panel opening

All ten routes are registered with literal `mux.HandleFunc` patterns in
[`sidecar.go`](../../internal/gui/sidecar.go) via `providerRoutes` and listed
in `notYet` in [`settings_parity_test.go`](../../internal/cli/settings_parity_test.go)
(guarded by `TestEveryRouteIsNamedForTheCLI` in
[`route_cli_named_test.go`](../../internal/gui/route_cli_named_test.go) and
`TestEveryRouteHasACommandOrIsNamed`). Like other `/api/` routes they sit
behind `noFramedAPI` (rejects `Origin: null`, frame destinations and
cross-site fetches) and `appPageOnly` (window name header plus
`X-Magpie-Window` key on non-GET writes), tested in
`TestSidecarRoutesFramedAndWindowKeyProtection` in
[`sidecar_test.go`](../../internal/gui/sidecar_test.go).

| Route | Request body / query | Behavior & errors |
| --- | --- | --- |
| `GET /api/sidecars` | none | `200 {pluginsDir, plugins: [...]}` from in-memory snapshots merged with bridge `Status` (`kind`, `models` = full normalized plugin `/v1/models` list for the exposure dialog, `modelsDetail` = optional `context_window`/`max_output_tokens` metadata per model, `modelsError`, `providerId`) plus snapshot/derived `path`, `startedAt` (latest ready time RFC3339), `restartCount` (automatic restarts in the current Start cycle), `configEditable` (`Manager.ConfigEditable`, same rule as config saves/delete), `defaultModels` (plugin whitelist defaults from `FilterModels`, used by `Restore plugin defaults`), `exposedModels` (effective models exposed to magpie after user picks), `exposedCount`, `exposedNoModels`, `exposedMatch` and `providerExists` (`provider.Find` found `providerId`, gating card `View provider`). `panelAvailable` is true iff running with non-empty panel base URL. No tokens, no private map. |
| `POST /api/sidecar/dir` | `{dir}` | `Manager.SetDir` (absolute existing directory or `""`); reconciles bridge so old owned providers turn off; **never spawns** anything. `400 invalid_dir` on bad path. |
| `POST /api/sidecar/start` | `{id}` | Calls `Manager.Start`; returns `starting`/`running` snapshot immediately. `409 port_conflict`, `409 external_running`, or `400 start_failed` on failure. |
| `POST /api/sidecar/stop` | `{id}` | Calls `Manager.Stop` (bounded wait for owned tree exit); returns `stopped` snapshot. |
| `GET /api/sidecar/config` | `?id=` | Returns `{id, name, version, path, private, providerJson, editable}` for the on-demand full `provider.json` editor (`RawConfig` reads the text with BOM stripped; `private` kept for the private map); `404 unknown_plugin`. May contain plugin's own keys — only called after explicit user click on Edit. |
| `POST /api/sidecar/config` | `{id, provider_json}` or legacy `{id, private}` | Body limited to 1 MiB; `provider_json` calls `Manager.SaveConfigJSON` after validating JSON/id/entry/api_version (atomic write + `.bak-sidecar`), legacy `private` calls `Manager.SavePrivateConfig`; `403 readonly_dir` for Program Files / read-only roots, `400 bad_config` for missing/invalid body, `400 save_failed` for write/read/validation errors. Success returns `{ok:true, plugin: row}`. |
| `POST /api/sidecar/open-panel` | `{id}` | Rejects presence of any `url` field with `400 url_not_allowed`. Derives loopback URL server-side and returns `200 {url}`. Returns `409 panel_unavailable` when stopped, no panel configured, or `panel_url` is unsafe/non-loopback. |
| `POST /api/sidecar/models` | `{id, models, noModels, match}` | Only updates a bridge-owned provider's model exposure (`Models`, `NoModels`, `Match`, clearing `BestInFamily`/`FreeOnly`) via `Bridge.SetModelExposure` under bridge `mu` with `provider.SavePicks` and `provider.Changed()`, never touching `Chat`/`Key`/`Headers`/`Proxy`/`Routing`/`Fallback`/`Off` and never writing plugin `provider.json`. `404 unknown_plugin` for unknown sidecar, `409 provider_not_owned` for unowned (`ErrNotOwned`), `400` on bad body/save error. Returns `200 {ok:true, exposedModels, exposedCount}` and `Notify()`s bridge. |
| `POST /api/sidecar/refresh-models` | `{id}` | Manually re-reads the running plugin's `/v1/models` immediately (C's 刷新模型): calls `Bridge.Reconcile` synchronously, then returns `200 {ok:true, plugin: row}` with refreshed `models`/`modelsDetail`/`defaultModels`/`exposedModels`. `404 unknown_plugin`; `409 plugin_not_running`; `500 refresh_failed`. User exposure picks are preserved by Reconcile; it is the same refresh the 15s bridge poll performs. |
| `POST /api/sidecar/delete` | `{id}` | Calls `Manager.Delete` (stops any owned process, removes the whole writable plugin directory, clears `sidecar.json` settings and the in-memory row). `404 unknown_plugin`; `403 readonly_dir` for Program Files / read-only roots; `400 delete_failed` otherwise. `400 bad_request` on missing id. This backs the trash icon + inline confirmation on each card. |

`buildSidecarPanelURL` requires the plugin to be running and uses
`Manifest.PanelBaseURL` in priority order:

1. `provider_private_configs.panel_url` if non-empty — must be a valid
   `http` loopback URL (`127.0.0.1`, `localhost`, `::1`) with an explicit port
   (1..65535, implicit default 80 is not accepted),
   no userinfo and no unsafe characters. If present but invalid or
   non-loopback it returns `""` (no silent fallback to a different port).
   For `sidecar-launcher` plugins this points straight at `panel_url`
   (e.g. `http://127.0.0.1:28000/`) without a 302 hop that would drop query
   parameters.
2. Otherwise `panel == "sidecar"` with the **current** live `BaseURL` (dynamic
   port, re-read on every click so restarts never open a stale port).
3. Otherwise `panel_port` (`http://127.0.0.1:<port>/`).

Query parameters added with `url.Values`, aligned with opencode2api's
`CustomModelsPage.openPluginPanel` so plugin panels render their 网关接入 card
and gateway debug tools correctly:

- `gateway`: magpie gateway OpenAI base derived from `gateway.Addr()` (`/v1`
  appended if missing).
- `plugin`: magpie's **provider id** (`BridgeProviderID(id)`, e.g.
  `sp-qw2api`), not the bare sidecar id. Panels use it as the model prefix in
  their gateway debug requests and headings (`qw2api`/`skywork` add it to raw
  model names, `mmxproxy` displays it); C's provider id equals its plugin id,
  magpie's does not.
- `key`: `gateway.Token` (`"magpie"`), the gateway's documented loopback bearer
  token. Magpie's gateway accepts loopback calls without authentication, so no
  stored gateway key or secret is put into the panel URL or browser history.
  Panels mask it by default (`ma••••••ie`-style) and can copy/send it; the
  gateway accepts it locally.
- `models`: when the user exposes at least one model, the comma-separated
  `<providerId>/<model>` names from `Bridge.ExposedModelsFor(id)` — i.e. only
  the models magpie actually exposes, not the plugin's full `/v1/models`
  list (the full list is only for the exposure dialog). If none are exposed,
  the parameter is omitted.

The final string is re-checked for quotes/angle brackets/whitespace and
control injection.

Frontend globe click (`sidecar.js`): calls `api("sidecar/open-panel", {id})`
then `api("open", {url})`. In desktop windows `/api/open` calls `host.OpenURL`
(Wails `Browser.OpenURL`, system default browser); in `magpie web` mode
`api("open")` calls `window.open(url, "_blank", "noopener")`
(`app.js` line 196). Because `url` is `http://127.0.0.1:...`, opening a panel
in `magpie web` from **another computer** opens loopback on the viewer's
machine — cross-machine panel proxying is intentionally not part of MVP.

## GUI budgets, lifecycle and translations

- `index.html` and `app.js` contain **no** Sidecar markup or `modDraw` mount on
  Providers (`app.js` net one line removed vs MVP, `codeBytes` strictly lower
  than baseline; `core_budget_test.go` constants untouched). The only mount
  is inside lazy-loaded `plugininstalled.js` (itself dynamically imported by
  `plugins.js` and excluded from `<script src>` core scripts), which lazy
  `import("./sidecar.js")`s. `moduleMap` in `api.go` walks `staticFS()`
  automatically, so `sidecar.js` is hashed and served without a list edit.
- Group container is a module-level singleton node passed inside `out` to
  `replaceKeeping` on every Installed branch (`!mine`, `!es.length`, error
  and normal), so npm kind/source filtering or redraws never detach it or
  lose directory input drafts. Row DOM is redrawn only when serialized list
  JSON changes (the status filter redraws immediately). The full
  `provider.json` editor (`.sc-editor`) and model exposure
  picker (`.sc-exp-panel`) open as centered modal dialogs appended to
  `document.body` (`div.sc-modal` carrying a `.sc-dialog` with `role="dialog"`
  and `aria-modal="true"`), so the `.sc-list` redraws and 4 s background poll
  never touch an open dialog or its draft. Dialogs follow the opencode2api
  modal geometry (about 722 px wide, 86vh max height, fixed header/footer,
  scrolling body; `.sc-exp-items` scrolls up to `min(52vh, 460px)`), close on
  the X / Cancel / Save buttons or Escape, ignore backdrop clicks, and close
  automatically when the Plugins view hides or the plugin leaves the list.
  Their styles live in `app.css` (`.sc-modal*`; CSS is not part of the core
  script budget). Group fold state is persisted in `localStorage` under
  `magpie.sidecarGroupCollapsed` (`groupCollapsedFromStored`: `"1"` = folded,
  default expanded). Group poll uses one module-level interval (4 s)
  returning immediately when `document.hidden` or `#sidecarInstalledHost` is
  disconnected.

## Model exposure layers and Installed card interactions

Three distinct model-filter layers must not be conflated:

1. **Upstream plugin whitelist** (`provider.json` top-level `expose_all` /
   `exposed_models`): applied by `sidecarbridge.FilterModels` with C's
   `filterAllowed` semantics (`ExposeAll` or empty `ExposedModels` passes all).
   It seeds a new bridge provider's initial `Provider.Models` picks and the
   exposure dialog's `defaultModels`, but it **does not drive chat/service
   classification and does not truncate the exposure dialog**: bridge
   `Status.Models` (`row.models` on `/api/sidecars`) keeps the plugin's full
   normalized `/v1/models` list, `row.defaultModels` carries the
   `FilterModels` defaults, and the dialog lists every plugin model so the
   user can tick models outside the whitelist. A stale whitelist that matches
   none of the currently served models does not turn a chat plugin into
   `service`. magpie **never writes** these top-level fields (and B under
   Program Files is read-only).
2. **Bridge `chat` vs `service` classification**: uses the plugin's full
   normalized `/v1/models` list (empty or sole `"echo"` → `service`), not the
   upstream `FilterModels` result. It **never** uses user `Provider.Models`
   picks, so selecting zero models in magpie does not reclassify a chat plugin
   to service or stop its process / panel.
3. **User exposure picks in magpie** (`Provider.Models`, `NoModels`,
   `Match` via official `provider.SavePicks` normalization): stored in
   magpie's own config dir, preserved across sidecar token/port rotations by
   `Bridge.Reconcile`, and editable from the card's `Exposed models` dialog
   through `POST /api/sidecar/models`. `SetModelExposure` runs under bridge
   `mu` (serialized with `Reconcile`) and clears conflicting
   `FreeOnly`/`BestInFamily`; empty `models` with empty `match` sets
   `NoModels=true` (official semantics: empty `Models` without `NoModels`
   would fall back to vendor list). `Bridge.ExposedModelsFor` evaluates
   effective exposed models with official `p.ExposedOf` over the full plugin
   `Status.Models`; `Bridge.ModelExposureFlags` returns saved `NoModels` and
   `Match` so the panel restores exact state.

Default exposure policy (updated 2026-12-29, IL-20261229-01, -02 and -14): **initial
`Provider.Models` = upstream `FilterModels` list (same as C), but the exposure
dialog lists every plugin `/v1/models` model**. Cards are now rendered like
opencode2api's plugin-provider cards: name + id chip + state badge + version
chip, monospace path, stats line with total/exposed model counts, optional
plugin whitelist count, `Context: {n} tokens` from `/v1/models` metadata,
start time and auto-restart count, plus a red inline last-error; the switch
toggles Start/Stop (`isActiveState` includes `need_config`), followed by icon
buttons: globe (`api("sidecar/open-panel")` then `api("open")`), list-checks
for exposure (chat rows; disabled unless running), pencil for Edit, and
trash for Delete (disabled when `configEditable` is false, with inline
confirmation before `POST /api/sidecar/delete`). `View provider →` remains a
magpie-specific text action for chat rows with `providerId` AND
`providerExists`: calls `window.show("providers")` and uses a 3 s
`MutationObserver` watch to apply `.sc-flash` highlight onto the live
`.row.provider[data-id=...]` node across Providers' multi-pass initial
redraws. A status filter (`all`/`running`/`need_config`/`stopped`/`error`)
sits beside the directory Refresh/Save controls.

The exposure dialog matches C's order (`Exposed models · <name>`), exposes the
`Exposed models` label + `Expose all` checkbox, selected count, and the
"unchecked models do not appear in `/v1/models`" note, and shows per-model
context/output metadata; it preselects saved `exposedModels` and supports
`Select all` (all plugin models), `Select none`, `Restore plugin
defaults` (selects `defaultModels`, the `FilterModels` subset), `Refresh
models` (`POST /api/sidecar/refresh-models`, merging the fresh plugin list
while keeping still-available picks; the button remains available when the
cached list is empty so a failed/missing list can be retried), case-insensitive
search that keeps hidden selections, and glob/`re:` `Match` patterns
separated by commas or spaces. Pure service rows never show an `Exposed
models` button; chat rows with a provider id show it disabled unless running
(and enabled even with an empty cached list so they can refresh into a list).

The Edit dialog matches opencode2api's `Edit plugin · <id>`: display-name
input (syncs the top-level `name` in the JSON live), read-only plugin ID and
path fields, full `provider.json` textarea, `Reset to disk`, and `Save`
(`POST /api/sidecar/config {id, provider_json}`). When `configEditable` is
false (Program Files / `readOnlyRoots`), the notice is shown, name/JSON inputs
are read-only, and Reset/Save are disabled; client-side checks reject invalid
JSON or a changed `id` before posting. This replaces the earlier
private-config-only editor.

Remaining differences from opencode2api's plugin card are intentional: the
desktop app starts saved-enabled sidecars on launch after a short settle
delay, while another host still holding a plugin produces the visible
`external_running` conflict (never killing it), and Program Files / configured
read-only roots remain non-editable and non-deletable. Deleting in magpie
removes a writable plugin directory just like C, so do not use it on a copy
shared with another host while that host is running it.

- GUI-visible strings use `t()` with keys in core `i18n.js` under `zh`,
  `zh-TW`, `ja`, `de` and `ko`. New keys are unique across both `i18n.js` and
  every `assets/plugins/*/i18n.js` (a first draft key `"Open control panel"`
  collided with `plugins/library/i18n.js` and was replaced by core-owned
  `"Open sidecar panel"`).

## Plugin privacy and what belongs in the repo (`custom-dev`)

Sidecar work has two cleanly separated halves (clarified by the user on
2026-12-28, superseding an earlier over-broad push ban on `custom-dev`):

- **Framework / spec — tracked and shareable**: the host manager
  (`internal/sidecarhost/`), provider bridge (`internal/sidecarbridge/`),
  GUI routes (`internal/gui/sidecar.go`), frontend (`internal/gui/assets/sidecar.js`),
  their tests and fake child fixture (`internal/sidecarhost/testdata/fakesidecar/`),
  and this specification. These commits implement the third plugin kind and
  **may be committed and pushed** (pushing still requires the user's explicit
  authorization per workflow rules). Anyone else can implement their **own**
  external `--provider-serve` plugin against this spec without receiving ours.
- **Real local plugins — private payloads, never committed or pushed**:
  source trees, compiled binaries, `provider.json` private configs, account
  pools/cookies/browser profiles, and runtime data of our own local plugins
  (e.g. `hermes`, `mmxproxy`, the other plugin folders under
  `D:\Program Files\opencode2api\bin\providers\`). Testing one locally does
  not make it part of magpie's repository.

Protection layers in the root `.gitignore` (one isolated block at end of file):

- Local plugin container dirs and local sidecar state files:
  `/local-sidecars/`, `/sidecars/`, `/sidecar.local/`, `/sidecar.local.json`.
  Prefer pointing `pluginsDir` directly at an external absolute directory
  outside this repo; if a local copy or link sits inside the repo, put it
  under `/local-sidecars/` or `/sidecars/`.
- Exact private plugin IDs (20 names: `buddyhub`, `devin`, `grok`,
  `flonno2api`, `hermes`, `infinall`, `lobsterai`, `mmxproxy`,
  `popcraft2api`, `qw2api`, `siftq2api`, `xhx`, `loomy`, `higgsfield`,
  `viggle`, `lobsterhub`, `runbiosproxy`, `skywork`, `vibex`, `zcode`)
  anchored at both repo root (`/<id>/`) and official `/plugins/` (`/plugins/<id>/`)
  so accidentally dropping a private plugin into either place is ignored.
  None of these 20 names collides with the 16 tracked official `/plugins/`
  subdirectories (`all`, `budget`, `gateway`, etc.), and root-anchored rules
  never affect framework packages or `testdata/fakesidecar`.

Operating rules to keep private payloads out of remote history:

1. `custom-dev` itself is **not** under a push ban — only plugin payloads are.
   Standard workflow rules still apply: never push without explicit user
   authorization, and keep `main` for official upstream sync only.
2. Never stage with `git add -A` or force-add (`git add -f`) plugin folders.
   Stage only explicitly named framework/doc files; review `git status --short`.
3. `.gitignore` only prevents untracked files from being staged. It does not
   untrack files already committed and does not block `git add -f`. Before a
   push, verify `git ls-files local-sidecars sidecars` is empty and check
   `git ls-files` has no entries under private plugin payload paths.

## Sidecar plugin sync (`internal/davsync/sidecars.go`)

When magpie's sync is on (GitHub, WebDAV, S3, Azure or Google Drive), the
Sidecar plugin folders under `sidecar.json`'s `pluginsDir` are put in the
same repository/remote as the backup, one sealed archive per plugin:

- `magpie/sidecars/<plugin>.magpie-sidecar`

`shareSidecars` runs in the sync's success path right after `sharePages`
(`davsync.go` `syncRun`), at most once per `sidecarEvery` (15 minutes) on
automatic syncs, and on every requested sync (`magpie github now`,
`SyncSidecarsNow`, or `magpie sidecar-sync now`). It honours
`Config.FollowServer` by putting nothing, like the other shared parts.

What goes in an archive (selection in `collectSidecarFiles` /
`sidecarSkipName`):

- Every regular file under the plugin folder except:
  - cache/browser/runtime-scratch folders: `browser-profiles`,
    `browser-profile`, `claim-profile`, `chrome-autoreg`,
    `turnstile-profiles`, `logs`, `temp`, `tmp`, `fail-dumps`,
    `egress-children`, `videos`;
  - backups and logs: names containing `.bak`, ending/containing `.old`,
    `*.log`, `events.jsonl*`, `requests-*.jsonl`, `requests.json(l)`,
    `usage.json`, `usage-log.json`, `usage-log*`, `*.tmp*`, `*.lock`,
    `*.part`;
  - symlinks and non-regular files.
- So `provider.json`, accounts/credentials JSON, `vault/` files, state and
  ledgers, and the program itself (entry executable, `sidecar-launcher`'s
  `app/`, a kernel's scripts and `node_modules`) go; gigabytes of browser
  profiles, chrome-autoreg/turnstile profiles, logs and usage logs stay
  local. One plugin archive must stay under GitHub's 64 MiB Contents API
  write limit (real plugin archives are megabytes).
- The tar holds a deterministic manifest `.magpie-sidecar.json`
  (`format`, `plugin`, `name`, `version`, `computer`, file list with
  `size`/`sha256`/`executable`) and the files sorted by path, with zero
  mtimes and no timestamp in the manifest, so identical files give the same
  `Sum`. The tar is gzip-compressed and sealed with the sync passphrase
  via `writeSealed`/`readSealed` (the same helpers usage/locals/pages use).
- Each plugin's sent stamp/sum (a path, size and mtime stamp to skip unchanged
  folders cheaply, archive `Sum` to skip an unchanged re-read) lives in
  the sidecar sync's own file `sidecar-sync.json` beside `sync-state.json`
  (`sidecarsState`, `sentSidecar`), not in `sync-state.json`: an older
  magpie that knows nothing of sidecars writes that file and would drop
  them. The file is written under the same sync lock, so the running
  magpie's automatic syncs see the same state. Files changing while an
  archive is built abort that plugin's upload with `errSidecarChanged` and
  are retried next round.
- One archive per plugin id, overwritten by whichever computer last put it
  (no merge; two computers should not run the same sidecar plugin at once).

CLI (`internal/cli/sidecar_sync_cli.go`, `magpie sidecar-sync`):

- `status` — prints the sync URL, `pluginsDir`, plugin count, last sidecar
  sync time, last error and per-plugin files/size/time (`SidecarSyncStatus`).
- `now` — `SyncSidecarsNow(ctx)`: takes the same sync file lock as
  `syncRun` and syncs only the sidecars (no backup upload).
- `list` — lists the repository's `<id>.magpie-sidecar` files
  (`ListSidecars`).
- `restore <plugin>` — `RestoreSidecar(ctx, id)` reads the sealed archive,
  verifies the manifest, every listed file and its checksum, then writes
  each file atomically into `<pluginsDir>/<id>/`. Files already there are
  first copied to `<config dir>/sidecar-restore/<id>-<time>/` (outside the
  plugins folder, so a restored backup never looks like a plugin). The
  plugin id must be safe (`[A-Za-z0-9._-]+`, no path); the manifest's
  plugin id must match. Browser profiles/caches aren't restored, so some
  plugins may ask to sign in again. Restore is explicit only, never part of
  a sync.
- Help is matched in any position before doing anything
  (`TestHelpOnEveryCommandDoesNothing` covers it).

Tests (`internal/davsync/sidecars_test.go`):

- `TestSidecarArchiveSkipsCachesAndIsStable` — selection excludes caches/
  logs/old backups, archive is deterministic, manifest/files round-trip,
  only the sidecars folder lists `.magpie-sidecar`.
- `TestShareSidecarsWithUploadsOnlyChanges` — sealed upload, no rewrite
  when unchanged (forced or auto), rewrite after an account file changes.
- `TestRestoreSidecarFilesBacksUpAndValidates` — restores over an existing
  folder, keeps replaced files in the backup dir, leaves unlisted cache
  files alone, refuses escaping paths and bad ids.
- `TestSyncSidecarsNowThroughWebDAV` — `Configure` + `SyncSidecarsNow`
  through a fake WebDAV server, `SidecarSyncStatus`, `ListSidecars`,
  `RestoreSidecar` round trip.

Not in this phase: a GUI button/status for sidecar sync (CLI only); browser
profiles/login caches; automatic restore on another computer; per-computer
copies of one plugin (single archive per plugin id).

## Verification

Chromium browser test with mocked API routes (`NODE_PATH` pointing at an installed `playwright` package, without adding repo `node_modules`): `node --test internal/gui/tests/sidecar-section.test.cjs` (Chromium only in environments without WebKit).

Run Go commands in a temporary HOME (with `USERPROFILE` on Windows) and pinned
`GOPATH`/`GOMODCACHE`/`GOCACHE` so tests never touch real agent or magpie
config directories, and pass `-mod=readonly` so `go test`/`go vet` never
rewrite `go.mod`.

- Process and store tests with race detection:
  `go test -mod=readonly -race -tags nogui ./internal/sidecarhost/ -count=1`
  (tests compile `testdata/fakesidecar` once into the `testenv.RunIn` temp
  home and clean it with the temp home; covers token echo rejection, noisy
  stderr, `need_config` same-PID continuation, crash respawn and no respawn
  after `Stop`, grandchild tree kill and absence from process list, fixed
  port conflict keeping external listener alive, and `Program Files` write
  refusal).
- Bridge and real gateway round-trip tests with race detection:
  `go test -mod=readonly -race -tags nogui ./internal/sidecarbridge/ -count=1`
- GUI routes, security middleware, route parity, script budget:
  `go test -mod=readonly -tags nogui ./internal/gui -run 'Sidecar|TestEveryRouteIsNamedForTheCLI|TestCoreScriptBudget' -count=1`
  and `go test -mod=readonly ./internal/cli -run 'TestEveryRouteHasACommandOrIsNamed' -count=1`
- Browser-free GUI source guards and sidecar pure unit test:
  `node --test internal/gui/tests/nav-timeout.test.cjs internal/gui/tests/page-going.test.cjs internal/gui/tests/i18n-keys.test.cjs internal/gui/tests/i18n-en-no-cjk.test.cjs internal/gui/tests/sidecar-unit.test.cjs`
- Translation checks: `go test -mod=readonly ./internal/gui ./internal/uilang`
- Cross-platform vet: `go vet -mod=readonly ./...`,
  `GOOS=linux go vet -mod=readonly -tags nogui ./...` and
  `GOOS=windows go vet -mod=readonly ./...`.

## Deliberately not in MVP (future phases)

- Taking over or stopping a running opencode2api-managed plugin automatically
  (one-click handoff from C). Currently the user must stop the plugin in the
  other host first, then click Start in magpie.
- In-app Wails Webview windows (G2) or embedding panels into `magpie.page`
  iframes (panels are opened in top-level browser tabs to avoid sandboxed
  iframe `localStorage`/`Origin: null`/`X-Frame-Options` constraints).
- Reverse proxying sidecar HTTP panels for remote `magpie web` clients, or
  exposing non-chat APIs (`/v1/videos`, StoryStudio task endpoints).
- Bridging pool balances or check-in into native magpie `auth.usage` /
  `auth.checkin` cards via a community JS plugin.
- Auto-starting saved `enabledByUser` sidecars on magpie startup, or running
  the sidecar host in headless `magpie serve` outside GUI route registration.
