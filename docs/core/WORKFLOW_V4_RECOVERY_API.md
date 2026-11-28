
# Workflow v4 私有固定输入恢复

AUD-004 的 Track-C02.1 与 B11 共同接口。以 `56adcb444a08ad2351430f0f98972a6aea84a65c` 为起点，使用既有 Schema v12、Workflow Run、固定快照关联与输入绑定。不增加持久化格式或迁移。

## 私有读取

`GET /v1/projects/{project}/workflow-runs/{run}/fixed-inputs`。无查询参数。服务端成功及错误响应均使用现有 `Cache-Control: no-store`；Gateway 和工作台按私有请求处理。

| 字段 | 含义 |
| --- | --- |
| `contract_version` | 整数 4。旧契约仍使用原 API。 |
| `run_id`、`context_snapshot_id` | 十进制字符串。 |
| `snapshot_digest` | 固定快照登记摘要。 |
| `run_state`、`run_revision` | 当前权威运行状态及整数 revision。 |
| `original_integrity` | `not_rechecked`。本入口复读登记数据，不重新读材料内容或 Blob。 |
| `input_slots` | 按槽名索引，固定 `type_ref`、`role`、有序 `members`。成员包含整数 `ordinal`（源位置，从 1 起）、`version`，十进制字符串 `id`，`kind`、`representation`、`original_sha256`，按原登记提供 `range` 与 `excerpt_sha256`。无正文、Prompt 或权限账本。 |
| `analysis` | `stage` 和布尔 `result_committed`。适用时提供 `step_key`、`step_revision`（整数）、`step_state`、`invocation_state` 或稳定 `reason`。无私有 Invocation ID。 |

| `analysis.stage` | 解释 |
| --- | --- |
| `awaiting_confirmation` | 原具名门禁尚无在当前有效尝试上提交的接受决定。 |
| `awaiting_activation` | 具名接受已提交，尚无分析接纳。只有 `step_state=ready` 可以尝试显式激活，调用权限在写路径重新校验。 |
| `invocation_pending` | 已绑定当前 attempt 的 Invocation 处于 `accepted` 或 `running`。刷新只读。 |
| `invocation_unknown` | 已存在 Invocation，结果为 `unknown`。不创建新的尝试。 |
| `result_committed` | 当前调用成功且已有与对应 assistant 消息绑定的结果身份。后继产物与结果内容仍由原私有步骤 Invocation 入口读取。 |
| `unavailable` | 对可以判断的终态或失效返回稳定原因，例如 `invocation_terminal`（授权仍有效时另含正式状态）、`invocation_access_revoked`、`attempt_invalidated`、`attempt_unbound`、`result_unavailable`、`run_not_active`、`step_not_active`、`no_analysis_step`、`multiple_analysis_steps`。 |

项目无读取权限为 403。合法项目成员查看他方运行的私有绑定、旧成员代次、旧合同或不存在的对象时为 404。合法发起者遇到固定关联摘要、快照所有权或固定成员登记不一致时得到 409 `workflow_binding_invalid`，错误不带私有标识。只读绑定需要原发起人和原成员代次，读取已有调用状态还适用既有 Invocation grant。撤回独立调用 grant 时，当前合法发起人仍可读取原绑定，只返回调用访问失效。

公开 Run、Step 和 Checkpoint 保持原投影。两个项目事件入口保留游标、动作和账号，将私有固定快照冻结、v4 专属 Invocation 与对应会话事件的 `object_id` 投影为 0。数据库内部审计保留原身份。

## 显式激活

原 `POST /v1/projects/{project}/workflow-runs/{run}/steps/{step}/invocation` 保持。客户端可以省略 `context_snapshot_id`，服务端使用该运行已经登记的快照。显式发送原 ID 的旧客户端继续兼容，发送不同 ID 返回 409 `workflow_snapshot_mismatch`。同一请求键在省略或携带相同 ID 时有一致的请求身份。

激活仍要求实际具名门禁、运行与步骤 revision、账号、有效成员代次、独立模型与能力 grant、固定来源校验、容量、审计和 Core-B 接纳。若原件缺失或不完整，已有来源校验阻止激活，保持该绑定。读取和恢复各阶段不替代这些检查。
