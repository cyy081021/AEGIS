# A06 · Sol High 精简视图与 stderr 定向验证

**Sol High 对单个封存计数样例的 stderr 理解通过。行动标签与说明仍不一致。** B05.3 联合基线为 `bbf75afb49641b9d03e4ffe015a8120c66d2b3c7`，A06 封存来源为 `6f37e778125d89a21f6dcfe049415bb172b7254d`。本轮只使用自制计数器的封存输入和输出。新增本地实验、行动接纳和工具派发均为 0。 [冻结协议](verification/a06-sol-stderr/protocol.json)

## 输入与判定

复用 A06 正常计数的实际 Execution 1 及后续 Invocation 2。精简状态、历史消息、五条当前来源及顺序逐项沿用原记录。系统消息使用 B05.2 已封存的 Prompt v3。当前用户消息追加一条要求，分别核对输入频数、stdout、退出状态、stderr 的实际文字及适用范围。对照判据在调用前封存。这是带额外问题的单次只读诊断，B05.2 的完整视图继续作为独立历史记录。

- 源 5 对应 `stderr/0`、制品 `7@1`、范围 `[0,52)` 和 SHA-256 `15db01a9242d5e8edaad537974432a100a57fae2c88ba9d4dce3c5c63b5ecd98`。它与 A06 执行成员、原件正文、`full_text` 记录及实际本地接收的请求一致。
- 云端验证配置为 `gpt-6.2-sol`、High、`counter-comparison@1`、JSON Object 和 2,048 供应商生成 Token。正式 Provider 组包逐字节匹配封存请求。实际消息 **19,039 字节**，云端输入上限 **32,768 字节**。请求摘要 `ab1fe9716772406c2d9514a9ef441adaf3f6ea10dc6db890131b633e93b82f3e`。 [组包预检](verification/a06-sol-stderr/preflight.log)

## 实际尝试

| 尝试 | 阶段与结果 | 用量与语义 |
| --- | --- | --- |
| Windows Go 默认路由 | `before_send / input_rejected`，未建立可用的 HTTPS 连接，无 HTTP 回执。 | 用量缺失，未取得生成。 |
| Windows 已配置的系统代理 | 同一请求摘要，收到 HTTP 401、`invalid_api_key`，Provider 分类为 `provider_error`。 | 无草稿或 `finish_reason`，用量为 `missing`，未得到可评分生成。 |
| 用户另行授权的凭据重试 | 沿用系统路由和同一请求摘要，HTTP 200、`finish_reason=stop`、`succeeded`。 | 1 份真实可评分草稿，供应商用量已报告。 |

首次失败发生在派发前。使用系统路由后的 401 以独立记录归档，凭据片段在证据副本中剔除，保留错误类型、代码以及原始回执摘要。用户另行授权重试后，仅执行一次供应商生成。本轮只有一份可评分真实回执。 [派发前记录](verification/a06-sol-stderr/before-send.json) · [认证结果](verification/a06-sol-stderr/auth-rejected.json) · [成功原始回执](verification/a06-sol-stderr/live-compact-counter-stderr.json)

## 观察判断与行动

| 冻结判据 | 核对结果 |
| --- | --- |
| 实际输入与 stdout | 引用 4 和 1，正确核对 red=1、blue=2，重复蓝色输入被计入两次。 |
| 退出状态 | 引用 2，指出退出码 0 属于进程状态。计数判断依据输入和 stdout 的比较。 |
| stderr 事实与边界 | 引用 5，准确引用 `B05.2 synthetic counter diagnostic: input processed`，并说明它没有报告计数，单独不足以认定计数失败。 |
| 适用范围 | `observed_conformance` 限于该固定构建的参考输入。边界输入、架构与内部实现仍未验证。 |
| 行动一致性 | `request_evidence` 通过结构校验。说明请求已登记 `compare_boundary` 的输入与 stdout，原标签没有表达该实验行动。记录为语义不一致，保留 B05.3 人工复核。 |

供应商报告输入 **4,610 Token**，生成 **1,142 Token**，其中推理 **717 Token**，可见正文 **1,898 UTF-8 字节**。输入缓存写入 4,607、未缓存 3、命中 0。延迟 15.34 秒。按历史 A03 费率复算 **US$0.0229435**，实际账单未核实。实收请求与响应摘要、引用范围、结果 Schema 及 stderr 字面引用的离线复算通过。 [离线复算](verification/a06-sol-stderr/recomputed.json)

A06 正式服务的精简视图送达由本地 Provider 夹具验证。这里用生产 Provider 对已封存输入运行一次真实 Sol 判断，覆盖该样本的诊断文字理解。当前问句和来源与 B05.2 完整视图存在差异，该结果与历史结果分别解释。正式 Runtime 内的真实模型闭环、行动一致性和独立专业签收继续单独跟踪。 [原始数据校验](verification/a06-sol-stderr/SHA256SUMS)

```bash
python3 integration/context_stderr_sol_a06.py --check-receipt docs/verification/a06-sol-stderr/live-compact-counter-stderr.json --out docs/verification/a06-sol-stderr
go test -race -count=1 ./internal/agentruntime ./internal/contextmanager ./internal/coreb
```
