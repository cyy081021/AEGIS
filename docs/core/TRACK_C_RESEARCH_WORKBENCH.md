# Track-C 研究工作台服务端接缝

## 运行发现和复核

新端点通过现有 `AEGIS_EXPORT_CHECK` 开关装配。使用原数据库版本和 `export_check_runs`，无需迁移。两个端点均继承 API 的 `Cache-Control: no-store`。项目角色最低为 `editor`，运行资料继续限原发起者和同一有效成员代次。角色不满足返回 403。通过项目角色检查后，其他发起者或旧代次的运行使用原 404 表达。

| 端点 | 输入和权威响应 |
| --- | --- |
| `GET /v1/projects/{project}/research-checks?after=&limit=` | 更大 `id` 游标，按 `id` 升序。返回 `contract_version: 1`、`items`、`next_after`。每项提供 `id`、运行 `contract_version`、`revision`、`state`、`goal_id`、`goal_version`、可选 `reason`。运行版本仍是导出器 1、计数器 2。 |
| `GET /v1/projects/{project}/research-checks/{check}/review-brief` | 无查询参数。返回 `contract_version: 1`、`run` 概览及可空 `draft`。`draft` 仅在 `finished / bounded_model_stop` 且最后一次受理结果和固定来源匹配时存在。其他运行状态返回 `draft: null`。记录不一致返回 409 `review_draft_mismatch`。 |

`draft` 包含 `invocation_id`、`snapshot_id`、`result_schema_ref`、`model_judgment`、`hypothesis`、`model_statements`、`conditions`、`unresolved`、`stop_rationale`、`stop_source_indices` 和 `sources`。`sources` 是本轮确实被引用的固定来源，每项带 `citation_index`、`kind`、十进制字符串 `id`、`version`、`role`、`representation` 以及原账本中的范围和摘录摘要。执行输出额外提供 `output.execution_id`、角色和成员顺序。观点原文来自已接纳的最终 assistant 消息。模型陈述和 Observation 仍然分别表达。

复核读取同时核对私有 Invocation、会话尾序号、当前会话修订、已固定 Manifest 及结果 Schema、快照路径、已校验草稿、来源序号和历史使用授权。只接受现有普通固定研究的正式结果。工作台按需要复用原 Invocation、固定来源或 Execution 的读取接口，原件权限继续由对应服务端核验。

工作台可以根据 `run.goal_id` 和 `run.goal_version` 定位目标版本，并由用户在既有 Finding 流程中选择复核对象。相同目标版本不建立自动 Finding 关联。读取不会创建或确认 Finding，不会发起 Review、Acceptance、模型调用或工具执行。服务端不会根据 `finished` 声称专业通过。

## 文件责任

- Track-C 负责 `internal/exportcheck/workbench.go`、`internal/server/export_checks.go` 中的权威投影及有界结算。复用现有结果验证器，仅补充读取已校验模型陈述的结构化投影。
- B 线负责前端 Gateway 对上述实际接口的消费。本轮未改共享前端代码。
- A 线保留模型消息与证据投影所有权。本轮从已提交 Invocation 读取来源元数据，未更改 Context 契约或源码。

[旧研究运行契约](B03_EXPORT_CHECK_CONTRACT.md) · [公共限制](PUBLIC_LIMITS_REGISTER.md)
