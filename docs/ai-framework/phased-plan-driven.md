# 阶段化计划驱动交付规范（magpie custom-dev 适配版）

本规范适用于 `custom-dev` 分支上的跨任务、跨会话研发工作。它规定如何切阶段、写计划、交接执行和独立验收，并强制与 `docs/issue-log/` 双向留痕。

## 1. 核心原则

1. **官方规范优先，冲突时以官方规范为准**：
   - 代码与测试标准：[docs/code-standards.md](../code-standards.md)
   - 历史踩坑教训：[LESSONS.md](../../LESSONS.md)（改代码前先检索相关主题）
   - 子系统契约与设计文档同步：[docs/subsystems/README.md](../subsystems/README.md)
   - 用户可见文案与翻译：[docs/translating.md](../translating.md)
   - 入口规则：[AGENTS.md](../../AGENTS.md)
   - 本仓库特有的业务约束：改订阅/插件所有权或迁移逻辑前，先读 `AGENTS.md` 的「Built-in subscriptions that a plugin serves」与 `docs/subsystems/provider-plugins.md`，并检查 `movers` 映射与守卫测试。
2. **三原则**：
   - **任务定义落盘**：计划、边界、验收表写入 `docs/ai-framework/plans/`，不留在对话记忆里。
   - **进度靠 commit + 验收表恢复**：换会话/换 AI 后，以 `git log`、当前 HEAD 和验收表勾选状态恢复现场。
   - **交接与重跑幂等**：交接提示词自包含；同一 Task 重跑不会重复建文件、重复注册条目或制造冲突提交。
3. **与 issue-log 一体留痕**：任何进入阶段流的用户需求/问题，都必须先有 `IL-YYYYMMDD-NN` 编号（约定见 [../issue-log/README.md](../issue-log/README.md)）。一个 issue-log 条目可跨多个阶段，也可包含多个 Task；只有该条目自身的验收口径全部达成，条目才可关闭。

## 2. 运行模式与审查档位（开工前一次问清）

### 2.1 运行模式

- **交互式（默认）**：每阶段计划完成后先给用户确认，再进入实施；阶段验收后汇报结果再决定是否进入下一阶段。
- **目标模式**：用户明确给出宏观目标后，AI 自主推进「计划 → 实施 → 自证 → 独立验收 → 缺陷下放」，未完成的非阻塞人工验证项标「待人工」继续推进。
  - **红线不因目标模式豁免**（见 §3），遇到红线必须停下询问用户。

### 2.2 审查档位（只调审查深度，不调测试底线）

| 档位 | 做什么 | 适用场景 |
|------|--------|----------|
| 标准（默认） | 实现 + 红绿测试 + 沙箱内自证 + 独立验收（`phase-acceptor`） | 所有业务代码、网关、订阅、GUI 功能与缺陷修复 |
| 加强 | 标准 + 额外独立代码审查（对照 `docs/code-standards.md` 审全量提交链 diff）+ 跨平台/竞态专项（如 Linux 测试、`-race`） | 并发、安全边界、账号迁移、计费/用量、跨平台路径等高风险改动 |
| 轻量 | 仅做针对性文件/文档/守卫检查，并显式登记「未运行完整套件」及原因 | 仅限纯文档、模板、本地工作流配置；**业务代码改动不得用轻量档替代测试** |

## 3. 本仓库硬红线（写入每份计划 Global Constraints）

1. **分支纪律**：日常工作在 `custom-dev`；`main` 只用于同步上游/官方源码，不在 `main` 上直接提交自定义修改。未经用户明确指令，不合并到 `main`、不 rebase/force-push、不 push 远程。
2. **一次提交一个目标**：commit subject 采用本仓库风格 `<area>: <plain behavior>`（不用 gitmoji、不强制中文标题），commit body 必须写明：
   - 跑了哪些命令及实际结果；
   - 哪个测试在还原改动前失败（红→绿证据；纯文档等例外需明说无对应代码测试）；
   - `Issue-Log: IL-YYYYMMDD-NN`（关联条目编号，可多个）。
3. **测试安全与隔离**：
   - 测试永不访问真实外网（用 `httptest` 与真实字节样本 fixture），遵守 `testenv` 离线约定；
   - **验证类 `go test` / `go vet` / `go build` 一律加 `-mod=readonly`**：切换 `-tags`（如 `nogui`）时 Go 可能把某些依赖在 `go.mod` 中由 `// indirect` 提升为直接依赖而自动改写 `go.mod`/`go.sum`；只读模式可防止验证过程污染工作区。跑测试前后核对 `git status --porcelain`，若出现非预期 `go.mod`/`go.sum` 改动，先查明再清理；
   - 在临时 HOME 与固定 Go 缓存下跑测试（见 `docs/code-standards.md` Acceptance criteria 第 2 条），绝不读写真实 `~/.codex`、`~/.claude`、`~/.config/magpie` 等用户配置；
   - 同一台机器同一时间只跑一套全量 `go test ./...` 或 GUI 套件；全量跑在评审/推送对应的 HEAD 上。
4. **工作区整洁与防串提交**：提交前先查 `git status`，只 `git add` 本任务明确修改的文件（禁止无脑 `git add -A` 把别的会话或未排期文件卷进来）；提交后用 `git show --stat HEAD` 核对文件清单与主题一致。
5. **安全与最小改动**：提交 diff 不含密钥/token/真实凭证；不做计划外重构、不顺手升级无关依赖、不夹带私有中转地址；若改动涉及子系统契约或用户可见字符串，必须同步更新对应设计参考或按翻译规范补齐全语言文案。

## 4. 八步闭环

| 步 | 名称 | 关键动作与产出 |
|----|------|----------------|
| 0 | 定边界 + 登记 issue-log | 记录用户原话到当日 `docs/issue-log/YYYY-MM-DD.md`，分配 `IL-...` ID，加入 `OPEN.md`；明确「做 / 不做 / 红线 / 验收口径」。 |
| 1 | 摸现状与基线 | 记录当前分支、HEAD 完整 SHA、`git status`；读子系统设计参考与相关 `LESSONS.md` 条目；确认相关包当前测试基线状态。 |
| 2 | 写阶段计划 | 按 [phase-plan.template.md](phase-plan.template.md) 写到 `docs/ai-framework/plans/YYYY-MM-DD-phase-<slug>.md`。若有上一阶段，把未通过/未验证项原文放入「阶段开头：上阶段遗留」，并链接对应 `IL` ID。后续阶段计划必须贴着上一阶段真实落地产物（真实接口签名、文件路径、测试名、commit SHA）编写，不提前批量写死未来细节。 |
| 3 | 写交接提示词 | 计划末尾附五段式提示词（基线 / 做 / 不做 / 工作方式 / 交卷），零上下文可复制执行；可用 `/handoff` 单独导出。 |
| 4 | 实施 | 按 Task 1→N 顺序执行；每 Task 先写失败测试并实际跑出 FAIL（记录失败信息），再实现至 PASS；小步提交，commit body 关联 `IL` ID 并记录验证结果。发现计划外问题：先记 issue-log（或作为原条目补充），不悄悄扩大范围。 |
| 5 | 执行方自证 | 跑计划写明的验证命令；回填计划任务勾选与自证摘要；更新当日 issue-log 的修改记录、commit SHA 和验证证据，状态改为 `待验收`，同步 `OPEN.md`。 |
| 6 | 独立审查与验收 | 调用只读独立角色 `phase-acceptor`（在 OpenCode 中用 `/accept-phase`，在 LobsterAI 中用 `subagent` 加载 `.opencode/agents/phase-acceptor.md`）。验收方不参与实现、不改业务代码，核对 reviewed HEAD SHA 与 diff、复跑关键验证、审红线，输出「基线 / 对照表 / 结论 / 下一步」四段报告。主会话将报告摘要与结论写回计划验收记录及 issue-log。 |
| 7 | 流转与关闭 | **通过**：对应 `IL` 条目若全部验收口径已达成 → 状态改 `已关闭`（附关闭时间与证据），从 `OPEN.md` 移除。**有条件通过 / 不通过**：`IL` 保持未关闭（`OPEN.md` 状态同步更新），未通过项原文写入下一阶段计划「阶段开头：上阶段遗留」，并在 issue-log 登记关联或新建后续 `IL` 子项。 |

## 5. 缺陷下放与「不假全绿」规则

- **下阶段优先清旧账**：只要上一阶段存在未通过的验收项或代码审查阻塞项，下一阶段必须先处理「阶段开头：上阶段遗留」，全部回归通过后才推进本阶段新功能（除非用户明确批准拆分或延后，且延后原因写入 issue-log）。
- **未做 ≠ 失败，但必须显式**：因档位或人工条件未执行的检查标「未执行 / 待人工」，并说明原因；不得写成 ✅。
- **「在 main 上也失败」不是基线**：按 `docs/code-standards.md`，主分支上的红测试是需要定位的 bug，不能拿来做放行借口；遇到与本改动无关的红测试，登记进 issue-log 并附上是否阻塞本阶段的判断依据。
- **结论绑定具体提交**：验收结论只对验收时核对的 HEAD commit SHA 负责。验收后若有新提交，需对受影响项复验并更新记录。

## 6. 计划与日志文件命名

- 阶段计划：`docs/ai-framework/plans/YYYY-MM-DD-phase-<slug>.md`（`<slug>` 用英文小写短横线，如 `gateway-key-rotation`）。
- 每日 issue-log：`docs/issue-log/YYYY-MM-DD.md`（按 Asia/Shanghai 本地日期）。
- 开放索引：`docs/issue-log/OPEN.md`（只列未关闭项；关闭后移除行，明细留在日期文件中）。

以上新增目录均只存在于自定义分支，`main` 同步上游时不会与官方同名文件冲突。
