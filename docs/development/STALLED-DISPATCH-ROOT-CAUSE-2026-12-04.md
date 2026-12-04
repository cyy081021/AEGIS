# accepted 停滞：根因、修复与原路径回放

日期：2026-12-04。基线 `fcbba73`，分支 `harness/continuation-v2`。

## 结论

已定位并修复 narrow-021 对应的确定性停滞：CloudDeployment 已允许 80 KiB 的 messages，`coreb_provider_dispatches.request_body` 却仍有原先 64 KiB 的 CHECK。第六轮 messages 为 69,989 字节，完整请求为 70,148 字节。容量准入成功，随后写派发账本触发 SQLSTATE 23514；同一事务尚未提交 running，回滚后留下 accepted，旧代码没有重试或结算这次早退。上轮增加的超时结算最终把它转为 timed_out，但没有解除这条路径的阻塞。

问题在两个层次的上限不一致，不是模型请求超时、协程没有调度，也不是登记事务尚未提交。Create/Append 的登记确实先 commit 再 dispatch。

本次包含**原研究路径的修复前后回放**，不是只增加日志或凭单测推断解除阻塞。不能从本次证据推出所有历史停滞都同因，或真实 Worker 协作、研究质量已通过。

## 前后对照

沿现有 HTTP research API、CloudProvider、真实临时 PostgreSQL、Execution 和本机合成目标运行。使用本地 TLS fixture 拦截 Provider 请求，输入前五条历史模型回复；固定原目标 ID、目录顺序和缺陷位置，保留原 mission/manual。回放允许本地端口、时间和制品元数据随新实例变化，不宣称整个请求字节与原运行完全相同。第六条 finish 由夹具提供，仅用于确认运行能正常收尾。

| 项目 | 修复前 `codex-stall-replay-002` | 修复后 `codex-stall-replay-003` |
|---|---|---|
| 第六轮 messages | 69,989 bytes | 69,989 bytes |
| 第六轮派发 | dispatch_record / SQLSTATE 23514 | dispatch_committed，实际收到本地 Provider 回应 |
| 第六轮完整请求入账 | 无，事务回滚 | 70,148 bytes，capacity verified，invocation succeeded |
| 本地 Provider 请求 | 5 | 6 |
| 实际本机工具执行 | 4 | 4 |
| 运行结果 | blocked / invocation_timed_out | finished / model_finished |
| 外部模型调用 | 0 | 0 |

回放结果的通用 `model_calls` 字段是原驱动的发送计数；本批均为本地假 Provider，不能登记为新增 DeepSeek 实测。通用 accounting 字段会读到历史回复的 usage，其估算不代表本批新增支出。旧真实运行原件未修改。`001` 在启动前因挂载盘 git diff 超时失败，没有调用 Provider；后续改成明确标注范围的源文件哈希采集。

原始前后证据：`work/codex-stall-replay-002/`、`work/codex-stall-replay-003/`。便携回归材料 `integration/fixtures/stalled_dispatch_narrow021.json` 只摘取前五条原始 response、来源哈希与目标事实，逐条核对原始 response SHA-256。

## 修复范围

- 在 agentruntime 定义 `MaxCloudRequestBytes = 80 KiB + 1 KiB`，仅给已允许的 messages 加固定协议封装余量；消息输入上限仍为 80 KiB。生成完整请求时验证这个上限。
- Provider ledger 沿现有 `EnsureProviderLedgerTx` 显式移除旧自动命名的 65,536 字节约束，建立命名的 82,944 字节请求约束。仅改 CREATE TABLE 无法升级已有库，因此使用同一迁移事务执行 ALTER；不重写历史请求。
- `CheckProviderLedger` 检查准确的已验证约束，并拒绝旧约束残留、缺失或错误上限，提示先 migrate，避免旧库启动后继续静默停滞。
- 保留哈希、PK/FK、回执仅一次写入和不可变触发器。未改模型输出、引用接纳、授权规则、研究提示、自动重试或 Worker 流程；未增加队列、Runtime 或 Context 机制。

## 验证

- 修复前回放复现第六轮 23514，修复后同一路径 finished；`stalled_dispatch_replay.py --verify-only` 对两份已保存结果断言通过。
- 两个 Provider 最大合法 messages 的完整封装测试：通过；验证原消息字节不变且 wire 落在账本上限内。
- coreb / agentruntime 定向 race：通过。
- 真 PostgreSQL 迁移及边界测试：旧约束拒绝 65,537 字节并核对具体约束名；迁移及重复迁移；旧 body/hash/receipt 保留；65,537 与 82,944 字节可存；0 和 82,945 拒绝；旧/缺失/残留/错误定义约束启动拒绝；回执更改及删除仍拒绝。原有问题账本与 accepted 超时实库回归也通过。日志在 `work/codex-stall-fix-20261204/`。
- 仓库 `sh integration/verify_v041.sh`：exit 0，包含全仓 vet、19 个包 race 以及历史短回归、迁移和 v0.4.1 平台契约。未启用可选 `AEGIS_VERIFY_RESEARCH=1` 扩展套件；本次专项研究路径由上述回放与迁移实库测试覆盖。

测试工作树含用户原有三处未提交修改：`integration/specialist_deepseek.py`、`internal/exportcheck/advance.go`、`internal/exportcheck/question_state_view.go`；本次不修改或提交它们。测试不是纯净提交单独复测。

## 使用与下一步

新建临时库的 init 自动建立正确约束。**已有数据库须先用新二进制执行 `aegis migrate`，再启动 `aegis serve`**，沿用原数据库连接环境；本次没有替用户连接未知持久数据库。未经迁移的新服务会明确拒绝启动，不会再悄悄沿用旧 64 KiB 约束。

可重复离线验证：`python3 integration/stalled_dispatch_replay.py --out work/<新的批次目录> --expect finished`；WSL 使用现有 Go/PostgreSQL 环境和 `GOFLAGS=-buildvcs=false`。命令只使用假凭据和本地 TLS Provider，不读取真实密钥。

当前阻塞已经有具体因果链和同路径通过证据。下一步回到既定 Worker 执行、回报与主 Agent 使用回报的真实任务；不再围绕这个已修复上限扩建基础设施。真实模型是否能稳定读准证据和深入研究仍需独立评价，不能由夹具的 finish 或零错误推断。
