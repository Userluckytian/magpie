# 阶段计划：Sidecar MVP 验收条件项清理与独立复验（遗留优先）

## 0. 元信息

- **目标（Goal）**：集中修复上一阶段独立验收发现的 4 个条件项缺陷（C1–C4），完成红→绿测试与 `-race` 并发回归、Chromium 回归，再经独立 `phase-acceptor` 复验通过后关闭 `IL-20261228-03`。
- **运行分支**：`custom-dev`
- **基线 commit**：`701a2f0c9e597aa1e9974a9efd56eec2b92474bf`（代码语义基线；实施前分支实际 HEAD 为 `0208cec278e2a7161e5d429953169dafcbc6901e`，两者仅隔 1 个纯文档回填 commit）
- **计划验收 HEAD**：`77938f05eca973c4248b61da148e22696d8d7a1f`（独立复验核对 HEAD；代码语义 HEAD 为 `dfa5b2ca1d7e35b80ccdb23badf6f3a9e9cdacaa`，两者之间仅 1 个纯 Markdown 回填 commit，复验核对 `dfa5b2ca1..HEAD` 代码差异为 0）
- **关联 Issue-Log**：`IL-20261228-03`（链接：[../../issue-log/2026-12-28.md#il-20261228-03](../../issue-log/2026-12-28.md#il-20261228-03)）；`IL-20261228-04`（环境/基线测试红项，**不在本阶段修复范围**，仅交叉引用）
- **运行模式**：**交互式**（本计划经用户确认后才实施；复验通过后向用户汇报并请求人工真实插件联调授权）
- **审查档位**：**标准**（先红后绿测试 + `-race` 专项 + 独立 `phase-acceptor` 复验）
- **计划状态**：已通过（独立 phase-acceptor 复验结论「通过」，上阶段条件项 C1–C4 与可选 C5① 全部闭环，`IL-20261228-03` 已关闭）
- **创建日期**：2026-12-28 13:56 (Asia/Shanghai)

## 1. 阶段开头：上阶段遗留（硬性小节）

来源：阶段 1 计划 `2026-12-28-phase-sidecar-host-mvp.md` 的独立 `phase-acceptor` 验收结论「**有条件通过**」（验收核对 HEAD `701a2f0c9e597aa1e9974a9efd56eec2b92474bf`，AC-1～AC-11 ✅、AC-12 ⚠️、AC-13 ✅ 附边界说明）。

以下 **C1–C4 为上一阶段条件项原文（等义完整保留，含验收方最小修复建议）**，是本阶段最优先处理项；全部回归通过并经独立复验前，**不推进任何新功能**（用户明确批准拆分除外）：

| 编号 | 未通过项原文（严重度） | 关联 IL / AC | 本阶段 Task | 当前状态 |
|------|------------------------|--------------|-------------|----------|
| C1 | 「`internal/sidecarhost/manager.go:380-382` `persistSetting` 在 `SaveConfig` 返回错误时未执行 `m.cfgMu.Unlock()`，一旦 `sidecar.json` 写盘失败会永久占住 `cfgMu`，后续 `Start`/`Stop`/`SetDir`/`Close` 全部死锁。」（中等，P1）<br>最小修复建议：内层闭包 + `defer m.cfgMu.Unlock()` 确保所有 return 路径释放 `cfgMu`，`m.mu` 在 `cfgMu` 释放后再获取；补测试「`SaveConfig` 失败后紧接着调用 `Stop`/`Start` 在超时内返回且不阻塞」。 | `IL-20261228-03` / AC-4 锁纪律 | Task 1 | 已修复并复验通过 |
| C2 | 「`internal/sidecarhost/manager.go:437,447`（及 454 行 `it.forceKind`）在 `m.mu` 外读取 `it.m`，而生产配置 `ScanInterval=3s`（`internal/gui/sidecar.go:61`）触发 `Rescan` 在 `m.mu` 下写 `it.m = mf`（`manager.go:283`），构成真实数据竞争；现有测试 `ScanInterval: 0` 未覆盖并发 `Rescan`+`Start`。」（中等，P1）<br>最小修复建议：在 `Start` 开头持 `m.mu` 拷贝 `man := it.m`、`forceKind := it.forceKind` 到局部变量，预检、`FindExternal`、`persistSetting` 与 `setIdleConflict` 全程使用快照（同时排查 `Start` 路径所有 `it.m`/`it.forceKind` 在锁外的裸读）；补并发 `Rescan`+`Start`/`Stop` 的非零 `ScanInterval` `-race` 测试。 | `IL-20261228-03` / AC-4 | Task 1 | 已修复并复验通过 |
| C3 | 「`internal/sidecarhost/manager.go:251` `SetDir` 无条件调用 `m.stopAllRunning(ctx)`，即使用户保存的是与当前完全相同的 `pluginsDir`（`changed == false`）也会停掉所有正在运行的 sidecar 并把 `enabledByUser` 持久化为 `false`。」（中等，P2）<br>最小修复建议：仅在目录发生变化（`changed`）或清目录（`clean == ""`）时停止旧实例；同目录仅 `Rescan()` 刷新清单；补「运行中再次 `SetDir` 为同一路径，PID 不变且不 respawn、`enabledByUser` 不变」测试。 | `IL-20261228-03` / 目录设置语义 | Task 2 | 已修复并复验通过 |
| C4 | 「`internal/gui/assets/sidecar.js:212` 把 `need_config` 归入 `p.state !== "running" && p.state !== "starting"` 分支，渲染『启动』按钮而非『停止』；但 `need_config` 下子进程仍存活且 `wantRun=true`，点『启动』幂等无效，用户无法在行内单独停止该实例。」（中等偏低，P2）<br>最小修复建议：导出纯函数 `isActiveState(state)`（`running`/`starting`/`need_config` 均为 true）并让按钮分支用它判断，`need_config` 行显示「停止」调 `/api/sidecar/stop`；补 `sidecar-unit.test.cjs` 和 Chromium `sidecar-section.test.cjs` 覆盖按钮类型与停止请求。 | `IL-20261228-03` / AC-12 | Task 3 | 已修复并复验通过 |

### 非阻塞附记（原验收 C5 / C6 裁决记录）

- **C5②（模型列表拉取失败重试间隔）**：原计划写「0/5/15/30s 或 5s 有限重试」，实现为 `Bridge.Run` 每 **15s 周期重试 + `Notify()` 事件触发**。验收方裁决：**属可接受的常驻周期重试实现，非缺陷，不要求改代码**（计划此处即为正式表述对齐记录，不再写 0/5/15/30s）。
- **C5①（低优先级 P3，可选顺手项，不作为复验阻塞条件）**：`PrivatePorts` 目前只合并 `panel_port` 与 `require_ports`，未并入 `panel_url` 的显式端口；若做，可在 Task 4 独立小 commit 补 `panel_url` 显式端口解析并入 `PrivatePorts`（同时 `normalizeLoopbackRoot` 要求 `panel_url` 必须显式带端口），同步更新 `sidecar-plugins.md` 端口预检说明；不做则保持 P3 后续打磨并在验收记录写明未做原因。
- **C6（低优先级 P3，纯观察项，本阶段明确不改）**：`Bridge.Reconcile` 持 `b.mu` 串行拉取多插件 `/v1/models` 及每 15s 对未变化 provider 调 `provider.Save`（底层 `sameStored` 已避免落盘，仅缓存失效开销）属非阻塞性能打磨；本阶段不扩大范围重构 `b.mu` 锁结构。`Manager.Close` 将实例持久化为 `enabledByUser=false` 与「重启不自动拉起」语义一致，文档已写明。

### 环境/基线测试与待人工项（关联 `IL-20261228-04`，不属于 C1–C4 代码条件项）

- AC-12 中默认 GUI 标签 `go test -mod=readonly ./internal/gui ./internal/uilang` 的 `internal/gui` 整包在本机无 symlink 特权、窗口可见性与 900s 超时未全绿（`internal/uilang` 已由验收方独立补跑 PASS）；V7 全仓非全绿（日志对应提交 `6578983c3`，其中点名 sidecar 的 2 条 HTTP 守卫已在 `08a82002f` 修复并在 `701a2f0c9` 复验 exit 0）。上述环境/基线红由 **`IL-20261228-04`（保持 `待处理` 留在 `OPEN.md`）** 独立跟踪，本阶段不修改任何无关测试代码。
- 待人工 / 未运行验证项（如实记录，不写失败也不写已测）：① WebKit（本机未安装浏览器）；② **真实 B 插件在 magpie 桌面从 C 受控接管与真实管理面板联调**（须待用户确认并先停 C 侧对应插件后人工执行，优先选 `hermes` + 1 个动态 `panel=="sidecar"` 插件验证 chat 桥接、`autoOff` 恢复与 🌐 打开面板）。

## 2. 边界与红线（Global Constraints）

- **一次只修验收列出的条件项**：不夹带新功能、不重构无关模块、不改 `IL-20261228-04` 所列的任何基线/环境测试文件、不修 `provider-find.test.cjs`、不改上游 `Provider` 字段或预算常量。
- 遵守 [AGENTS.md](../../../AGENTS.md)、[LESSONS.md](../../../LESSONS.md)、[docs/code-standards.md](../../code-standards.md) 与 [阶段工作流规范](../phased-plan-driven.md)；先红后绿（每个修复先有「可编译、断言 FAIL 或 `-race` 检出 DATA RACE / 超时断言 FAIL」的真实红测试记录，再实现到 PASS）。
- 所有 `go test` / `go vet` 加 `-mod=readonly`，在临时 `HOME`/`USERPROFILE` + 固定 `GOPATH`/`GOMODCACHE`/`GOCACHE` 沙箱中运行，测试全程不触碰真实 `~/.config/magpie` 或 `D:\Program Files`。
- 运行 C1–C4 修复验证时不触碰任何正在运行的 localhost 服务、C 配置或 B 下真实插件；自动测试只用 `t.TempDir()` 与自建假 sidecar 二进制；未经授权不 push、不改 `main`。
- 前端改动依旧走 `t()`（不新增英文 key，复用已有 `Stop`/`Start` 键），`app.js` 与预算常量零改动；commit 格式 `scope: plain behavior`、body 写命令/结果与 `Issue-Log: IL-20261228-03`（及独立小 commit 对应范围）。

## 3. 现状基线与代码锚点

- 当前分支 `custom-dev`，HEAD `701a2f0c9e597aa1e9974a9efd56eec2b92474bf`，工作区干净（本计划回填 docs commit 后 HEAD 前移一个 docs commit，实施开始时记录实际 HEAD）。
- 已核对属实的问题位置：
  - `internal/sidecarhost/manager.go:364-394` `persistSetting`：`m.cfgMu.Lock()` 后在 L380 `SaveConfig` 出错直接 `return err` 漏 `Unlock`。
  - `internal/sidecarhost/manager.go:437`（`PrivatePorts(it.m)`）、`447`（`FindExternal(it.m)`）、`454`（`persistSetting(..., it.forceKind)`）在 `m.mu` 解锁后裸读 `it.m`/`it.forceKind`；另外 `setIdleConflict` 在锁外调用 `persistSetting(it.id, false, it.forceKind)` 也读了 `it.forceKind`，一并纳入快照/锁内拷贝检查。
  - `internal/sidecarhost/manager.go:245-263` `SetDir`：`changed` 计算后 L251 无条件 `m.stopAllRunning(ctx)`（内部还会把 `EnabledByUser` 持久化为 false）。
  - `internal/gui/assets/sidecar.js`：`drawRows` 中按钮分支 `p.state !== "running" && p.state !== "starting"`（`need_config` 被错误归入 Start 分支）。

## 4. 功能 Task

### Task 1：修复 C1（写盘失败锁泄漏）与 C2（并发 Rescan/Start 数据竞争）

- **关联 Issue-Log**：`IL-20261228-03`
- **目标文件**：`internal/sidecarhost/manager.go`、`internal/sidecarhost/types.go`（仅给 `Deps` 增加可选注入 seam `SaveConfig func(string, Config) error`，nil 时默认用包级 `SaveConfig`）、`internal/sidecarhost/manager_test.go`
- **红测试步骤（先做，必须跑出真实失败再实现）**：
  1. **C1 写盘失败不死锁测试** `TestManagerConfigSaveFailureDoesNotDeadlock`：
     - 新增 `Deps.SaveConfig` 注入缝（测试先写好调用处代码与最小 seam 桩字段——为保证红测试不是编译错，先给 `Deps` 加 `SaveConfig` 字段但生产 `persistSetting` 暂时仍用包级 `SaveConfig` 或在测试中通过真实只读失败路径触发 `SaveConfig` 失败：**首选注入 `Deps.SaveConfig` 并在首次启动成功后第二次调用返回 `errors.New("disk write failed")`**；为使桩代码先可编译，先在 `types.go` 加字段并在 `manager.go` 用一个最小 helper 引用它，再写测试让行为断言失败）。
     - 测试流程：第 1 次启动/持久化成功后 `Stop`（或直接让 `SaveConfig` 第 1 次返回失败），随后在第 1 次 `SaveConfig` 返回错误的路径之后，用 goroutine 调 `m.Stop(ctx, id)` 和 `m.Start(ctx, id)`（确保再次触发 `persistSetting`），`select` 断言 **2 秒内返回**；若 `cfgMu` 泄漏锁未释放，`select` 超时断言失败（真实行为红，带 `FAIL` 行）。同时测 `SetDir` 的 `SaveConfig` 失败分支已正确释放锁（`SetDir` L239-241 本就有 Unlock，用测试一并锁定不回归）。
  2. **C2 并发竞争测试** `TestManagerConcurrentRescanAndStartRace`：
     - `Deps.ScanInterval` 设为 `5*time.Millisecond` 启动后台扫描 ticker，同时在测试里再起 4 个 goroutine 直接高频调用 `m.Rescan()`，另外 2 个 goroutine 循环对若干假插件 `id` 调用 `Start` / `Stop`（插件根目录放 2–3 个临时假 sidecar exe 副本），运行约 300ms 后统一 `Close` 并确认所有子进程退出（`t.Cleanup` 兜底）。
     - 在未修复 `it.m` 锁外读时，运行 `go test -mod=readonly -race ./internal/sidecarhost/ -run 'TestManagerConcurrentRescanAndStartRace|TestManagerConfigSaveFailureDoesNotDeadlock' -count=1` 应被 `-race` 检出 **WARNING: DATA RACE**（或 C1 死锁超时断言 FAIL）——**把 `-race` 输出的 `DATA RACE` 关键栈行与测试名原样记入 commit body 作为真实红证据**。
- **实现修复**：
  1. C1：`persistSetting` 内层闭包执行 `m.cfgMu.Lock(); defer m.cfgMu.Unlock()`（内部使用注入的 `m.saveConfig` 函数或 `SaveConfig` 默认），闭包返回错误后先判断 `if err != nil { return err }`，**之后才获取 `m.mu`** 更新 `m.settings`/`it` 字段——任何路径都不会漏解锁，也绝不形成 `cfgMu` 与 `m.mu` 嵌套。
  2. C2：在 `Start` 持 `m.mu` 的首段同时拷贝 `man := it.m`、`forceKind := it.forceKind` 局部快照；端口预检（`PrivatePorts(man)`）、外部进程检测（`FindExternal(man)`）、持久化（`persistSetting(id, true, forceKind)`）和 `setIdleConflict`（其内部如需 `forceKind` 在 `m.mu` 内先拷贝局部变量再解锁）全部改用局部快照，消除 `Start` 路径对 `it.m`/`it.forceKind` 的锁外访问。
- **绿验证**：上述两个新测试在 `-race` 下 `-count=3` 全过，且整个 `internal/sidecarhost` 包 `-race` 全过。
- **提交计划**：subject `sidecar: fix settings lock leak and rescan data race`（一个修复主题；若 C1/C2 分两个 commit 更清晰也可各自独立小 commit，每个 commit 各自带对应红测试证据）。body 写真实 FAIL/DATA RACE 输出摘要与修复后 PASS 结果、`Issue-Log: IL-20261228-03`。

### Task 2：修复 C3（同目录重复 SetDir 不停运行实例）

- **关联 Issue-Log**：`IL-20261228-03`
- **目标文件**：`internal/sidecarhost/manager.go`、`internal/sidecarhost/manager_test.go`
- **红测试步骤**：新增 `TestManagerSameDirSetDirKeepsRunningProcess`：启动假 sidecar `plug-x` 到 `running`，记录 `PID` 与 `spawnCount(dir)==1`，调用 `m.SetDir(ctx, 相同路径)`，断言 `State` 仍为 `running`、`PID` 未变、`spawnCount` 仍为 1、`Get` 的 `EnabledByUser` 仍为 true（且 `sidecar.json` 里该插件 `enabledByUser` 仍为 true）。先在当前代码上跑出 FAIL（当前会误停变 stopped、PID 归零、spawnCount 不变或后续手动拉起）。另测**目录真正改变**时旧实例仍会被正确停掉并清理（`changed` 分支行为不回归）。
- **修复实现**：调整 `SetDir` 顺序：`changed := m.dir != clean` 判断后，仅在 `changed` 时先停旧实例（在清换 `m.items` 前停，避免旧实例状态写到新 map）再替换 `m.dir`、重建 `m.items`；`!changed` 分支只更新 `m.dir`（值相同）并调用 `m.Rescan()`，不调用 `stopAllRunning`、不修改 `enabledByUser`。注意检查 `m.dir` 赋值与 `Rescan` 内读取 `m.dir` 的一致性（不要在持锁外出现半更新窗口让 `Rescan` 用错目录）。
- **绿验证**：新测试与 `internal/sidecarhost` 全包 `-race` 通过。
- **提交计划**：subject `sidecar: keep running plugins on same-directory SetDir`；body 写 FAIL→PASS 测试名与 `Issue-Log: IL-20261228-03`。

### Task 3：修复 C4（`need_config` 行显示「停止」按钮）

- **关联 Issue-Log**：`IL-20261228-03`
- **目标文件**：`internal/gui/assets/sidecar.js`、`internal/gui/tests/sidecar-unit.test.cjs`、`internal/gui/tests/sidecar-section.test.cjs`
- **红测试步骤**：
  1. 在 `sidecar-unit.test.cjs` 增加对导出纯函数 `isActiveState(state)` 的断言：`running`、`starting`、`need_config` 必须为 `true`；`stopped`、`conflict`、`error` 必须为 `false`。先在 `sidecar.js` 加最小可编译桩（如 `export function isActiveState(state) { return state === "running" || state === "starting"; }`——当前旧行为等价桩）让测试跑出**断言 FAIL**（`need_config` 得 false）。
  2. 在 `sidecar-section.test.cjs` 的 fixture `rows` 增加第 4 行 `nc-p`（`id:"nc-p"`, `state:"need_config"`, `kind:"chat"`, `enabledByUser:true`），行渲染数量断言更新为 4；增加断言：`nc-p` 行内存在 `t("Stop")` 按钮而不存在 `t("Start")` 按钮，点击其 Stop 按钮向 `/api/sidecar/stop` POST `{id:"nc-p"}`（mock route 同步处理 `/api/sidecar/stop` 记录调用并把该行 state 改 `stopped`）。先在当前代码上跑出 FAIL（找到的是 Start 按钮、找不到 Stop 按钮）。
- **修复实现**：`export function isActiveState(state)` 返回 `state === "running" || state === "starting" || state === "need_config"`；`drawRows` 中按钮分支改为 `if (!isActiveState(p.state))` 显示 Start，`else` 显示 Stop（调 `api("sidecar/stop", {id: p.id})`）。不新增英文翻译 key。
- **绿验证**：
  - `node --test internal/gui/tests/sidecar-unit.test.cjs` PASS。
  - Chromium 测试（注意沙箱环境变量坑：若临时改 HOME/USERPROFILE，**必须保留默认 `LOCALAPPDATA` 或显式设 `$env:PLAYWRIGHT_BROWSERS_PATH = 'C:\Users\ASUS\AppData\Local\ms-playwright'`**，避免上次验收首次运行因 `LOCALAPPDATA` 被改而找不到 `chrome.exe` 的环境失败）：设 `$env:NODE_PATH = 'D:\Programs\LobsterAI\resources\SKILLs\pptx\node_modules'; $env:PLAYWRIGHT_CHANNEL = 'msedge'` 运行 `node --test internal/gui/tests/sidecar-section.test.cjs`，跑完取消该环境变量 → 全部 PASS。跑后复核 `nav-timeout.test.cjs` 通过（新测试仍不新增无 nav-timeout 的 `setDefaultTimeout`）。
- **提交计划**：subject `gui: show stop button for need-config sidecars`；body 写 FAIL→PASS 输出（node 与 Chromium）与 `Issue-Log: IL-20261228-03`。

### Task 4（可选顺手项，非复验阻塞条件）：C5① 端口并集补齐与文档对齐

- **关联 Issue-Log**：`IL-20261228-03`
- **是否执行**：若用户确认计划时未反对，作为独立小 commit 顺手完成；若想最小范围只修 C1–C4 也可跳过并在验收记录写明「C5① 未做（低优先级 P3，不影响契约主路径）」。
- **内容**（仅当执行时）：
  1. `manifest.go` 的 `PrivatePorts` 额外解析 `Private["panel_url"]`（仅当它是合法 loopback URL 且带显式 1..65535 端口时取其端口）并入去重排序结果；`PanelBaseURL` 对 `panel_url` 校验要求显式带端口（`u.Port() != ""` 且在 1..65535 之间，避免隐式 80 与契约不符——先核对现有 `manifest_test.go` 中 `panel_url` 用例均带 `:28000` 显式端口，若有隐式端口用例同步调整并写明）。
  2. 先加测试 `TestPrivatePortsIncludesPanelURLPort` 跑出 FAIL 再实现；同步 `docs/subsystems/sidecar-plugins.md` 冲突预检段落与 `docs/ai-framework/phase-plan.template.md` 无需改动的说明。
- **提交计划**：subject `sidecar: include panel_url port in fixed-port prechecks`；独立 commit，body 带 `Issue-Log: IL-20261228-03`。

### Task 5：文档收尾、完整回归矩阵与独立复验

- **关联 Issue-Log**：`IL-20261228-03`
- **内容**：
  1. 检查并同步 `docs/subsystems/sidecar-plugins.md` 与 `2026-12-28-phase-sidecar-host-mvp.md`（阶段 1 计划保持历史验收结论「有条件通过」不改写，在 Task 5 的阶段 2 计划中引用复验结论）。
  2. 跑 §5 完整回归矩阵并回填实测结果，将本计划状态改为 `待验收`、更新 `IL-20261228-03` 实施记录与 commit SHA（状态保持 `待验收`，暂不自关）。
  3. 提请独立 `phase-acceptor` 子代理对阶段 2 范围做复验（只读审查 `git diff <本阶段基线>..HEAD`、重点核对 C1–C4 逐项关闭证据及新红→绿测试与 `-race` 结果）。
  4. 主会话收到复验报告后回填本计划 §9 与 `IL-20261228-03`：
     - 若独立复验结论为**通过**（且 C1–C4 条件项全部关闭）→ 将 `IL-20261228-03` 状态改 **`已关闭`**、从 `docs/issue-log/OPEN.md` 移除该行（**`IL-20261228-04` 保持 `待处理` 不动**）；阶段 1 计划与阶段 2 计划 §9 均记录「条件项已关闭」闭环说明（阶段 1 历史「有条件通过」结论保留不改，追加闭环行指向阶段 2 复验 HEAD）。
     - 若仍有非通过项 → 继续 `IL-20261228-03` 未关闭（`进行中` 或 `待验收`），剩余项如实写入下一阶段「阶段开头：上阶段遗留」并汇报用户。

## 5. 验证矩阵

> Go 测试均在临时 `HOME`/`USERPROFILE` + 固定 `GOPATH`/`GOMODCACHE`/`GOCACHE` 沙箱中跑，带 `-mod=readonly`；一次只跑一组进程测试，不与其它重型套件并行。

| # | 命令 | 目的 / 期望 | 实测结果（执行方填） |
|---|------|-------------|----------------------|
| W1 | `gofmt -l internal/sidecarhost` | 无输出 | ✅ PASS：`gofmt -l` 输出为空（exit 0） |
| W2 | `go test -mod=readonly -race ./internal/sidecarhost/ ./internal/sidecarbridge/ -count=1 -timeout=180s`（随后 `-count=3` 复跑新并发测试） | C1/C2/C3 新测试与两包全部测试在 `-race` 下通过，无 DATA RACE、无死锁 | ✅ PASS：`sidecarhost ok 10.055s` / `sidecarbridge ok 4.075s`（默认标签 + `-race`）；三个新遗留修复测试在 `-race -tags nogui` 下 `-count=3` 全 PASS（exit 0）；全程 `GOPROXY=off` 沙箱运行 |
| W3 | `go test -mod=readonly -race -tags nogui ./internal/gui -run 'Sidecar|TestCoreScriptBudget|TestEveryRouteIsNamedForTheCLI' -count=1` | 预算未变、路由与守卫测试全过 | ✅ PASS：`-race` 下 `Sidecar`/`TestCoreScriptBudget`/`TestEveryRouteIsNamedForTheCLI` 全部通过（exit 0）；本阶段 `app.js` 零改动，预算增量 0 B，预算常量未动 |
| W4 | `node --test internal/gui/tests/nav-timeout.test.cjs internal/gui/tests/page-going.test.cjs internal/gui/tests/i18n-keys.test.cjs internal/gui/tests/i18n-en-no-cjk.test.cjs internal/gui/tests/sidecar-unit.test.cjs` | 4 个官方守卫 + 单元测试全过 | ✅ PASS：4 个官方 node 守卫 + `sidecar-unit`（含 `isActiveState` 断言）共 **19/19 PASS**（exit 0，45.3s） |
| W5 | Chromium：`$env:NODE_PATH='D:\Programs\LobsterAI\resources\SKILLs\pptx\node_modules'; $env:PLAYWRIGHT_CHANNEL='msedge'`（保留默认 `LOCALAPPDATA` 或设 `PLAYWRIGHT_BROWSERS_PATH` 指只读缓存）`node --test internal/gui/tests/sidecar-section.test.cjs` | `need_config` 行显示 Stop 并可停止 + 既有地球按钮用例全 PASS | ✅ PASS：4/4 PASS（exit 0，16.1s）。执行环境实况：原 teamorouter 项目的 playwright 在会话中途被其项目侧移除，改用 LobsterAI 自带只读模块 + 系统 Edge Chromium 通道（默认 LOCALAPPDATA 未改、未下载浏览器）；测试覆盖 need_config 行有 Stop 无 Start、地球禁用、点击 Stop POST stop 且 en/zh 全过。注：测试标题前缀 chromium: 为原测试名，实际内核为系统 Edge Chromium |
| W6 | 定向守卫复跑：`internal/netguard TestEveryDialAsksHold`、`internal/redirect TestEveryClientHasARule`、`internal/proc TestNoCommandBypassesProc`、`internal/cli TestEveryRouteHasACommandOrIsNamed` | 相关全仓守卫全 exit 0 | ✅ PASS：四个目标守卫 exit 码依次为 0,0,0,0（全 exit 0） |
| W7 | `git diff --stat` / `git status` 与红线文件 diff 检查 | 仅本阶段 4 个条件项相关文件（及可选 C5① 对应文档）改动；预算常量、`Provider` 字段、`IL-20261228-04` 相关测试文件、`go.mod`/`go.sum` 零改动；B 与 C 目录零写入；工作区干净 | ✅ PASS：改动范围仅限 sidecarhost 相关 Go/测试、sidecar.js 与两个 sidecar 测试文件及计划/日志/子系统文档；红线文件（预算常量、provider.go、migrate.go、go.mod/sum、app.js、IL-04 基线测试文件）diff 全空；git diff --check exit 0；C 与 Program Files 零写入 |

（完整全仓 `go test -tags nogui ./...` 本阶段默认**不重跑**——刚在本日跑过一次 32 分钟全量并定位非本改动环境红项；本阶段为小范围定向缺陷修复，重跑 W1–W6 全部相关包与全仓守卫即可。若用户或独立验收要求再跑全量，须单独说明并串行执行。未重跑全量如实标「未运行（原因：沿用上轮全量证据且本轮仅局部修复）」，不冒称全量绿。）

## 6. 验收标准总表（Acceptance Criteria）

| 编号 | 验收标准（可观察、可复验） | 关联 Task / IL | 验证方式 | 自证结果 | 独立复验结果 |
|------|----------------------------|----------------|----------|----------|--------------|
| AC-F1 | C1 已修：`SaveConfig` 返回错误后，`cfgMu` 在所有路径释放；后续 `Start`/`Stop` 调用在 2s 内正常返回不阻塞，且任何路径都不嵌套持有 `cfgMu` 与 `m.mu` | Task 1 / IL-20261228-03 | `TestManagerConfigSaveFailureDoesNotDeadlock` 先超时 FAIL、修复后 PASS（附代码核对） | ✅ 已修并验证：persistSetting 内层闭包 defer Unlock，m.mu 在闭包外获取；死锁红测试修复后约 0.05s 通过（-race -count=3 全过） | ✅ 通过（独立复验，见 §9） |
| AC-F2 | C2 已修：`Start`/`setIdleConflict` 路径不再在 `m.mu` 外裸读 `it.m`/`it.forceKind`；开启 `ScanInterval` 并并发 `Rescan`+`Start`/`Stop` 时 `-race` 零 DATA RACE（含修复前 `-race` 报 DATA RACE 的红证据） | Task 1 / IL-20261228-03 | `TestManagerConcurrentRescanAndStartRace` 在 `-race` 下 `-count=3` 全过 | ✅ 已修并验证：Start 用锁内 man/forceKind 快照，setIdleConflict 锁内拷贝；并发测试修复前 -race 报 DATA RACE、修复后 -count=3 与整包 -race 全过 | ✅ 通过（独立复验，见 §9） |
| AC-F3 | C3 已修：运行中再次 `SetDir` 为同一路径时进程不被停掉（PID 不变、`enabledByUser` 仍为 true、不重复 spawn）；目录真正变化时仍正常停止并清理旧目录实例 | Task 2 / IL-20261228-03 | `TestManagerSameDirSetDirKeepsRunningProcess` 先 FAIL 后 PASS | ✅ 已修并验证：SetDir 同目录只 Rescan；同目录测试修复前 PID 消失变 stopped、修复后 PID 不变不重启，真换目录旧端口仍回收 | ✅ 通过（独立复验，见 §9） |
| AC-F4 | C4 已修：`need_config` 行显示「停止」按钮（不显示「启动」），点击调用 `/api/sidecar/stop`；`isActiveState` 纯函数单测通过 | Task 3 / IL-20261228-03 | `sidecar-unit.test.cjs` 与 Chromium `sidecar-section.test.cjs` 先 FAIL 后 PASS | ✅ 已修并验证：isActiveState 含 need_config；单测与浏览器测试（Stop 按钮、无 Start、POST stop）均先红后绿 | ✅ 通过（独立复验，见 §9） |
| AC-F5 | 范围与红线守住：预算常量/`app.js`（本阶段无改动则增量 0）/`Provider` 字段/基线环境测试文件零改动，B/C/运行中服务零写入，相关全仓守卫与 node 守卫全绿，未跑项如实写明 | Task 5 / IL-20261228-03 | W3/W4/W6/W7 结果与独立 diff 核对 | ✅ 守住：app.js 增量 0，预算常量/Provider 字段/基线测试文件/go.mod/sum diff 全空；W3/W4/W6 全绿；未重跑全仓及未跑 WebKit/真实插件接管已如实写明 | ✅ 通过（独立复验，见 §9） |

### 阶段 2 执行环境变更附记（如实记录）

- 执行 Task 3 浏览器测试期间，原外部借用路径 `D:\AI_Projects\teamorouter-project\node_modules\playwright` 被该项目自身依赖操作移除（`Test-Path` 变 False），并非 magpie 仓库或脚本删除。随后改用 LobsterAI 安装包内自带的只读 `playwright` 模块（`D:\Programs\LobsterAI\resources\SKILLs\pptx\node_modules`），其默认捆绑 Chromium 修订号不在本机缓存，因此用 `PLAYWRIGHT_CHANNEL=msedge` 调用系统已装 Microsoft Edge（Chromium 内核）运行，结果稳定全过；全程未执行任何 `npm install` 或浏览器下载，仓库内无新增依赖文件。
- 全仓 `go test -tags nogui ./...` 本阶段**未重跑**（阶段 1 刚在本日执行过 32.2 分钟完整全量并定位非本改动环境红项；本阶段为小范围局部修复，已完整复跑所有相关包 `-race` 与全仓相关守卫 W2/W3/W6）。

## 7. 风险与降级方案

- **风险 1：并发测试在慢机器上抖动** → 用明确同步信号（启动计数文件或 channel 事件）等待子进程 `running` 后再进入并发阶段，超时给足余量；`-race` 多轮 `-count=3` 验证稳定性，禁止用「重跑碰运气」掩盖真实 race。
- **风险 2：`SetDir` 改顺序时引入 `m.dir` 与 `m.items` 短暂不一致** → 在 `changed` 分支下先按旧 `m.dir` 停掉并回收旧实例（或先快照 `items` 停止、再持锁一次性替换 `m.dir` 与 `m.items`），保证 `Rescan` 读到的 `m.dir` 与 `m.items` 同属一个目录版本；用「旧目录进程退出后新目录同 ID 插件互不影响」测试锁定。
- **降级 / 回滚**：每个 Task 独立 commit，`git revert` 单个 commit 可独立撤回；`IL-20261228-03` 在独立复验前始终保持未关闭，用户可在「停用 Sidecar」状态不受影响地使用原自定义 Provider 以外的功能。

## 8. 交接提示词（可直接交给执行 AI）

```text
请完整执行本「Sidecar MVP 验收条件项清理与独立复验」阶段，先修上一阶段遗留 C1–C4，不推进新功能、不修改无关测试。

【1. 基线】
- 仓库：D:\AI_Projects\magpie；分支：custom-dev。
- 代码语义基线 commit：701a2f0c9e597aa1e9974a9efd56eec2b92474bf（开始前用 git rev-parse HEAD 与 git status 记录实际 HEAD；其上方一个纯 docs 回填 commit 无代码差异）。
- 计划文件：D:\AI_Projects\magpie\docs\ai-framework\plans\2026-12-28-phase-sidecar-carryover-fixes.md
- 关联 Issue-Log：先读 docs/issue-log/OPEN.md 与 docs/issue-log/2026-12-28.md 中 <a id="il-20261228-03">、<a id="il-20261228-04"> 小节。IL-20261228-03 当前为未关闭的「进行中」。

【2. 本阶段要做（按顺序）】
- Task 1：修复 C1（persistSetting 在 SaveConfig 返回错误时漏释放 cfgMu → 内层闭包 + defer Unlock，m.mu 在 cfgMu 释放后再获取；增加 Deps.SaveConfig 可注入 seam 以跨平台确定性模拟写盘失败）和 C2（Start 开头在 m.mu 下拷贝 man := it.m 与 forceKind := it.forceKind 快照，预检/FindExternal/persistSetting/setIdleConflict 全部使用快照或锁内拷贝，消除锁外裸读）。先写行为红测试（C1 写盘失败后后续 Start/Stop 超时阻塞 FAIL；C2 非零 ScanInterval + 并发 Rescan/Start/Stop 在 -race 下报 DATA RACE），再修到 -race 全过（-count=3）。
- Task 2：修复 C3（SetDir 仅在 changed 时停止旧实例；同目录重复 SetDir 只 Rescan 不 stopAllRunning、不持久化 enabledByUser=false）。先写 TestManagerSameDirSetDirKeepsRunningProcess 跑出 FAIL 再修到 PASS（含真正换目录时旧进程仍正确回收的测试）。
- Task 3：修复 C4（sidecar.js 导出 isActiveState，running/starting/need_config 为 true，按钮分支用 !isActiveState 决定 Start 否则 Stop）。先在 sidecar-unit.test.cjs 与 Chromium sidecar-section.test.cjs（加 need_config 行并断言显示 Stop 且点击发 /api/sidecar/stop）跑出 FAIL，再实现到 PASS。
- Task 4（可选非阻塞）：若未跳过则独立小 commit 补 PrivatePorts 并入 panel_url 显式端口并同步文档；跳过则写明原因。
- Task 5：跑 W1–W7 验证矩阵并回填，状态改「待验收」，更新 issue-log 与 OPEN.md，提交后汇报，等待独立 phase-acceptor 复验（不要自己宣布通过或自行关闭 IL-03）。

【3. 明确不做】
- 不修 IL-20261228-04 里的任何基线/环境测试（不改 provider-find.test.cjs，不改 symlink/分配预算/sandbox 测试），不做 C6 锁结构重构。
- 不改预算常量、Provider 字段、retiredBuiltins、AGENTS.md/.gitignore；不装任何 npm 包或 git hook；不在仓库内生成 node_modules。
- 不触碰 B 目录真实插件、C 目录配置或本机任何正在运行的 localhost 服务；自动测试只用 t.TempDir() 与假 sidecar / mock API；未经授权不 push、不改 main。

【4. 工作方式】
- 所有 go test 加 -mod=readonly 在临时 HOME（同时 USERPROFILE）+ 固定原 GOPATH/GOMODCACHE/GOCACHE 沙箱里跑，跑完清理临时 HOME；必须确认 go.mod/go.sum 零 diff 后才提交。
- Playwright 运行用 $env:NODE_PATH='D:\Programs\LobsterAI\resources\SKILLs\pptx\node_modules'; $env:PLAYWRIGHT_CHANNEL='msedge'，且若改临时 HOME 必须保留默认 LOCALAPPDATA 或设 PLAYWRIGHT_BROWSERS_PATH='C:\Users\ASUS\AppData\Local\ms-playwright'（只读使用浏览器缓存），否则 chrome.exe 找不到。跑后取消这些环境变量。
- 提交用 `area: plain behavior`，body 写真实红测试输出（含 -race 的 DATA RACE 栈行）与修复后命令结果及 `Issue-Log: IL-20261228-03`；只 git add 明确文件，提交后核对 git show --stat HEAD。
- 留痕（计划矩阵/AC 回填、issue-log、OPEN.md）单独作为最后 1 个 docs commit，commit 后工作区保持干净。

【5. 交卷】
- 汇报分支、代码 HEAD 与含 docs 回填的最终 HEAD、commit 链、W1–W7 每条命令真实结果、未重跑全量及未跑 WebKit/真实插件联调的原因，等待独立 phase-acceptor 复验。
```

## 9. 验收记录（独立复验后由主会话回填）

### 第 2 轮独立复验（阶段 2 条件项清理与 C5① 收尾，2026-12-28 14:54:33–14:57:51 Asia/Shanghai）

> 说明：首次启动的复验子代理因传输流中断（`STREAM_CLOSED`）在给出结论前失败退出；主会话确认仓库 HEAD 与干净工作区未变后重新启动全新独立子代理完成本次复验。

- **验收方角色**：未参与阶段 1 实现也未参与阶段 2 修复的全新独立只读子代理 `phase-acceptor`（严格只读，未改任何文件或 git 状态，未触碰任何运行中的服务/进程，未改 C 或 `Program Files`）。
- **验收日期 / 核对 HEAD**：2026-12-28 / **`77938f05eca973c4248b61da148e22696d8d7a1f`**（代码语义 HEAD：`dfa5b2ca1d7e35b80ccdb23badf6f3a9e9cdacaa`）。验收方核实 `dfa5b2ca1..77938f05e` 仅改 5 个 Markdown 文件、Go/JS/CJS 差异为 0；`main` 为 HEAD 祖先；复验前后 `git status --porcelain` 均为空，`go.mod`/`go.sum` 零 diff，临时 HOME 已清理。
- **独立复跑实测结果（均在其临时 HOME/USERPROFILE 沙箱 + 原 GOPATH/GOMODCACHE/GOCACHE + `GOPROXY=off` + `-mod=readonly` 下逐组串行执行）**：
  1. `go test -mod=readonly -race ./internal/sidecarhost/ ./internal/sidecarbridge/ -count=1 -timeout=180s` → **exit 0**（墙钟 11.92s；`sidecarhost ok 8.170s`、`sidecarbridge ok 3.227s`）。
  2. `go test -mod=readonly -race -tags nogui ./internal/sidecarhost/ -run 'TestManagerConfigSaveFailureDoesNotDeadlock|TestManagerConcurrentRescanAndStartRace|TestManagerSameDirSetDirKeepsRunningProcess' -count=3 -timeout=90s` → **exit 0**（墙钟 7.54s，`ok 5.155s`，`-count=3` 全 PASS）。
  3. `go test -mod=readonly -race -tags nogui ./internal/gui -run 'Sidecar|TestCoreScriptBudget|TestEveryRouteIsNamedForTheCLI' -count=1 -timeout=120s` → **exit 0**（墙钟 11.21s，`ok 1.726s`，未弹真实窗口）。
  4. 四组全仓守卫均 **exit 0**：`netguard TestEveryDialAsksHold`（ok 1.423s）、`redirect TestEveryClientHasARule`（ok 1.051s）、`proc TestNoCommandBypassesProc`（ok 1.086s）、`cli TestEveryRouteHasACommandOrIsNamed`（ok 0.251s）；`GOOS=linux go vet -mod=readonly -tags nogui ./internal/sidecarhost/` → **exit 0**。
  5. node 4 守卫 + `sidecar-unit`（5 个文件）→ **exit 0，19/19 PASS**（墙钟 44.48s）。
  6. 浏览器测试（`NODE_PATH` 指 LobsterAI 自带只读模块、`PLAYWRIGHT_CHANNEL=msedge`、未改 `LOCALAPPDATA`、未下载浏览器）→ **exit 0，4/4 PASS**（墙钟 15.91s；en、zh 桌面与 web 模式全过，含 `need_config` 行 Stop 按钮及点击停止断言）。**实际内核为系统 Microsoft Edge Chromium（版本 159.0.4402.78）**，测试标题中的 `chromium:` 仅为测试名文字；跑后临时环境变量已清理。
- **独立代码审查要点**：
  - C1：`persistSetting` 内层闭包 `defer m.cfgMu.Unlock()`，所有错误返回均释放 `cfgMu`，外层在闭包返回后才获取 `m.mu`（无嵌套）；`SetDir` 保存路径同样无漏锁。
  - C2：`Start` 锁内快照 `man`/`forceKind` 贯穿预检与持久化，`setIdleConflict` 锁内拷 `fk`；全包 grep 确认其余 `it.m`/`it.forceKind` 访问均在 `m.mu` 内；并发 `-count=3` 零 DATA RACE。
  - C3：`SetDir` `!changed` 只 `Rescan` 不停止实例；`changed` 先停旧实例再原子替换 `m.dir`/`m.items`；`Rescan` 二次取锁校验 `m.dir`；`persistSetting` 重读磁盘只改 `Plugins[id]`，不会把已写入的新 `cfg.PluginsDir` 覆盖回旧值。
  - C4：`isActiveState` 含 `need_config` 且按钮分支用它判断，单元与浏览器新断言均能抓回归。
  - C5①：`PrivatePorts` 只并合法 loopback `panel_url` 显式端口（非 loopback 不并入），显式端口要求不影响 `panel_port` 与动态 `sidecar` URL，子系统文档已同步。
  - 红线与回归：预算常量/`app.js`/`provider.go`/`migrate.go`/`go.mod`/`go.sum`/基线测试文件 diff 全空，无新增 npm 依赖/git hook；阶段 1 的 AC-1～AC-11 回归全部未破坏（验收方明确逐组确认）。
- **独立验收结论**：**通过**。必须修完才能关闭 `IL-20261228-03` 的条件项为 **无**。
- **非阻塞观察（不挡关闭，不影响验收绑定代码树）**：`manifest.go` 中 `PrivatePorts` 函数注释仍写 `panel_port or require_ports` 漏提 `panel_url`（代码与 `sidecar-plugins.md` 均已含 `panel_url`）。为保持本验收核对 HEAD 的代码树与验收结果严格绑定，本次纯闭环提交不改动 `.go` 文件，将该注释补字留作后续可选顺手打磨。
- **未运行 / 未覆盖项（如实记录）**：① WebKit（本机未安装浏览器）；② 本轮未重跑全仓 `go test ./...` 或默认 GUI 整包（沿用阶段 1 32.2 分钟全量证据与基线对照结论，相关包 `-race` 与全仓守卫已独立跑绿）；③ 真实 B 插件在 magpie 桌面从 C 受控接管与真实面板联调（待用户明确授权并先停 C 侧对应插件确认独占后人工执行）；④ 验收方遵守只读未回退工作区代码重造红测（核查了 commit body 与日志中的红输出并审查断言后独立复跑绿态）。
- **Issue-Log 处置执行结果**：
  - `IL-20261228-03` → 已改为 **`已关闭`**，并从 `docs/issue-log/OPEN.md` 移除对应行；阶段 1 计划 §9 保留第 1 轮「有条件通过」历史结论并追加闭环说明。
  - `IL-20261228-04` → 保持 **`待处理`** 原样留在 `docs/issue-log/OPEN.md`（与本需求解耦，由用户另行决定是否治理环境/基线测试问题）。