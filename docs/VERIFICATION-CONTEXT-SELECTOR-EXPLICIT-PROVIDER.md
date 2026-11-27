# Context Selector 显式 Provider 接入检查点

起点为 `dev/context-llm-selector` 的 `4cf240cab772a92f381710a02ece794ab4a080e3`。本检查点覆盖显式 Provider、结果契约兼容和受控反馈接口审阅。沿用原始质量结果和协议归因。新取舍留出集、真实外部调用及组合反馈实验待另行开展。

## 启用和兼容

- 运维在 `aegis serve` 环境显式配置 `AEGIS_SELECTOR_PROVIDER_PROTOCOL=deepseek-chat-completions-json-object@1`，并提供已有的 `AEGIS_MODEL_ENDPOINT`、`AEGIS_MODEL_ID` 和 `AEGIS_MODEL_CAPACITY_FILE`。端点仍需是部署者控制的数值 loopback `/v1/chat/completions`。继续使用真实模板和 Tokenizer 预检。同一服务承载的旧清单或其他结果 Profile 继续使用原来的严格 Schema。
- 项目所有者发布 v2 Manifest 时，为 `result_profile: "context-selection"` 明确提交 `provider_protocol: "deepseek-chat-completions-json-object@1"`。字段缺省时继续锁定 `local-chat-json@2`。同项目 Profile 版本的既有清单保留原协议，换协议需要新 Profile 版本和请求键。
- 新路径的 Profile 锁定版本为 2，原有 `context-selection@1` 业务结果 Schema 锁定值保持不变。新提示词明确五个根字段、`contract` 回显、四处 160 Unicode 码点限制以及 `partial` 的范围。显示长度应在视图层独立处理，历史拒收不重判。合法 `partial` 的可用片段仍可发布，模型草稿不改变 Finding、Review 或 Acceptance。[契约审查与历史案例](core/CONTEXT_SELECTOR_RESULT_CONTRACT_REVIEW.md)

显式 Manifest 已声明其希望发送的协议。本机 HTTP 请求实际发送 `response_format: {"type":"json_object"}`。严格业务契约继续由服务端校验。记录涵盖可观察的 AEGIS 与数值回环端点边界，代理后的上游请求、计量和执行能力需独立提供证据。关闭部署开关后，既有显式记录仍可按原授权复读，新调用在派发前以 `input_rejected/unsupported_result_contract` 终止。整个过程没有隐式 G8 回退或追加生成。

## 调用账本及迁移

现有项目和成员代次检查继续保护 Invocation 详情。显式路径在原派发事务中保存 **实际请求字节**、请求摘要与派发检查点。检查点表示程序准备外发，未知时无法证明端点已收到。完整接收且可留存的响应保留在既有内联或 Blob 回执中，原始助手内容可从信封取得，`selector_wire_result` 记录助手内容摘要、HTTP 状态、结构校验状态和适用的转换差异。尝试成功后继续由原发布路径检查来源成员、版本、范围、完整性、权限、目标容量和合规快照。取消、撤权后和在途结果未知时按原流程隔离迟到内容。

PostgreSQL 基础 schema 版本维持现状，固定上下文组件从 v6 加法升级到 v7。迁移只为显式协议新增请求和验证凭据；历史记录两列为空，原账本响应保持兼容。新证据只可写入一次并在数据库核对请求摘要。旧只支持 v6 的二进制不会在新写入环境中启动。应在维护窗口断开其他客户端、完成数据库和 Blob 配对备份，再运行 `aegis migrate`。恢复旧环境使用迁移前配对备份。

[协议和传输](../internal/agentruntime/contract.go) · [Manifest 锁定](../internal/coreb/contract.go) · [派发检查](../internal/coreb/dispatch_contract.go) · [账本详情](../internal/server/core_b_ledger.go) · [v7 迁移](../internal/coreb/context_selection_protocol.sql)

## 受控研究反馈接口核查

现有 Core-B 固定来源和 R.1 受信本地执行可支持人工批准后的证据接线。设计沿用固定的合成导出检查、精确执行产物、Observation 版本和下一轮实际请求的逐字节复核。两种不同的本地观察可用于检查模型草稿是否修订判断。工具执行、模型建议与人工判断各自保存。本检查点完成源码核查及验收设计，成对实验仍待实施。[受控反馈接口核查](core/CONTROLLED_FEEDBACK_INTERFACE_REVIEW.md)

## 工程验证

| 核查 | 本次结果 |
| --- | --- |
| 显式 Provider 及分离账本 | 12 项确定性回环控制通过。实测旧清单维持严格 Schema、新清单确实送出 JSON Object、请求散列与实际接收字节一致。原始响应与转换证据可同时读取。别名、冲突标记、额外字段继续拒收，合法 `partial` 原样发布。错误句柄、容量超限、取消、撤权、审计失败和禁用后拒派均按预计处理。[逐项证据](verification/context-selector/explicit-provider/engineering.json) |
| 旧路径和故障 | 17 项既有 Go／PostgreSQL 守卫回归通过。第一次显式回归发现旧路径未启用协议时把空字节串写入新列，修改为 SQL NULL 后，旧路径与显式路径均重跑通过。[既有守卫证据](verification/context-selector/explicit-provider/guard-regression.json) |
| v6 → v7 及恢复 | 真实旧程序建立历史调用、快照及 Blob。通过活动旧进程拦截、晚期 DDL 失败事务回滚、幂等升级、旧二进制拦截、历史 API 字节核对和两侧独立配对恢复。备份工具也已补上组件 v7 的兼容登记。[迁移证据](verification/context-selector/explicit-provider/migration.json) |
| 代码短回归 | `go vet ./...` 与 `go test -race -count=1 ./...` 通过。[静态检查](verification/context-selector/explicit-provider/go-vet.log) · [竞态与单测](verification/context-selector/explicit-provider/go-race.log) |
| 真实外部 Provider、独立质量和组合反馈 | 本检查点使用确定性回复和本地模板计数。外部模型调用 0 次，费用 US$0。新留出和成对反馈实验未启动。 |

以下命令在已配好 Go、PostgreSQL 和本地容量模型的 WSL 或 Linux 中运行。使用与前期相同的 `LLAMA_SERVER` 和 `LLAMA_MODEL`，以及仓库外的输出目录。两个应用工程脚本只用合成资料和确定性回复。

```sh
go vet ./...
go test -race -count=1 ./...
python3 integration/context_selection_explicit_provider.py --server "$LLAMA_SERVER" --model "$LLAMA_MODEL" --out /tmp/aegis-selector-engineering.json
python3 integration/context_selection.py --server "$LLAMA_SERVER" --model "$LLAMA_MODEL" --out /tmp/aegis-selector-guards.json
python3 integration/context_selection_protocol_migration.py --server "$LLAMA_SERVER" --model "$LLAMA_MODEL" --out /tmp/aegis-selector-migration.json
```

生产默认策略与历史正式成绩维持原状。新任务族质量、Core-C 综合质量、Core-D 正式准入和独立人工签收分别保持其原有状态。2 小时与 4 小时长稳继续延期。
