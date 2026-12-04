# accepted 派发前停滞：诊断补齐与证据边界

日期：2026-12-04。基线：`9381ac9`，分支 `harness/continuation-v2`。

本次修复的是“派发前失败没有阶段诊断”的缺口，不能宣布 narrow-021 原因已经查实或停滞根因已经消除。上轮超时结算将无限等待变成明确失败；本轮让后续同类失败可定位。真实 Worker 执行回报、全面深入研究和模型判断稳定性均不由本次工程测试证明。

## 已核对与仍未知

- `internal/coreb/store.go` 的 Create、Append 都先成功提交登记事务，再调用 `s.dispatch`。因此“派发在登记事务提交前开始”不符合当前源码。
- 120 秒 context 从 dispatch 开始，覆盖取得数据库连接、锁、校验、审计及提交，不仅覆盖 Provider 请求。
- accepted 到 running 之间有多条提前返回路径。历史空日志不足以区分连接耗尽、锁等待、校验返回或事务错误，不能据此认定协程未运行。
- narrow-021 现存材料显示最终 blocked / invocation_timed_out；没有足够的派发前阶段记录来确定原故障原因。不得将本轮人为注入的故障追认成历史原因，也不得将 run checkpoint 中的 Round.State 直接当作底层调用当前状态。

## 改动

复用现有日志，在 queued、数据库连接、owner lock、会话/调用行锁、授权及历史检查、输入检查、preflight、running 更新、审计和提交处写固定阶段名、项目/会话/调用 ID、相对毫秒和错误类别。入阶段即记录，早退补总结；排队耗时延续到 invoke。保留原先被忽略或被局部变量遮蔽的错误类别。

日志不包含原始错误文本、SQL 参数、请求正文、材料或凭据；SQLSTATE 只接受五位大写字母/数字。`dispatch_committed` 仅表示派发事务已提交，不代表 Provider 收到请求、模型回答或研究成功。`owner_busy` 仅表示本次尝试未获得锁，不代表整个运行必然失败。

不增加自动重发、队列、状态表、迁移或新 Context 机制；不放宽授权/证据校验，不改研究提示、调用预算和历史原件。诊断用例保留 accepted 是有意的：它们只验证记录，超时结算仍由已有路径负责。

## 实际验证

环境：WSL Ubuntu、Go 1.26、临时 PostgreSQL 18，本轮外部模型调用 0。

测试针对当前工作树，包含用户预存的 `internal/exportcheck/advance.go`、`internal/exportcheck/question_state_view.go` 和 `integration/specialist_deepseek.py` 修改；本次不修改或提交这三项，不能将结果宣称为纯净提交的独立复测。

- `go vet ./...`：exit 0。
- `go test -race -count=1 ./...`：exit 0，19 个有测试包通过。
- `python3 integration/question_ledger_roundtrip.py`：exit 0。带 `-tags integration` 实际执行：四类派发故障（连接池耗尽、owner 锁占用、会话行锁超时、assembly JSON 形状错误）、两项日志单测，以及原有四项 exportcheck 实库测试。四类故障均核对精确阶段，Provider 计数为 0，底层调用保持 accepted。不是通过未加载 integration 文件的空运行得到 PASS。
- 仓库短回归 `sh integration/verify_v041.sh`：exit 0，历史短回归与 v0.4.1 平台契约通过。未启用可选 `AEGIS_VERIFY_RESEARCH=1` 扩展套件。首次构建的 Git 状态采集曾较慢，但自行完成，未使用临时启动器或重跑此套件。

新增实库测试仅覆盖上述四类代表性故障，未穷举所有派发前分支。未执行新的真实模型任务，未证明历史 accepted 停滞不再出现。

原始输出在 `work/codex-dispatch-diagnostics-20261204/`：`vet.log`、`race.log`、`storage-diagnostics.log`、`storage-ledger.log`、`short.log`。runner 支持 `AEGIS_QUESTION_LEDGER_LOG` 与 `AEGIS_DISPATCH_DIAGNOSTICS_LOG` 指定新批次文件，避免反复覆盖诊断记录。

## 下一步仅处理具体阻塞

下一次既定任务使用本提交并保留服务日志。若再次停滞，按同一 invocation ID 对照最后一个 enter、failure 和退出记录：先区分没进入协程、连接/锁等待、校验返回、审计/提交失败，再修被证实的路径。只有 queued 而没有下一阶段也不能单凭这一点证明调度器故障，仍须对照进程是否存活。不为了制造成功盲目重发模型请求；定位后回到 Worker 实际执行、回报改变主 Agent 判断的任务。
