---
description: 起草阶段实施计划（含验收表、issue-log 关联与交接提示词）
---

为当前阶段起草一份可执行、可独立验收的实施计划。元规范见 `docs/ai-framework/phased-plan-driven.md`，模板见 `docs/ai-framework/phase-plan.template.md`。

执行要求：

1. **先读再规划**：
   - 读 `docs/ai-framework/phased-plan-driven.md`、`docs/issue-log/README.md`、`docs/issue-log/OPEN.md`、根目录 `AGENTS.md`。
   - 检索 `docs/ai-framework/plans/` 下最近一份相关阶段计划，把其中未通过的验收项/遗留问题准备填入「阶段开头：上阶段遗留」。
   - 查看 `git status`、当前分支与 `git rev-parse HEAD`；确认当前分支（默认应为 `custom-dev`，不在 `main` 上规划自定义实施）。
2. **Issue-Log 对齐（必做）**：
   - 本阶段对应的需求/问题必须有 `IL-YYYYMMDD-NN` 编号。若用户输入的目标尚未登记，先按 `/issue` 的规则在当日 `docs/issue-log/YYYY-MM-DD.md` 与 `OPEN.md` 登记并分配 ID。
   - **若目标命中 `OPEN.md` 中的「暂缓」或历史「已取消」项，必须停下提醒用户，除非用户明确说恢复/重新启动，否则不做实施计划**。
3. **开工前一次问清三件事**（如果用户在参数里已经明确给出某项，则不重复问）：
   - ① 运行模式：交互式（默认，计划写完等确认再实施）/ 目标模式（后续自主连续推进，红线仍需授权）。
   - ② 审查档位：标准（默认，含红绿测试 + 独立验收）/ 加强（额外独立 diff 审查与竞态/跨平台专项）/ 轻量（**仅限纯文档/本地配置**，业务代码不可选）。
   - ③ 本次是否只产出计划等你确认，还是「规划并立即开始实施」。
4. **调用 `@phase-planner` 子代理**（若当前环境支持子代理委派，使用 Task 工具调用 `phase-planner`；不支持时由你本人读取并严格扮演 `.opencode/agents/phase-planner.md` 中的角色）起草计划：
   - 文件写到 `docs/ai-framework/plans/YYYY-MM-DD-phase-<slug>.md`，替换模板中所有 `<...>` 提示。
   - 验证命令必须是本仓库真实存在且适用的命令（参考 `docs/code-standards.md` 的 Acceptance criteria），不得编造 `npm test` 之类脚本；测试用临时 HOME 沙箱。
   - 同步在 `docs/ai-framework/plans/README.md` 的索引表添加一行（最新在前），并在对应 issue-log 条目中补上计划路径与 Task 编号（保持状态为 `待处理` 或 `进行中`，不要提前写「已通过」）。
5. 汇报：计划文件路径、关联 `IL` ID、Task 数量、建议是否先解决上阶段遗留，以及下一步操作（确认后执行，或用 `/handoff` 导出执行提示词）。不擅自 push。

人类补充的阶段目标与约束：

$ARGUMENTS
