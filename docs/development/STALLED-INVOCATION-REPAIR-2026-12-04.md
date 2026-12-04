# accepted 停滞的有界结算

## 事实与边界

已有 `coreb_invocations.created_at` 和 `coreb.Invocation.CreatedAt`，无需增加数据库字段。调用拥有者持有 advisory lock，提交 running 后才执行 Provider。原代码已有启动 Resume：重派 accepted，对无拥有者 running 按既有规则处理。因此交接文档的“只有 Stop 处理”不完整。

另一个关键区别：exportcheck checkpoint 的 Round.State 在 readDecision 看见 accepted/running 时不会更新。`latest-run.json` 中 accepted 并不能证明底层 coreb 仍是 accepted，更不能单凭它断言请求没发出。`narrow-020` 目录只有快照等文件，缺底层调用终态；本轮未修改原现场，也未将它标成修复后通过。导致历史停滞的具体原因仍未证实。

## 改动

- coreb `ExpireAccepted` 使用数据库时钟，阈值 120 秒；只处理实际状态 accepted、确已过期、当前 actor 有 editor 权限且会话身份代次匹配的调用。
- 先只读筛选过期状态，再争用与 invoke 相同的拥有者锁。不会短暂占住新鲜 accepted 的锁而导致正常 invoke 的 try-lock 失败。
- 同事务锁会话和调用行，复查状态，写 timed_out、finished_at 和 `coreb.invocation.accepted_timeout` 审计；审计失败整体回滚，重复处理不重复写审计。
- exportcheck.readDecision 先执行有界结算，再沿现有失败处理。主 Agent 运行进入 blocked/invocation_timed_out；Worker 沿既有失败回报路径处理，不冒充成功。
- invoke/Resume 同样检查过期 admitted 请求，防止重启给它新的派发窗口。该新增规则不回收 running，不重派请求、不增加预算、不新建调度器或迁移。

调度器和数据库正常可用时，该机制能把真正无人拥有的过期 accepted 变为明确终态。服务整体停止期间无法自行写状态；需恢复进程。它不保证修复未知的进程回收、数据库不可用或全部 running 停滞。

## 验证

证据目录：`work/codex-stall-repair-20261204/`。外部模型调用 0。

- `vet.log` / `race.log`：全仓 vet 和 19 个有测试 Go 包 race 通过。
- `readback-storage-go.log`：真实临时 PostgreSQL 四项 integration 测试通过，包含本轮过期结算及前轮三项账本存储回归。
- 过期测试覆盖：旧 accepted 超时、新 accepted 不动、running 不动、重入审计一次、审计故障回滚、拥有者锁竞争跳过、viewer 拒绝、释放同会话 pending 唯一索引、Resume 超时且无派发记录，以及生产 readDecision 将 run 的 blocked/invocation_timed_out 写入数据库并读回。
- 同会话后续 admission 只验证数据库唯一索引释放；没有将手工 fixture 插入说成一次新的完整 HTTP/模型任务。
- 没有追加真实模型任务，没有重跑全部旧版 Python 兼容套件。

先前两轮修复已独立提交 `24b4d19`。用户既有引用说明及 advance.go 文本拼接改动保留，不纳入本轮提交。未推送远端。
