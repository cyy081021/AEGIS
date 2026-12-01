# 单次契约纠错修复验收

日期：2026-12-01。分支：`harness/continuation-v2`。起点：
`a02b44b6a2fa82afb11274010775ce833cb0727a`。本轮为该提交上的未提交工作树修改；
没有推送、合并或部署。最终修改文件及摘要见同目录 `source-manifest.json`。

验收结果：22 个确定性场景、19 个 Go 包的 race 测试、全仓 vet 和最终受影响包
vet 均通过；传统短回归按下述环境恢复方式完成全部 16 套集成检查，续跑退出 0。

**目的与范围**

让局部表达错误在有可靠原件、预算和授权的前提下获得一次反馈机会，并准确记录
发送、应用接纳和中断恢复。主 Agent 与全部 Worker 共用整 Run 一次机会。
这次验收使用本地确定性 Provider、隔离临时 PostgreSQL 和固定 JSON 计数/导出程序；
真实模型调用为 0，没有请求研究目标。它检验工程行为，不测专业研究质量。

显式启用方式保持为 Plan 的 `correction_contract: "research-step-correction@1"`，
仅适用于 `research-step`；省略时保持原行为。调用仍受既有主预算、Worker 子预算、
总截止时间、授权及实际消息容量控制。没有新增迁移、服务、全局状态或通用重试框架。

**修复内容**

- 回执必须为 `invalid_output + complete + inline + stop`，核对实际字节数和 SHA-256；
  验证 UTF-8、唯一 JSON 键、单个 choice、冻结部署的模型身份，排除 refusal、
  实际 tool_calls、signed 路径及缺失元数据。无法核实的存储或协议继续原失败路径。
- 白名单保留 `check.outcome`、`proposal.checks` 的非法枚举及 summary 超过 800
  Unicode 码点。先复用原严格校验器检查其余结构，再复用交付来源核验和独立内存
  ledger 的接纳检查，排除未送达证据、关闭问题、重复提问等混合错误。
  诊断中使用的临时合法值只用于只读检查，既不保存为研究结果，也不代替模型选择。
- 预约在同一事务内核对 run revision、当前 Invocation/Conversation/Snapshot、
  成员和能力代次、期限，写入 `pending_model` 和审计。固定完整 Append 参数、
  请求键、原输出摘要、请求正文摘要及 Worker 归属，然后交回既有调度器发送。
- 恢复复用同一个 Append 请求。新调用已创建但 checkpoint 尚未写回时，认领同一
  Invocation；取消流程也会认领这条孤立于 checkpoint 的调用，不能把它记成未发送。
- Provider 的 `succeeded` 与应用接纳分开记录。应用拒收记为 rejected；Worker
  执行预算不足也不记为 accepted。Worker 返回父 Agent 时不带走未发送的纠错通知；
  后续另一处失败不覆盖先前已接纳的纠错结果，不重新获得机会。
- 删除已经撤回的缺引用纠错死代码和不一致的引用文案。`response_input_missing_citations`
  **仍不自动纠错**：没有据此推断其他接纳条件均已通过。

**恢复记录**

checkpoint 中的 `correction` 保存 source_invocation、conversation_id、
source_snapshot、delegation、source_sha256、request、request_sha256、
new_invocation、invocation_state、outcome 和 result_reason。
`source_sha256` 对应原回执中的 draft 内容；Provider envelope 的原字节摘要仍以
Core-B 的不可变回执为准。`request_sha256` 对应冻结的 Append content。

原失败保留；新结果仍通过原接纳流程。旧版本已经预约却没有冻结 Request 的中间
checkpoint 会明确停止为 `correction_request_unavailable`，不会猜测请求或重新给机会。
本批不恢复已经结束的旧 Run，也不改写历史实验成绩。

**实际验证**

主/Worker 确定性接线由 `integration/research_correction.py` 覆盖：

| 场景 | 实际 Provider 请求 / 本地工具执行 | 观察 |
|---|---:|---|
| 主 Agent 非法枚举后修正 | 4 / 1 | 原失败保留，单独纠错 Invocation，后续正常结束 |
| Worker summary 829 后修正 | 7 / 2 | 留在原 Worker，合法回报后返回父 Agent |
| 主纠错后 Worker 再失败 | 7 / 2 | 不产生第二次机会，父回合无旧纠错通知 |
| Worker 修正输出要求已耗尽的执行预算 | 7 / 2 | 返回父 Agent，但纠错结果为 rejected |
| 总调用预算耗尽、未启用契约 | 各 2 / 1 | 0 次额外纠错调用 |
| 纠错结果再次非法 | 3 / 1 | 仅一次机会，最终 rejected |
| Provider refused / unknown / length / tool_calls / 混合字段 | 各 2 / 1 | 不预约纠错，unknown 保持 unknown |
| 非法枚举同时引用未送达来源 | 2 / 1 | 不把混合失败归为可纠表达错误 |

其他 Provider 和混合错误负例的逐案结果见
`work/correction-acceptance-001`；最终汇总列于 `test-results.json`。

恢复脚本 `integration/research_correction_recovery.py` 实测：

| 场景 | 请求数 | 结果 |
|---|---:|---|
| 预约成功、Append 前故障，服务重启 | 2 | 同一冻结请求恢复，accepted |
| Append 成功、checkpoint 写回失败，服务重启 | 2 | 认领已有调用，未重复发送 |
| 预约审计失败 | 2 | 预约和状态回滚，解除故障后仅一次纠错 |
| 两个服务并发推进 | 2 | 同一 Run 仅一个纠错 Invocation |
| 预约后撤销 model.invoke 权限 | 1 | 不发送纠错，blocked / not_sent |
| Append 已发送但未写回时取消 | 2 | 找回已发送调用，cancelled |
| Provider succeeded，应用拒收未知控件 | 2 | rejected，不误记 accepted |
| 纠错调用传输结果 unknown | 2 | unknown，不重发 |
| 原始回执摘要故障注入 | 1 | 不预约纠错，保持失败 |

上述恢复场景没有工具执行。每案还检查终态后重启无新增发送。
`work/correction-recovery-002` 保存前五项成功原件；该脚本随后在取消场景的锁冲突
处理处退出。夹具改为按最新 revision 有界重试取消后，仅补跑剩余四项，保存于
`work/correction-recovery-003`。第一次 `001` 在已恢复到 finished 后错误地从公开
View 读取内部 correction 字段，属于夹具读数错误；保留原日志，没有记为整套 PASS。

仓库要求的检查和最终退出码列于 `test-results.json`；原始输出位于
`work/correction-final-001`。本机 Go 1.26.8 / PostgreSQL 18 / WSL Ubuntu。
`verify_v041.sh` 已完成 Go 前置检查，但内部覆盖 GOFLAGS 后，第一项集成的 Go
构建卡在 Windows 挂载目录的 `git status --porcelain`；主动结束该构建，脚本退出 1。
此轮原件保留，不标整条脚本 PASS。随后按原顺序运行全部 16 项集成用例，使用
测试专用 go 包装器保留原 `-race` 等选项、仅追加 `-buildvcs=false`。
包装器和续跑命令保存在 `work/correction-final-001/host-tools/go`、
`work/correction-final-001/legacy-remaining.sh`；没有修改仓库原验收脚本。

最终结果索引包含 22 个独立确定性场景。主/Worker/共享机会三项的最终原件位于
`A-main-only-correction-final02`、`B-worker-correction-final02`、
`C-main-then-worker-final02`，同时保留运行视图、实库 checkpoint 和 Provider 帧。
结果汇总再次核对了所有本地工具动作都已有 observed 状态和 execution_id，
原失败 Invocation 仍为 invalid_output，新 Invocation 与原件不同。

重跑新场景：

```sh
python3 integration/research_correction.py --case main-only-correction --out work/new-main-correction
python3 integration/research_correction.py --case worker-correction --out work/new-worker-correction
python3 integration/research_correction_recovery.py --out work/new-correction-recovery
```

输出目录必须不存在。Provider 请求由脚本自建 loopback 代理截获，仅使用自造凭证。
这些脚本不能用作开启真实模型调用或解除研究执行边界的授权。

**与项目目标的关系**

工程纠错不等于自主研究能力已经通过。真实模型纠错成功率、本领域及跨领域研究的
覆盖与深度、专业 Worker 的方法质量、基于新证据的转向/撤回，以及最终成果的
独立复核质量，本轮均未测。0 Finding 本身不表示失败。后续应选择一个未预告问题位置、
授权范围和预算明确的对象，验收其自主研究过程与覆盖说明，再据实际阻塞补最小缺口。
