# 阶段计划：Sidecar 桥接模型源行归属、连接参数保护与反向跳回插件

## 0. 元信息

- **目标（Goal）**：让 Sidecar 桥接出的对话模型源在「供应商」页与桥接插件双向关联、观感清晰且连接参数不被手改：默认源名干净显示插件名（不再带生硬的 ` (Sidecar)` 后缀）、编辑器明确提示模型连接由插件托管并锁定 URL/Key 防止手改随机 token、提供从模型源编辑器一键跳回所属 Sidecar 插件卡片并滚动高亮定位的入口；后端对保存做兜底保护，且绝不改动 `Provider` 结构体字段或 `movers` 订阅迁移体系。
- **运行分支**：`custom-dev`
- **基线 commit**：`ed9fa00f97d3ac6742f74f8051310cb8425f59b5`（阶段 1 已收口且其后仅计划文档 commit，代码语义与 `02fb13607` 一致）
- **计划验收 HEAD**：第 2 轮独立复验核对 HEAD ``e7425233eb9aaac21dd19e308d48b351bd4a9fca``（其后仅纯格式 commit `4f262b765` 与纯 Markdown 收口 commit；`gofmt` 展开无逻辑差异）
- **关联 Issue-Log**：[`IL-20261228-08`](../../issue-log/2026-12-28.md#il-20261228-08)（跨阶段主条目；阶段 1 已 `已通过` 闭环，本阶段为该条目最后一个阶段，全部验收通过后方可关闭并移出 `OPEN.md`）。关联已关闭 `IL-20261228-03`；`IL-20261228-04` 保持独立 `待处理`。
- **运行模式**：交互式（本计划经用户确认后再进入实施；实施后独立 `phase-acceptor` 验收）
- **审查档位**：标准（业务代码改动：先红后绿测试 + 临时 HOME 沙箱自证 + 独立 `phase-acceptor` 验收）
- **计划状态**：已通过（第 1 轮「不通过」C1 修复后，第 2 轮独立复验判「有条件通过」：AC-B1～AC-B6 全过、C1/N1–N4 全闭环，唯一非阻塞条件 F1 已由 `4f262b765` 当场清零并验证，`IL-20261228-08` 正式关闭）
- **创建日期**：2026-12-28 16:38 (Asia/Shanghai)

## 1. 阶段开头：上阶段遗留（硬性小节）

阶段 1 第 1 轮独立复验结论为「有条件通过」，其中 N1–N4 非阻塞条件项已由主会话在阶段 1 收口前全部修复并验证通过（提交 `02fb13607`：`provider_not_owned` 专属 5 语言文案与单测/409 浏览器断言、`gotoSidecarProvider` 接入 `scrollOnPurpose` 与视口内滚动测试、`bridge.go` 注释归位、测试文件格式与筛选点击硬断言；其余文档类 N2 与本计划一同在收口文档 commit 中修正），**阶段 1 AC 无未通过项**。

| 来源阶段 | 原验收编号 | 未通过项原文与原因 | 关联 IL | 处理 Task | 当前状态 |
|----------|------------|--------------------|---------|-----------|----------|
| 无（阶段 1 条件项 N1–N4 已清完） | 无 | 无（`IL-20261228-04` 基线/环境测试红项独立跟踪，不属于本阶段缺陷） | `IL-20261228-04` | 无 | — |

## 2. 边界与红线（Global Constraints）

### 做什么
- 对话类 Sidecar 桥接生成的 `sp-` 自定义供应商默认名称直接使用插件显示名（`snap.Name`），去掉新创建源行的 ` (Sidecar)` 后缀；对已经存在的、名字仍等于旧自动默认 `X (Sidecar)` 的行，在下次 reconcile 时同步为当前插件名（若用户手动改过名字则**绝不覆盖**用户改名）。
- 供应商页模型源行/编辑器可识别「Sidecar 托管模型源」：通过后端 `/api/providers` 响应为 bridge 拥有的 provider 附加一个只读布尔标记字段（不改 `provider.Provider` 存储结构体），编辑器显示「由 Sidecar 插件自动管理连接」说明与「管理所属插件」跳转按钮；普通非 Sidecar 自定义源完全不受影响。
- 编辑器只读锁定 + 后端保存兜底双保险：对 bridge-owned provider，编辑器里的 Base URL / API 地址与 Key 输入框设为只读（`readOnly`）并带说明提示；后端在 `POST /api/provider/save` 保存路径对 bridge-owned provider 强制保留原有 `Chat`/`Responses`/`Anthropic`/`Key`/`Headers` 等连接凭据（防止绕过前端手改随机 token/动态端口导致 401），同时正常保留用户通过编辑器合法修改的 `Models`/勾选、`Proxy`、`Routing`、`Fallback`、`Off` 开关等字段（保存后仍需触发一次 bridge 同步或保证 bridge 下次 `Reconcile` 不会回滚用户非连接字段——bridge 原本就只改 `Chat/Key/Website`，天然保留）。
- 「管理所属插件」反向跳转：点击后切到「插件 → 已安装」视图（必要时切到 `installed` tab）、定位 `#sidecarInstalledHost .sc-row[data-id="<sidecarId>"]`，用官方 `scrollOnPurpose`（可信事件下）滚入视口并加 `.sc-flash` 高亮；找不到对应卡片时安全回退（不报错、不创建插件进程）。

### 明确不做（Out of Scope）
- 不改 `internal/provider/provider.go` 的 `Provider` 结构体字段、不改 `movers`/`retiredBuiltins`/`migrate*.go`/订阅迁移体系；不把这个模型源做成 C 的内置供应商。
- 不改 bridge 所有权状态文件 `sidecar-bridge.json` 格式，不实现跨机远程 Sidecar 管理或自动停 C 侧进程的一键交接。
- 不启动真实 B 插件、不停改本机运行中的 localhost 服务（含隔离测试实例 `13430`/`13425` 之外的任何实例；隔离测试实例更新镜像留给阶段 2 验收后或明确需要时由主会话告知用户后进行）。
- 不在 `app.js` 中堆砌超过预算的大块逻辑；不为 Sidecar 源往「添加供应商」目录里塞重复入口。

### 项目硬红线（默认继承，按本阶段补充）
- 遵守 `AGENTS.md`、`docs/code-standards.md`、`docs/translating.md`（新可见文案走 `t()` 并补齐 `zh`/`zh-TW`/`ja`/`de`/`ko`）、`LESSONS.md`、`docs/subsystems/sidecar-plugins.md` 与 `docs/subsystems/provider-plugins.md`（先读后者确认不碰订阅所有权边界）。
- `coreScriptBudget`/`appScriptBudget` 常量（`internal/gui/core_budget_test.go`）**零改动**；`app.js` 的 `codeBytes` 必须不超过预算（实测当前 `app.js` 约 985,367 B，预算 987,204 B，余量约 1.8 KB——所有 `app.js` 新增逻辑务必精简并实测 `TestCoreScriptBudget`；若超预算则把逻辑放进懒加载模块或复用既有 DOM 结构，严禁上调预算常量）。
- 不新增任何初始化副作用：判断 provider 是否 bridge-owned 时，若 Sidecar 控制器从未被使用过，**绝不能**调用 `globalSidecarController()` 触发懒加载建进程，只能用只读窥视（无实例返回空集合）。
- 每个业务 Task 先写「旧实现必 FAIL」的新测试再实现到 PASS；Go 测试 `-mod=readonly` + 临时 HOME（含 `USERPROFILE`）+ 固定原 `GOPATH/GOMODCACHE/GOCACHE` + `GOPROXY=off`；同机不并行跑多套测试；只显式 `git add` 指定文件；未经用户授权不 push、不改 `main`、不 push 任何真实插件文件。

## 3. 现状基线与契约

- **基线测试现状**（基线 `02fb13607` 及紧邻代码 HEAD 实测）：
  - `sidecar-unit` + 4 个 i18n/nav 守卫：22/22 PASS（45.5s）。
  - `sidecar-section.test.cjs`（`--test-name-pattern=chromium`，Edge Chromium）：7/7 PASS（40.5s）。
  - `sidecarbridge` `-race`（ok 14.472s）、GUI `-run 'Sidecar|TestCoreScriptBudget'` `-race`（ok 2.183s）全过。
  - `TestCoreScriptBudget` PASS；`internal/gui` 全包在本机存在 `IL-20261228-04` 记录的基线/Windows 环境红项与全包超时（已在阶段 1 独立复验中由 `phase-acceptor` 证实与本代码无关），本阶段继续以受影响包定向测试与守卫为准并如实记录全包未重跑原因。
- **相关子系统参考文档**：`docs/subsystems/sidecar-plugins.md`（更新 Provider bridge 段落命名规则、GUI API 中 `/api/providers` 的 `sidecar`/`sidecarId` 标记说明、编辑器只读与后端保存兜底契约、反向跳转行为）。
- **文件与改动面**（最小范围）：
  - 后端：`internal/sidecarbridge/bridge.go`（默认名规则小改）、`internal/sidecarbridge/bridge_test.go` 或新增测试文件（名字/保留规则测试）、`internal/gui/sidecar.go`（导出无初始化副作用的只读查询 helper，如 `sidecarOwnedProviderMeta()` 从已有 `sidecarGlobalState.ctrl` 非锁阻塞读取 owned providerId → sidecarId 映射）、`internal/gui/providers.go`（`/api/providers` 行 DTO 附加字段 + `case "save":` 在 `provider.SavePicks(in)`（约 4158 行）前对 bridge-owned 源强制回填原连接字段 `Chat`/`Responses`/`Anthropic`/`Gemini`/`Key`/`Headers` 等）、对应 Go 测试文件（`internal/gui/sidecar_test.go` 或 `providers` 相关测试文件，沿用现有测试 helper）。
  - 前端：`internal/gui/assets/app.js`（`renderEditor` 自定义 URL/Key 输入区仅对带 `p.sidecar` 标记的行设置 `readOnly` 与最小提示/按钮挂载；以及编辑器头部或说明行的「管理所属插件」按钮事件调用懒加载 `import("./sidecar.js")` 的导出函数执行反向跳转——把具体跳转/高亮逻辑全部放在 `sidecar.js` 内，控制 `app.js` 新增 `codeBytes` 在 ≤500 B 内）、`internal/gui/assets/sidecar.js`（导出 `jumpToSidecarPlugin(ev, sidecarId)` 与复用高亮辅助；补编辑器提示语对应 i18n 键）。
  - 文案：`internal/gui/assets/i18n.js`（新增少量键，先查重避免与插件 i18n 冲突）。
  - 测试/文档：`internal/gui/tests/sidecar-section.test.cjs` 或新增专门的懒加载编辑器锁定测试文件（放独立 `sidecar-editor-lock.test.cjs` 更清晰且不拖慢原用例）、`docs/subsystems/sidecar-plugins.md`。
- **接口 / 数据契约**：
  - `/api/providers` 响应中属于 bridge-owned 的 provider 行 JSON 新增字段（普通行不输出或为零值，前端判真值即可）：`"sidecar": true` 与 `"sidecarId": "<插件 id>"`（DTO 是 `map[string]any` 还是 struct 由执行方只读核对 `providers.go` 2721 行附近 `/api/providers` 输出构造方式后选择最小 diff 方式）。
  - 编辑器保存兜底：在 `providers.go` `case "save":` 内当 `old != nil` 且 `old.ID` 属于 bridge-owned 映射时，`in.Chat = old.Chat; in.Responses = old.Responses; in.Anthropic = old.Anthropic; in.Gemini = old.Gemini; in.Key = old.Key; in.Headers = old.Headers`（具体连接凭据清单以现有保存代码会写的凭据字段核对后定，确保 URL/密钥类不可被改；模型、Proxy、Routing、Fallback 等非连接字段照常保存）。非 bridge-owned 源（含同名用户自建源、普通自定义源）行为一字不差。
  - 桥接默认命名：`Provider.Name` 新建时为 `snap.Name`（`snap.Name` 为空时回退 `snap.ID`）；已存在行仅当其 `p.Name` 等于旧格式默认 `baseName + " (Sidecar)"` 时更新为新 `snap.Name`（含旧默认名匹配），用户自定义过的名称不动。已有测试若断言旧 `(Sidecar)` 后缀需同步更新并先跑出红。
  - 卡片 `查看供应商 →` 显隐规则（实机发现补强）：阶段 1 停止行也带 `providerId`（桥接在停止分支保留了 `ProviderID`），导致未桥接出模型源的停止行也显示该按钮、点了空跳。阶段 2 将其改为「仅当目标桥接模型源行确实存在（后端在 `sidecarRow` 标明 `providerExists` 布尔或前端确认行存在）时才显示/可点」，未桥接时隐藏并引导先点「启动」。
  - 反向跳转导出函数：`sidecar.js` 导出 `jumpToSidecarPlugin(ev, sidecarId)`：在 `ev` 存在时调用 `window.scrollOnPurpose?.(ev, 3000)`；设置 `localStorage.setItem("magpie.pluginTab", "installed")`（若用户未手动改过插件页 tab 状态或直接用点击已安装 tab 方式）后 `await window.show("plugins")`，用 `MutationObserver` + 有界超时（3 s）在 `#sidecarInstalledHost` 内找 `.sc-row[data-id="<sidecarId>"]`，找到则滚入视口并加 `.sc-flash` 高亮（分组若被折叠则先展开分组并持久化展开），返回布尔值。`app.js` 编辑器按钮处理函数只写几行调 `import("./sidecar.js").then(m => m.jumpToSidecarPlugin(ev, id))`。

## 4. 功能 Task（有序、可测、可独立提交）

### Task 1：后端桥接默认名干净化与 provider-owned 标记、保存兜底

- **关联 Issue-Log**：`IL-20261228-08`
- **目标文件**：`internal/sidecarbridge/bridge.go`、`internal/sidecarbridge/`（新测试文件）、`internal/gui/sidecar.go`、`internal/gui/providers.go`、`internal/gui/sidecar_test.go`（或独立 `_test.go`）
- **行为契约**：
  - 新桥接源 `Name` 为纯 `snap.Name` 不带 ` (Sidecar)`；旧默认名 `X (Sidecar)` 在 reconcile 时变为 `snap.Name`，用户手动改过的名字保持不变。
  - `/api/providers` 中 bridge-owned 的 `sp-` 行带 `sidecar: true` 与 `sidecarId`；未使用过 Sidecar 控制器的会话里 `/api/providers` 请求不会触发 Sidecar 单例创建（`sidecarGlobalState.ctrl` 保持 nil）。
  - 对 bridge-owned 源调用普通编辑器保存（`POST /api/provider/save` 对应 action）提交伪造的 `Chat`/`Key`，保存后 `Chat` 与 `Key` 仍为原插件连接值；同时合法修改的 `Models`/`Proxy` 等照常保存成功。普通自定义源改 URL/Key 仍正常保存不受任何影响。
- **步骤**：
  1. 在 `sidecarbridge` 与 `internal/gui` 写新测试（临时 HOME + `isolateProviders` 或 GUI 测试隔离 config 方式；GUI 路由测试用注入的假 controller 或只读映射覆盖，避免真实建进程）：覆盖新默认名、旧默认名更新、用户改名保留、DTO 标记存在与无实例时不初始化单例、保存伪造 Chat/Key 被后端忽略且 Proxy/Models 修改生效、普通源改 Key/URL 仍生效。
  2. 运行沙箱 `go test -mod=readonly -tags nogui -race ./internal/sidecarbridge/ -run 'Name|Exposure' -count=1` 与 `go test -mod=readonly -tags nogui -race ./internal/gui -run 'Sidecar' -count=1` 确认新测试在旧实现上 **FAIL** 并记录失败输出。
  3. 实现后端改动并复跑上述测试转绿；同时跑 `TestEveryRouteIsNamedForTheCLI`、`TestCoreScriptBudget` 确保无新路由遗漏或预算违规（本 Task 不新增路由）。
- **提交计划**：`sidecar: tag bridge providers and guard managed connection fields`

### Task 2：供应商编辑器只读提示与「管理所属插件」反向跳转、i18n 与文档收尾

- **关联 Issue-Log**：`IL-20261228-08`
- **目标文件**：`internal/gui/assets/app.js`、`internal/gui/assets/sidecar.js`、`internal/gui/assets/i18n.js`、新增 `internal/gui/tests/sidecar-editor-lock.test.cjs`（或扩展 sidecar 测试）、`docs/subsystems/sidecar-plugins.md`
- **行为契约**：
  - 打开普通自定义源编辑器：URL/Key 可正常编辑，不出现 Sidecar 提示或按钮。
  - 打开 `p.sidecar === true` 的桥接源编辑器：`.base-url`（及对应 `draft.chat` 编辑输入框，以执行方核对 `renderEditor` 实际哪个分支渲染 URL 为准——本类 `BaseAPI:"chat"` 源走 `draft.chat` 分支，若 `renderEditor` 走的是 9863 行 `endpoint` 或 9669 行 `url`，必须把该源实际可见的 URL 输入框和 Key 输入框都设为 `readOnly`）不可手改并显示只读托管说明；出现「管理所属插件」按钮。编辑器里改模型勾选或代理后保存仍然可用（配合 Task 1 后端兜底）。
  - 点击「管理所属插件」：跳回「插件 → 已安装」并定位对应 `data-id` 卡片滚入视口且带 `.sc-flash` 高亮；若分组处于折叠状态会自动展开再定位。按钮点击不修改/清空用户在编辑器里尚未保存的其他草稿之外的状态，若 `show` 因 `leaveDraft()` 拒绝离开（用户有未保存修改时官方确认流程）则尊重官方 `show` 返回值不强行跳转。
  - 所有新可见文案 5 语言齐全，`TestCoreScriptBudget` 通过且预算常量不动。
- **步骤**：
  1. 写浏览器测试（真实渲染 `renderEditor`：mock `/api/providers` 含一个带 `sidecar:true, sidecarId:"hermes"` 的行、一个普通自定义源行和 `/api/sidecars` 对应分组）：断言桥接源编辑器 URL/Key `readOnly === true`、普通源自如故；点击「管理所属插件」跳转回 plugins Installed 并出现高亮目标卡片（覆盖分组初始折叠场景）。先运行新测试确认在旧实现上 **FAIL** 并记录输出。
  2. 实现精简编辑器锁定与按钮（逻辑主体在 `sidecar.js` 的 `jumpToSidecarPlugin`，`app.js` 内只写最小挂载/只读代码），补齐 5 语言 i18n 键。
  3. 运行新测试 + `sidecar-section.test.cjs` + 单测/i18n 守卫 + `TestCoreScriptBudget`（沙箱）确认全绿；同步 `docs/subsystems/sidecar-plugins.md`。
- **提交计划**：`gui: lock sidecar managed endpoints and link back to plugin card`

## 5. 验证矩阵（计划执行/验收时运行的命令）

> 环境纪律同阶段 1：Go 用 `-mod=readonly` + 临时 HOME/USERPROFILE 沙箱 + 固定原 GOPATH/GOMODCACHE/GOCACHE + `GOPROXY=off`；`-race` 保持默认 cgo 开启（不要设 `CGO_ENABLED=0`）；PowerShell 5.1 用 `cmd /c` 跑测试避免 stderr 提前中断。浏览器测试设 `NODE_PATH='D:\Programs\LobsterAI\resources\SKILLs\pptx\node_modules'`、`PLAYWRIGHT_CHANNEL='msedge'`，不改 `LOCALAPPDATA`，`--test-name-pattern='chromium'`。所有命令串行执行。

| # | 命令 | 目的 / 期望 | 实测结果（执行方填） |
|---|------|-------------|----------------------|
| V1 | `gofmt -l`（本阶段改动 Go 文件） | 无输出 | ✅ 无输出（6 个改动 Go 文件） |
| V2 | `go test -mod=readonly -tags nogui -race ./internal/sidecarbridge/ ./internal/sidecarhost/ -count=1 -timeout=180s` | 桥接/宿主全包 `-race` 全过（含新命名规则与旧勾选保留） | ✅ PASS（exit 0，`sidecarbridge ok 19.875s`、`sidecarhost ok 24.875s`，`-race`） |
| V3 | `go test -mod=readonly -tags nogui -race ./internal/gui -run 'Sidecar|TestCoreScriptBudget|TestEveryRouteIsNamedForTheCLI' -count=1 -timeout=180s` | 保存兜底/DTO 标记/无初始化副作用与预算守卫全过 | ✅ PASS（含扩展 `TestProvidersWrite`/`TestProviderSave` 的广覆盖跑在 `5693a136e` 上 `-race` ok `162.303s`；最终代码 HEAD `4c25bf6fc` 上重跑 `Sidecar|TestCoreScriptBudget|TestEveryRouteIsNamedForTheCLI` 亦 `-race` ok `3.264s`；代码差异仅为测试 vet 修正） |
| V4 | `go test -mod=readonly ./internal/cli -run 'TestEveryRouteHasACommandOrIsNamed' -count=1 -timeout=60s` | CLI parity 守卫全过 | ✅ PASS（exit 0，`ok 1.206s`） |
| V5 | `go test -mod=readonly -tags nogui ./internal/gui -run 'Lang|I18n|Locale|Translation' -count=1 -timeout=90s` 与 `go test -mod=readonly ./internal/uilang -count=1` | Go 翻译守卫全过 | ✅ PASS（Go 翻译定向 ok `3.120s`、`internal/uilang` ok `0.183s`） |
| V6 | `node --test internal/gui/tests/sidecar-unit.test.cjs internal/gui/tests/i18n-keys.test.cjs internal/gui/tests/i18n-en-no-cjk.test.cjs internal/gui/tests/nav-timeout.test.cjs internal/gui/tests/page-going.test.cjs` | 纯逻辑与 i18n/nav 守卫全过 | ✅ PASS（exit 0，**22/22 pass**，墙钟 48.24s） |
| V7 | `node --test --test-name-pattern='chromium' internal/gui/tests/sidecar-section.test.cjs`（`NODE_PATH` + `PLAYWRIGHT_CHANNEL=msedge`） | 阶段 1 全部 7 个分组/面板浏览器用例不回归 | ✅ PASS（exit 0，**7/7 pass**，墙钟 40.49s，系统 Edge Chromium） |
| V8 | 新增编辑器锁定测试 `node --test --test-name-pattern='chromium' internal/gui/tests/sidecar-editor-lock.test.cjs`（若合并进 sidecar-section 则注明文件路径） | 桥接源编辑器只读、普通源自如、反向跳转与折叠展开高亮全过 | ✅ PASS（`sidecar-editor-lock.test.cjs` **3/3 pass** 11.67s；相邻 `plugin-installed-filter` + `plugin-off-fold` **24/24 pass** 70.57s，全部 exit 0） |
| V9 | `GOOS=linux CGO_ENABLED=0 go vet -mod=readonly -tags nogui ./internal/gui ./internal/sidecarbridge/` | Linux 交叉 vet 通过 | ✅ PASS（首跑 vet 抓到测试里拷贝 `sync.Once` 含 `noCopy` 的 red，提交 `4c25bf6fc` 修复后 Windows `go vet` 与 `GOOS=linux` vet 均 exit 0；中途一条复合 cmd 因遗留 `CGO_ENABLED=0` 令末段 `-race` 报缺 cgo，单独去该环境变量后 `-race` 亦 PASS `4.153s`） |

（全仓 `go test ./...` 与 `internal/gui` 全包不重复跑：基线/环境红项已在阶段 1 由独立复验裁定与 Sidecar 无关并归入 `IL-20261228-04`；相关包 `-race` 与所有守卫全跑。）

## 6. 验收标准总表（Acceptance Criteria）

| 编号 | 验收标准（可观察、可复验） | 关联 Task / IL | 验证方式（命令或检查点） | 自证结果 | 独立验收结果 |
|------|----------------------------|----------------|--------------------------|----------|--------------|
| AC-B1 | 新桥接源 `Name` 无 ` (Sidecar)` 后缀（直接用插件名）；旧默认名 `X (Sidecar)` 自动更新为插件名而用户手动改名不被覆盖 | Task 1 / IL-08 | V2 中新命名测试 | | ✅ 首轮测试通过；C1/N 修复后新增行为断言复跑全绿（见 §9 修复自证） | ✅ 第 2 轮独立复验通过（AC 全 ✅，条件 F1 已清零） |
| AC-B2 | `/api/providers` 给 bridge-owned 源行带 `sidecar:true` 与 `sidecarId`，非 bridge 源不带；未用 Sidecar 时请求不触发单例控制器初始化 | Task 1 / IL-08 | V3 中 Go 测试 | | ✅ 首轮测试通过；C1/N 修复后新增行为断言复跑全绿（见 §9 修复自证） | ✅ 第 2 轮独立复验通过（AC 全 ✅，条件 F1 已清零） |
| AC-B3 | 后端保存兜底：对 bridge-owned 源伪造提交 `Chat`/`Key` 被忽略（保留原连接值），而合法 `Models`/`Proxy` 等修改保存生效；普通自定义源修改 URL/Key 不受影响 | Task 1 / IL-08 | V3 中 Go 保存测试 | | ✅ 首轮测试通过；C1/N 修复后新增行为断言复跑全绿（见 §9 修复自证） | ✅ 第 2 轮独立复验通过（AC 全 ✅，条件 F1 已清零） |
| AC-B4 | 前端编辑器对 bridge-owned 源将实际可见的 URL 与 Key 输入框设为 `readOnly` 并显示托管说明（普通源编辑器可正常编辑）；模型/代理等用户可编辑项保存正常 | Task 2 / IL-08 | V8 浏览器测试 | | ✅ 首轮测试通过；C1/N 修复后新增行为断言复跑全绿（见 §9 修复自证） | ✅ 第 2 轮独立复验通过（AC 全 ✅，条件 F1 已清零） |
| AC-B5 | 未桥接出模型源的停止行不显示可点的「查看供应商」空跳按钮；从编辑器点击「管理所属插件」可切回「插件 → 已安装」找到对应卡片、自动展开折叠分组、滚入视口并加 `.sc-flash` 高亮（找不到卡片安全降级不报错） | Task 2 / IL-08 | V8 浏览器测试 | | ✅ 首轮测试通过；C1/N 修复后新增行为断言复跑全绿（见 §9 修复自证） | ✅ 第 2 轮独立复验通过（AC 全 ✅，条件 F1 已清零） |
| AC-B6 | `TestCoreScriptBudget` 通过且预算常量零改动，`app.js` 代码增量在预算余量内；新 i18n 键 5 语言齐全无重名、Go/JS 守卫过；不动 `Provider` 字段、`movers`/`retiredBuiltins`、`go.mod`、`.gitignore`，不启动真实插件 | Task 1 & 2 / IL-08 | V3、V5、V6、V9 + `git diff` | | ✅ 首轮测试通过；C1/N 修复后新增行为断言复跑全绿（见 §9 修复自证） | ✅ 第 2 轮独立复验通过（AC 全 ✅，条件 F1 已清零） |

## 7. 风险与降级方案

- **主要风险 1（编辑器分支差异导致只读加错输入框）**：`renderEditor` 有通用 URL（`app.js:9669` `.base-url`）与特定 `endpoint`（9863 行）等多个分支，桥接 `BaseAPI:"chat"` 实际走哪个分支必须实测 DOM 而非猜。→ 浏览器测试直接断言「桥接源编辑器内所有可输入 URL/Key 的 `input` 均 `readOnly`」，不绑死某一个内部变量名。
- **主要风险 2（`providers.go` 保存守卫误初始化 Sidecar 或误拦普通源）**：若调用 `globalSidecarController()` 会创建监督器 goroutine 与配置状态；若按 `sp-` 前缀判断会把用户碰巧手建的 `sp-` 源误判为托管源。→ 只用 `sidecarGlobalState` 已存在实例的 owned 集合判断（无实例直接跳过），并写「同 `sp-` 前缀但非 bridge-owned 的用户源仍可改 Key/URL」测试。
- **主要风险 3（`app.js` 超预算）**：编辑器锁定与按钮若写太长可能逼近 `appScriptBudget`。→ 跳转/高亮/说明文案拼装主体放 `sidecar.js` 懒加载模块，`app.js` 只做 `readOnly` 属性赋值与按钮事件委托/小片段，每次 Task 跑 `TestCoreScriptBudget`。
- **降级 / 回滚方式**：Task 1、Task 2 独立 commit，可单独 revert Task 2 保留后端防手改兜底，或整体 revert 两 Task 回退到阶段 1 收口态。绝不靠删测试回退。

## 8. 交接提示词（可直接交给执行 AI）

```text
请完整执行阶段计划，不要只写方案或只完成一半后自行宣布完成。

【1. 基线】
- 仓库：D:\AI_Projects\magpie；工作分支：custom-dev；计划基线 commit：02fb136072172899a4dc86dc435cb15c8ccaa9f4（其后有阶段 1 收口与阶段 2 计划文档 commit，实施前核对 git status 干净与最新 HEAD）。
- 阶段计划文件：D:\AI_Projects\magpie\docs\ai-framework\plans\2026-12-28-phase-sidecar-provider-row-integration.md
- 关联 Issue-Log：IL-20261228-08（先读 OPEN.md 与 2026-12-28.md 对应条目）。

【2. 本阶段要做】
- 无未清上阶段代码遗留。按 Task 1 → Task 2 顺序：Task 1 桥接默认名去 (Sidecar)（旧默认名更新、用户改名保留）、/api/providers 行 sidecar/sidecarId 只读标记（绝不触发单例初始化）、providers.go 保存兜底保护 Chat/Key 等连接字段而放行 Models/Proxy；Task 2 编辑器对 bridge-owned 源实际 URL/Key 输入框只读+托管说明+「管理所属插件」反向跳转按钮（主体逻辑在 sidecar.js jumpToSidecarPlugin），补齐 i18n 与 sidecar-plugins.md。全部先红后绿、独立小步提交。

【3. 明确不做】
- 不改 provider.Provider 结构体字段、movers/retiredBuiltins、预算常量、go.mod/go.sum、.gitignore；不启动真实插件、不停改运行中服务、不 push、不改 main。
- 不在编辑器强制劫持普通自定义源或用户自建 sp- 前缀源；不往「添加供应商」塞入口。

【4. 工作方式】
- 先读 AGENTS.md、docs/code-standards.md、docs/subsystems/sidecar-plugins.md、docs/subsystems/provider-plugins.md、docs/translating.md 与 renderEditor/providers.go 保存段真实代码。
- Go 测试 -mod=readonly + 临时 HOME/USERPROFILE 沙箱 + 固定原 GOPATH/GOMODCACHE/GOCACHE + GOPROXY=off；-race 保持 cgo 默认；PowerShell 5.1 用 cmd /c 跑测试。浏览器测试用 NODE_PATH='D:\Programs\LobsterAI\resources\SKILLs\pptx\node_modules'、PLAYWRIGHT_CHANNEL='msedge' 和 --test-name-pattern='chromium'，不改 LOCALAPPDATA、不装 node_modules。
- commit subject 用 <area>: <plain behavior>，body 写红→绿测试名、验证命令结果与 `Issue-Log: IL-20261228-08`；只显式 git add 本任务文件。

【5. 交卷（执行方自证）】
- 回填本计划 §5 验证矩阵与 §6 AC-B1～AC-B6 自证结果；更新当日 issue-log IL-20261228-08 实施/验证记录并转「待验收」（同步 OPEN.md）。
- 汇报分支与 HEAD、各 commit SHA/subject、实测命令结果与未运行项；随后交独立只读 phase-acceptor 验收。IL-20261228-08 须待独立验收通过后由主会话回填关闭。
```

## 9. 验收记录（独立验收后由主会话回填）

### 第 1 轮独立复验（验收核对 HEAD `2c50d6aea3c060766ceb6e02e4c7daa2e44c24df`，复跑时间 2026-12-28 17:01:52–17:09:12 Asia/Shanghai）

- **验收方角色**：未参与实现的独立只读 `phase-acceptor`（复跑前后工作区干净、`go.mod/go.sum` SHA-256 不变、未启动真实插件、未触碰受保护实例 PID `151248`/`78892`/50080）。
- **独立验收结论**：**不通过**（主路径功能与全部自动化复跑通过，但 AC-B6 明文要求 i18n 5 语言齐全且列为项目硬红线，而 2 个新键只写入 `zh`）。
- **决定性证据与复跑结果**：
  - `i18n.js` diff 仅 +2 行（line 12–13）位于 `zh` 块；按语言块扫描 `zh` 各 1 次、`zh-TW`/`ja`/`de`/`ko` 均为 **0** 次（既有 `Exposed models` 为 5 次）。现有 `i18n-keys.test.cjs` 设计上不强制核心键五语言齐全（核心 i18n 允许回退英文），因此全绿未能拦截。
  - 其余独立复跑均绿：V1 `gofmt` 空；Windows/Linux vet exit 0；V2 两包 `-race`（4.512s/9.061s）；V3 GUI `-race`（3.355s，另补充定向 3.661s）；V4 CLI parity（0.325s）；Go 翻译定向（3.183s）与 `uilang`（0.170s）；V6 Node **22/22**；V7 **7/7**；V8 编辑器锁定 **3/3** 与相邻基线 **24/24**。
  - AC-B1～B6 独立判定：AC-B2 ✅；AC-B1 ⚠️（`strings.HasSuffix` 可能误覆盖以 `" (Sidecar)"` 结尾的用户自定义名 N1）；AC-B3 ✅ 但指出伪造 key 时 `KeyProtocol/KeyName` 未连带恢复的低危不一致 N2；AC-B4 ✅（非阻塞提示折叠面板附加 URL 与 BaseAPI 切换细节）；AC-B5 ⚠️ 主行为过但未检查 `window.show` 返回 `false`（草稿取消离开）N3；AC-B6 ❌（C1 i18n 缺 4 语言）+ N4 文档/测试断言清理。另指出 `ddb9c30bf` 红测证据为编译错误，不符合 `code-standards.md`「compile error doesn't count」，本次修复改用真实行为断言 FAIL；commit `5693a136e` body 写 `x5 locales` 与 diff 不符，留此更正不篡改历史。
### 第 1 轮「不通过」修复闭环与复验前自证（代码修复 commit `229a4f781d2ffdda32fc6bf0c2f6845a4ec43d1d`）

- **C1（阻塞项）**：在 `zh-TW`/`ja`/`de`/`ko` 四个语言对象补齐 `Manage sidecar plugin` 与 `Connection managed by Sidecar plugin` 各 1 条（`zh` 原本已有）；新增永久回归单测 `all Sidecar i18n keys exist in each of the 5 core language dictionaries`（通过官方 `strings.cjs` 解析核心 `i18n.js` 的五个语言字典，逐一断言 7 个 Sidecar 专属键在 `zh`/`zh-TW`/`ja`/`de`/`ko` 中均为非空字符串，未来缺语言会直接行为 FAIL，不再依赖只查重名的守卫）。
  - 行为红：修前 `AssertionError: zh-TW is missing Sidecar translation key: Manage sidecar plugin`（exit 1）。
  - 绿：修后该单测及 `i18n-keys`/`i18n-en-no-cjk` 全过。
- **N1**：`bridge.go` 由 `strings.HasSuffix` 改为 `isLegacyBridgeName` 精确匹配默认名（`bridgeDisplayName(snap)+" (Sidecar)"` 或 `snap.ID+" (Sidecar)"`）。行为红：`user custom name ending in (Sidecar) must not be overwritten, got "Hermes Pool"` → 修后 PASS（`Custom Label (Sidecar)` 保留）。
- **N2**：`providers.go` 保存兜底连带恢复 `KeyName/KeyProtocol/KeyWeight/KeyWeightTenths/KeyPlan` 与 `BaseAPI`（非空时）。行为红：`KeyName:evil-name KeyProtocol:anthropic BaseAPI: ` FAIL → 修后 PASS。
- **N3**：`jumpToSidecarPlugin` 判 `const shown = await window.show("plugins"); if (shown === false) return false;`。行为红：修前未返回而是进入 DOM `paint` 抛 `CSS is not defined` → 修后 `r === false` 且 `domTouched === false` PASS。
- **N4**：`sidecar-plugins.md` 同步 `providerExists` 条件与字段说明、`bridgeDisplayName` 准确措辞、Key 元数据/BaseAPI 保护与 `show` 取消分支说明；`sidecar-editor-lock.test.cjs` 改为直接断言可见 `input.base-url` 与 `input[type="password"]` 的 `readOnly`（普通源两者均可编辑对照）。浏览器 10/10 PASS（含新断言）。
- **复验前自证实测**（临时 HOME 沙箱，`GOPROXY=off`，`-mod=readonly`）：node 单测+i18n/nav 守卫 **24/24 PASS**（52.3s）；浏览器 `sidecar-section`+`sidecar-editor-lock` **10/10 PASS**（41.6s）；`sidecarbridge` 全包 `-race` ok（14.88s）；GUI Sidecar/预算/路由 `-race` ok（3.718s）；Go 翻译定向 ok（3.118s）；Windows `go vet` 与 Linux `go vet` 均 exit 0；提交后于 `229a4f781` 再单跑五语言字典测试 exit 0。
- **审计备注**：commit `5693a136e` body 中 `x5 locales` 描述有误，已在 `dba32715f` 日志更正且未篡改历史；`ddb9c30bf` 早先红记录为编译错误不符合 `code-standards` 第 1 条，本次修复全部补做了真实行为断言红→绿。用户明确不做真实插件启动实测，本阶段仍未启动任何真实插件。

### 第 2 轮独立复验与 F1 清零收口（2026-12-28 17:17:57–17:22:24 复跑，主会话随后清零 F1）

- **独立验收方与核对 HEAD**：全新未参与实现的只读 `phase-acceptor` 子代理；核对 HEAD `e7425233eb9aaac21dd19e308d48b351bd4a9fca`（与期望完全一致，`main` 为祖先，前后工作区干净、`go.mod/go.sum` SHA-256 不变；未启动真实插件、未触碰运行中的实例 PID `151248`/`78892`/50080）。
- **独立验收结论**：**有条件通过**。AC-B1～AC-B6 **全部 ✅**；第 1 轮阻塞项 C1 独立核验 **35/35 键值在 5 个核心语言字典中各恰好出现 1 次且非空**（5 语言译文逐项核对无误），N1–N4 **全部闭环确认**。
- **第 2 轮独立复跑实测**：Windows 与 Linux `go vet` exit 0；`sidecarbridge` `-race` ok 6.439s、`sidecarhost` `-race` ok 7.711s、GUI `-race` 定向 ok 3.084s、CLI parity ok 1.089s、Go 翻译定向 ok 2.252s、`uilang` ok 0.166s；Node 单测+i18n/nav 守卫 **24/24 PASS**（49.14s 墙钟）；Edge Chromium 合并浏览器测试 **10/10 PASS**（41.26s 墙钟）。未运行项：WebKit、`internal/gui` 全包/全仓（基线 `IL-20261228-04`）、真实插件启动联调（用户明确不做）。
- **唯一非阻塞条件 F1（已当场清零）**：独立复验跑 `gofmt -l` 报 `bridge.go` 的 `isLegacyBridgeName` 两行单行 `if` 未展开。主会话已执行 `gofmt -w` 提交于 **`' + 4f262b765 + '`**，并给 `sidecar-unit.test.cjs` 补文件末尾换行；同收口文档 commit 顺手给 `sidecar-plugins.md` 的 `BaseAPI` 注明「`old.BaseAPI` 非空时」。
  - F1 清零验证：`gofmt -l`（全部 6 个改动 Go 文件）输出为空；`go test -mod=readonly -tags nogui -race ./internal/sidecarbridge/ -run TestBridgeDefaultProviderNameDropsSidecarSuffixAndPreservesUserRename -count=1` → PASS（`ok 1.474s`）；`node --test sidecar-unit.test.cjs` → 6/6 PASS。
- **遗留说明（不阻塞代码关闭）**：① 真实插件（如 hermes）从 C 受控接管与真实对话/面板/反向跳转联调未做——系用户在本阶段明确选择「先不实测真实插件」，后续需用户明确授权并在 C 侧先停用对应插件确认独占后另行人工验证；② WebKit 与全仓全包未跑（`IL-20261228-04` 独立 `待处理`）。