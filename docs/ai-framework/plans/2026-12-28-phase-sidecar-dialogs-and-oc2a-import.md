# 阶段计划：Sidecar 已安装卡片弹窗化与 opencode2api 自定义供应商导入

## 0. 元信息

- **目标（Goal）**：① 把「插件 → 已安装」Sidecar 卡片上内联展开的【编辑】（私有配置）与【暴露模型】改成居中 dialog 弹窗（对齐 40000 管理面弹窗：固定标题栏与底部操作区、正文滚动、`role="dialog"`/`aria-modal`），让卡片保持紧凑、模型选择不再拥挤；② 把 40000 opencode2api 管理面里的用户自定义供应商（`%APPDATA%\opencode2api-manager\config.json` 的 `providers` `type=custom` 条目）接入 magpie 现有「Import from other apps」导入流程，由用户勾选导入为 magpie 供应商。供应商页 Sidecar 插件区域保持现状不改（用户明确确认）。
- **运行分支**：`custom-dev`
- **基线 commit**：`3c7e8075a0e9c39600e1306c595837a796e3b922`
- **计划验收 HEAD**：`c165c021e11fcf9a8999a8cfbb0e168540530e98`（独立验收核对）；非阻塞项清零提交 `a6ac9d844`；收口留痕为本计划 §9 所在文档提交
- **关联 Issue-Log**：`IL-20261228-09`（Task 1：弹窗化）、`IL-20261228-10`（Task 2：opencode2api 自定义供应商导入）。关联已关闭 `IL-20261228-11`（定时任务/签到等兼容性咨询答复，无代码）；`IL-20261228-12`（OpenCode 菜单方向）处于**暂缓**，严禁纳入本阶段。`IL-20261228-04` 保持独立 `待处理`。
- **运行模式**：交互式（计划经用户确认后再实施；实施后独立 `phase-acceptor` 验收）
- **审查档位**：标准
- **计划状态**：已通过（独立验收「有条件通过」，C1–C4 已在 `a6ac9d844` 清零；2026-12-28 关闭）
- **创建日期**：2026-12-28 18:22 (Asia/Shanghai)

## 1. 阶段开头：上阶段遗留（硬性小节）

| 来源阶段 | 原验收编号 | 未通过项原文与原因 | 关联 IL | 处理 Task | 当前状态 |
|----------|------------|--------------------|---------|-----------|----------|
| 无（上一阶段 `IL-20261228-08` 已通过并关闭） | 无 | 无；`IL-20261228-04` 基线/环境测试红项独立跟踪，不属于本阶段缺陷 | `IL-20261228-04` | 无 | — |

## 2. 边界与红线（Global Constraints）

### 做什么
- **Task 1（IL-20261228-09）**：`internal/gui/assets/sidecar.js` 将两处面板改为居中 **dialog 弹窗**：
  - 【暴露模型】：标题 `插件显示名 · 暴露模型`，右上角 X 关闭；固定头部 + 可滚动模型清单 + 固定底部`保存/取消`；保留现有能力（搜索、勾选、全选、全不选、恢复插件默认、`gpt-*, claude-*` 通配符匹配、计数 `已选/总数`、禁用状态）；弹窗内模型清单可滚动高度明显大于原 220px（如 `min(52vh, 460px)` 或随视口自适应）。
  - 【编辑】：标题 `插件显示名 · provider_private_configs`，弹窗内 JSON textarea（等宽、行数随视口）、`只读` 提示（当 `configEditable=false` 时同现状禁用保存并显示提示）、`保存/取消`、错误信息显示在弹窗内。
  - 弹窗挂在卡片/列表之外的独立节点（建议 `document.body` 下 `.sc-modal`），4 秒后台轮询重绘 `.sc-list` 不会销毁弹窗与草稿；同一时刻只存在一个 Sidecar 弹窗；打开另一插件弹窗替换前一个未保存草稿应关闭旧弹窗（简单替换即可）；点击遮罩**不关闭**（对齐 40000 `Modal` 默认 `closeOnBackdrop=false`）；支持 Esc 关闭与 `role="dialog" aria-modal="true"`；关闭后焦点回到触发按钮（可做）。
  - 保留 `.sc-exp-*` / `.sc-editor` / `.sc-json` 等既有类名与语义选择器，便于测试与样式；卡片本身不再内联展示任何编辑/暴露面板。
  - 弹窗视觉对齐 40000 管理面 `src/components/Modal.tsx`：遮罩、白/主题卡片圆角、最大宽度约 722px、`max-height: 86vh`、卡片 flex 纵排、头部/底部 `flex: none`、中间正文 `overflow-y: auto`。样式可加在 `app.css` 或 `sidecar.js` 注入，保持与 magpie 主题变量一致（`--card`/`--line`/`--muted` 等），不得改预算常量。
- **Task 2（IL-20261228-10）**：新增 magpie「Import from other apps」的导入源 `opencode2api`：
  - 只读读取 `%APPDATA%\opencode2api-manager\config.json`（Go：`os.UserConfigDir()` + `opencode2api-manager/config.json`，Windows 下即 `%APPDATA%`；文件不存在 → 该源 `Found=false` 不报错）。仅解析 `providers[]` 中 `type=="custom"` 条目，不写该文件、不调用 40000 服务写接口、不读取 `custom_models/` 缓存（模型清单由 magpie 自身拉取）。
  - 字段映射（`params`）：
    - `protocol=="openai"` → `Chat=base_url`，`BaseAPI="chat"`；`"responses"` → `Responses=base_url`，`BaseAPI="responses"`；`"gemini"` → `Gemini=base_url`，`BaseAPI="gemini"`；`"anthropic"` → `Anthropic=base_url`，`BaseAPI="anthropic"`；未知协议 → `Skip` 原因说明。
    - `api_keys[]` → 去掉空值去重后：第一个非空 key 存 `Provider.Key`，其余按 `Provider.Keys`（`KeyAccount{Key: ...}`）保存为多 Key。
    - `allowed_models[]` 非空 → `Provider.Models`；为空（opencode2api 语义=全部暴露）→ 不设置 `Models/NoModels`（magpie 默认按上游列表）。
    - `key_strategy`：`round_robin` → `Routing="rotate"`；`failover` → `Routing="order"`；`health`/未知 → 留空（magpie 默认 smart）。`key_403_cooldown` 不迁移（magpie 自有冷却机制）。
    - `params.proxy` 非空 → `Provider.Proxy`；`use_proxy`/全局代理不迁移（由 magpie 自身全局代理设置接管），仅 `proxy` 为空时留空。
    - `enabled==false` → `Provider.Off=true`，并在 `AppImport.Off` 写明「Off in opencode2api」（导入弹窗默认不勾选，仍可手动勾选）。
    - `ID` 用原 `id`（经 `settle` 去重/撞名逻辑自动 `-2`/taken 处理）；`Name` 用原 `name`；`Ref="custom/"+id`；`From="opencode2api"`（禁用条目写 `opencode2api · off` 之类说明，文案走已有 `t()`/`Off` 显示）。
  - `appReaders` 新增 `{id:"opencode2api", name:"opencode2api", path: opencode2apiConfigPath, read: readOpenCode2API, asked:true}`（`asked:true`：只有用户打开导入弹窗才读取，Providers 页自动发现不碰该文件）。
  - `internal/gui/assets/importapps.js` 的 `appIcon` 映射 `opencode2api: "opencode.svg"`（复用现有官方图标，避免缺图）。
  - 复用 `internal/gui/importapps.go` 既有密钥掩码与 `POST /api/importapps` 服务端重读导入逻辑，不在页面暴露明文 key（`/api/importapps` 已 `Mask` Key 并清空 `Keys`）。
- 文档：更新 `docs/subsystems/sidecar-plugins.md`（弹窗行为与交互约定）、`docs/subsystems/providers-accounts.md`（新增 `opencode2api` 导入源与字段映射，注明只读与 `asked:true`）。

### 明确不做（Out of Scope）
- 不改「供应商 → Sidecar 插件」区域（`#sidecarHost`/bridge/`sp-` 行/只读连接/跳转等全部保持 IL-08 现状，用户明确「先保持这样吧」）。
- 不改 `Provider` 结构体字段（`internal/provider/provider.go`）、不动 `movers`/`migrate*.go`/上游插件机制；不新增 magpie 自有 Sidecar 类型以外的插件类型。
- 不改 `app.js`/`index.html` 或预算常量（`TestCoreScriptBudget` 常量零改动）；不把弹窗逻辑塞进 core script。
- 不启动/停止/修改任何真实 B 插件或本机运行中的 localhost 服务（40000/50080/40080/隔离测试实例以外的实例一律不碰）；不修改 `D:\Program Files\opencode2api\bin\providers` 或 `%APPDATA%\opencode2api-manager\config.json`；不执行真实导入（导入由用户界面操作；测试仅用临时 fixture）。
- 不实施 `IL-20261228-12`（OpenCode 菜单方向，暂缓）。

### 项目硬红线（默认继承，按本阶段补充）
- 遵守 `AGENTS.md`、`docs/code-standards.md`、`docs/translating.md`（新可见文案 5 语言 `zh`/`zh-TW`/`ja`/`de`/`ko` 并跑 `i18n-keys` 守卫）、`LESSONS.md`、`docs/subsystems/sidecar-plugins.md`、`docs/subsystems/providers-accounts.md`。
- 每个业务 Task 先写「旧实现必 FAIL」的新测试（编译通过后的真实断言 FAIL）再实现到 PASS。
- Go 测试 `-mod=readonly` + 临时 HOME（含 `USERPROFILE`，必要时 `APPDATA`）+ 固定原 `GOPATH/GOMODCACHE/GOCACHE` + `GOPROXY=off`；同机同一时间只跑一套测试；浏览器测试保持真实用户 HOME，只设 `NODE_PATH='D:\Programs\LobsterAI\resources\SKILLs\pptx\node_modules'` 与 `PLAYWRIGHT_CHANNEL='msedge'`，用 `--test-name-pattern=chromium`；不并行跑多套。
- 只显式 `git add` 指定文件；未经用户授权不 push、不改 `main`、不碰 `.gitignore`/上游文件（`AGENTS.md`/`CLAUDE.md`/`LESSONS.md`）。
- 不把真实 opencode2api `config.json`（含大量明文密钥）复制进仓库/测试/日志；fixture 只用脱敏假数据。

## 3. 现状基线与契约

- **基线测试现状**（基线 `3c7e8075a`，上一阶段收尾后）：Sidecar 相关 Node 单测与浏览器测试（`sidecar-unit`、`sidecar-section`、`sidecar-editor-lock`、i18n/nav 守卫）全绿；`go test -mod=readonly -tags nogui -race ./internal/sidecarhost/ ./internal/sidecarbridge/` 与 GUI 定向预算/路由守卫通过。`IL-20261228-04` 记录的本机环境/基线红项仍独立存在（全仓 `go test ./...` 与 `internal/gui` 全包不重跑，按既有口径如实记录）。
- **相关子系统参考**：`docs/subsystems/sidecar-plugins.md`（GUI 段：`.sc-editor`/`.sc-exp-panel` 在 `.sc-list` 之外由 4s 轮询保留草稿 — 本阶段把两者迁为弹窗并更新说明）、`docs/subsystems/providers-accounts.md`（导入其他应用供应商）、`docs/translating.md`。
- **相关源码基线**：
  - `internal/gui/assets/sidecar.js`：`buildSkeleton` 预建 `.sc-editor` 与 `.sc-exp-panel` 并 append 到 `body/card`；`openPrivateEditor(card,p)`、`toggleExposurePanel(card,p)`、`buildExposurePanelShell(card)`、`renderExposureItems(panel)`、`drawRows`。
  - 40000 弹窗参考：`D:\AI_Projects\opencode2api_guide\opencode2api_enhance\src\components\Modal.tsx`（overlay、`role="dialog"`、`aria-modal="true"`、默认 `closeOnBackdrop=false`、`max-h-[86vh]`、头部/正文/底部结构）与 `src/pages/CustomModelsPage.tsx` 的暴露模型弹窗（标题、搜索、全选/清零、`已勾选 N / M`、底部保存/取消）。
  - 导入框架：`internal/provider/importapps.go`（`appReaders`、`ImportSources`/`DiscoverSources`、`settle`、`ImportFromApps`、`readCCSwitch` 示例）、`internal/gui/importapps.go`（两个 GET、一个 POST、fingerprint）、`internal/gui/assets/importapps.js`（`appIcon`、tab/pick 渲染）。
  - `internal/provider/provider.go`：`Chat`/`Responses`/`Anthropic`/`Gemini`、`BaseAPI`、`Key`/`Keys`/`KeyName`、`Models`/`Match`/`NoModels`、`Routing`、`Proxy`、`Off`。
  - 真实配置只读核对（不复制明文）：`%APPDATA%\opencode2api-manager\config.json` 当前 `providers` 36 条全部 `type=custom`（9 启用/27 禁用）；只映射这 36 条；`providers[].params` 字段名为 `base_url/api_keys/allowed_models/protocol/key_strategy/key_403_cooldown/proxy/use_proxy`。

## 4. 功能 Task（有序、可测、可独立提交）

### Task 1：Sidecar「编辑」「暴露模型」居中 dialog 弹窗（IL-20261228-09）

- **状态**：已通过（commit `1e295991c`；C4 测试覆盖已在 `a6ac9d844` 补齐）
- **关联 Issue-Log**：`IL-20261228-09`
- **目标文件**：`internal/gui/assets/sidecar.js`、`internal/gui/assets/app.css`（或 sidecar 自注入样式）、`internal/gui/tests/sidecar-section.test.cjs`（及必要的辅助测试）、`docs/subsystems/sidecar-plugins.md`
- **行为契约**：
  - 点击运行中对话插件卡片的【暴露模型】按钮：出现覆盖全窗的遮罩 + 居中 dialog（`role="dialog"`、`aria-modal="true"`、可见标题含插件名与「暴露模型」、右上角关闭按钮）；卡片内不再出现内联 `.sc-exp-panel`（或内联面板始终隐藏不可见）。
  - 弹窗内：模型清单是可滚动区域（`max-height` ≥ 原 220px 且在 420px/720px 高视口内不溢出 dialog）、搜索框、全选/全不选/恢复插件默认、通配符输入框、`已选/总数`、底部固定的 `保存`/`取消` 按钮；所有既有保存 payload 与行为等价（`/api/sidecar/models` 调用参数不变）。
  - 点击【编辑】：出现居中 dialog，标题含插件名与 `provider_private_configs`，正文 JSON textarea；`configEditable=false` 时 `readOnly=true` 且保存禁用并显示只读提示；保存/取消/错误提示行为与现状等价（`/api/sidecar/config` 调用参数不变）。
  - 4 秒轮询更新数据时已打开的弹窗/草稿保持；Esc 关闭；点击遮罩不关闭；关闭后卡片恢复紧凑。
  - 新增文案（如需要）5 语言齐全；不改 `app.js`、`index.html`、预算常量；不新增后端路由。
- **步骤**：
  1. 在 `internal/gui/tests/sidecar-section.test.cjs` 写「旧实现必 FAIL」的浏览器断言（先确认：点开暴露模型/编辑后 `page.locator('.sc-modal [role="dialog"]')` 或约定结构不存在、或内联 `.sc-exp-panel`/`.sc-editor` 仍在卡片内可见）。
  2. 实现 dialog 结构与样式：把 `buildExposurePanelShell` 的节点改为挂到 `document.body` 的 `.sc-modal`（含遮罩 + dialog 卡 + 头部标题/X + 可滚动 body + 固定 footer），`openPrivateEditor` 同样打开编辑 dialog；`toggleExposurePanel` 负责开关与重置草稿；`drawRows`/`refreshSidecars` 不触碰弹窗节点；弹窗按 `role=dialog` 设置无障碍属性与 Esc 关闭；关闭时清理状态并把焦点还给触发按钮（可选但建议）。
  3. 跑 `node --test --test-name-pattern=chromium internal/gui/tests/sidecar-section.test.cjs`（`NODE_PATH` + `PLAYWRIGHT_CHANNEL=msedge`）与 `sidecar-unit.test.cjs` 转绿；检查卡片高度未膨胀、弹窗模型列表可滚动；同步 `sidecar-plugins.md`。
- **提交计划**：`gui: open sidecar edit and exposure dialogs from installed cards`

### Task 2：opencode2api 用户自定义供应商导入源（IL-20261228-10）

- **状态**：已通过（commits `10bb18ce0`、`6415581d6`；C1/C2 已在 `a6ac9d844` 补齐）
- **关联 Issue-Log**：`IL-20261228-10`
- **目标文件**：`internal/provider/importapps.go`（或新增 `internal/provider/import_opencode2api.go` 并注册进 `appReaders`）、新增 `internal/provider/import_opencode2api_test.go`、`internal/gui/assets/importapps.js`、`internal/gui/importapps.go`/测试（如需）、`docs/subsystems/providers-accounts.md`
- **行为契约**：
  - `provider.ImportSources()` 返回含 `opencode2api` 的源（当 `%APPDATA%\opencode2api-manager\config.json` 存在时 `Found=true` 并列出 `type=custom` 条目；不存在时 `Found=false`、`Items=[]`）。`DiscoverSources()` 不读取它（`asked=true`）。
  - 解析与映射遵循 §2 映射表：协议→对应 URL/BaseAPI；多 key → `Key` + `Keys`；`allowed_models`→`Models`；`key_strategy`→`Routing`；`proxy`→`Proxy`；`enabled=false`→`Off=true` + 导入弹窗备注；未知协议/无 key 等设为可读 `Skip` 原因，不崩溃。
  - `/api/importapps` 返回的 `provider.key` 与 `keys` 为掩码/清空（绝不回传明文）；勾选导入（`POST /api/importapps`）时服务端按 `Ref` 重读源文件再保存；写一次后原配置文件字节不变（只读测试）。
  - `importapps.js` 的导入弹窗能显示 `opencode2api` tab（图标复用 `opencode.svg`），可勾选新建/冲突处理沿用现有 `settle`/`ImportFromApps` 逻辑。
- **步骤**：
  1. 写 Go 测试（临时 HOME/临时配置文件 fixture，使用假 key 如 `sk-test-1`）：解析数与字段映射断言、多 key 映射、`allowed_models` 空/非空、`enabled=false` 标记、`ImportSources` 仅含 custom、`ImportSources` 不写源文件、`POST /api/importapps` 掩码（若在 gui 包加 handler 测试）。在旧实现上运行确认 FAIL。
  2. 实现 `opencode2apiPath`/`readOpenCode2API` 与 `appReaders` 注册，补 `appIcon` 映射与文档；可选触发 `scheme`/`Type` 解析细节按实际配置核对（`params` 类型为对象）。
  3. 跑 `go test -mod=readonly -tags nogui -race ./internal/provider -run 'Import|OpenCode2API' -count=1` 与 GUI 导入相关测试转绿；核对 `TestCoreScriptBudget`/`TestEveryRouteIsNamedForTheCLI` 不回归（本轮不改路由）；更新 `providers-accounts.md`。
- **提交计划**：`provider: import custom providers from opencode2api settings`

## 5. 验证矩阵（计划执行/验收时运行的命令）

> 环境纪律同上一阶段：Go 用 `-mod=readonly` + 临时 HOME/USERPROFILE 沙箱 + 固定原 GOPATH/GOMODCACHE/GOCACHE + `GOPROXY=off`；`-race` 保持默认 cgo 开启；浏览器测试设 `NODE_PATH` 与 `PLAYWRIGHT_CHANNEL=msedge`，不改 HOME/USERPROFILE/LOCALAPPDATA，`--test-name-pattern=chromium`。所有命令串行执行。

| # | 命令 | 目的 / 期望 | 实测结果（执行方填） |
|---|------|-------------|----------------------|
| V1 | `gofmt -l`（本阶段改动 Go 文件） | 无输出 | 通过：4 个 Go 文件无输出 |
| V2 | Sandbox `go test -mod=readonly -tags nogui -race ./internal/provider -run 'Import|OpenCode2API' -count=1 -timeout=180s` | 新导入源解析/映射/多 key/禁用标记/不写源文件全过 | 通过：`ok github.com/yetone/magpie/internal/provider 12.848s` |
| V3 | Sandbox `go test -mod=readonly -tags nogui -race ./internal/gui -run 'Import|OpenCode2API|Sidecar|TestCoreScriptBudget|TestEveryRouteIsNamedForTheCLI' -count=1 -timeout=240s` | GUI 导入、Sidecar、预算与路由守卫全过 | 通过：`ok github.com/yetone/magpie/internal/gui 16.747s`（原命令 `-run` 漏掉 `TestOpenCode2APIWaitsForPickerAndMasksKeys`，已由验收方单独补跑 PASS，并将模式补入 `OpenCode2API` 后复跑通过） |
| V4 | Sandbox `go test -mod=readonly ./internal/cli -run 'TestEveryRouteHasACommandOrIsNamed' -count=1 -timeout=60s` | CLI parity 守卫全过 | 通过：`ok github.com/yetone/magpie/internal/cli 1.229s`（同时带 `-tags nogui` 跑 `TestEveryRouteHasACommandOrIsNamed|TestEveryRouteIsNamedForTheCLI`） |
| V5 | `node --test internal/gui/tests/sidecar-unit.test.cjs internal/gui/tests/i18n-keys.test.cjs internal/gui/tests/i18n-en-no-cjk.test.cjs internal/gui/tests/nav-timeout.test.cjs internal/gui/tests/page-going.test.cjs` | 纯逻辑与 i18n/nav 守卫全过 | 通过：24/24 pass（62.8s） |
| V6 | `node --test --test-name-pattern=chromium internal/gui/tests/sidecar-section.test.cjs`（`NODE_PATH` + `PLAYWRIGHT_CHANNEL=msedge`） | 弹窗结构、滚动、保存/取消/Esc、取消勾选/搜索/通配符、4s 轮询不丢草稿、只读配置全过 | 通过：7/7 pass（55.9s；含标题、编辑弹窗 Esc/遮罩/4s 轮询保草稿断言）；另运行新增 `import-opencode2api.test.cjs` 12/12 pass（6 语言 en/zh/zh-TW/ja/de/ko × 2 宽度） |
| V7 | `GOOS=linux CGO_ENABLED=0 go vet -mod=readonly -tags nogui ./internal/gui ./internal/provider` | 跨平台 vet 通过 | 通过：无输出 |
| V8 | `git diff --check` + `git diff --stat` 红线核对 | 无空白错误；`provider.go`、`app.js`、`index.html`、预算常量、`go.mod/go.sum` 零改动 | 通过：`git status --porcelain` 为空、`git diff --check` 无输出、红线文件均 unchanged、工作区干净 |

（全仓 `go test ./...` 与 `internal/gui` 全包沿用 `IL-20261228-04` 记录的本机环境/基线限制不重跑；受影响包定向 `-race` 与全部相关守卫已覆盖。）

## 6. 验收标准总表（Acceptance Criteria）

| 编号 | 验收标准（可观察、可复验） | 关联 Task / IL | 验证方式（命令或检查点） | 自证结果 | 独立验收结果 |
|------|----------------------------|----------------|--------------------------|----------|--------------|
| AC-1 | 插件→已安装点击【暴露模型】弹出居中 dialog（`role="dialog"`、`aria-modal="true"`、标题含插件名/暴露模型、右上角关闭），卡片内不再内联展示暴露面板；模型清单在独立滚动区（高度大于原 220px 且不溢出弹窗），搜索/全选/全不选/恢复默认/通配符/保存 payload 与旧行为一致 | Task 1 / IL-09 | V6 浏览器断言 | 通过：`1e295991c`，V6 7/7 pass | ✅ 通过（独立验收：V6 7/7） |
| AC-2 | 点击【编辑】弹出居中 dialog（标题含插件名与 `provider_private_configs`），JSON 编辑区可编辑/`configEditable=false` 只读禁用保存并提示；保存/取消/错误显示等价现状；Esc 关闭、遮罩点击不关闭、4s 轮询不销毁打开弹窗与草稿 | Task 1 / IL-09 | V6 浏览器断言 | 通过：`1e295991c`，V6 7/7 pass（标题、只读/可写、保存/关闭、Esc/遮罩、4s 轮询保草稿均覆盖；验收补充项 C4 已在清零提交补齐） | ✅ 通过（独立验收：Esc/遮罩/4s 轮询等；C4 清零后覆盖完整） |
| AC-3 | `ImportSources()` 出现 `opencode2api` 源（`asked=true` 不参与 discovery），读取 `%APPDATA%\opencode2api-manager\config.json` 的 `custom` 条目并按映射表生成 magpie Provider（协议 URL/BaseAPI、多 Key、Models、Routing、Proxy、Off）；缺失文件 `Found=false` 不报错；未知协议可读 Skip | Task 2 / IL-10 | V2 Go 测试 | 通过：`10bb18ce0`，V2 `ok`（12.848s） | ✅ 通过（独立验收：V2 -race ok 12.667s） |
| AC-4 | `/api/importapps` 输出中 `opencode2api` 条目密钥已掩码/清空；POST 导入时服务端按 Ref 重读配置；测试过程中源文件字节未变；导入弹窗 tab 显示图标且可正常勾选导入 | Task 2 / IL-10 | V2/V3 Go 测试 + V6（若加页面断言） | 通过：V2/V3 `ok`；`import-opencode2api.test.cjs` 12/12 pass（6 语言 × 2 宽度，图标/勾选/off 未勾选/跳过禁用/picks） | ✅ 通过（独立验收：GUI 测试 2/2、导入弹窗 10/10；C2 清零后 12/12） |
| AC-5 | 两侧既有测试不回归：`sidecar-unit`/i18n/nav 守卫、`sidecar-section` 全部旧行为、预算/路由守卫、CLI parity 全过；「供应商→Sidecar 插件」区域无 diff；`app.js`/`index.html`/`provider.go`/预算常量/`go.mod`/`.gitignore` 无改动；相关文档同步 | Task 1+2 | V1–V8 | 通过：V1–V8 全过，红线文件零改动，文档已同步 | ✅ 通过（独立验收：V1–V8 全过，红线文件零改动） |

## 7. 风险与降级方案

- **弹窗被轮询/重绘销毁**：弹窗节点挂在 `document.body` 下独立容器，不在 `#sidecarInstalledHost` 的 `replaceKeeping` 子树内；`drawRows` 只重画 `.sc-list`，不关闭弹窗；若正在查看的插件被移除则安全关闭。
- **z-index/遮罩与官方 `#modal` 冲突**：使用独立 `.sc-modal` 类与固定定位，避免复用 `#modal` 单例（app.js 的编辑弹窗仍用它）；z-index 不低于 `.modal`（20）且仅在 Sidecar 弹窗打开期间存在，关闭即移除。
- **焦点/键盘可访问性**：`role="dialog"`、`aria-modal="true"`、Esc 监听只绑定到当前打开的弹窗节点/一次性 keydown；容器关闭时移除监听避免泄漏。
- **opencode2api 配置格式漂移**：解析器对未知 `protocol`/缺失 `params` 字段容错（跳过并说明原因），不因一条坏数据失败；只用标准库 `encoding/json`，不写源文件。
- **真实密钥泄露**：测试只用假 key；handler 继续走 `Mask`/清 Keys；不把真实 `config.json` 复制进仓库；提交前 `git status`/grep 核对无真实 key 字符串。
- **降级/回滚**：Task 1、Task 2 各自独立 commit，可单独 `git revert`；弹窗保留原 API 与 DOM 语义，回退只影响 UI 展示方式；导入源注册是 `appReaders` 一条表项 + 新文件，回退不影响其他导入源。

## 8. 交接提示词（可直接交给执行 AI）

```text
请完整执行阶段计划，不要只写方案或只完成一半后自行宣布完成。

【1. 基线】
- 仓库：D:\AI_Projects\magpie；工作分支：custom-dev；计划基线 commit：3c7e8075a0e9c39600e1306c595837a796e3b922（开始前先核对 git status 与 git log -1）。
- 阶段计划文件：D:\AI_Projects\magpie\docs\ai-framework\plans\2026-12-28-phase-sidecar-dialogs-and-oc2a-import.md
- 关联 Issue-Log：IL-20261228-09、IL-20261228-10（开始前先读 docs/issue-log/OPEN.md 及 docs/issue-log/2026-12-28.md 对应条目；IL-20261228-12 为暂缓严禁实施）。

【2. 本阶段要做】
- Task 1：internal/gui/assets/sidecar.js 把「插件→已安装」Sidecar 卡片的【编辑】与【暴露模型】从内联面板改为居中 dialog 弹窗（对齐 40000 Modal.tsx 观感：遮罩+居中卡片 max-width~722px/max-height 86vh、固定头尾、正文滚动、role=dialog aria-modal=true、Esc 关闭、点遮罩不关），保留搜索/全选/全不选/恢复默认/通配符/保存 payload/只读配置禁用保存/4s 轮询不丢草稿；卡片恢复紧凑；不改 app.js/index.html/预算常量/后端接口。
- Task 2：internal/provider/importapps.go 新增 opencode2api 导入源（新文件 import_opencode2api.go），只读解析 %APPDATA%\opencode2api-manager\config.json 的 providers[type=custom]（36 条），按计划 §2 映射为 AppImport/Provider（protocol→URL+BaseAPI、多 key、allowed_models→Models、key_strategy→Routing、proxy→Proxy、enabled=false→Off）、appReaders 注册 asked=true、importapps.js 图标映射、复用 /api/importapps 掩码与 POST 重读；测试只用脱敏 fixture，绝不复制真实密钥。

【3. 明确不做】
- 不改「供应商→Sidecar 插件」区域；不改 Provider 结构体/movers；不改 app.js/index.html/预算常量；不启动/停止/修改任何真实 B 插件或本机运行中 localhost 服务；不修改 %APPDATA%\opencode2api-manager\config.json 或 D:\Program Files\opencode2api 下任何文件；不实施 IL-20261228-12。

【4. 工作方式】
- 先读 AGENTS.md、docs/code-standards.md、docs/translating.md、docs/subsystems/sidecar-plugins.md、docs/subsystems/providers-accounts.md 与 LESSONS.md 相关条。
- 严格按 Task 顺序小步实施；每个业务改动先跑出旧实现 FAIL 的红测再实现到 PASS；测试用临时 HOME 沙箱与 GOPROXY=off/-mod=readonly，浏览器测试只设 NODE_PATH/PLAYWRIGHT_CHANNEL=msedge 且不改 HOME/USERPROFILE/LOCALAPPDATA，`--test-name-pattern=chromium`；同机串行跑测试。
- commit 用 `<area>: <plain behavior>`，body 写明验证命令、失败测试证据与 `Issue-Log: IL-...`；只显式 git add 指定文件；不 push、不改 main。

【5. 交卷（执行方自证）】
- 回填本计划 Task 勾选、验证矩阵 V1–V8 实测结果与 AC 表「自证结果」。
- 更新当日 issue-log：写清改动文件、commit SHA、真实验证输出摘要，状态改「待验收」，并同步 docs/issue-log/OPEN.md。
- 汇报时给出：分支与 HEAD SHA、每个 commit 的 subject、运行过的命令与结果、未运行项及原因。随后等待独立验收（不要自己宣布整阶段已通过）。
```

## 9. 验收记录（独立验收后由主会话回填）

- **验收日期 / 验收方角色**：2026-12-28 21:41–21:55 (Asia/Shanghai) / 独立只读 `phase-acceptor`（子智能体）
- **验收核对的 HEAD SHA**：`c165c021e11fcf9a8999a8cfbb0e168540530e98`
- **独立验收结论**：**有条件通过**（Task 1 / Task 2 主路径与 AC-1～AC-5 全部有独立复跑证据通过，未触碰红线文件，工作区复跑前后干净；剩余 C1–C4 为计划表述/测试覆盖非阻塞项，无需改产品代码）
- **四段报告**（摘要）：
  1. **基线**：仓库 `D:\AI_Projects\magpie`，分支 `custom-dev`；实际验收 HEAD 与调用方期望 SHA 一致；`main` 未动；基线 `3c7e8075a` 为 HEAD 的第 4 个祖先；复跑前后 `git status --porcelain` 均空。
  2. **对照表**：AC-1 ✅（V6 7/7 pass）；AC-2 ✅（编辑器只读/可写、Esc/遮罩/4s 轮询保草稿；C4 指出标题与部分交互未断言）；AC-3 ✅（V2 `-race` `ok` 12.667s）；AC-4 ✅（GUI 掩码测试单独 PASS、导入弹窗 10/10、源文件只读/服务端重读）；AC-5 ✅（V1–V8 通过，`provider.go`/`app.js`/`index.html`/`go.mod`/`go.sum`/`.gitignore`/movers 零改动，文档与 5 语言 i18n 同步）；commit 拆分与红线扫描无异常，无真实密钥。
  3. **结论**：**有条件通过**；主路径与 AC 全过、无阻塞问题，C1–C4 为非阻塞计划表述/测试覆盖项。
  4. **下一步**：`IL-20261228-09`、`IL-20261228-10` 待 C1–C4 清零后关闭；`IL-20261228-12` 保持暂缓；`IL-20261228-04` 保持待处理；最小修复为补 V3 模式、补 `ko`、断言弹窗标题与编辑弹窗交互/轮询、更新验收 HEAD。
- **非阻塞项清零记录**（提交 `a6ac9d844` 与本节收口提交）：
  - C1（V3 `-run` 漏 `TestOpenCode2APIWaitsForPickerAndMasksKeys`）：已把 `OpenCode2API` 加入 V3 模式并复跑 `ok 16.747s`。
  - C2（导入弹窗测试缺 `ko`）：已补 `ko`，`import-opencode2api.test.cjs` 12/12 pass（6 语言 × 2 宽度）。
  - C3（§0 验收 HEAD 仍写 `6415581d6`）：已更新为实际验收核对 HEAD、清零提交与本收口提交。
  - C4（编辑弹窗 Esc/遮罩/4s 轮询/标题未断言）：已补 `.sc-exp-title` 与 `.sc-ed-title` 文案断言、编辑弹窗 4.2s 轮询保草稿、遮罩不关与 Esc 关闭；复跑 `sidecar-section.test.cjs` 7/7 pass。
- **关联 Issue-Log 处理结果**：`IL-20261228-09`、`IL-20261228-10` 已于 2026-12-28 关闭并从 `docs/issue-log/OPEN.md` 移除；`IL-20261228-12` 保持暂缓；`IL-20261228-04` 保持待处理。
