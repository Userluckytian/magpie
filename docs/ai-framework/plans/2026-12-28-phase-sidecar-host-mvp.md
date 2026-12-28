# 阶段计划：Sidecar 外部插件（第三套）底座、Provider 桥接与 🌐 面板入口（MVP）

## 0. 元信息

- **目标（Goal）**：在 magpie 中新增第三套插件托管形态「Sidecar 外部插件」的可用最小闭环——由 Go 托管器按 `--provider-serve` 契约显式启停和监督外部插件进程，把其中有对话模型的自动桥接为 magpie 自定义 Provider，并在 Providers 页独立「Sidecar 插件」区块提供状态、启停与 🌐 球形图标打开管理面板。
- **运行分支**：`custom-dev`
- **基线 commit**：`304327b39eec37cc046f34df2617f67b05b75047`
- **计划验收 HEAD**：代码末次提交为 `bf58118d06f85c5269144ae72389c8e0e9bc5627`（紧随其后的 1 个 commit 仅回填本计划、issue-log 与子系统文档，不改代码）；请独立验收方核对 `bf58118d0..HEAD` 确为纯文档/日志差异并在「9. 验收记录」填实际核对的完整 HEAD SHA
- **关联 Issue-Log**：`IL-20261228-03`（链接：[../../issue-log/2026-12-28.md#il-20261228-03](../../issue-log/2026-12-28.md#il-20261228-03)）
- **运行模式**：**交互式**（本阶段计划经用户确认后才进入实施；本阶段验收完成后向用户汇报，再讨论下一阶段是否扩展全部 15 个插件及增强项）
- **审查档位**：**标准**（业务逻辑全部先红后绿测试 + 沙箱自证 + 独立 `phase-acceptor` 验收）
- **计划状态**：有条件通过（独立验收于 2026-12-28 核对 HEAD `701a2f0c9`；AC-1～11 通过，遗留条件项 C1–C4 转下一阶段「阶段开头：上阶段遗留」处理）
- **创建日期**：2026-12-28 12:00 (Asia/Shanghai)

## 1. 阶段开头：上阶段遗留（硬性小节）

| 来源阶段 | 原验收编号 | 未通过项原文与原因 | 关联 IL | 处理 Task | 当前状态 |
|----------|------------|--------------------|---------|-----------|----------|
| — | 无 | 上一阶段 `IL-20261228-02`（本地工作流建设）独立验收结论为「通过」并已关闭，无未通过项。其附记的非阻塞文字打磨项（模板 V2 示例字符串补写 `-mod=readonly`）并入本阶段 Task 6 的文档小提交顺手完成。 | — | Task 6 | 可选打磨已排期 |

## 2. 边界与红线（Global Constraints）

### 做什么（本阶段范围）

1. 新增独立的 Sidecar 托管包 `internal/sidecarhost`（只用标准库 + magpie 内部通用基础包，**不 import** `internal/provider`、`internal/gui` 或 C 仓库代码）：
   - 解析与校验 `provider.json` 清单（`id` 必须等于目录名且合法、`api_version` 必须为 1，`entry` 相对路径必须安全落在插件目录内且文件存在）；
   - 进程生命周期监督（显式 `Start` / `Stop` / `SetDir` / `SavePrivateConfig`），严格按 C 契约 spawn 与握手；
   - 端口/外部实例冲突预检、Windows 进程树回收、平台进程抽象（Windows / 非 Windows 交叉编译通过）；
   - Sidecar 自有状态配置持久化（存于 magpie 配置目录下的独立文件 `sidecar.json`，**绝不写 `providers.json` 以外的无关状态**，也不把运行 token 写入明文持久化状态文件——运行 token 只存内存）。
2. 新增桥接包 `internal/sidecarbridge`（可 import `internal/sidecarhost`、`internal/provider`，不形成包循环）：
   - 区分「对话插件」与「服务型插件（launcher sidecar / 空模型列表 / 仅 echo 占位）」；
   - 对话插件 `ready` 时自动 upsert 自定义 Provider（ID 形如 `sp-hermes`、`sp-mmxproxy`），动态同步最新端口与 `PLUGIN_AUTH_TOKEN` 到 `Chat` 与 `Key`，并保留用户自己的其他设置；
   - 停止/冲突/清空目录时把本桥自动接管的 Provider 停用（`Off=true` 并记录 `autoOff`），重启就绪后仅恢复被自动停用的项，不覆盖用户手动关闭的选择。
3. 新增 GUI 后端路由（`internal/gui/sidecar.go`，全部使用字面量 `mux.HandleFunc("METHOD /api/...", ...)`）并在 `internal/cli/settings_parity_test.go` 登记，满足两个仓库路由守卫：
   - 查询列表（**绝不返回 `PLUGIN_AUTH_TOKEN`**）、设置根目录、启动、停止、合并保存私有配置、打开管理面板；
   - 打开面板 URL 完全由**服务端根据实时状态推导**（`panel_url` 优先 → `panel=="sidecar"` 最新动态端口 → `panel_port`），严格校验 `http` + loopback 后返回 `{"url": ...}` 由前端调现有 `api("open")` 打开，拒绝客户端传任意 URL。
4. 在 GUI 的 Providers 页加独立「Sidecar 插件」管理区块（独立懒加载模块 `internal/gui/assets/sidecar.js` 通过 `import("./sidecar.js")` 加载）：
   - 目录配置（**默认空，未设置前不扫描也不启动任何外部进程**）；
   - 行内展示状态/类型/模型数/错误原因、显式「启动 / 停止」、私有配置编辑（仅 `provider_private_configs`）和 **🌐 球形图标按钮**（运行时且有面板地址可点）。
5. 在 `app.go` 退出流程（`OnShutdown`）中接入有界时间的 Sidecar 停止清理，避免 magpie 退出或版本 handover 后留下本进程拉起的插件子树与端口占用。
6. 同步子系统文档与验证记录：`docs/subsystems/` 新增 Sidecar 参考并更新索引（及 `gui-shell.md` 若有路由表）；更新 `docs/ai-framework/plans/README.md` 索引。

### 明确不做（Out of Scope，本阶段严禁夹带）

- **不自动接管、不自动停止 C 或其他宿主的进程**：发现目标插件已由外部拉起（如 C 的 50080 供应商服务正在运行它）或固定端口被占，只报告冲突/外部运行状态，绝不调用 kill 去杀非本 `Manager` 拥有的 PID。一键「从 C 接管」留到后续阶段经用户单独授权再做。
- **不自动启动 B 里的任何插件**：设置目录不等于启动；启动必须由用户在 GUI 点击（或本阶段测试中由测试代码显式调用 `Start` 临时目录里的假二进制）。
- **不修改 `D:\Program Files\` 下的任何文件**：`SavePrivateConfig` 对位于 `D:\Program Files`（大小写不敏感）及注入只读根目录内的 `provider.json` 直接返回 `readonly_dir` 拒绝写入。读取和拉起只读运行不在本阶段自动测试范围内（单测只用 `t.TempDir()` 副本）。
- 不改 C（`D:\AI_Projects\opencode2api_guide\opencode2api_enhance`）和 B 现有 `provider.json` 的提交内容；不重启、不停启本机正在运行的任何服务（包括 40000、50080、现有 15 个插件、游离的 `go run` 实例等）。
- 不做 G2（独立 Wails 内嵌窗口）、iframe 内嵌面板、`magpie.page.service` 反代、跨机器 `magpie web` 面板反代——本阶段 🌐 统一走系统默认浏览器（G1）。后续若需要 G2 另立计划。
- 不做薄 OpenCode JS 插件（`auth.usage` / `auth.checkin` 卡片）、视频/媒体非 chat 接口（`/v1/videos`、StoryStudio 任务 API）接入。
- 不扩展 15 个插件的手工联调进自动化单测；单测**只用自建假 sidecar 二进制**。真实 B 插件的联调属于「待用户授权的人工/受控验证」，不作为本阶段自动测试一部分。

### 项目硬红线（继承并具体化）

- 遵守 [AGENTS.md](../../../AGENTS.md)、[LESSONS.md](../../../LESSONS.md)、[docs/code-standards.md](../../code-standards.md)、[子系统参考规范](../../subsystems/README.md)、[docs/translating.md](../../translating.md)。
- 一次提交一个目标；commit subject 用 `scope: <plain behavior>`（书写时用 `scope: summary` 形式，无 gitmoji）；body 写明实际运行的命令与结果、红→绿测试证据、`Issue-Log: IL-20261228-03`。
- 只 `git add` 本任务明确文件；提交前查 `git status`，提交后核对 `git show --stat HEAD`。
- **Provider 结构体字段零新增**（不碰 `internal/provider/provider.go` 的字段定义，避免 `TestProviderFieldsSortedForSync` 与备份/同步 schema 变更）；不碰 `retiredBuiltins` / `movers`、不改 `internal/plugin`（Bun 插件）或 `pluginrt`。
- **脚本体积预算绝不调高**：
  - 基线实测（`304327b39`）：`app.js` codeBytes = 985,367（预算 987,204，余量 **1,837 B**）；全部 core script codeBytes = 1,179,460（预算 1,180,821，余量 **1,361 B**）。
  - 因此 `app.js` 本阶段新增 codeBytes **不得超过 400 B**，core 合计新增 **不得超过 600 B**；所有业务界面代码放 `internal/gui/assets/sidecar.js` 用动态 `import("./sidecar.js")` 加载（`TestCoreScriptBudget` 只统计 `index.html` 中 `<script src>` 且排除 `plugins/` 与 `i18n.js`）。**禁止**修改 `core_budget_test.go` 的常量，**禁止**为了省预算删注释或删无关功能。
- 测试隔离与无副作用：
  - 所有 `go test` / `go vet` 验证加 `-mod=readonly`；在临时 HOME（Windows 同时设 `USERPROFILE`）+ 固定原 `GOPATH`/`GOMODCACHE`/`GOCACHE` 的沙箱环境跑；
  - 单测全部通过依赖注入使用 `t.TempDir()` 作为配置目录与插件根目录，**绝不读写真实 `appdir.Config()`、`~/.config/magpie`、`~/.qw2api` 或 B 目录**；
  - HTTP 测试只访问 `httptest.NewServer`（注意：`httptest` 绑定 `127.0.0.1` 属于本机环回，符合 `testenv` 离线规则；不得拨号外部地址）；桥接内部查询插件 `/v1/models` 的 HTTP Transport 必须 `Proxy: nil` 且禁用环境代理/系统代理，防止本机请求被代理软件劫走；
  - 进程测试必须等所有启动的子进程与 goroutine 结束后再返回（通过 `TestMain` 统一构建临时假 sidecar exe 并在 `m.Run()` 后清理，或用 `t.Cleanup` 精确清理）；涉及状态/goroutine 的测试必须跑 `-race`。
- 写锁与并发纪律：持有 `Manager` 互斥锁时**绝不**执行 `Wait()`、网络请求、长 sleep 或向无缓冲 channel 阻塞发送（遵循「锁内不做阻塞操作」教训）；stdout 与 stderr 必须全程持续消费直到进程结束（stderr 不读会撑满管道阻塞子进程）。
- GUI 可见文本全部通过 `t("英文原文")`，并同步写入 `internal/gui/assets/i18n.js` 的 `zh`、`zh-TW`、`ja`、`de`、`ko` 五个对象（韩语遵循 `docs/translating.md` 的术语表，如 `Provider`/`Panel`/`Endpoint` 保留英文，`해요체` 规则等）。

## 3. 现状基线与契约

### 基线实测（2026-12-28，在临时 HOME + `GOPROXY=off` 沙箱下）

- 分支 `custom-dev`，HEAD `304327b39eec37cc046f34df2617f67b05b75047`，`git status --porcelain` 为空。
- `go test -mod=readonly -tags nogui ./internal/gui -run '^TestCoreScriptBudget$' -count=1` → `ok github.com/yetone/magpie ./internal/gui 0.638s`（exit 0）。

### 已核实的源码锚点（执行时复核符号，按行为测试验证）

| 位置 | 已核实事实 | 本计划如何使用 |
|------|------------|----------------|
| `internal/provider/provider.go` | `Provider` 已有 `ID`、`Name`、`Key`（L77）、`Chat`（L119，OpenAI base 以 `/v1` 结尾）、`BaseAPI`（L149，取 `"chat"`）、`Headers`（L442）、`Models []string`（L971）、`ByHand`（L1034）、`Off bool`（L1090）、`Website`（L1105）；`Save(p)`（L1959）要求 ID 小写字母/数字/横杠；`Path()`（L1207）在 `appdir.Config()` 下 | 桥接直接复用现有字段构造自定义 Provider，不新增字段；`ID = "sp-" + slug(id)` 保证合法小写 |
| `internal/provider/hold.go:148` 与 `provider.go` | `provider.Changed()` 负责丢弃 memo/held 缓存（`filememo.Forget()` + `dropHeld()`）；grep 显示 `provider.go` 内部未直接调用 `Changed()` | 桥接每次 `provider.Save` 变更后显式调用 `provider.Changed()`，并由端到端网关测试验证请求立即打到新端口/新 token（若网关还有监听/刷新函数，按 GUI `/api/provider/{action}` 保存路径里实际调用的刷新函数补齐，以端到端测试为准，不猜） |
| `internal/appdir/appdir.go` | `appdir.Config()`（约 L230 起）返回 magpie 配置目录，支持便携模式与测试环境变量；`appdir.Join` 可用 | `sidecar.json` 放 `appdir.Join(appdir.Config(), "sidecar.json")`；单测通过注入路径函数替换，绝不真读写它 |
| `internal/gui/providers.go` | `providerRoutes(mux, w)`（L2679）用 `mux.HandleFunc("GET /api/...", ...)` 注册路由；`POST /api/open`（L5829）会静默忽略不允许的 URL 且允许任意 http 主机；`api()`（`app.js:193`）请求相对路径 `"api/" + path`（body 为 undefined 发 GET，否则发 POST JSON） | 新增独立 `sidecarRoutes(mux)`（内部经 `sidecarRouteTable` 按请求解析单例，注册路由本身不起 goroutine），用字面量路由（不改动 `/api/open` 影响存量调用），前端统一 `api("sidecar/...", body)` 或 `api("sidecars")`，open-panel 返回 URL 后前端调 `api("open")`，错误返回非 204 JSON |
| `internal/gui/route_cli_named_test.go` | 正则 `HandleFunc\("([A-Z]+ /api/[^"]*)"` 扫描 `internal/gui/*.go` 非测试文件，要求 `"METHOD /api/..."` 作为 key 出现在 `internal/cli/settings_parity_test.go`（`cliForRoute` 或 `notYet`） | 所有新路由用字面量 `mux.HandleFunc("...")`；同步在 `internal/cli/settings_parity_test.go` 的 `notYet`（或对应表，实施前先读文件结构确认）中逐项写明为什么没有对应 CLI 命令的具体原因，并跑通 `internal/cli` 的路由 parity 测试 |
| `internal/gui/app.go` | `OnShutdown`（L517–531）含 `stopServing()`、`if handedOver.Load() { return }` | Sidecar 停止清理插在 `stopServing()` 附近且位于 `if handedOver.Load()` 返回之前，保证版本 handover 也不遗留子进程端口冲突；单次停止总等待有上限（例如最多 8 秒）不卡死退出 |
| `internal/gui/assets/app.js` 与 `core_budget_test.go` | `app.js` L19836 使用 `import("./updatesource.js")` 动态懒加载；预算测试只累加 `index.html` 的 `<script src>`；`window.cardActsFill` / `modDraw` 是现有懒模块模式 | 新增 `assets/sidecar.js` 动态 import；`app.js` 仅插入容器节点 + 触发加载（≤400B）；`sidecar.js` 复用全局 `t`、`el`、`api` 等（与 `updatesource.js`/`cardactions.js` 一致） |
| `.github/workflows/test.yml:373` 与 `docs/translating.md` | 新增/改动 GUI 文件必须跑 `node --test internal/gui/tests/nav-timeout.test.cjs internal/gui/tests/page-going.test.cjs internal/gui/tests/i18n-keys.test.cjs internal/gui/tests/i18n-en-no-cjk.test.cjs` 与 `go test ./internal/gui ./internal/uilang` | 全列入验证矩阵必跑项 |

### C 契约对照（必须逐条实现）

- **Spawn**：`argv = [entry绝对路径, "--provider-serve", "--port", "0"]`，`cwd = 插件目录绝对路径`，env 追加 `PROVIDER_DIR`、`PROVIDER_CONFIG`（`provider.json` 绝对路径）、`PLUGIN_AUTH_TOKEN`（每次启动用 `crypto/rand` 生成至少 24 字节随机 base64url，不写入日志/前端响应）。
- **stdout JSON 行协议**：
  - `ready`：`auth` 必须等于本次 spawn 的 token，`id` 非空时必须等于目录名，`port` 在 1..65535；有效后状态置 `running` 并记录 `baseURL = "http://127.0.0.1:端口"`；**继续读后续 stdout 行**（进程重握手或新 `ready` 更新端口/token 时也能处理，同一行解析失败不得 panic）。
  - `need_config`：状态置 `need_config`，记录 `hint`，**进程保持运行不杀**，继续读后续 `ready`。
  - `fatal`：记录 `error`，终止该子进程并进入退避重启（仅当插件处于用户要求的「启用/运行」意图状态才重启；用户显式 `Stop` 后绝不自动重启）。
  - 非 `{` 开头或非上述三种 `state` 的 JSON（如 `panel_ready`）忽略，不触发状态抖动或重启。
- **超时与退避**：从 spawn 起超过 `readyTimeout`（生产默认 15s，测试注入 1–2s）未收到有效 `ready`/`need_config` → 杀树并按退避重试；失败/早夭（存活 < 30s）退避按 `1s → 2s → 4s …` 翻倍封顶 60s；存活 ≥ 30s 后下一次重启退避重置为 1s；非用户停止的意外退出同样走该退避。退避定时器必须可取消（Stop 或 Manager Close 立即唤醒退出，不留下计时器 goroutine 等 60 秒）。
- **进程回收**：Stop/Close 时对子进程执行树杀（Windows `taskkill /PID n /T /F` 并隐藏控制台窗口；Unix 使用进程组 kill 或等效实现，文件用 `proc_windows.go`/`proc_other.go` 构建标签隔离），随后有界等待子进程 `Wait` 返回并确保 stdout/stderr 扫描 goroutine 退出。
- **冲突预检（只针对启动前，不动外部进程）**：
  - 本 `Manager` 已在运行该 id → 幂等返回当前状态，不重复 spawn；
  - 私有配置中的 `panel_port`（正整数）或 `require_ports`（数组元素为正整数）对应的 `127.0.0.1` 端口当前已被监听 → 置 `conflict` 状态，`error` 用机器码 `port_conflict` 并附端口号，**不 spawn**；
  - 若配置了 `provider_private_configs.command`（launcher sidecar），其内部服务固定 `panel_url` 端口也应包含在预检端口集合内（`require_ports` 通常已含，实现时取并集去重）。

### 相关子系统参考文档（本阶段须同步更新）

- 新增 [Sidecar 外部插件参考](../../subsystems/README.md)（新文件 `docs/subsystems/sidecar-plugins.md`，并在 `docs/subsystems/README.md` 表格加一行链接），写明：职责与边界、数据目录与 `sidecar.json` 事实源、进程状态机、与 `provider.Provider` 的桥接映射（含 `autoOff` 规则）、只读 Program Files 与 C 独占约束、🌐 URL 推导优先级与安全校验、验证命令。
- 检查并更新 `docs/subsystems/gui-shell.md`（若其中列出 `/api` 路由分组或 Providers 数据接口），以及 `docs/subsystems/providers-accounts.md` 中自定义 Provider 由 Sidecar 桥接产生的简短说明链接（只加事实和链接，不大改原文结构）。
- 用户可见字符串全部进 `internal/gui/assets/i18n.js` 五语言对象，无 `site/` 改动。

## 4. 功能 Task（有序、可测、可独立提交）

### Task 1：清单解析、`sidecar.json` 配置存储与原子私有配置写回

- **关联 Issue-Log**：`IL-20261228-03`
- **目标文件**（均为新建，除注明的已有文件外）：
  - `internal/sidecarhost/manifest.go`、`internal/sidecarhost/manifest_test.go`
  - `internal/sidecarhost/store.go`、`internal/sidecarhost/store_test.go`
  - `internal/sidecarhost/types.go`
- **行为契约**：
  1. `ParseManifest(dir string)` 读 `dir/provider.json`（读侧剥 UTF-8 BOM）：校验目录名与 `id` 一致、`api_version == 1`、`entry` 非空且 `filepath.Clean` 后不是绝对路径、不以 `..` 逃逸目录、目标文件存在且非目录；解析 `name`（空则回退 `id`）、`version`、`expose_all`（**缺省 true**）、`exposed_models`、`provider_private_configs`（原样保存为 `map[string]any` 供面板端口解析和合并写回）。
  2. 状态配置 `Config`：`PluginsDir string`（**默认空字符串 = 未配置**）、`Plugins map[string]PluginSetting`（每项记录 `EnabledByUser bool`（用户点击过启动且未点停止）、可选 `ForceKind string`（`""`/`"chat"`/`"service"`））。`Store` 的路径通过依赖注入函数提供，原子写入（同目录临时文件 + rename，UTF-8 **无 BOM**，权限 0600），读取失败/JSON 损坏返回明确错误且**绝不当作空配置覆盖回写**（遵循「读取失败=未知，保留旧文件，坏文件另存备份」规则：返回错误给调用方，内存沿用上一份有效配置）。
  3. `SavePrivateConfig(dir string, patch map[string]any, readOnlyRoots []string) error`：先检查目标路径是否在 `readOnlyRoots` 或 Windows `Program Files` / `Program Files (x86)` 目录内（大小写不敏感），命中直接返回哨兵错误 `ErrReadOnlyDir`；重新读最新 `provider.json` 原文并解析为 map，仅替换其中的 `provider_private_configs`（其余 `id`/`entry`/`exposed_models` 等保持原样），校验 `id`/`entry` 未被改变，先写同目录备份文件（如 `provider.json.bak-sidecar`）再原子 rename 写入无 BOM UTF-8。
- **步骤**：
  1. 先写测试：合法/缺省 `expose_all`、BOM 容忍、`id != 目录名`、逃逸 `entry`（`../foo.exe`）拒绝、`api_version: 2` 拒绝、损坏 JSON 返回错误且不覆盖原文件、`Program Files` 路径拒绝且文件字节未变、`provider_private_configs` 合并后 `entry`/`exposed_models` 字节语义不变、写出文件无 BOM。运行 `go test -mod=readonly ./internal/sidecarhost/ -run 'Manifest|Store|PrivateConfig' -count=1` 确认编译/断言失败（FAIL 记录真实信息）。
  2. 实现 `types.go`、`manifest.go`、`store.go` 至测试通过，并跑 `-race`。
- **提交计划**：subject `sidecar: parse manifests and store sidecar settings atomically`；body 附 FAIL→PASS 测试名与命令、`Issue-Log: IL-20261228-03`。

### Task 2：进程监督器（spawn、stdout 握手、退避、冲突预检、树杀回收）

- **关联 Issue-Log**：`IL-20261228-03`
- **目标文件**：
  - `internal/sidecarhost/manager.go`、`internal/sidecarhost/manager_test.go`
  - `internal/sidecarhost/ports.go`（端口预检与进程内互斥）
  - `internal/sidecarhost/proc_windows.go`、`internal/sidecarhost/proc_other.go`（构建标签 `//go:build windows` 与 `//go:build !windows`）
  - `internal/sidecarhost/testdata/fakesidecar/main.go`（仅测试用编译的小工具，支持参数 `--mode ready|need-config-then-ready|fatal|silent|exit-early`、启动一个孙进程 `--mode grandchild`、打印 stderr 噪音和非状态 JSON 行以测忽略逻辑）
- **行为契约**：
  1. `Manager` 由 `NewManager(Deps)` 构造（`Deps` 可注入：`ReadyTimeout`、`BackoffBase`、`MinStable`、`HTTPClient`（不用在这里拉模型也行，本包只管进程）、日志函数、时间/进程操作接口）。公开只读快照 `List() []Snapshot`（**无 token 字段**：`ID, Name, Version, State, Port, BaseURL, Hint, ErrorCode, Detail, PID, EnabledByUser`）与订阅/回调接口（供桥接层注册 `OnChange` 非阻塞回调，回调在锁外触发）。
  2. `Start(ctx, id)`：仅在 `PluginsDir` 非空且清单有效时执行；已 running → 幂等成功；置 `EnabledByUser=true` 并持久化到 `sidecar.json`（写失败则不启动并报错）；做端口冲突预检（`panel_port` ∪ `require_ports` 的 `127.0.0.1` TCP 监听探测）→ 命中置 `conflict`/`port_conflict` 且**不 spawn、不杀任何现有进程**；通过后 spawn 假 sidecar 并完成契约握手（见 §3 C 契约）。
  3. `Stop(ctx, id)`：置 `EnabledByUser=false` 持久化，取消该实例退避 timer/重启意图，对子进程执行平台树杀，在有界时间内等退出（锁外等待），清理快照为 `stopped`。若本来就没在运行只更新 `EnabledByUser` 不报错。`Manager.Close(ctx)` 停止扫描 ticker 与所有本 `Manager` 拥有的子进程，确保所有 goroutine 在超时内退出。
  4. 状态事件：`OnChange` 回调给桥接层使用；同一实例连续收到第二个有效 `ready`（新端口/新 token）时更新内存 `Port`/`BaseURL`/内存 token 并触发 `OnChange`；非状态 JSON 行与 stderr 高频输出不得阻塞管道或造成内存无限增长（stderr 仅保留最近 64KB 环形缓冲用于错误详情）。
  5. 崩溃重启仅对 `EnabledByUser=true` 的实例进行；意外退出先置 `error`（`detail` 含退出码，不含环境变量/token），再按退避重拉。
- **步骤**：
  1. 先在 `manager_test.go` 用 `TestMain` 把 `testdata/fakesidecar` 编译到 `os.MkdirTemp` 的独立目录（`-mod=readonly` 构建），写红测试覆盖：
     - `ready` 正常握手拿到动态端口、token 鉴权回显校验（篡改 token 的假模式被判启动失败）；
     - 非状态 JSON 行与 2MB stderr 输出后仍能收到 `ready`（证明 stderr 被持续消费）；
     - `need_config` 后进程未死、随后补发 `ready` 状态转为 `running`；
     - 意外退出后按退避自动重启，新 token/端口被更新（启用态）；`Stop` 后即使进程退出也**不再重启**；
     - `Stop` 时 launcher/假子进程带起的孙进程（grandchild）一并被回收，本机不再残留该临时二进制进程（通过 `Manager` 注入的 `processOps` 记录或轮询子进程 PID 不存在验证，超时断言失败）；
     - 占用 `panel_port`（测试用 `net.Listen("tcp", "127.0.0.1:0")` 拿到一个已监听端口写入私有配置）时 `Start` 返回 `port_conflict` 且**不 spawn 也不影响测试监听器**；
     - `Close` 后 goroutine 数回落且无数据竞争（`-race`）。
     运行 `go test -mod=readonly -race ./internal/sidecarhost/ -count=1` 记录旧实现缺失导致的 FAIL（编译失败不算最终验收的红测试——Task 内先建立最小可编译骨架让核心行为断言跑出真实 FAIL 再补齐实现，按 `code-standards.md`「FAIL 必须指名行为而非编译错」执行）。
  2. 实现监督器与平台文件，跑 `-race` 至通过；并用 `GOOS=linux go vet -mod=readonly ./internal/sidecarhost/` 与 `GOOS=windows go vet -mod=readonly ./internal/sidecarhost/` 验证跨平台编译测试文件无 syscall 错误。
- **提交计划**：subject `sidecar: supervise provider-serve processes with backoff and tree cleanup`；body 记录先红后绿测试名、`-race` 与跨平台 vet 结果、`Issue-Log: IL-20261228-03`。

### Task 3：对话 Provider 桥接（模型拉取、动态 token 同步、保留用户设置与服务型分类）

- **关联 Issue-Log**：`IL-20261228-03`
- **目标文件**：
  - `internal/sidecarbridge/bridge.go`、`internal/sidecarbridge/bridge_test.go`（新建包 `internal/sidecarbridge`，import `internal/sidecarhost` 与 `internal/provider`）
- **行为契约**：
  1. 桥接层依赖注入 `StoreFn`（默认读写 `provider` 包，测试注入内存 map 或指向临时 HOME 的真实 `provider.Save`+`provider.All`——优先真实 `provider.Save` 加临时 HOME/`appdir` 环境隔离以覆盖 `normalize` 行为，但必须验证绝不触碰真实 `~/.config/magpie`；若 `provider.Save` 有全局缓存需调用 `provider.Changed()` 清理）与 `HTTPClient`（`Transport: &http.Transport{Proxy: nil}`，超时 5s）。
  2. **分类规则**（决定 `kind`：`chat` 或 `service`）：
     - `ForceKind` 非空时以用户设置为准（用户手动标 `chat` 才允许强制当对话源）；
     - 私有配置含非空 `command`（`sidecar-launcher` 包装）→ `service`；
     - 否则 `ready` 后带 Bearer `PLUGIN_AUTH_TOKEN` 请求 `GET baseURL/v1/models`：HTTP 非 200、超时或解析失败 → 视为暂时不可用（**不得当成「零模型服务」去改配置**，遵循失败=未知原则；记录 `models_error` 并按 0/5/15/30s 或 5s 间隔有限重试，进程停止时取消）；
     - 读取成功后按清单白名单过滤：`expose_all == false` 且 `exposed_models` 非空时只保留交集（`exposed_models` 为空则保留模型全量——与 C 的 `allowedOf` 一致：`expose_all=false` 且列表为空表示全隐藏还是全保留？**实施前先对照 C `manager.go:1498` / `plugin_vendors.go` 的 `allowedOf` 写测试确认语义并保持一致**，不要凭猜测）；
     - 过滤后模型数 = 0，或唯一模型为占位 `echo` 且用户未设 `ForceKind="chat"` → 归类为 `service`，**不创建/不更新对话 Provider**（若之前由桥接建过对应 `sp-插件id` Provider 则置 `Off=true`）；
     - 其余非空模型列表 → 归类为 `chat`，upsert 自定义 Provider。
  3. **Upsert 与「不覆盖用户值」规则**：
     - Provider ID：`"sp-" + id`（过 `provider.Save` 的小写 slug 规则；若插件 id 含下划线/大写等，先转小写并把非法字符折叠为 `-`，保证生成结果匹配 `provider` 的 `Slug` 校验且保持稳定，冲突时在状态里报错不静默串台）；
     - **首次创建**：`Provider{ID, Name: manifest.Name + " (Sidecar)", Chat: baseURL + "/v1", Key: token, BaseAPI: "chat", Models: models, ByHand: models（按需核对 custom provider 语义，确保模型可选）, Off: false, Website: panelURL}`；
     - **后续重连/新 token**：先读出已有 `Provider`（找不到已删则按用户意图：若用户在 magpie 手动删了桥接 provider，重新 ready 时是否重建？本阶段定为：**只要 `EnabledByUser=true` 且分类为 chat 就重建/保持存在**，并在文档写明），**只更新** `Chat`、`Key`、`Website`（以及桥接自身造成的 `autoOff` 恢复），**绝不覆盖**用户后来改过的 `Models`/`ByHand`（用户勾掉的模型不重加）、`Proxy`、`Fallback`、`Routing`、`MaxConcurrency` 等字段，也**不把用户手动 `Off=true` 的 provider 强行打开**（桥接在内存/`sidecar.json` 中记录哪些 `Off=true` 是桥接自己设的 `autoOff`）。
     - 插件 `Stop` / 被停用 / `pluginsDir` 被清空：把桥接创建过的 provider 置 `Off=true` 并标记 `autoOff=true`（保存原始设置）。状态持久化文件（注入路径）损坏时返回错误保留旧数据，不静默清空映射导致误开。
  4. 每次写 `provider.Save` 后调用 `provider.Changed()`，并核对 GUI `/api/provider/{action}` 保存后所用的刷新钩子（如网关重载/通知函数），确保**正在运行的 magpie 网关**在不重启主进程的情况下把请求打到新的端口与 token。写端到端测试证明：模拟 sidecar 重启（端口 A→端口 B、token t1→t2）后，经 `magpie` 侧对应 provider 发起一次真实 HTTP chat 请求（可直接用 `httptest` 起两个假上游并用网关/Provider 请求函数发起，验证收到请求的上游端口为 B、`Authorization` 为 `Bearer t2`、body `model` 为纯上游模型名）且用户预设的 `Proxy`/`Models` 未被覆盖。
- **步骤**：
  1. 先读 C 的 `allowedOf`（`core/manager/plugin_vendors.go` 或 `core/vendors/remote/remote.go`）确认白名单语义并记录在该 Task 提交 body；写 `bridge_test.go`（全部用 `t.TempDir()` 与本地 `httptest`）跑出核心行为 FAIL。
  2. 实现 `bridge.go` 到测试通过；额外跑 `-race` 与跨平台 vet。
- **提交计划**：subject `sidecar: bridge chat sidecars into custom providers`；body 写白名单语义核对结果、FAIL→PASS 证据（含 token 轮换与保留用户设置测试名）、`Issue-Log: IL-20261228-03`。

### Task 4：GUI 后端路由、应用启停接线与路由守卫登记

- **关联 Issue-Log**：`IL-20261228-03`
- **目标文件**：
  - `internal/gui/sidecar.go`（新建：Manager/Bridge 装配与 `sidecarRoutes(mux, deps)`）
  - `internal/gui/sidecar_test.go`（新建：路由安全与状态测试）
  - `internal/gui/providers.go`（只在 `providerRoutes` 中新增一行 `sidecarRoutes(mux, ...)`）
  - `internal/gui/app.go`（只在 `OnShutdown` 中 `handedOver` 提前返回之前插入 Sidecar 停止清理调用）
  - `internal/cli/settings_parity_test.go`（只在新路由对应表/`notYet` 中补字面量 key 与具体原因）
- **行为契约与接口**（全部 `mux.HandleFunc("METHOD /api/...", ...)` 字面量写法）：
  - `GET /api/sidecars` → `200` JSON：`{pluginsDir, plugins: [...]}`，`plugins` 每项含 `id, name, version, kind, state, port, baseUrl（供前端只读展示，含动态端口）, panelAvailable, models, errorCode, detail, enabledByUser`。**绝不包含 `PLUGIN_AUTH_TOKEN` / token / pluginToken 字段**（写专门测试在假 token 放进运行时后断言整个响应体不含该字符串）。
  - `POST /api/sidecar/dir` body `{"dir": "..."}` → 校验 `dir` 为绝对路径且存在且为目录（空字符串允许，表示关闭托管并停用桥接 provider）；写入 `sidecar.json` 配置并触发后台重扫，**不自动启动任何插件**；目录不存在返回 JSON 错误（非 204）。
  - `POST /api/sidecar/start` body `{"id": "..."}` → 调 `Manager.Start`；若因端口冲突返回冲突错误（HTTP 409 + `code: "port_conflict"` 与冲突端口号），不碰外部进程。
  - `POST /api/sidecar/stop` body `{"id": "..."}` → 调 `Manager.Stop`，返回最新快照。
  - `GET /api/sidecar/config?id=<urlencoded id>`（写法上用字面量 `mux.HandleFunc("GET /api/sidecar/config", ...)`）→ 仅返回当前已扫描清单的 `provider_private_configs` 原文 JSON，供点击「配置」按钮的编辑器读取（受现有窗口管理接口中间件保护；`GET /api/sidecars` 列表轮询接口不返回完整私有配置）。
  - `POST /api/sidecar/config` body `{"id": "...", "private": {...}}` → 调 Task 1 的 `SavePrivateConfig`（`private` 序列化大小限制 ≤1MB，`id` 必须是当前已扫描到的清单 id）；命中 Program Files 只读区返回明确 `readonly_dir` 错误码（HTTP 403 + 结构化 `code`）；成功后插件按自身 watch 热重载或后续 `need_config`/`ready` 变化由 Manager 感知（若 `entry`/`api_version` 未变不主动重启子进程）。
  - `POST /api/sidecar/open-panel` body `{"id": "..."}` → **只读 `id`，忽略/拒绝任何客户端传来的 `url` 字段**；从 Manager 当前实时内存快照与已解析清单计算面板地址：
    1. 私有 `panel_url` 非空（要求解析后 scheme=http、host 为 `127.0.0.1`/`localhost`/`::1`、端口在 1..65535）；
    2. 否则 `panel == "sidecar"` 且当前插件 `running` → 用当前动态端口拼 `http://127.0.0.1:端口/`（代码里用 strconv 拼接，此处仅示意）；
    3. 否则 `panel_port` 为 1..65535 整数且当前插件 `running` → 用 `panel_port` 拼 `http://127.0.0.1:端口/`（同上）；
    4. 都不可用 → 返回 JSON 错误码 `panel_unavailable`（HTTP 409）。
    拼 query 参数（`url.Values` 编码）：`gateway`（magpie 本机 OpenAI 网关 `/v1` 地址，实施时查现有网关地址 helper，若无则回退 `http://127.0.0.1:3425/v1`）、`plugin`（原插件 `id`，与 C 一致便于面板显示）、`models`（桥接后完整模型名逗号表，如 `sp-hermes/model-a,sp-hermes/model-b`）；**不带 `key` 参数**（避免把 magpie 网关密钥放进 URL 历史，文档写明）。严格复校最终 `u.Scheme=="http"`、`u.User==nil`、hostname 属于 loopback、字符串无控制字符/引号/尖括号/换行后，返回 `200 {"url": "最终URL"}`。**后端此接口不直接弹浏览器**（返回前不调用 `w.OpenURL`）：前端拿到 `data.url` 后，桌面模式调现有 `api("open", {url})`（走 Wails `Browser.OpenURL` 打开系统默认浏览器），`web` 模式用 `window.open(url, "_blank", "noopener")`——与 `app.js:196` 的既有双模式行为完全一致，且 URL 推导函数可纯单测。
  - 安全测试：确认这些新路由挂在与现有 `/api/...` 相同的中间件链下，跨源 iframe 请求/`Origin: null` 按现有 `apiFramed`/`windowPage` 规则被拒绝（参考现有 GUI 安全测试写法加一条针对 `/api/sidecar/open-panel` 的测试）。
  - 生命周期单例：`sidecar.go` 内用 `sync.Once` 或注入 `Deps` 创建 GUI 单例（路径默认走 `appdir.Config()`），`app.go` `OnShutdown` 调带超时（`context.WithTimeout(..., 8*time.Second)`）的 `Close`；`OnShutdown` 清理函数内部自身也有硬上限，不无限阻塞。测试用 `Deps` 注入临时目录与 `t.TempDir()`，**绝不启动单例连接真实 B 目录**。
- **步骤**：
  1. 先写 `sidecar_test.go`（URL 优先级、非 loopback `panel_url` 拒绝、`open-panel` 拒收 body.url、token 不出现在响应、`readonly_dir`、冲突码、Shutdown 清理），跑 `go test -mod=readonly ./internal/gui -run 'Sidecar' -count=1` 记录 FAIL。
  2. 实现路由与接线；在 `internal/cli/settings_parity_test.go` 按文件内 `notYet` 格式逐条写明原因（例如本机 Sidecar 进程生命周期与桌面面板打开仅由窗口管理器实时状态提供，无独立 CLI 对应；若文件测试要求更严格的格式以测试报错为准修正），跑通：
     - `go test -mod=readonly -tags nogui ./internal/gui -run 'Sidecar|TestEveryRouteIsNamedForTheCLI|TestCoreScriptBudget' -count=1`
     - `go test -mod=readonly ./internal/cli -run 'Route|Parity' -count=1`（先 grep `settings_parity_test.go` 中的 `func Test` 名，跑实际存在的测试名并写进提交 body）
  3. 跑 `internal/gui` 与 `internal/cli` 相关包测试并 `-race` 跑新增测试。
- **提交计划**：subject `gui: add sidecar management routes and loopback panel opening`；body 记录 FAIL→PASS 与 CLI 路由守卫测试结果、`Issue-Log: IL-20261228-03`。

### Task 5：GUI 前端 `sidecar.js` 区块、🌐 按钮、最小 `app.js` 挂钩与五语言 i18n

- **关联 Issue-Log**：`IL-20261228-03`
- **目标文件**：
  - `internal/gui/assets/sidecar.js`（新建，全部界面渲染与轮询逻辑）
  - `internal/gui/assets/app.js`（只加极小挂载点，**codeBytes 增量 ≤ 400 B**）
  - `internal/gui/assets/i18n.js`（只在 `zh`、`zh-TW`、`ja`、`de`、`ko` 五个对象中加英文 key 对应译文，英文 key 用 `t("...")` 直接出现在 `sidecar.js`）
  - 可选新增纯逻辑测试或 GUI 源守卫验证（不放宽任何现有守卫）
- **行为契约**：
  1. `sidecar.js` 导出挂载函数（如 `mountSidecar(el, api, t)` 或读取与 `cardactions.js`/`updatesource.js` 相同的模块全局约定——实施时先读这两个文件确认模块作用域怎么访问 `t`/`api`/`el`/`statusErr`，照其写法保持一致）。
  2. 在 Providers 页视图内合适位置插入容器（例如列表顶部或独立分隔卡片区域，执行时读 `renderProviders` 上下文选不破坏现有行事件与右键菜单的位置），包含：
     - 标题「Sidecar 插件」（`t("Sidecar plugins")`）+ 简短说明与根目录输入框（placeholder/label 走 `t()`）+ 保存按钮（调 `api("sidecar/dir", {dir})`）；未配置目录时明确显示未启用提示，不轮询刷错误。
     - 每行：名称与 `id`、类型徽标（`chat` → `t("Chat")` 或现成翻译；`service` → `t("Service")`）、本地化状态标签（`running` / `stopped` / `need_config` / `conflict` / `error` / `starting` 映射到 `t()` key）、错误/冲突摘要（如 `port_conflict` 带端口号本地化提示）、「启动」/「停止」按钮（请求期间防重复点击）、「配置」按钮展开内联 JSON 编辑器（只编辑 `provider_private_configs`，从后端快照或单独只读字段获取初值——若后端需要为编辑器返回 `private` 配置初值，在 `GET /api/sidecars` 中返回 `provider.json` 的非敏感私有配置但**必须先剥离可能含密钥的键？注意：`provider_private_configs` 里本身可能有 `mail_api_key` 等插件私有密钥** → **改为：点击「配置」时调 `GET /api/sidecar/config?id=...`（或 POST 读取动作）返回原文，且明确这是本机管理员窗口接口，受现有 `apiFramed` 保护；`GET /api/sidecars` 列表轮询接口只返回展示必需的非敏感字段，不携带完整私有配置**！同时检查任何接口响应均不含 `PLUGIN_AUTH_TOKEN`。补充该读取路由后记得同步 `route_cli_named` / parity 测试），以及 **🌐 圆形图标按钮**（内联 SVG 地球，圆形外框样式写在 `sidecar.js` 注入的样式或现有通用按钮 class 上；`title` 与 `aria-label` 均为 `t("Open sidecar panel")`；`panelAvailable` 为真且插件 running 才可点击，否则 disabled 并给原因 tooltip）。
     - 点击 🌐 调 `await api("sidecar/open-panel", {id})` 拿到 `data.url` 后，桌面模式调 `api("open", {url: data.url})`（后端走 Wails `Browser.OpenURL` 打开系统默认浏览器），`web` 模式用 `window.open(data.url, "_blank", "noopener")`（与 `app.js:196` 完全一致）。这样前端永不自行拼 URL、后端永不开任意客户端传入的地址，URL 推导逻辑用纯 Go 单测覆盖，桌面与 `magpie web` 两种运行方式行为一致。
  3. 轮询治理：仅当容器节点 `isConnected === true` 且 `document.hidden === false` 时轮询 `GET /api/sidecars`（模块级单一 interval 每 4 秒一次，页面 `renderProviders` 重绘不会新建第二个定时器）；定时器在 `document.hidden` 或 `#sidecarHost` 脱离 DOM 时直接返回不请求；行 DOM 在 JSON 内容未变时不重绘，输入框草稿与打开的编辑器不被轮询覆盖。`GET /api/sidecars` 后端只读内存快照（`GET /api/sidecars` 后端只读内存快照）。
  4. 失败反馈：API 返回非 2xx 时前端用现有 toast/错误展示函数显示本地化原因，不静默吞掉（参考 `code-standards.md`「用户被拒绝/失败要说原因」）。
- **步骤**：
  1. 先读 `updatesource.js`、`cardactions.js` 开头 30 行和 `renderProviders` 周边 40 行确认挂载方式与 `web` 全局变量（`app.js` 里判断 web 模式的变量名，照用即可）；写纯 URL/状态文案映射的可测辅助函数（如放到 `sidecar.js` export 纯函数，用 Node 内置 `node --test` 加一条测试 `internal/gui/tests/sidecar-unit.test.cjs` 用动态 `import` 测纯函数，或按现有 `tests/*.test.cjs` 的源码解析方式测试纯逻辑——实施时看 `tests/` 现有测试写法选最贴合的一种，不得引入新 npm 依赖）。
  2. 实现 `sidecar.js` 与 5 语言词条；在 `app.js` 插入尽量小的容器与懒加载调用。
  3. 运行并记录：
     - `go test -mod=readonly -tags nogui ./internal/gui -run 'TestCoreScriptBudget|TestEveryRouteIsNamedForTheCLI' -count=1`（验证预算未超、`app.js` 增量 ≤400B，实测数字写进结果表）；
     - `node --test internal/gui/tests/nav-timeout.test.cjs internal/gui/tests/page-going.test.cjs internal/gui/tests/i18n-keys.test.cjs internal/gui/tests/i18n-en-no-cjk.test.cjs`（外加新增的纯逻辑测试文件若有）；
     - `go test -mod=readonly -tags nogui ./internal/gui ./internal/uilang`（按 `docs/translating.md` 要求；在临时 HOME 沙箱跑）。
  4. 若本机具备 Playwright 浏览器环境，额外跑与 Providers 页相关的现有 GUI 冒烟测试并记录结果；若环境不可用或耗时超长，如实记「未运行（原因）」，不以本地未跑冒称通过。
- **提交计划**：subject `gui: add sidecar section and panel button to providers`；body 写 `app.js` 与 core 的 codeBytes 实测增量、i18n/预算守卫输出、`Issue-Log: IL-20261228-03`。

### Task 6：子系统文档同步、模板 V2 打磨与全量验证

- **关联 Issue-Log**：`IL-20261228-03`
- **目标文件**：
  - `docs/subsystems/sidecar-plugins.md`（新建参考文档）
  - `docs/subsystems/README.md`（表格加一行链接）
  - `docs/subsystems/gui-shell.md` / `docs/subsystems/providers-accounts.md`（按第 3 节核对后补相应事实/链接）
  - `docs/ai-framework/phase-plan.template.md`（仅把 V2 示例字符串中的 `go test -tags nogui` 补为 `go test -mod=readonly -tags nogui`）
  - `docs/ai-framework/plans/README.md`（更新本计划状态）
- **行为契约**：文档描述**当前已落地的真实行为与源码符号**，不把未实现的 G2/iframe/C 一键接管写成已有能力；写明 C 与 D 独占托管约束、Program Files 只读策略、`sidecar.json` 路径、`sp-` 前缀桥接规则与 `autoOff` 语义、🌐 URL 推导与 query 参数（不含 `key`）、验证命令。
- **步骤**：
  1. 用 grep 核对文档里提到的每个源码符号确实存在，所有 Markdown 相对链接指向存在的文件。
  2. 在临时 HOME + 固定缓存沙箱中按 §5 验证矩阵完整执行（一次只跑一套全量测试，不与其他全量套件并行）。
- **提交计划**：subject `docs: document sidecar plugin hosting and update plan index`（模板 V2 打磨若单独小提交也可，保持主题单一）；body 记录全部验证命令、退出码、未运行项及原因、`Issue-Log: IL-20261228-03`。

## 5. 验证矩阵（执行与验收共同使用）

> 统一沙箱约定（PowerShell 示例，Bash 同理）：先记录原 `$gp=(go env GOPATH)`、`$gm=(go env GOMODCACHE)`、`$gc=(go env GOCACHE)`，再设临时 `$env:HOME` 与 `$env:USERPROFILE` 为 `t.TempDir` 等价临时目录，并设回原 `$gp/$gm/$gc`；退出后恢复环境变量并删除临时目录。每个表格行填真实退出码与输出摘要，未跑写「未运行」+ 原因。

| # | 命令 | 目的 / 期望 | 实测结果（执行方填） |
|---|------|-------------|----------------------|
| V1 | `gofmt -l internal/sidecarhost internal/sidecarbridge internal/gui/sidecar.go internal/gui/sidecar_test.go`（及所有改动的 `.go` 文件） | 无输出（LF 格式合规） | ✅ 实测 `gofmt -l` 输出为空（exit 0）；LF 且无 BOM |
| V2 | `go test -mod=readonly -race ./internal/sidecarhost/ ./internal/sidecarbridge/ -count=1`（临时 HOME 沙箱） | 托管器与桥接全部测试在竞态检测下通过 | ✅ PASS（guard 修复后最终复跑：`sidecarbridge ok 3.901s`、`sidecarhost ok 7.376s`，exit 0；此前亦跑过 `GOPROXY=off` 沙箱 pass） |
| V3 | `go test -mod=readonly -tags nogui ./internal/gui -run 'Sidecar|TestCoreScriptBudget|TestEveryRouteIsNamedForTheCLI' -count=1` | 路由安全测试与两个关键守卫通过；`app.js` codeBytes 增量 ≤400 B | ✅ PASS（`ok ... 0.735s` 及懒加载单例后 `-race` pass `2.170s`）。预算实测：`app.js` 985367 → 985467（**+100 B**），core 1179460 → 1179560（**+100 B**），预算常量未改 |
| V4 | `node --test internal/gui/tests/nav-timeout.test.cjs internal/gui/tests/page-going.test.cjs internal/gui/tests/i18n-keys.test.cjs internal/gui/tests/i18n-en-no-cjk.test.cjs` | 4 个无浏览器 GUI 守卫全部通过 | ✅ 4 个官方守卫 + 新增 `sidecar-unit.test.cjs` 共 **19/19 PASS**（44s 那次全量结果；后续 `nav-timeout` 单独复跑含新增浏览器测试也通过）。注：首次 i18n 检查曾抓出 `"Open control panel"` 与 `plugins/library/i18n.js` 撞键，已改为独占键 `Open sidecar panel` 后全绿 |
| V5 | `go test -mod=readonly ./internal/cli -run 'TestEveryRouteHasACommandOrIsNamed' -count=1` | 新路由在 `settings_parity_test.go` 命名完整 | ✅ PASS（`ok ... 0.691s`，exit 0；7 个新路由均已在 `notYet` 登记） |
| V6 | `go vet -mod=readonly ./...`、`GOOS=linux go vet -mod=readonly -tags nogui ./...`、`GOOS=windows go vet -mod=readonly ./...` | 全仓三目标 vet 通过 | ✅ 三个命令全部 **exit=0**（临时 HOME 沙箱、固定 GOMODCACHE、`go env` 默认 GOPROXY 允许补下载 skydive 测试依赖模块；首轮误设 `GOPROXY=off` 因缺 pion/webrtc 下载失败，按官方模块缓存规则放开后全过）。`-mod=readonly` 下 `go.mod` 零改动 |
| V7 | 临时 HOME 沙箱下 `go test -mod=readonly -tags nogui -p 4 -timeout=15m -count=1 ./...`（整仓一次全量，同机不并行跑其他全量套件） | 全量结果如实记录，本改动引入的红全部清零 | ⚠️ **已真实跑完（32.2 分钟，exit=1）**：141 包 ok、31 包无测试文件、31 包 FAIL、149 个失败测试/子测试名。其中 `sidecarhost`（ok 6.372s）与 `sidecarbridge`（ok 3.417s）两包本身均 PASS。全量中点名本改动的 2 条全仓守卫（`netguard TestEveryDialAsksHold` 和 `redirect TestEveryClientHasARule` 点名 `bridge.go`）已修复并单独复验 PASS。其余失败集中在未改动的包（见下方说明与 `IL-20261228-04`） |
| V8 | `go test -mod=readonly ./internal/gui ./internal/uilang`（临时 HOME 沙箱） | `docs/translating.md` 指定 Go 测试 | ⚠️ `internal/uilang` PASS（`ok 0.472s`）；`internal/gui` 全包（未过滤）在 Windows 本机环境跑满 15m 超时（卡在 `TestRestartedWindowIsDrawn`，该测试此前另报窗口 `the page isn't visible`），并出现大量 symlink 权限失败（本机 `A required privilege is not held by the client`）与 6 个已在基线复现的环境红。本改动自己的 `Sidecar` 测试全部 PASS |
| V9 | `git diff` / `git status` / 仓库守卫 | 预算常量、`Provider` 字段、`retiredBuiltins`/`movers`、`Program Files` 与 C 零改动、工作区干净 | ✅ 核对通过：`core_budget_test.go`、`internal/provider/provider.go`、`internal/provider/migrate.go`、`internal/proc`、`internal/testenv` 均未改；`D:\Program Files` 与目录 C 未写一字节；基线 worktree 已 `git worktree remove` 清理；实施代码提交后 `git status` 干净（仅本回填文档待提交） |
| V10 | 全仓相关守卫复跑 + Chromium Playwright 测试 | 受影响的全仓守卫全绿；🌐 与区块在真实浏览器跑通 | ✅ 受影响守卫全过：`TestNoCommandBypassesProc`/`TestProcessToolsGoThroughAsk`、`TestEveryPackageStaysOffTheNetwork`、根包 `TestNoEagerPackageRegexps`/`TestGUIBindsNoServices`/`TestAllLazyPatternsCompile`、`internal/redirect` 与 `internal/netguard` 相关测试（含 `TestHeldDials`）全部 exit 0。Chromium 下新增 `sidecar-section.test.cjs` **4/4 PASS**（en/zh 桌面模式、🌐 点击调 `/api/open`、Start 点击、zh aria-label、4s 轮询不覆盖输入草稿、web 模式 `window.open`）。现有 `provider-find.test.cjs` 失败 `['/api/window/titlebar']`，**在基线 `304327b39` worktree 独立复跑结果完全相同**（基线固有失败，非本改动引入）。WebKit 本机未安装，记为未运行 |

## 6. 验收标准总表（Acceptance Criteria）

| 编号 | 验收标准（可观察、可复验） | 关联 Task / IL | 验证方式 | 自证结果 | 独立验收结果 |
|------|----------------------------|----------------|----------|----------|--------------|
| AC-1 | 未设置 Sidecar 目录时，启动管理器或轮询 `/api/sidecars` 不扫描、不 spawn 任何外部进程 | Task 1,2,4 / IL-20261228-03 | 单测断言 fake spawner 调用次数为 0 | ✅ `TestManagerDoesNotAutoStartOnNewOrSetDir` 断言即使 `enabledByUser:true` 预写配置也不自动拉起（start-count 文件始终 0），`SetDir` 不 spawn | ✅ 独立复验通过（见 §9） |
| AC-2 | 清单解析拒绝 `id != 目录名`、`api_version != 1`、逃逸 `entry`，容忍 BOM，缺省 `expose_all` 语义正确；坏 JSON 保留旧配置不覆盖 | Task 1 / IL-20261228-03 | `internal/sidecarhost` 对应单测名 PASS | ✅ `TestLoadManifestDefaultsAndBOM` / `TestLoadManifestRejectsInvalid` / `TestLoadConfigCorruptKeepsFileAndReturnsError` 全过 | ✅ 独立复验通过 |
| AC-3 | `SavePrivateConfig` 只合并 `provider_private_configs`、原子写入且无 BOM；对 `Program Files` 路径返回 `readonly_dir` 且目标文件 SHA 不变 | Task 1 / IL-20261228-03 | `SavePrivateConfig` 测试（含 Program Files 模拟路径测试）PASS | ✅ `TestSavePrivateConfigMergesAndBacksUp`（私有对象整体替换、顶层不变、无 BOM、`.bak-sidecar` 备份）与 `TestSavePrivateConfigRejectsProgramFilesAndCorrupt`（`ErrReadOnlyDir` 且原文件不变）全过 | ✅ 独立复验通过 |
| AC-4 | `ready` 鉴权（auth/id/port）严格；stderr 大量输出与非状态 JSON 不阻塞不误判；`need_config` 保活后补 `ready` 转 running；意外退出自动退避重启，`Stop` 后绝不重启 | Task 2 / IL-20261228-03 | 假 sidecar 进程测试在 `-race` 下全过 | ✅ `TestManagerBadAuthNotRunning`、`TestManagerNoisyStderrAndNonStatusLines`（200KB stderr + 非状态 JSON 不误重启）、`TestManagerNeedConfigKeepsAliveThenReady`（同 PID）、`TestManagerCrashRestartAndStopStopsRestarts` 在 `-race` 下全过 | ✅ 主路径独立复验通过（并发 Rescan/Start 竞态边界另列条件项 C2 跟进） |
| AC-5 | `Stop` / `Close` 回收包括孙进程在内的整棵子进程树并在有界时间内返回，不留 goroutine 泄漏 | Task 2 / IL-20261228-03 | grandchild 回收测试与 `Manager.Close` 测试在 `-race` 下 PASS | ✅ `TestManagerStopKillsGrandchildTree` 验证孙进程监听端口关闭且孙进程 PID 不在 `proc.List` 进程列表；`Close` 在 8s 有界内完成，`-race` 全绿 | ✅ 独立复验通过 |
| AC-6 | `panel_port` 或 `require_ports` 已被外部监听时 `Start` 返回 `port_conflict` 且不 spawn、不杀外部占用者 | Task 2,4 / IL-20261228-03 | 测试用占用监听器前后 `Accept`/连接均正常 + 状态断言 | ✅ `TestManagerConflictRefusesWithoutSpawnOrKill`（占用端口不 spawn、外部监听器存活）与 GUI `port_conflict`/`external_running` 错误码测试全过 | ✅ 独立复验通过 |
| AC-7 | 对话插件桥接后 `GET /v1/models` 模型（按 C 的 `expose_all`/`exposed_models` 语义过滤）可经 `magpie` Provider 发起 chat 请求；模拟插件重启换端口与换 token 后请求自动打到**新端口**并带**新 Bearer token**，上游收到的 body `model` 为纯模型名 | Task 3 / IL-20261228-03 | 双 `httptest` 假上游端到端桥接测试断言端口、Auth 头与 body model | ✅ 真实假 sidecar + 真实 `gateway.New().Handler()` 的 `TestBridgeEndToEndGatewaySurvivesPortAndTokenRotation` 通过：重启换端口换 token 后请求打到新端口、带新 Bearer token、上游收到裸 `model:"m1"` | ✅ 独立复验通过（真实网关端到端轮换测试 `-race` 通过） |
| AC-8 | 桥接重连更新绝不覆盖用户设置的 `Proxy`、`Routing`、`Fallback` 或用户裁剪后的 `Models`，也不把用户手动 `Off=true` 的 provider 强开；桥接因 sidecar 停止而自动停用的项在重启恢复后可正确恢复；`echo` 占位与 launcher 服务不生成可用对话模型 | Task 3 / IL-20261228-03 | 用户字段保留测试、`autoOff` 状态流转测试与分类测试 PASS | ✅ `TestBridgePreservesUserEditsOnTokenRotationAndClearsDir`（保留 `Proxy`、裁剪 `Models`、手动 `Off` 不被强开、`autoOff` 恢复）与 launcher/echo 分类测试通过；白名单语义经 C `vendors/remote/remote.go:146` 源码核对（空白名单=全暴露） | ✅ 独立复验通过（C 白名单语义经源码核对一致） |
| AC-9 | `GET /api/sidecars` 等响应体绝不包含运行时 `PLUGIN_AUTH_TOKEN`；`open-panel` 路由完全服务端推导 URL，`panel_url` 优先且非 loopback 拒绝，不接受客户端任意 URL | Task 4 / IL-20261228-03 | 路由测试断言响应体无 token 子串、URL 优先级与拒绝用例 PASS | ✅ `TestSidecarRoutesListOmitsTokensAndPrivate` 断言响应无 token/私有密钥子串；`TestSidecarOpenPanelURLRules` 覆盖 `panel_url` 优先、非 loopback 409 拒绝、动态端口点击时最新值、`panel_port`、停用 409 与拒收客户端 `url` | ✅ 独立复验通过 |
| AC-10 | 新路由在 `settings_parity_test.go` 登记，`TestEveryRouteIsNamedForTheCLI` 与 `internal/cli` 路由 parity 测试通过；`OnShutdown` 清理在 `handedOver` 提前返回之前执行 | Task 4 / IL-20261228-03 | V3/V5 命令 PASS + 代码行核对 | ✅ `TestEveryRouteIsNamedForTheCLI` 与 `internal/cli TestEveryRouteHasACommandOrIsNamed` PASS；`app.go` 中 `shutdownSidecars()` 位于 `stopServing()` 之后、`if handedOver.Load()` 之前 | ✅ 独立复验通过（路由 parity 守卫全过） |
| AC-11 | `app.js` 与 core script 预算**未改常量且测试通过**，实测 `app.js` 增量 ≤400 B、core 增量 ≤600 B；界面逻辑全在懒加载 `sidecar.js` | Task 5 / IL-20261228-03 | V3 测试 PASS + node 预算计算脚本输出 | ✅ `TestCoreScriptBudget` PASS 且常量未改；`app.js` 与 core 实测增量均为 **+100 B**（远低于 400B/600B 上限），全部逻辑在懒加载 `sidecar.js` | ✅ 独立复验通过（验收方独立重算 +100 B / +100 B） |
| AC-12 | 用户可见字符串全部走 `t()`，`zh`/`zh-TW`/`ja`/`de`/`ko` 五语言齐全；4 个无浏览器 GUI 守卫与 `internal/gui`/`internal/uilang` 测试通过 | Task 5 / IL-20261228-03 | V4/V8 命令退出码 0 | ⚠️ 部分：`i18n.js` 五语言键齐全（`i18n-keys`/`i18n-en-no-cjk` 全过），4 个无浏览器守卫与 `sidecar-unit` 19/19 通过，Chromium `sidecar-section` 4/4 通过；但 `go test ./internal/gui ./internal/uilang` 的 `internal/gui` 整包在本机因无 symlink 特权、沙箱误检本机 `zcode`、基线分配数红与窗口可见性测试超时未全绿（`internal/uilang` PASS）——详见 `IL-20261228-04` | ⚠️ 有条件通过（i18n/4 守卫/Chromium 全过；默认 GUI 整包环境受限；`need_config` 按钮问题列条件项 C4） |
| AC-13 | `go vet` 三目标与 `go test -tags nogui ./...` 全量结果如实记录（未跑项明确写未跑原因，不冒充全绿）；最终 `git status` 干净、`D:\Program Files` 与 C 零改动 | Task 6 / IL-20261228-03 | V6/V7/V9 实测输出与独立验收复核 | ✅ 已如实运行并完整记录：V6 三目标 vet 全 exit 0；V7 全仓 `-tags nogui ./...` 真实跑完（非全绿，141 ok / 31 fail pkgs，点名本改动的 2 条 HTTP 守卫已修复并复验绿）；V8 超时与基线红已记录；未跑/未支持项（WebKit、B 真插件接管联调）明确标未运行。V9 红线文件与 C/B 零改动已核对 | ✅ 通过（附边界说明：V7 全量在 `6578983c3` 跑完，HTTP 守卫修复于 `701a2f0c9` 复验 exit 0，未冒称最终 HEAD 全量全绿） |


### 关于 V7/V8 非全绿的补充证据说明（执行方自证附注）

- V8 后已建独立临时 worktree 指向基线 `304327b39`（不含任何 Sidecar 代码）逐条隔离对比 `TestAgentsHereKeptAllocatesNothing`、`TestGroupPassesAllocateLittleACall`、`TestStateSaysGatewayMode`、`TestPluginPageFramedRefusal`、`TestPluginAgentMissingSaysSo`、`TestProxyCheckSaysAProxyPassedBy`：6 个测试在基线与分支**全部一致失败**（分配数预算基线同为 10408 allocations、本机存在 ZCode 配置导致沙箱检出 agent、账户无 symlink 特权、Kimi 路径期望、代理探测）。对比完成后 worktree 已 `git worktree remove` 移除。
- V7 中另有若干包在 `-p 4` 下运行 855–901s 后达到 900s 超时（`internal/agent`、`internal/cli`、`internal/library`、`internal/gui`）及多类跨平台/本机工具测试失败（如 `TestFnmWinBins` 找不到 fnm 的 `node.exe`），这些包代码均未被本阶段修改，登记为 `IL-20261228-04`（`待处理`）供后续单独决策，不在本阶段擅自改动无关测试。

## 7. 风险与降级方案

- **风险 1：C 与 D 双开同一插件争用端口/账号文件** → 默认 `pluginsDir` 为空 + 绝不自动启动 + 固定端口/`require_ports` 预检冲突拒绝 + 不杀外部进程四重防护；文档明确写「同一插件同一时间只能由一个宿主运行」，本阶段用户要试用某插件需先确认它在 C 侧未运行（本阶段实现和自动测试不碰 C 运行状态，由用户在界面上手动确认后点启动）。
- **风险 2：插件私钥/token 泄露到 GUI 或日志** → 运行 token 仅存在内存实例结构，快照 DTO 与日志格式不包含 token 字段（写专门序列化测试防字段误加）；私有配置列表轮询接口不返回私有配置全文，仅点「配置」读取时经受保护的 API 读取（仅改配置用）。
- **风险 3：`provider.Save` 副作用或全局缓存导致网关不及时生效 / 覆盖用户设置** → Task 3 用双 `httptest` 上游做真实请求链路验证（不靠猜）；桥接更新前重新读现有 `Provider` 只改必要三字段，并用 `autoOff` 区分桥接停用与用户停用；若验证发现某字段会被 `normalize` 覆盖（如 `ByHand`/`Website`），在测试中抓出来后按 `provider` 的正式语义调整构造，不回改用户字段。
- **风险 4：`app.js` 或 core 预算超限** → 所有逻辑在 `sidecar.js`；若 `app.js` 挂载代码超出 400B 增量，精简挂载为容器 + 函数调用，绝不调高预算或删注释凑数。
- **风险 5：Windows 控制台弹黑窗或 `taskkill` 误伤** → `proc_windows.go` 给 spawn 与 `taskkill` 设置隐藏窗口属性；`taskkill` 只对 `Manager` 自己 spawn 且当前仍持有的 `cmd.Process.Pid` 调用，调用前加锁核对实例指针与 PID 未复用（通过 `cmd.ProcessState`/`Wait` 同步确认进程未退出或被替换）。
- **降级 / 回滚方式**：
  - 运行时降级：在 UI 把 Sidecar 根目录清空并点停止 → 托管器停掉本进程拥有的所有 sidecar，桥接把 `sp-*` provider 置 `Off=true`，普通 `magpie` 功能完全不受影响；
  - 代码回滚：各 Task 独立小 commit，`git revert` 单个 commit 即可撤回对应层；文档 commit 独立。

## 8. 交接提示词（可直接交给执行 AI）

```text
请完整执行本阶段计划，不要只写方案；严格按 Task 1 → Task 6 顺序小步实施、小步提交，并在每个 Task 完成先红后绿验证后才进入下一个 Task。

【1. 基线】
- 仓库：D:\AI_Projects\magpie；工作分支：custom-dev；计划基线 commit：304327b39eec37cc046f34df2617f67b05b75047。
- 开始前先运行 git status --porcelain、git rev-parse HEAD（若 HEAD 因计划文档提交前进而不同，记录实际最新 HEAD 并确认工作区除本计划/日志外干净，不要 reset 或 checkout 别人文件）。
- 阶段计划文件：D:\AI_Projects\magpie\docs\ai-framework\plans\2026-12-28-phase-sidecar-host-mvp.md
- 关联 Issue-Log：IL-20261228-03（先读 docs/issue-log/OPEN.md 与 docs/issue-log/2026-12-28.md 中 <a id="il-20261228-03"> 小节）。

【2. 本阶段要做】
- Task 1：internal/sidecarhost 清单解析（BOM、api_version=1、id=目录名、安全 entry）、默认 pluginsDir 为空的 sidecar.json 原子配置存储、SavePrivateConfig 原子合并写回（Program Files 只读拒绝、坏 JSON 不覆盖）。
- Task 2：internal/sidecarhost 进程监督器（--provider-serve --port 0、三环境变量、stdout JSON ready/need_config/fatal 状态机、stderr 持续排空、15s 注入超时、1s→60s 退避与 ≥30s 清零、panel_port/require_ports 端口冲突预检不 spawn、Windows taskkill /T 与 Unix 进程组树杀、Stop/Close 可取消退避与 goroutine 回收），用 testdata/fakesidecar 真实编译子进程测试（含 grandchild 树杀）并过 -race。
- Task 3：internal/sidecarbridge 分类（launcher/空模型/纯 echo 为 service 不进聊天 Provider；其他为 chat），Provider 以 sp- 前缀 upsert，重连只更新 Chat/Key/Website，保留用户 Proxy/Models/Routing/Fallback 与手动 Off（用 autoOff 区分），停止/清目录时桥接项置 Off，provider.Save 后正确触发缓存失效与网关生效（用双 httptest 上游真实请求验证换端口换 token 后打到新上游）。
- Task 4：internal/gui/sidecar.go 路由（字面量 HandleFunc：GET /api/sidecars 不泄露 token 且不带完整私有配置、GET /api/sidecar/config 读私有配置、POST /api/sidecar/dir|start|stop|config|open-panel），open-panel 纯服务端推导 loopback URL 返回 `{"url":...}`，在 providerRoutes 挂一行、app.go OnShutdown 在 handedOver 返回前清理、internal/cli/settings_parity_test.go 登记全部新路由并通过 TestEveryRouteIsNamedForTheCLI 与 internal/cli parity 测试。
- Task 5：懒加载 internal/gui/assets/sidecar.js 渲染独立「Sidecar 插件」区块（目录设置、启停、配置编辑、运行时可点的 🌐 按钮调 open-panel 拿 URL 后桌面 api("open")/web window.open），app.js 增量 ≤400 code bytes、core ≤600、绝不改预算常量；i18n.js 补齐 zh/zh-TW/ja/de/ko；过 4 个 node 守卫与 TestCoreScriptBudget。
- Task 6：docs/subsystems/sidecar-plugins.md + README 索引 + gui-shell/providers-accounts 必要同步，顺手补 phase-plan.template.md V2 的 -mod=readonly 字样，更新 plans/README.md 状态，跑验证矩阵并如实记录未跑项。

【3. 明确不做】
- 不自动接管或停止 C/外部进程的实例；冲突只报错，绝不 taskkill 非本 Manager 拥有的 PID。
- 不自动启动任何 B 目录真实插件；自动测试只用 t.TempDir() 与自建假 sidecar / httptest，绝不碰真实 ~/.config/magpie、~/.qw2api 或 D:\Program Files\opencode2api。
- 不修改正在运行的任何 localhost 服务或 C 的配置/文件；不对 D:\Program Files 下文件做任何写操作。
- 不做 G2 独立窗口、iframe 面板、跨机反代、JS usage/checkin 插件、非 chat 媒体 API、Provider 新字段、retiredBuiltins/movers 改动、plugins.json/Bun 插件体系改动。
- 未经授权不 push、不改 main、不合并分支、不修改 core_budget_test.go 预算常量。

【4. 工作方式】
- 先读 AGENTS.md、LESSONS.md（grep 检索 provider、route、bridge、i18n、budget、process 相关条目）、docs/code-standards.md、docs/subsystems/README.md 及本计划点名的参考文档。
- 每个业务行为测试先跑出「可编译但行为断言 FAIL」的真实红测试（记录测试名与 FAIL 输出），再实现到 PASS；测试绝不访问外网（httptest 环回除外），HTTP 到 sidecar 的请求 Transport.Proxy=nil。
- 所有 go test / go vet 加 -mod=readonly，在临时 HOME（同时设 USERPROFILE）+ 固定原 GOPATH/GOMODCACHE/GOCACHE 沙箱里跑，结束清理临时 HOME；涉及 goroutine 与状态锁跑 -race。锁内不做网络、Wait 或阻塞 sleep。
- commit 用 `area: plain behavior`（英文祈使短句描述行为），body 写实际运行的命令/结果、红→绿测试名和 `Issue-Log: IL-20261228-03`；只 git add 本任务明确文件，提交后核对 git show --stat HEAD；每完成一个或几个内聚 Task 更新当日 issue-log 实施记录与 OPEN.md 最后更新时间（用单独的 docs 留痕或并入文档提交，保持代码提交主题干净）。

【5. 交卷（执行方自证）】
- 回填本计划 §5 验证矩阵与 §6 AC 表「自证结果」（未跑全量或 GUI 套件必须写「未运行」+ 真实原因），计划状态改为「待验收」。
- 更新 docs/issue-log/2026-12-28.md 的 IL-20261228-03：追加全部 commit SHA 与 subject、验证证据摘要，状态改「待验收」，同步 docs/issue-log/OPEN.md 为「待验收」。上述留痕更新作为一个独立的 docs commit 提交（body 带 Issue-Log: IL-20261228-03 与检查说明）。
- 最后汇报：分支、最终 HEAD SHA、commit 链（git log --oneline main..HEAD）、每条验证命令结果、未运行项与原因；不要自己宣布整阶段已通过，交给独立 phase-acceptor 验收。
```

## 9. 验收记录（独立验收后由主会话回填）

### 第 1 轮独立验收（2026-12-28 13:49–13:56 Asia/Shanghai）

- **验收方角色**：未参与实现的独立只读子代理 `phase-acceptor`（严格只读，未改任何文件/git 状态，未碰 C 或 `Program Files`）。
- **验收日期 / 核对 HEAD**：2026-12-28 / `701a2f0c9e597aa1e9974a9efd56eec2b92474bf`（核对与代码末次提交 `bf58118d0` 之间仅隔纯 Markdown 提交 `701a2f0c9`，无代码差异；`main` 为 HEAD 祖先；验收前后 `git status --porcelain` 均为空，`go.mod`/`go.sum` 零 diff）。
- **独立复跑命令与实测结果（均在其临时 HOME 沙箱、`-mod=readonly`、`GOPROXY=off` 下）**：
  - `go test -mod=readonly -race ./internal/sidecarhost/ ./internal/sidecarbridge/ -count=1 -timeout=180s` → exit 0（墙钟 12.02s；`sidecarhost ok 8.039s`、`sidecarbridge ok 3.514s`）。
  - `go test -mod=readonly -race -tags nogui ./internal/gui -run 'Sidecar|TestCoreScriptBudget|TestEveryRouteIsNamedForTheCLI' -count=1` → exit 0（`ok 2.453s`）；`internal/cli TestEveryRouteHasACommandOrIsNamed` → exit 0。
  - 全仓守卫复跑全 exit 0：`netguard TestEveryDialAsksHold`、`redirect TestEveryClientHasARule`、`proc TestNoCommandBypassesProc`、`testenv TestEveryPackageStaysOffTheNetwork`、根包 `TestNoEagerPackageRegexps`/`TestGUIBindsNoServices`；补跑 `internal/uilang` → `ok 0.155s`。
  - node 4 守卫 + `sidecar-unit` → 19/19 PASS（墙钟 48.95s）。
  - Chromium `sidecar-section.test.cjs`：首次因验收脚本把 `LOCALAPPDATA` 也重定向到临时目录导致 Playwright 在临时目录找不到 `chrome.exe`（环境设置副作用，exit 1）；第二次保持 `PLAYWRIGHT_BROWSERS_PATH` 指向本机只读缓存 `C:\Users\ASUS\AppData\Local\ms-playwright` 后重跑 → **exit 0，4/4 PASS**（墙钟 9.05s）。此经验已写入下一阶段 Task 3 防重蹈。
  - 只读核对 V7 日志摘要文件：确认 V7 全量跑时 `headCommit` 为 `6578983c3`（早于 HTTP 守卫修复 `08a82002f`），V7 中点名本改动的 2 条报错确为 `TestEveryDialAsksHold`（bridge.go:85）与 `TestEveryClientHasARule`（bridge.go:82），二者在最终验收 HEAD 已由验收方复验 exit 0。保护文件（`provider.go`/`migrate.go`/`core_budget_test.go`/`AGENTS.md`/`CLAUDE.md`/`LESSONS.md`/`.gitignore`/`go.mod`/`go.sum`）diff 全空；C 仓库 dirty 文件均为先前遗留且与 sidecar 无关（C diff 检索 sidecar 0 命中）。

- **验收结论**：**有条件通过**。
  - 理由：Sidecar MVP 主路径 AC-1～AC-11 与全部红线在绑定 HEAD 上经独立复跑实证通过；V7/V8 非全绿属本机 Windows 权限/桌面会话/基线分配数等环境约束（基线 worktree 已复现且单列 `IL-20261228-04`），与本阶段代码无因果关系。
  - 不判直接「通过」原因：代码审查发现 4 个真实但非 MVP 主路径阻塞的缺陷 **C1–C4**（C1 `persistSetting` 写盘失败漏解 `cfgMu` 致死锁风险；C2 `Start` 锁外读 `it.m`/`it.forceKind` 与 3s `Rescan` 数据竞争；C3 同目录重复 `SetDir` 误停运行实例；C4 `need_config` 行显示「启动」而非「停止」按钮）。

- **关联 Issue-Log 处理结果**：
  - `IL-20261228-03`：**保持未关闭**，状态由 `待验收` 同步改回 `进行中` 跟踪 C1–C4；C1–C4 原文已完整写入下一阶段计划 `2026-12-28-phase-sidecar-carryover-fixes.md` 的「阶段开头：上阶段遗留」小节，待修复并独立复验通过后关闭本 IL。
  - `IL-20261228-04`：保持 **`待处理`** 并留在 `OPEN.md`（由用户另行决定是否处理环境/基线测试问题）。
  - 遗留边界项解耦说明：V7/V8 环境非全绿归 `IL-20261228-04`；代码缺陷条件项 C1–C4 归 `IL-20261228-03` 下一阶段清理。
### 条件项闭环说明（2026-12-28 追加；上方第 1 轮「有条件通过」历史结论保留不改）

第 1 轮验收条件项 **C1–C4**（以及可选打磨 **C5①**）已在阶段 2 计划 `2026-12-28-phase-sidecar-carryover-fixes.md` 中修复并通过先红后绿验证；全新独立 `phase-acceptor` 复验结论为 **「通过」**（复验核对 HEAD `77938f05eca973c4248b61da148e22696d8d7a1f`，代码语义 HEAD `dfa5b2ca1d7e35b80ccdb23badf6f3a9e9cdacaa`），AC-F1～AC-F5 全过、阶段 1 AC-1～AC-11 回归未破坏。至此本阶段遗留代码条件项已全部闭环，`IL-20261228-03` 已关闭（非代码类基线/环境测试问题由 `IL-20261228-04` 独立 `待处理` 跟踪）。未运行项（WebKit、真实 B 插件受控接管联调等）同阶段 2 §9 记录。