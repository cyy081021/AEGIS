# 已反驳问题的覆盖补查修复

基线 `f09c5ca`，Harness 工作区；本轮改动未提交、未推送。保留已有修改和所有历史运行原件。

## 原因与修复

`shared-reports-narrow-016` 和 `017` 的第 4 轮用 exclude 反驳问题，第 6 轮分别用原先未完成的 attribute / reproduce 记录另一对象检查，却被 `question_is_closed` 拒收。命题已有反例，并不意味着覆盖工作结束。

在已有 `research-revision@1` 下，应用入口允许 `refuted` 问题补记声明过、尚无证据的检查。新增 Ledger.Supplement 复用原 Record 的来源、交付批次、项目/run、结论枚举和依据验证；必须已有绑定证据的反例。补查保持原问题状态、原因和全部已完成检查，只追加 checked 事件。已完成检查不可覆盖，未声明检查、未送达/跨项目证据及其他关闭状态仍拒绝。旧 Record 以及未启用修订契约的应用行为不变。

版本 3 状态说明仅在启用修订契约时说明此例外；原来用户的引用说明保留。没有新表、迁移、Runtime、重试循环或模型调用额度调整。

## 验证与范围

原件目录：`work/codex-supplement-repair-20261204/`。

- `final-targeted.log`：question/exportcheck 的 race 测试，涵盖三种补查结果、原反证/历史保留、重复/未声明/未送达/跨项目拒绝以及其他状态拒绝。
- `ledger-final-go.log`：真实临时 PostgreSQL 的三个带 integration 标签测试，包含应用检查接纳 → 保存 → 新事务读回 → 再保存幂等 → 重载后禁止覆盖。
- `vet.log`、`race.log`：全仓 vet/race；最后收紧绑定反例条件后另跑 `final-vet.log` 与定向 race。
- 此轮没有重跑 16 项旧版 Python 兼容套件，没有外部真实模型调用，也没有将旧 narrow 运行改为通过。

注意：017 的模型将局部正常响应与全局命题反驳混写在一个 check 中。本修复只解除合法补查的入账阻塞，不证明该判断具有正确的专业语义，更不证明 Worker 协作和迁移能力。剩余判断质量仍需原始报文复核。
