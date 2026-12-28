# 阶段计划目录

这里存放 `custom-dev` 分支各阶段的实施与验收计划实例，命名格式：

```text
YYYY-MM-DD-phase-<slug>.md
```

## 使用规则

1. 新建计划复制 [../phase-plan.template.md](../phase-plan.template.md)，填写后替换掉所有 `<...>` 提示。
2. 计划头部必须列出关联的 `IL-YYYYMMDD-NN` 编号（对应 [issue-log 目录约定](../../issue-log/README.md) 中的条目）。
3. 每份计划只写自己阶段的详细 Task；下一阶段计划在上一阶段验收后，**基于上一阶段真实落地的 commit SHA、接口签名和文件清单**再细化，不提前批量写死。
4. 若存在未通过项，必须写入下一份计划的「阶段开头：上阶段遗留」小节，并在 `../../issue-log/OPEN.md` 中保持可见。
5. 验收完成后，计划文件本身作为历史档案保留（不删不改历史验收结论；后续补充复验以追加记录方式写明新 HEAD SHA 与时间）。

当前阶段计划索引（最新在前）：

| 日期 | 计划文件 | 关联 IL | 状态 |
|------|----------|---------|------|
| 2026-12-28 | [2026-12-28-phase-sidecar-dialogs-and-oc2a-import.md](2026-12-28-phase-sidecar-dialogs-and-oc2a-import.md) | `IL-20261228-09`、`IL-20261228-10` | 实施中（计划已确认） |
| 2026-12-28 | [2026-12-28-phase-sidecar-provider-row-integration.md](2026-12-28-phase-sidecar-provider-row-integration.md) | `IL-20261228-08` | 已通过（第 2 轮有条件通过后 F1 已清零，IL-20261228-08 已关闭） |
| 2026-12-28 | [2026-12-28-phase-sidecar-ui-and-model-exposure.md](2026-12-28-phase-sidecar-ui-and-model-exposure.md) | `IL-20261228-08` | 已通过（第 1 轮有条件通过后 N1–N4 已闭环；后续阶段 2 亦已通过） |
| 2026-12-28 | [2026-12-28-phase-sidecar-carryover-fixes.md](2026-12-28-phase-sidecar-carryover-fixes.md) | `IL-20261228-03`（遗留 C1–C4 关联 `IL-20261228-04`） | 已通过（独立复验通过，上阶段条件项已全部闭环） |
| 2026-12-28 | [2026-12-28-phase-sidecar-host-mvp.md](2026-12-28-phase-sidecar-host-mvp.md) | `IL-20261228-03` | 有条件通过（C1–C4 遗留转入下一阶段清理） |
