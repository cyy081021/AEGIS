# B05.2 · 结果契约与生成预算

冻结 B05.1 证据提交 `5bdb3107d9f3732db6472f3aae39647a326730d3`。v3 继续仅由 Manifest 显式选用。默认 v1、v3 提示、结果 Schema、360 码点校验与行动接纳均保持原样。本阶段工程改动限于定向回归及本地夹具。生产 Profile 的采用待实测后独立决定。

## 单变量候选

同一道正常计数 v3 的原回执为 HTTP 200、`finish_reason=length`。700 个生成 Token 全部为推理，正文为空，旧正式结果仍为 `invalid_output`，语义未评分。

候选只把序列化请求中的 `max_completion_tokens` 从 700 改成 2048。删去这一处变化可逐字节还原原请求。模型、推理档位、原材料、消息顺序、Prompt、JSON Object 协议和结果 Schema 固定。通过生产 Provider 组包的零外呼验证，实际预备请求 SHA 与封存候选一致。有效消息仍为 18,456 字节，低于固定部署 32,768 字节上限。

仅计划一次真实生成。按原回执的 4,424 输入 Token 和历史 A03 计量口径，满额估算 US$0.0315385。已申请本轮预算上限 US$0.08，等待明确授权。当前尚无新 HTTP 回执、供应商实报总生成量、推理、正文、结束原因、结构结果或语义分数。授权后独立记一份回执，任何 unknown 和失败保留首次结果。不会因为结果未通过而追加调用。

[封存候选与请求 SHA](verification/b052-budget-contract/candidate.json) · [组包预检](verification/b052-budget-contract/preflight.log) · [B05.1 原配对](VERIFICATION-B05.1-SOL-PAIRS.md)

## 三种容量及 Manifest 边界

| 边界 | 实际语义 |
| --- | --- |
| 本地原生 Tokenizer | 固定 tokenizer、模板和窗口，计算 `context_window - output_reserve - safety_margin`。本地 Provider 以部署预留作为生成请求上限。计量属于本地模板和模型。 |
| 云端字节准入 | `cloud_message_bytes@1` 核对最终有效消息字节数和部署摘要。报告只给云端输入字节口径，不把本地 Token 或 `output_reserve` 混入这一报告。 |
| 云端生成上限 | 云端 Provider 根据其部署的 `provider_max_generation_tokens` 写入 `max_completion_tokens`。包括推理与可见生成。最终成本使用回执，缺失用量保留为未知。 |

源码核查表明，Core-B 虽共用组包接口，云端 Provider 在其分支使用部署的上限，与本地 reserve 独立。无需增加公共容量字段。700 与 2048 生成部署指纹不同。隔离实库实测切换后旧 Manifest 返回 `deployment_changed / input_rejected`，未派发。明确发布的新 Manifest 能够使用 2048，同一固定消息的请求体只改变供应商生成值。现有线上默认没有调整。

[本地容量契约](../internal/modelcapacity/capacity.go) · [云端计数与组包](../internal/agentruntime/cloud.go#L159) · [派发](../internal/coreb/dispatch_contract.go#L103) · [两个部署的原始账本](verification/b052-budget-contract/provider-budget.json)

## 工程回归

真实 `aegis serve`、隔离 PostgreSQL 和本地 TLS Provider 夹具覆盖 6 次已接收请求，包含旧 700 正常控制和新部署的五类响应。旧 Manifest 拒绝在出站前，模型生成与本项工具执行均为 0。

| 回执条件 | 正式记录 |
| --- | --- |
| 正常结果 | `succeeded / stop` |
| 2048 生成预算用尽且无正文 | `invalid_output / length`，实报 2048 Token 均为推理 |
| Schema 枚举错误 | `invalid_output / stop` |
| Provider 拒绝 | `refused / content_filter` |
| 有派发但无回执 | `unknown / receipt_unknown`，用量缺失 |

```bash
go test -race -count=1 ./internal/coreb ./internal/agentruntime ./internal/modelcapacity ./internal/execution
python3 integration/provider_budget_b052.py --out /tmp/b052-budget.json
python3 integration/stderr_fixture_b052.py --out /tmp/b052-stderr.json
```

[Provider 日志](verification/b052-budget-contract/provider-budget.log) · [Go 定向 race](verification/b052-budget-contract/focused-race.log)

## A05.1 交接

交接记录对照 A05 验收 `f1d22ed234d3f839b679c6b0aa9709a743cd1d4a`。包含实际 v3 完整系统 Prompt、Sol High、JSON Object、700 生成上限，以及两份完整视图的请求和回执摘要。精简视图优先使用已有正文且已接纳的 v3 计数反例。仅可改变同位置的研究状态呈现，其他消息、参数及固定材料保持字节一致。正常 v3 的 700 回执没有正文，适用于用量和结束原因对照。将来如选择 2048 的精简视图，须与相同生成配置的完整视图配对。当前候选没有新生成回执。

固定本地计数器通过原 Workflow / R.1 Execution 运行成功。输入 `red\\nblue\\nblue\\n`，stdout 为 `{"blue":2,"red":1}\\n`，退出码 0。stderr 为下列 52 字节 UTF-8 行含末尾换行，产物 `6@1`，范围 `[0,52)`。

```text
B05.2 synthetic counter diagnostic: input processed
```

stderr SHA-256 为 `15db01a9242d5e8edaad537974432a100a57fae2c88ba9d4dce3c5c63b5ecd98`。输入、stdout、stderr 和解析产物的字节及 SHA 均以实际 API 回读验证。夹具构建以 Go overlay 加入诊断行，只在本地测试登记其独立摘要。A05.1 可在自己的项目里重跑夹具并验证实际 Context 交付，保存的项目和制品 ID 只用于这次取证。此阶段未修改精简算法。该取证的真实本地执行 1 次，云端模型调用 0 次。

[A05.1 交接文件](verification/b052-budget-contract/handoff-a051.json) · [原始 Execution、stderr 和成员出处](verification/b052-budget-contract/stderr-capture.json) · [证据 SHA-256](verification/b052-budget-contract/SHA256SUMS)

Core-C、Core-D 原判定及历史 v1／v2／v3 成绩继续保留。真实配对待明确预算批准，正式反馈闭环和生产采用继续待验。
