# 本轮修复与验收记录（2026-12-05）

在 `AEGIS-Harness-Workspace` 的 `harness/continuation-v2` 工作树修复。基线为 `287c0a25809fdb47e3a17492056e8bbdb45ee5c4`，以下结果对应基线加本轮未提交改动，不代表该基线提交本身已包含修复。

本轮解决跨轮重复检查漏拦、系统与应用层工具复用规则冲突，并纠正验收记录。目标仍是默认自主、全面且深入的授权研究；工程验证不能代替真实模型的研究质量和泛化验收。

## 1. 代码修复

### 同一证据跨轮重送，不再被当成新证据

原去重条件比较整个 `EvidenceRef`。实际投递会重绑 `InvocationID` 和 `SnapshotID`，所以同一 observation 的同一字节区间再次送达后，可以重复登记相同检查和相同结论。新增回归在旧实现上复现了这一点，账本层与应用绑定路径均失败，原件见 `work/round-repair-2026-12-05/before-fix.log`。

修复复用 `sameSourceRange`，按来源种类、ID、版本、字节区间及摘要识别同一证据。先执行原有的当前轮实际送达和 project/run 校验，再做去重；拒绝后不改原检查、不加审计事件。新来源、新版本、新区间、新摘要以及既有允许的结论更新路径保留。数据库重载后也验证了重复拒绝与原引用保留。

这是去重修复，不是自动研究判断器。被拒绝后的行为沿用现有一次纠错机会及预算规则；本轮没有扩展重试次数或更改账本终态。

### 两层提示统一说明派生输入工具可以换对象再查

原应用层已经允许 `response_input` 使用另一资源 ID，但 `coreb` 的系统提示仍要求已用控制一概不得重复。仅修改应用层无法消除这一矛盾。

新增显式 `research-step` prompt profile **v5**，系统和应用复用同一段执行控制说明：派生输入可选择不同的已观察资源 ID；相同派生请求仍被拒绝；无观察派生输入的固定控制仍不可重复。结果 schema、策略、协议、授权和容量上限均未改变。v1–v4 的提示生成分支保留，不改旧封存消息。

`integration/http_identity_deepseek.py` 的新主/Worker Manifest 选择 v5，确定性 HTTP 验证也使用 v5。已有 v4 Manifest 不会自动升级；下一批须由更新后的驱动创建新 Manifest。只恢复旧运行不能获得新的系统提示。

## 2. 验收口径勘误

[当前验收表](ACCEPTANCE-TABLE-CURRENT.md) 已更正，并保留逐项成果、受测版本、反例和未验证能力。三份历史分析仅加置顶勘误，旧分析正文保留。

- `docs-cover-001` 是 12 次调用、5 次工具执行、1 条 Finding、四对象覆盖；6 个 act 包含成果登记。
- `docs-rules-002` 读到四对象，但最后一次 check 被拒而 blocked，不能写成正常 finish。
- `transfer-clean-001` 虽然执行了检查更正，但没有修正原全称命题。合法可见的反例仍反驳“submitter 看不到该字段”；把 outcome 改为 supports 不能算正确自我纠错。
- 遗漏披露真实、预算数字真实，与研究面选择合理、覆盖充分和分析深入分开记录。两类接口的全部对象覆盖不能套用单接口算术；身份核实和必要成果登记也不能一概算成浪费。
- 十个样本上的资源 ID 正则检查只作事后辅助，不作通用语义准入门；本轮没有实施这个门。

## 3. 实际验证

原始输出集中在 `work/round-repair-2026-12-05/`。

| 检查 | 结果与范围 | 原件 |
|---|---|---|
| 旧代码回归复现 | 两种跨轮重送和实际应用绑定均漏拦，预期失败已记录 | `before-fix.log` |
| `go test -race -count=1 ./internal/question ./internal/coreb ./internal/exportcheck` | 通过，含跨轮、来源区间、未送达、跨任务、提示版本兼容测试 | `targeted-race.log` |
| `python3 integration/question_ledger_roundtrip.py` | 通过；真实 PostgreSQL 的保存、重载、拒绝后原件不变，以及附带诊断/容量迁移测试 | `ledger-integration-fixed.log`、`ledger-go-fixed.log`、`dispatch-go-fixed.log` |
| `python3 integration/http_response_research.py --out .../http-v5-003` | 通过；实际系统消息与应用历史说明一致。同一控制换两个 ID 执行，两份输出回读，重启零追加；四类负例仍拒绝 | `http-v5-003/result.json`、`cases/positive/restart-receipt.json` |
| `sh integration/verify_v041.sh` | 退出 0；包括全仓 vet/race、历史版本迁移、审计回滚、重启恢复、容器隔离和公共契约。可选 research suites 按脚本默认未运行；本轮定向研究集成另见上两行 | `verify-v041-native-archive.log`、`native-snapshot-archive.json` |

HTTP 正例为 4 次脚本 Provider 请求、3 次工具执行、5 条 loopback HTTP 请求；全套为 13 次脚本 Provider 请求、6 次工具执行、8 条 loopback HTTP 请求。**外部模型调用为 0**，不把这些数字计入真实模型能力证据。该次运行前后 411 个源码/夹具摘要及 tracked diff 摘要一致。

验证过程中发现并修正了一处既有测试前提：容量迁移负例硬编码 90000 字节，在当前上限下已不是“过宽限制”，会被已存最大请求直接顶住。测试改用生产上限加一，继续验证过宽约束被启动检查拒绝；生产容量和数据库迁移代码未改。

首次实库附带用例失败、WSL Git 指纹读取超时，以及本次新 HTTP 断言误要求后续轮重复首轮完整说明，均保留日志。后者改为核对真正送达的系统消息与会话内应用说明，没有往每轮追加提示。完整短回归的 Windows 挂载目录 Git 扫描停滞后，改在逐件核对的 Linux 临时副本执行；漏带封存回执和未接入历史 Git 归档的副本失败均保留，补齐 12 份实际测试依赖，并把迁移测试的 `git archive` 只读指向原仓库对象库后通过。没有修改套件、跳过迁移或伪造历史版本。最终副本共 776 份输入文件，测试前逐件 SHA256 一致，测试后原工作区这些文件零变化。

## 4. 保留的边界与下一步

进入本轮前已有的 `integration/specialist_deepseek.py` 与 `internal/exportcheck/question_state_view.go` 改动保持不变，文件 SHA256 与开始时一致。本轮未提交、未推送，旧真实运行原件未重写。

尚不能宣称模型已经稳定避免重复、全面覆盖或准确改判：本轮没有新增真实模型运行。`docs-rules-003` 的成果与证据语义错挂、正确修订既有判断、自主专业协作及换对象后的研究深度，仍需独立验收。

下一步应使用 v5 新 Manifest，在冻结预算的一次真实任务中核对实际研究行为：是否按证据选择另一对象或研究面、能否正确区分身份与资源归属、何时停止及其理由是否充分。允许零 Finding；不要把这轮工程通过变成总体通过，也不要为了取得正例连续刷同一字段样本。
