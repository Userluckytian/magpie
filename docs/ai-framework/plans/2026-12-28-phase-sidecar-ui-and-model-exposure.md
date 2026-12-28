# 阶段计划：Sidecar 插件管理归位「插件 → 已安装」与暴露模型筛选

## 0. 元信息

- **目标（Goal）**：把外部 Sidecar 插件的管理入口从供应商页底部迁入「插件 → 已安装」底部的独立可折叠分组，用对齐官方社区插件（Qoder 卡片）的紧凑卡片样式呈现；对话类插件在卡片上直接提供「暴露模型」筛选面板（只改 magpie 自身模型源的用户勾选，不写插件 `provider.json`），与供应商页的 `sp-` 模型行双向跳转联动。
- **运行分支**：`custom-dev`
- **基线 commit**：`9e3303a8927d7c011f69e0338da645e75053a532`
- **计划验收 HEAD**：<独立验收后填验收方实际核对的完整 HEAD SHA>（代码自证完成于 `a4b587f2395a2562009157bec9664061972c54f9`；其后仅有 1 个纯 Markdown 自证回填 commit）
- **关联 Issue-Log**：[`IL-20261228-08`](../../issue-log/2026-12-28.md#il-20261228-08)（Sidecar 插件管理搬进插件页并对齐已安装卡片版式、暴露模型筛选）；背景关联已关闭的 `IL-20261228-03`；不改动仍 `待处理` 的 `IL-20261228-04`。
- **运行模式**：交互式（本计划经用户确认后进入实施；阶段 1 独立验收通过后再基于真实落地 commit 细化阶段 2「模型源行归属与连接参数只读保护」计划，遵守 `plans/README.md` 第 3 条不提前写死后续阶段细节）
- **审查档位**：标准（业务代码改动：红→绿测试 + 临时 HOME 沙箱自证 + 独立 `phase-acceptor` 验收）
- **计划状态**：已通过（第 1 轮独立复验「有条件通过」后非阻塞条件项 N1–N4 已全部修复闭环；本阶段计划收口通过，`IL-20261228-08` 跨阶段继续跟踪阶段 2）
- **创建日期**：2026-12-28 15:35 (Asia/Shanghai)

## 1. 阶段开头：上阶段遗留（硬性小节）

| 来源阶段 | 原验收编号 | 未通过项原文与原因 | 关联 IL | 处理 Task | 当前状态 |
|----------|------------|--------------------|---------|-----------|----------|
| 无（`IL-20261228-03` 的条件项已全部闭环通过） | 无 | 无（`IL-20261228-04` 为本机 Windows 权限/沙箱/官方基线测试红项，与本阶段功能无关，按独立条目保持 `待处理`，不在本阶段顺手修） | `IL-20261228-04` | 无 | — |

## 2. 边界与红线（Global Constraints）

### 做什么
- 在「插件 → 已安装」页底部渲染「外部托管插件（Sidecar）」分组：npm 插件列表为空（`No plugins yet` 空态）与非空（含筛选/排序切换重绘）两种情况下都稳定挂载，分组标题可折叠并记忆状态；分组内提供插件目录设置（输入路径、保存、重新扫描）与紧凑插件卡片列表。
- 卡片对齐官方已安装卡片视觉（参照 `plugininstalled.js` 的卡片节奏）：图标占位、插件名、版本、对话/服务标签、单行状态摘要（运行状态点 + 对 magpie 实际暴露模型数）、启动/停止、🌐 管理面板、`查看供应商 →` 跳转链接；私有配置编辑收进次级详情区，只读目录提前提示不可改。
- 在对话类 Sidecar 卡片上提供「暴露模型」面板：基于插件上游允许模型集合做勾选筛选、搜索、全选、全不选（`NoModels`）、恢复插件默认白名单勾选，以及可选通配符 `Match` 输入；写入 magpie 自身配置里的桥接供应商行（`Models`/`NoModels`/`Match` 等），**绝不写插件目录下的 `provider.json`**。
- 后端新增专用的模型筛选保存接口与模型暴露信息合并字段，严格只改桥接自己拥有的 `sp-` 供应商的模型筛选字段，不覆盖 `Chat`、`Key`、`Proxy`、`Routing`、`Fallback`、手动 `Off` 等字段；不改动桥接判断 `chat`/`service` 的分类依据（仍按上游 `FilterModels` 结果判定，用户在 magpie 里勾成 0 个模型也不会把插件误判为 service 或停掉进程）。

### 明确不做（Out of Scope）
- 不写 B（`D:\Program Files\...`）或 A 插件目录里的 `provider.json` 顶层 `expose_all` / `exposed_models`（避免改动 C 部署文件与跨宿主配置冲突）；不实现从 magpie 一键安装/下载 npm 包到 Sidecar 的机制。
- 阶段 2 内容（`sp-` 模型行视觉/名称去 `(Sidecar)` 后缀改造、`Chat`/`Key` 编辑器只读锁定、从供应商行反向跳回插件卡片高亮）不在本阶段提前实施；本阶段只实现卡片侧的「查看供应商 →」跳转与高亮定位。
- 不实现一键从 C 接管（自动停 C 侧进程）、G2 Wails 独立窗口、面板 iframe、跨机面板反代。
- 不启动任何 B 真实插件、不停启本机正在运行的 opencode2api 服务；测试一律用假插件 fixture 与 mock API。隔离测试实例（`13430`/`13425`）仅在功能验证需要时由主会话在告知用户后重启切换。

### 项目硬红线（默认继承，按本阶段补充）
- 遵守 `AGENTS.md`、`docs/code-standards.md`、`docs/translating.md`、`LESSONS.md` 及 `docs/subsystems/sidecar-plugins.md`、`docs/subsystems/provider-plugins.md`（本阶段**不改订阅迁移/movers/retiredBuiltins/内置订阅所有权**，若误触 `movers` 即属超界）。
- 业务代码改动必须带「还原旧实现会失败」的新测试并先跑出红；测试不访问真实外网、不碰真实用户配置（临时 HOME 含 `USERPROFILE` + 固定原 `GOPATH/GOMODCACHE/GOCACHE` + `GOPROXY=off`）。
- Go 验证命令一律加 `-mod=readonly`；同一台机器同一时刻只跑一套全量测试/GUI 套件；提交只显式 `git add` 本任务文件（禁 `git add -A`），验收前后 `git status` 干净、`go.mod`/`go.sum` 零 diff。
- `coreScriptBudget` / `appScriptBudget` 常量、`AGENTS.md`、`CLAUDE.md`、`LESSONS.md`、`.gitignore`、`internal/provider/provider.go` 结构体、`migrate*.go` 全部零改动；`plugins.js` 零改动（已安装页已有动态 `import("./plugininstalled.js")` 懒加载，本阶段挂载代码只进 `plugininstalled.js` 和 `sidecar.js`，争取 `app.js` 因移除旧挂载行只减不增）。
- 私有 Sidecar 插件产物（真实源码/exe/配置）不进 Git；`custom-dev` 未经用户明确授权不 push、不改 `main`。

## 3. 现状基线与契约

- **基线测试现状**（基线 HEAD `9e3303a89` 实测）：
  - `node --test internal/gui/tests/sidecar-unit.test.cjs internal/gui/tests/sidecar-section.test.cjs` 及 i18n/nav 守卫：24/24 PASS（在 IL-20261228-07 提交前实测；折叠提交时同套 24/24 PASS）。
  - Go：`go test -mod=readonly -tags nogui ./internal/gui -run 'TestCoreScriptBudget|TestEveryRouteIsNamedForTheCLI' -count=1` PASS（沙箱实测 1.116s）。
  - 相邻已安装页浏览器测试基线：`NODE_PATH` 指 LobsterAI 只读模块、`PLAYWRIGHT_CHANNEL=msedge`，`node --test --test-name-pattern='chromium' internal/gui/tests/plugin-installed-filter.test.cjs internal/gui/tests/plugin-off-fold.test.cjs` → **exit 0，24/24 PASS（墙钟约 72s）**；不带 `--test-name-pattern='chromium'` 时 webkit 子用例因本机未安装 `webkit-2287` 报错（已知环境项 `IL-20261228-04`）。
- **相关子系统参考文档**：`docs/subsystems/sidecar-plugins.md`（需更新「GUI API routes」表新增 `/api/sidecar/models`、行响应新字段，以及「Providers-page section」改为「Plugins › Installed Sidecar group」小节与模型筛选行为说明）；`docs/subsystems/README.md` 与 `provider-plugins.md`（只读核对边界，确认无跨宿主订阅所有权交叉）。
- **文件与改动面**（控制在最小范围）：
  - 后端：`internal/gui/sidecar.go`（路由与合并行字段、`configEditable`、新增 `POST /api/sidecar/models`）、`internal/gui/sidecar_test.go`（新路由与字段、归属与字段保护测试）、`internal/cli/settings_parity_test.go`（仅在既有 `notYet` map 追加 `POST /api/sidecar/models` 一行及注释）。
  - 前端挂载：`internal/gui/assets/plugininstalled.js`（挂载单例外部插件分组节点到 `out`，空列表与非空列表两分支一致）、`internal/gui/assets/sidecar.js`（导出供插件页调用的分组渲染函数；移除旧 `window.renderSidecarHost` 挂载逻辑或改为兼容空节点安全空操作，含分组卡片、详情私有配置、模型筛选面板）、`internal/gui/assets/index.html`（移除 `<div id="sidecarHost" hidden></div>` 一行）、`internal/gui/assets/app.js`（移除 `renderSidecarHost` 那一行 `modDraw`，删除后 `codeBytes` 只减不增）。
  - 文案：`internal/gui/assets/i18n.js`（`zh`/`zh-TW`/`ja`/`de`/`ko` 新增本阶段键，键名带 Sidecar 语境且全局唯一，避开所有 `assets/plugins/*/i18n.js` 键）。
  - 测试与文档：`internal/gui/tests/sidecar-unit.test.cjs`、`internal/gui/tests/sidecar-section.test.cjs`（改为驱动「插件 → 已安装」页面与挂载点；补充卡片、详情只读、模型筛选面板、跳转供应商测试）、`docs/subsystems/sidecar-plugins.md`。
- **接口 / 数据契约**：
  - `GET /api/sidecars` 现有字段全部保留不删（`pluginsDir` 与每行 `Snapshot` 的 `id/name/version/state/.../exposeAll/exposedModels` 加上 bridge `Status` 合并出的 `kind/models/modelsError/providerId/errorCode`）。**新增可选只读字段**（合并进每行 map，具体 Go 实现时在 `sidecar.go` 组装）：
    - `configEditable`（bool）：由后端按目标 `provider.json` 路径是否落在 `Program Files` / 配置的 `readOnlyRoots` 下算出（复用 `store.go` 路径只读判断逻辑，规则须与 `SavePrivateConfig` 完全一致，不出现前端显示可改保存却 403 的偏差）。
    - `exposedModels`（`[]string`，可选）：桥接自有 provider 当前对 magpie 实际暴露的模型列表（按该 provider 的 `Models`/`ByHand`/`NoModels`/`Match` 结合桥接上游模型列表求值；`NoModels=true` 时为空数组）。
    - `exposedCount`（int）：`len(exposedModels)`，方便前端显示「对 magpie 暴露 X / 上游白名单 N 个」；无桥接供应商（未运行/纯 service/冲突）时 `exposedCount` 为 0。
  - `POST /api/sidecar/models`（新增第 8 个 sidecar 路由，注册在 `sidecarRoutes` 内 `providerRoutes` mux，自动受 `noFramedAPI` 与 `appPageOnly` 保护）：
    - 请求 JSON：`{"id":"<sidecar id>","models":["..."],"noModels":false,"match":["..."]}`（`match` 可省略/空数组）。body 上限沿用现有侧车写接口大小限制。
    - 校验：该 sidecar `id` 当前存在且 bridge 拥有对应 provider（通过 `Bridge` 已公开的状态/所有权信息核实归属；**绝不修改不在 bridge `owned` 中的同名用户自定义供应商**）。非拥有/未知 `id` → `404 unknown_plugin` 或 `409 provider_not_owned`（计划实现时选定其一并写进测试与文档）。
    - 行为：在受 `opMu` 或 bridge 互斥保护的串行写路径里读取该 `provider.Find(providerID)` 副本，**只更新** `Models`、`NoModels`（`len(models)>0` 时强制 `noModels=false` 与官方编辑器语义一致，`len(models)==0` 时由请求 `noModels` 决定）、`Match`（有显式 `models` 勾选时与官方 normalize 一致清理互斥的 `BestInFamily`/`FreeOnly`）；**保持 `Chat`、`Key`、`Headers`、`Proxy`、`Routing`、`Fallback`、手动 `Off`、`AutoOff` 不动**，调 `provider.Save` 后 `provider.Changed()` 使缓存失效，并触发 bridge 状态同步（`bridge.Notify()`）。`Models`/`NoModels` 变更不得触发 sidecar 进程启停。
    - 成功响应 `200 {"ok":true,"exposedModels":[...],"exposedCount":N}`。
  - 卡片模型筛选默认值策略（用户已于 2026-12-28 15:35 明确拍板确认）：**按上游白名单全放**——`Provider.Models` 初始值维持桥接首次创建时的上游白名单过滤全集（与 C 行为一致，`expose_all=true` 的插件不擅自盲砍模型）；卡片醒目显示「上游白名单 N 个 / 对 magpie 暴露 X 个」并提供一键勾选、全不选、恢复默认筛选面板，由用户随时收窄。

## 4. 功能 Task（有序、可测、可独立提交）

### Task 1：后端暴露模型只读计算、专用保存路由与只读可写预判

- **关联 Issue-Log**：`IL-20261228-08`
- **目标文件**：`internal/gui/sidecar.go`、`internal/gui/sidecar_test.go`、`internal/cli/settings_parity_test.go`
- **行为契约**：
  - `GET /api/sidecars` 每行新增 `configEditable`、`exposedModels`（非 nil 或明确 `[]` 序列化口径统一）、`exposedCount`；当插件未桥接时 `exposedCount == 0` 且不含 token。
  - `POST /api/sidecar/models` 只改桥接自有 provider 的模型筛选字段；保存后重启/重连 reconcile 仍保留用户勾选（bridge 原有保护不破）。用户在面板选「全不选」传 `models: [], noModels: true` 时，`provider.ServesNone()` 生效对网关不供模型，但 sidecar 进程不停止、bridge 分类仍为 `chat`（不因 `p.Models` 空而走 `turnOffOwned`）。
  - 新路由已登记 `internal/cli/settings_parity_test.go` `notYet`；CLI parity、GUI 路由命名守卫、`noFramedAPI`/`appPageOnly` 中间件保护全部通过。
- **步骤**：
  1. 在 `sidecar_test.go` 写测试（用临时 HOME 与假 manifest/mock 桥接 owned 状态，禁止写真实目录）：① 保存 `models` 子集后 provider 的 `Proxy`/`Routing`/`Fallback`/`Chat`/`Key`/`Off` 与保存前一致，模型重启 token 轮换 reconcile 后勾选仍在；② 对非 bridge 拥有（同 id 冲突用户自建 provider）或未知 id 调用返回非 2xx 且用户 provider 原字节不变；③ `models:[]` + `noModels:true` 保存后生效且随后 `bridge.Reconcile` 不 turnOff/不停进程；④ Program Files 路径插件 `configEditable == false`、临时非只读目录 `configEditable == true`；⑤ 响应无运行时 token。
  2. 运行沙箱命令 `go test -mod=readonly -tags nogui ./internal/gui -run 'Sidecar' -count=1`，确认新测试在旧实现上 **FAIL**（404/缺字段断言失败）并记录输出摘要。
  3. 实现 `sidecar.go` 字段合并、保存路由与串行保护；在 `settings_parity_test.go` `notYet` 加 `POST /api/sidecar/models`。
  4. 再次运行 `go test -mod=readonly -tags nogui -race ./internal/gui -run 'Sidecar|TestEveryRouteIsNamedForTheCLI|TestCoreScriptBudget' -count=1` 与 `go test -mod=readonly ./internal/cli -run 'TestEveryRouteHasACommandOrIsNamed|TestEveryRouteHasACommand' -count=1`（按实际 parity 测试名调整）确认全 PASS。
  5. 若 `Provider` 模型筛选求值已有导出方法（只读查 `internal/provider/models.go` 的 `Picks`/`Serving` 等），优先复用官方导出方法计算 `exposedModels` 而不自写一套不一致的匹配逻辑；若需新增 `sidecarbridge` 只读辅助查询所有权，同步给 `sidecarbridge` 补最小只读方法与测试（先红后绿）。
- **提交计划**：`sidecar: add model exposure endpoint and row fields`（body 写红→绿测试名、命令结果、`Issue-Log: IL-20261228-08`）

### Task 2：挂载点迁移到「插件 → 已安装」，撤掉供应商页卡片

- **关联 Issue-Log**：`IL-20261228-08`
- **目标文件**：`internal/gui/assets/plugininstalled.js`、`internal/gui/assets/sidecar.js`、`internal/gui/assets/index.html`、`internal/gui/assets/app.js`、`internal/gui/tests/sidecar-section.test.cjs`
- **行为契约**：
  - 访问 `?view=plugins` 并切到 `已安装` tab（或直接 mock 进入 Installed）时，`plugininstalled.js` 在列表末尾（Bun 版本 footer 之前）挂载「外部托管插件（Sidecar）」分组容器（固定 id 如 `sidecarInstalledHost`）。
  - **两种情况都要有**：① `/api/plugins` 返回 `plugins: []`（npm 空态原本走 `if (!es.length)` 提前返回分支）② 装有 npm 插件（如 mock 1 个 Qoder 卡片）时；两种情况外部插件分组都存在且位于正确分组底部。
  - `plugininstalled.js` 内部 `replaceKeeping(body, out)` 重绘或 `instFill()` 排序/筛选重绘时，使用**模块级单例 DOM 节点**放进 `out`（或空分支容器列表）一起传给 `replaceKeeping`（先读 `replaceKeeping` 源码确认它对 `out` 内已有节点的保留策略），确保 `sidecar.js` 内部 DOM、目录输入草稿和分组展开状态不被重建销毁。
  - 供应商页（`?view=providers`）不再渲染 `#sidecarHost` 卡片；`index.html` 移除该空 div，`app.js` 移除那一行 `modDraw`（`codeBytes` 减少约 100B，预算常量不动）。
- **步骤**：
  1. 先读 `internal/gui/assets/plugininstalled.js` 中 `replaceKeeping` 定义（可能在同文件下部或公共 assets），确认保留节点语义。
  2. 改 `sidecar-section.test.cjs` 为新挂载点与 `view=plugins` 导航（mock 路由需覆盖 `/api/plugins` 空与非空两种 fixture、必要的插件页状态接口），断言供应商页无 Sidecar 卡片、`plugins` 页已安装 tab 出现分组。先运行浏览器测试确认在旧实现上 **FAIL**（分组不存在 / 旧供应商页卡片仍存在）并记录失败输出。
  3. 实现 `plugininstalled.js` 挂载与 `app.js`/`index.html` 清理，以及 `sidecar.js` 导出供挂载调用的初始化函数（本 Task 先复用现有行渲染保证功能可用，Task 3 再换新版式）。
  4. 重跑 `sidecar-section.test.cjs` + 相邻基线 `plugin-installed-filter.test.cjs plugin-off-fold.test.cjs`（全部带 `--test-name-pattern='chromium'`）及 Go `TestCoreScriptBudget`，确认全部 PASS 且 `app.js` 预算增量 ≤ 0。
- **提交计划**：`gui: mount sidecar plugins group on Installed plugins page`

### Task 3：Qoder 风格紧凑卡片、分组折叠与只读配置保护

- **关联 Issue-Log**：`IL-20261228-08`
- **目标文件**：`internal/gui/assets/sidecar.js`、`internal/gui/tests/sidecar-unit.test.cjs`、`internal/gui/tests/sidecar-section.test.cjs`、`internal/gui/assets/i18n.js`
- **行为契约**：
  - 分组头部采用原生折叠头样式（`fold` 按钮 + 标题「外部托管插件」/Sidecar 说明短词 + 数量与运行数摘要 `note` + chevron，`aria-expanded` 控制分组列表），折叠状态存 `localStorage`（独立键，不与 npm `magpie.offPluginsOpen` 混用）。首次默认展开紧凑卡片列表（用户来插件页就是为了看插件），点击可一键折叠成单行摘要。
  - 每张卡片紧凑单行（详情收起时目标高度 ≤ 96px）：左侧图标占位（无外部图片请求，用首字母/内联 SVG）+ 名称 + `v<version>`（version 非空才显示）+ 对话/服务 badge；中部/状态副行只显示一行状态：绿点 `运行中 · 模型 X/Y`（`X=exposedCount`，`Y=len(models)` 上游白名单后数量；若 `exposeAll=false` 且 `exposedModels` 非空，提示上游清单已限）/ 灰点 `已停止` / 黄点 `需配置` / 红点精简错误标签（详情放 `title`）。未运行的农场类预分类显示「对话」标签时，副行以进程状态（已停止）为准。
  - 右侧操作：`启动`/`停止`（沿用 `isActiveState` 含 `need_config`）、🌐 按钮（运行且 `panelAvailable` 可点，URL 服务端推导，前端 `api("open")`）、以及对话类有 `providerId` 时的 `查看供应商 →` 文字链接：点击切到供应商视图（复用页面既有视图切换方式或 URL hash/query + `renderProviders` 触发，先读 `app.js` 现有导航函数/链接怎么跳 `?view=providers` 避免重复造导航逻辑），滚动并把该行短暂高亮；找不到对应 `data-id` 行时静默兜底。
  - 次级「详情/配置」展开区：放完整路径、上次错误 `detail` 与私有 JSON 编辑器。`configEditable == false` 时 textarea 只读/禁用保存并显示只读提示（不发必然 403 的保存请求）；`configEditable == true` 时维持原原子保存接口与行为。
  - 分组折叠或切视图往返时，未保存的目录输入草稿与已打开的详情输入不被后台 4s 轮询清空。
- **步骤**：
  1. 在 `sidecar-unit.test.cjs` 与 `sidecar-section.test.cjs` 写新卡片契约测试（紧凑高度断言、`configEditable=false` 时保存按钮 disabled、点击「查看供应商」跳转到 providers 且目标 `sp-` 行进入视口/带高亮 class、npm 筛选切换后目录草稿仍在）。先跑出 **FAIL** 并记录。
  2. 实现 `sidecar.js` 卡片与分组折叠、`i18n.js` 对应 5 语言新键（每个新键名先在 `i18n.js` 与 `assets/plugins/*/i18n.js` grep 确认全局无重名）。
  3. 重跑 sidecar 单测/浏览器测试、i18n 四守卫、`go test -mod=readonly ./internal/gui ./internal/uilang`（临时 HOME 沙箱）。
- **提交计划**：`gui: render sidecar plugins as compact installed cards`

### Task 4：「暴露模型」筛选面板、多语言收尾与文档同步

- **关联 Issue-Log**：`IL-20261228-08`
- **目标文件**：`internal/gui/assets/sidecar.js`、`internal/gui/assets/i18n.js`、`internal/gui/tests/sidecar-unit.test.cjs`、`internal/gui/tests/sidecar-section.test.cjs`、`docs/subsystems/sidecar-plugins.md`
- **行为契约**：
  - 对话类且桥接上游模型集合 `models`（`FilterModels` 结果，不含未获上游白名单放行的隐藏项，避免 UI 绕过白名单概念混乱）非空的卡片提供「暴露模型」展开面板；面板未打开时不拉多余请求，打开时读取当前 `GET /api/providers` 找到 `providerId` 对应行的 `models`/`match`/`noModels`（或用 `/api/sidecars` 已合并字段）作为勾选初值。
  - 面板功能：搜索输入框过滤列表（不丢其他搜索词下已勾选项）、勾选框列表、全选（当前上游模型全勾）、全不选（`noModels=true`）、恢复插件默认（重置勾选为上游 `models` 全集、`noModels=false` 并清空 `match`）、可选通配符 `Match` 输入（逗号分隔，如 `gpt-*`；有 `match` 时卡片计数说明含匹配规则）。
  - 保存调用 Task 1 的 `POST /api/sidecar/models`，成功更新卡片「暴露 X/Y 个」计数并收起/保留面板不刷新整页；面板内未保存勾选草稿在 4s 轮询与分组折叠展开后保留（参照目录输入 `dataset.dirty` 或独立 draft 状态缓存，用户点取消/保存后才丢弃）。
  - 纯 service（launcher/空模型/纯 echo）不显示「暴露模型」面板，只显示「在 🌐 管理面板中操作」提示（若 `panelAvailable`）。
  - `docs/subsystems/sidecar-plugins.md` 同步新挂载位置、路由表、行响应字段、卡片交互与模型筛选三层语义说明（上游 `expose_all/exposed_models` → 桥接 `FilterModels` → magpie 用户 `Models/NoModels/Match`）。
- **步骤**：
  1. 写测试：面板打开默认勾选与已暴露一致、勾选子集保存发正确 payload、全不选发 `noModels:true`、恢复默认清空 `noModels`/`match`、搜索输入不清空已勾选、轮询不覆盖面板草稿、重启 reconcile mock 后用户勾选不变；`i18n.js` 5 语言键完整且无 CJK 英文键/无重名。先跑出 **FAIL** 并记录。
  2. 实现面板与 i18n 5 语言键，更新子系统文档（同步标注默认暴露策略选择结果）。
  3. 运行完整 V 矩阵自证并回填本计划 §5/§6 自证列。
- **提交计划**：`sidecar: add model exposure picker to plugin cards`

## 5. 验证矩阵（计划执行/验收时运行的命令）

> 通用环境：所有 `go test`/`go vet`/`go build` 加 `-mod=readonly`，在临时 `HOME` 与 `USERPROFILE` 沙箱（清理 `XDG_CONFIG_HOME` 等）+ 固定原 `GOPATH/GOMODCACHE/GOCACHE` + `GOPROXY=off` 下串行执行。浏览器测试设 `NODE_PATH='D:\Programs\LobsterAI\resources\SKILLs\pptx\node_modules'`、`PLAYWRIGHT_CHANNEL='msedge'`，不改 `LOCALAPPDATA`、不下载浏览器；统一加 `--test-name-pattern='chromium'` 过滤掉本机未安装的 webkit 用例并注明实际内核为 Edge Chromium。

| # | 命令 | 目的 / 期望 | 实测结果（执行方填） |
|---|------|-------------|----------------------|
| V1 | `gofmt -l`（全部改动 Go 文件） | 无输出 | ✅ 实测无输出（空） |
| V2 | `go test -mod=readonly -tags nogui -race ./internal/gui -run 'Sidecar|TestEveryRouteIsNamedForTheCLI|TestCoreScriptBudget' -count=1 -timeout=180s` | Sidecar 后端、路由命名、预算守卫全过 | ✅ PASS（自证实测 ok 2.268s；独立复验复跑 exit 0 ok 1.758s） |
| V3 | `go test -mod=readonly -race ./internal/sidecarhost/ ./internal/sidecarbridge/ -count=1 -timeout=180s` | 桥接原有「用户 Models 保留 / 轮转不丢」契约不回归 | ✅ PASS（exit 0，`sidecarhost ok 22.534s`、`sidecarbridge ok 16.522s`，全包 `-race`） |
| V4 | `go test -mod=readonly ./internal/cli -run 'TestEveryRouteHasACommandOrIsNamed' -count=1 -timeout=60s` | CLI parity（`notYet` 已含新路由） | ✅ PASS（exit 0，`ok ... 1.120s`，新路由已登记 `notYet`；登记前该测试与 GUI 守卫均先红点名此路由） |
| V5 | `go test -mod=readonly ./internal/gui ./internal/uilang -count=1 -timeout=180s`（沙箱临时 HOME；如基线已知环境红则记录具体项并与 `IL-20261228-04` 对照） | 翻译与 GUI Go 守卫 | ⚠️ 部分通过（`internal/uilang` 两跑均 PASS 0.83s/0.87s；定向翻译测试 `go test -tags nogui ./internal/gui -run 'Lang|I18n|Locale|Translation'` PASS 2.272s；但 `internal/gui` **全包**在默认与 `nogui` 标签下均 180s/240s 超时未跑完，且报 4 个与本改动无关的红：`TestAgentsHereKeptAllocatesNothing`（7 分配基线红）、`TestGroupPassesAllocateLittleACall`（10405 分配基线红）、`TestStateSaysGatewayMode`（Windows KnownFolder 检到本机真实 `~\.zcode` 配置，属 `IL-20261228-04`）、`TestGatewayHeldByAContainer`（测试断言全过，仅 Windows 删临时 `magpie.exe` 时 `unlinkat Access is denied` 清理竞态）。同环境单独 `-run Sidecar` 全过；全包 `go test ./...` 未重跑） |
| V6 | `node --test internal/gui/tests/sidecar-unit.test.cjs internal/gui/tests/i18n-keys.test.cjs internal/gui/tests/i18n-en-no-cjk.test.cjs internal/gui/tests/nav-timeout.test.cjs internal/gui/tests/page-going.test.cjs` | 纯逻辑与 i18n/导航守卫全过 | ✅ PASS（exit 0，**21/21 pass**，墙钟 45.36s） |
| V7 | `node --test --test-name-pattern='chromium' internal/gui/tests/sidecar-section.test.cjs`（`NODE_PATH` + `PLAYWRIGHT_CHANNEL=msedge`） | 插件页分组挂载、空/非 npm 列表、草稿保护、卡片折叠详情只读、跳转、模型筛选面板全过 | ✅ PASS（exit 0，**6/6 pass**，墙钟 34.88s，系统 Edge Chromium） |
| V8 | `node --test --test-name-pattern='chromium' internal/gui/tests/plugin-installed-filter.test.cjs internal/gui/tests/plugin-off-fold.test.cjs`（`NODE_PATH` + `PLAYWRIGHT_CHANNEL=msedge`，超时 ≥180s） | 相邻已安装页基线 24 用例无回归 | ✅ PASS（exit 0，**24/24 pass**，墙钟 70.39s，相邻已安装页筛选与已关闭折叠无回归） |
| V9 | `GOOS=linux go vet -mod=readonly -tags nogui ./internal/gui ./internal/sidecarbridge/`（沙箱） | 跨平台编译 vet 通过 | ✅ PASS（exit 0，无输出，沙箱 `GOOS=linux CGO_ENABLED=0`） |

（全仓 `go test ./...` 本阶段计划不重复跑：全仓存在 `IL-20261228-04` 已基线证实的 Windows 权限/沙箱/基线测试红且耗时约 32 分钟；相关包 `-race`、路由/CLI parity、预算与 i18n 守卫均已覆盖，独立验收方可按标准审查档抽跑确认。）

## 6. 验收标准总表（Acceptance Criteria）

| 编号 | 验收标准（可观察、可复验） | 关联 Task / IL | 验证方式（命令或检查点） | 自证结果 | 独立验收结果 |
|------|----------------------------|----------------|--------------------------|----------|--------------|
| AC-1 | 「插件 → 已安装」底部存在可折叠「外部托管插件」分组及目录输入/保存/重扫；npm 插件为空和非空时都挂载，筛选/排序重绘不丢目录草稿、不重建容器 | Task 2 / IL-08 | `sidecar-section.test.cjs` 对应测试名 | ✅ `sidecar-section` 空 npm 子用例与筛选重绘容器引用相等断言、4.2s 草稿保留断言通过 | ✅ 独立复验通过（核对 HEAD `b7f227c05a547e9cc1bff75523c17190c7005f4c`；附条件项 N1–N4 已在后续 `02fb13607` 等收口提交中清零） |
| AC-2 | 供应商页不再出现 Sidecar 插件管理大卡片；`index.html` 无 `sidecarHost`、`app.js` 无对应 `modDraw` 行，`TestCoreScriptBudget` 通过且 `app.js` codeBytes 不高于基线 | Task 2 / IL-08 | V2 + `git diff 9e3303a89..HEAD -- index.html app.js` | ✅ 测试断言 `index.html` 无 `#sidecarHost`、供应商页 `.sc-row` 为 0；`app.js`/`index.html` 各净删 1 行；`TestCoreScriptBudget` PASS | ✅ 独立复验通过（核对 HEAD `b7f227c05a547e9cc1bff75523c17190c7005f4c`；附条件项 N1–N4 已在后续 `02fb13607` 等收口提交中清零） |
| AC-3 | Sidecar 卡片对齐已安装卡片紧凑布局（详情收起高度 ≤96px），含名称、版本、对话/服务标签、单行状态摘要、`启动`/`停止`（含 `need_config`）、可用性正确的 🌐、`查看供应商 →`（点击跳供应商页并定位/高亮 `sp-` 行） | Task 3 / IL-08 | `sidecar-section.test.cjs` | ✅ `sidecar-section` 断言卡片高度 ≤96px、`v1.0`、`need_config` Stop、🌐 URL、`.sc-goto-provider` 点击后出现 `.row.provider[data-id="sp-hermes"].sc-flash` 全过 | ✅ 独立复验通过（核对 HEAD `b7f227c05a547e9cc1bff75523c17190c7005f4c`；附条件项 N1–N4 已在后续 `02fb13607` 等收口提交中清零） |
| AC-4 | `configEditable=false`（Program Files / readOnlyRoots）时私有配置区明确只读且不可提交，与后端 `SavePrivateConfig` 拒绝规则一致；`configEditable=true` 保存正常 | Task 1 & 3 / IL-08 | Go 测试 + `sidecar-section.test.cjs` | ✅ Go `TestPrivateConfigEditableMatchesSaveRefusal` + `sidecar-section` 对 `configEditable=false` 断言 `readOnly=true` 与保存按钮 disabled、可写行可编辑全过 | ✅ 独立复验通过（核对 HEAD `b7f227c05a547e9cc1bff75523c17190c7005f4c`；附条件项 N1–N4 已在后续 `02fb13607` 等收口提交中清零） |
| AC-5 | `POST /api/sidecar/models` 仅更新 bridge 自有 provider 的 `Models`/`NoModels`/`Match`，保持 `Chat/Key/Headers/Proxy/Routing/Fallback/手动 Off` 不变，非自有 provider 拒绝；已登记 CLI parity `notYet` | Task 1 / IL-08 | `sidecar_test.go` + V2 + V4 | ✅ `sidecarbridge/bridge_exposure_test.go` 与 `sidecar_test.go` `TestSidecarModelsRouteAndExposureFields`（含 409/404/400 与 403 中间件）及 V4 parity 全过 | ✅ 独立复验通过（核对 HEAD `b7f227c05a547e9cc1bff75523c17190c7005f4c`；附条件项 N1–N4 已在后续 `02fb13607` 等收口提交中清零） |
| AC-6 | 暴露模型面板支持勾选子集、搜索保勾选、全不选（`noModels=true`）、恢复默认（清 `noModels/match`）、`Match` 输入；保存后卡片显示有效暴露数 `exposedCount` 与上游过滤后总数；面板草稿不被 4s 轮询或折叠破坏 | Task 4 / IL-08 | `sidecar-unit.test.cjs` + `sidecar-section.test.cjs` | ✅ `buildExposurePayload` 单测与浏览器 `exposure` 子用例（子集、搜索保隐藏勾选、轮询/折叠保草稿、全不选、恢复默认、Match-only）全过 | ✅ 独立复验通过（核对 HEAD `b7f227c05a547e9cc1bff75523c17190c7005f4c`；附条件项 N1–N4 已在后续 `02fb13607` 等收口提交中清零） |
| AC-7 | 用户在 magpie 把某插件勾成 `noModels=true`（0 个模型）后，`bridge.Reconcile` 不把它改判为 `service`、不停 sidecar 进程、不触发 `turnOffOwned`（仅保留该 provider 已无对外模型）；重启换 token 后勾选仍保留 | Task 1 / IL-08 | Go 测试（`sidecar_test.go` / bridge 测试） | ✅ `TestBridgeModelExposureSelectNoneKeepsProcessChatAndOffUntouched` 与 `TestBridgeSetModelExposurePreservesFieldsAndSurvivesRotation` `-race` 全过 | ✅ 独立复验通过（核对 HEAD `b7f227c05a547e9cc1bff75523c17190c7005f4c`；附条件项 N1–N4 已在后续 `02fb13607` 等收口提交中清零） |
| AC-8 | 新可见字符串全部经 `t()` 并在 `i18n.js` 五种目标语言齐全、键全局唯一；i18n Go/JS 守卫通过 | Task 3 & 4 / IL-08 | V5 + V6 | ✅ 新 4 个键 × 5 语言补齐；`i18n-keys`/`i18n-en-no-cjk` 与定向 Go 翻译测试全过 | ✅ 独立复验通过（核对 HEAD `b7f227c05a547e9cc1bff75523c17190c7005f4c`；附条件项 N1–N4 已在后续 `02fb13607` 等收口提交中清零） |
| AC-9 | 不改 `provider.json` 顶层 `expose_all/exposed_models`、不启动真实 B 插件、不动 `movers`/`retiredBuiltins`/`provider.go`/`go.mod`/预算常量/`.gitignore`，工作区与提交边界干净 | 全部 / IL-08 | `git diff` 与 `git status` 审查 | ✅ 各 commit 显式 `git add` 对应文件，`git diff` 未触 `provider.json` 顶层字段/movers/预算常量/`go.mod`/`.gitignore`，工作区干净 | ✅ 独立复验通过（核对 HEAD `b7f227c05a547e9cc1bff75523c17190c7005f4c`；附条件项 N1–N4 已在后续 `02fb13607` 等收口提交中清零） |
| AC-10 | 阶段 1 通过后，在基于真实落地 commit 编写的阶段 2 计划中细化并完成：`sp-` 模型行来源标识与状态显示优化、`Chat`/`Key` 连接参数只读防手改、从模型源行反向跳回插件卡片高亮（属后续阶段验收口径，本阶段不提前标绿） | 后续阶段 / IL-08 | 下一阶段计划与验收 | 下一阶段处理 | 下一阶段处理 |

## 7. 风险与降级方案

- **主要风险 1（`plugininstalled.js` 重绘节点被替换）**：`replaceKeeping` 或 `fill()` 重建 DOM 若未把单例分组容器纳入保留列表，会导致切 npm 筛选时外部插件分组被移除或输入草稿丢失。→ 通过把模块级单例节点放进 `out` 并写「切换筛选/排序后草稿不变」测试锁死；`es.length==0` 提前 return 分支也必须走同一挂载。
- **主要风险 2（模型保存误覆盖用户字段或桥接误判 service）**：若直接复用 `/api/provider/save` 全表单序列化，可能把 `Proxy`/`Routing` 清空；若错误地按用户勾选后的 `p.Models` 判 service，会导致用户全不选时进程被关。→ 用专用窄接口 + 白名单字段更新 + `NoModels` 下进程与分类不变测试锁死。
- **主要风险 3（`Match` 计数口径偏差）**：`Match` 通配符动态匹配未来新拉到的模型，保存接口和 `exposedCount` 若简单只数 `p.Models` 会低估暴露数。→ 优先调用 `provider` 包现成的模型选择/匹配求值方法计算 `exposedModels`，没有合适导出方法时在 `provider` 中只读复用现有导出函数或写清有界求值口径并测试通配符用例。
- **降级 / 回滚方式**：各 Task 独立 commit，可单独 `git revert` Task 3/4 前端卡片提交回退到 Task 2 挂载版，或 `git revert` Task 2/3/4 整体恢复供应商页旧卡片；模型筛选接口默认值不修改任何存量 provider（只有用户主动点保存才写）。绝不靠删测试回退。

## 8. 交接提示词（可直接交给执行 AI）

```text
请完整执行阶段计划，不要只写方案或只完成一半后自行宣布完成。

【1. 基线】
- 仓库：D:\AI_Projects\magpie；工作分支：custom-dev；计划基线 commit：9e3303a8927d7c011f69e0338da645e75053a532（开始前先核对 git status 与 git log -1；若主会话已在基线后提交计划文档 commit，以分支最新干净 HEAD 为准并在记录里写明）。
- 阶段计划文件：D:\AI_Projects\magpie\docs\ai-framework\plans\2026-12-28-phase-sidecar-ui-and-model-exposure.md
- 关联 Issue-Log：IL-20261228-08（开始前先读 docs/issue-log/OPEN.md、docs/issue-log/2026-12-28.md 对应条目）。

【2. 本阶段要做】
- 「阶段开头：上阶段遗留」：无代码遗留（IL-20261228-04 为独立基线/环境问题保持待处理不动）。
- 按 Task 1 → Task 2 → Task 3 → Task 4 顺序：Task 1 后端 POST /api/sidecar/models 专用模型筛选保存与 exposedCount/configEditable 字段；Task 2 挂载迁入 plugininstalled.js（覆盖 npm 空/非空两分支与重绘单例复用）并撤掉供应商页卡片；Task 3 Qoder 风格紧凑卡片、分组折叠与只读保护、「查看供应商」跳转；Task 4 暴露模型筛选面板（勾选/搜索/全不选/恢复默认/Match）、5 语言 i18n 与子系统文档同步。全部小步先红后绿提交。

【3. 明确不做】
- 不写插件目录 provider.json 顶层 expose_all/exposed_models，不改 B/Program Files 文件，不启动真实 B 插件或停启本机 opencode2api 服务。
- 不提前实施阶段 2 的供应商行改名/编辑器锁定/反向跳回（AC-10 留待下一阶段验收）。
- 不改预算常量、go.mod/go.sum、movers/retiredBuiltins/Provider 字段、.gitignore/AGENTS.md/CLAUDE.md/LESSONS.md，不 push、不改 main。

【4. 工作方式】
- 先读 AGENTS.md、docs/code-standards.md、docs/subsystems/sidecar-plugins.md、docs/subsystems/provider-plugins.md（核对边界不动 movers）以及 docs/translating.md。
- 每个 Task 先写测试并跑出 FAIL 记录输出，再实现到 PASS；Go 一律 -mod=readonly + 临时 HOME（含 USERPROFILE）沙箱 + 固定原 GOPATH/GOMODCACHE/GOCACHE + GOPROXY=off；浏览器测试用 NODE_PATH='D:\Programs\LobsterAI\resources\SKILLs\pptx\node_modules' 与 PLAYWRIGHT_CHANNEL='msedge' 并加 --test-name-pattern='chromium'，不改 LOCALAPPDATA、不装 node_modules、不下载浏览器。
- commit 用 <area>: <plain behavior>，body 写验证命令、红→绿测试名和 `Issue-Log: IL-20261228-08`；只显式 git add 本任务文件，提交后核对 git show --stat HEAD。若测试断言调用了独立 provider 测试，注意同机不并行跑两套测试。

【5. 交卷（执行方自证）】
- 回填本计划 §5 验证矩阵实测结果与 §6 AC 表「自证结果」（AC-10 标「下一阶段处理」）；更新当日 issue-log IL-20261228-08 的改动文件、commit SHA 与真实验证摘要，当前状态改「待验收」，同步 docs/issue-log/OPEN.md 对应行。
- 汇报分支与 HEAD SHA、每 commit subject、运行命令与结果、未运行项（WebKit、全仓 go test 等）及原因；随后交由独立只读 phase-acceptor 验收，不自行宣布整阶段通过，也不擅自关闭跨两阶段的 IL-20261228-08（阶段 1 通过后保持未关闭，阶段 2 全过后再关闭）。
```

## 9. 验收记录（独立验收后由主会话回填）

### 第 1 轮独立复验（验收核对 HEAD `b7f227c05a547e9cc1bff75523c17190c7005f4c`，复跑时间 2026-12-28 16:18–16:23）

- **验收方角色**：全新独立只读子代理 `phase-acceptor`（未参与实现，未改任何文件或 git 状态，未停启任何 localhost 服务；临时 HOME 均清理，复跑前后工作区 `git status` 与 `go.mod/go.sum` diff 全空）。
- **独立复验结论**：**有条件通过**（AC-1～AC-9 主路径全 ✅；AC-10 属阶段 2 不计本次；条件项均为非阻塞的文案/文档/测试细节 N1–N4）。
- **独立复跑实测**（沙箱 + `GOPROXY=off` + `-mod=readonly` 串行）：
  - V1 `gofmt -l` 空；V2 GUI `-race` 定向 exit 0（`ok 1.758s`）；V3 两包 `-race` exit 0（`sidecarhost 9.728s`、`sidecarbridge 3.764s`）；V4 CLI parity exit 0（`ok 1.069s`）；定向 Go 翻译测试（2.350s）与 `internal/uilang`（1.210s）全 PASS；V6 node 守卫+单测 **21/21 PASS**（47.02s）；V7 浏览器测试 **6/6 PASS**（35.02s，实际内核为系统 Edge Chromium；验收方如实记录首次误给浏览器套临时 HOME 导致 Edge 启动失败一次，恢复原环境变量后重跑即 6/6 通过）；V8 相邻基线 **24/24 PASS**（71.13s）；V9 Linux vet exit 0。
  - V5 全包未重跑（避免重复花 8 分钟证明环境超时），改为单独复跑执行方报告的 4 个红测试（17.08s 内全部复现，确认与 Sidecar diff 无关）：两个分配预算基线红、`TestStateSaysGatewayMode`（Windows KnownFolder 检出真实 `~\.zcode` 配置）、`TestGatewayHeldByAContainer`（测试断言全过，仅 Windows TempDir 清理 `unlinkat ... magpie.exe Access is denied` 句柄延迟竞态）。验收方独立裁定：**V5 环境/基线限制不构成阶段 1 代码回归阻塞**；建议把 `TestGatewayHeldByAContainer` 证据补录进 `IL-20261228-04`（已照办）。
- **diff/红线审查结论**：4 个代码 commit 单目标无串提交，body 均带红→绿证据与 `Issue-Log:`；预算常量、`app.js`（净减 1 行）、`provider.go`、movers、`go.mod`、`.gitignore` 全零改动；`/api/sidecars` 不含 token；`PrivateConfigEditable` 与 `SavePrivateConfig` 共用同一函数；`NoModels` 全不选不影响 `chat` 分类和进程；模型面板草稿不被轮询/折叠破坏。

### 条件项 N1–N4 收尾记录（主会话闭环）

- 代码与测试修复 commit **`02fb136072172899a4dc86dc435cb15c8ccaa9f4`**（`sidecar: fix unowned error text and scroll to bridged row`）：
  - N1：`sidecar.js` 抽出导出 `errorTextKey`，`provider_not_owned` 改用专属 5 语言新键（`This model source is no longer owned by this Sidecar plugin; refresh and retry`），`bridge.go` 注释归位。红→绿：单测 `errorTextKey undefined` → 过；浏览器 409 实测旧代码显示 Program Files 只读原文 FAIL → 修后断言专属文案且不含 `Program Files` PASS。
  - N3/N4：`gotoSidecarProvider(p, ev)` 透传点击事件接入 `window.scrollOnPurpose(ev, 3000)` 并在 3s 观察窗口内定时 `scrollIntoView({ block: "nearest" })` 防止 `renderProviders` 还原 `scrollTop`。红→绿：420px 视口目标行初始在 `top: 587.8 bottom: 638.1` 屏外 FAIL → 修后滚入视口断言 PASS。同步去掉筛选按钮 `if` 软跳过改硬断言、修 `sidecar-section.test.cjs` 连写与末尾换行。
  - 复跑绿态：node 单测+i18n/nav 守卫 **22/22 PASS**；`sidecar-section` 浏览器 **7/7 PASS**（40.5s，Edge Chromium）；`sidecarbridge` `-race`（14.472s）与 GUI Sidecar/预算 `-race`（2.183s）PASS；`git diff --check` 干净。
- 文档条件项 N2 修复（与本回填同一纯文档 commit）：更新 `docs/subsystems/gui-shell.md` 为「插件 → 已安装」挂载说明；更新 `plans/README.md` 索引状态并新增阶段 2 草稿计划行；恢复本计划 §5 的 V2 行并去掉表格中空行；整理 `docs/issue-log/2026-12-28.md` IL-08 的关联计划描述、时间线顺序、双反引号与完整状态流转表。分组在 Installed 页的实际位置为底部（Bun footer 之后），符合 AC-1「底部存在」口径，特此说明对齐计划 Task 2 文字。