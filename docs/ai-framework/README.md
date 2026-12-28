# 本地阶段交付与留痕工作流（custom-dev 专用）

本目录与 `docs/issue-log/` 共同构成 `magpie` 自定义分支（默认 `custom-dev`）的本地研发工作流。
它裁剪自 `ai-framework-skill`，并按本仓库的硬性规则做了适配：

- **官方规则优先**：本工作流只做「计划、交接、留痕、独立验收」，不替代也不放宽 [AGENTS.md](../../AGENTS.md)、[LESSONS.md](../../LESSONS.md)、[docs/code-standards.md](../code-standards.md)、[子系统设计文档](../subsystems/README.md) 与 [翻译规范](../translating.md)。
- **上游文件零改动**：不修改根目录 `AGENTS.md`、`CLAUDE.md`、`LESSONS.md`、`.gitignore`，不安装 git hook，不引入任何第三方插件或前端脚手架。
- **测试不打折**：任何业务代码修复都必须带「还原旧代码会失败」的测试；所谓档位只调整审查/验收的独立角色深度，不允许跳过测试。

## 两大能力

| 能力 | 位置 | 作用 |
|------|------|------|
| 阶段化计划驱动 | [phased-plan-driven.md](phased-plan-driven.md)、[phase-plan.template.md](phase-plan.template.md)、[plans/](plans/README.md) | 定边界 → 写阶段计划（含验收表与交接提示词）→ 实施 → 独立审查/验收 → 未通过项下放下一阶段 |
| 问题/需求留痕（issue-log） | [../issue-log/README.md](../issue-log/README.md)、[../issue-log/OPEN.md](../issue-log/OPEN.md)、`../issue-log/YYYY-MM-DD.md` | 每个需求/缺陷有唯一 `IL-YYYYMMDD-NN` 编号，贯穿计划 Task、commit、验收结论与状态流转 |

两条线通过 **Issue ID（`IL-YYYYMMDD-NN`）** 串联：

```text
用户原话（当日 issue-log 条目 IL-...）
  → OPEN.md（未关闭期间始终可索引）
  → 阶段计划 Task #N（计划头部列出关联 IL 编号）
  → Git commit（body 写明 Issue-Log: IL-... 与验证记录）
  → 独立验收报告（验收表编号 + 实际命令输出摘要）
  → 关闭条目（从 OPEN.md 移除，完整证据永久留在当日 issue-log 与 git 历史中）
  ↘ 未通过/遗留项 → 下一阶段「阶段开头：上阶段遗留」+ issue-log 未关闭记录
```

## 在不同 AI 环境中的用法

### 1. 在 OpenCode 中

本仓库只提供纯文本命令与子代理定义（位于 `.opencode/commands/` 与 `.opencode/agents/`），没有配置外部插件：

| 入口 | 用途 |
|------|------|
| `/issue <需求或问题描述>` | 登记新条目到当日 issue-log 与 `OPEN.md`；也可用于更新状态（如 `/issue 更新 IL-20261228-02 进度：...`） |
| `/plan-phase <阶段目标>` | 调用 `@phase-planner` 起草阶段计划（自动带上关联 IL 编号与上阶段遗留） |
| `/handoff <计划路径>` | 从既有计划提取/生成可直接交给执行 AI 的完整提示词 |
| `/accept-phase <计划路径>` | 调用只读的 `@phase-acceptor` 独立验收，主会话把结论回填计划与 issue-log |

OpenCode 会自动加载根目录 `AGENTS.md`。本工作流的附加规则由各命令和计划文件显式引用，无需改动 `AGENTS.md`。

### 2. 在 LobsterAI / 其他 AI 会话中（无 `.opencode` 斜杠命令时）

直接用自然语言说明即可，AI 按相同文件规范执行：

- 「按阶段流做 XXX」→ 先登记/关联 issue-log 条目，再按 [phased-plan-driven.md](phased-plan-driven.md) 起草阶段计划，经确认后实施。
- 「继续阶段 YYY」→ 先读 `docs/issue-log/OPEN.md` 与对应计划文件，核对 `git log` 与当前 HEAD，从最近未完成 Task 继续。
- 「验收阶段 YYY」→ 通过 `subagent` 启动一个只读独立子代理扮演 `@phase-acceptor`（把 `.opencode/agents/phase-acceptor.md` 作为其角色指令），拿到报告后由主会话回填留痕。
