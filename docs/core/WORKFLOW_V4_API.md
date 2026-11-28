
# Workflow v4 公共接口

共同开发基线为 B09 `01dfe655550bfb564074b6b1d1ced361442a1fe4`，Schema v11 联合验收锚点为 `17b2e35a5cd096393ecb3c4b0ed74e07a895a794`。Track-C 与 B10 确认由本线提供 v4 权威运行状态和预约的 `012_workflow_typed.sql`，B10 消费接口并牵头共同提交上的迁移恢复和工作台验收。

所有路径从 `/v1/projects/{project}` 起。已有 v1、v2、v3 输入、定义摘要、运行状态及历史读取语义继续适用。读取定义和运行列表时返回显式 `contract_version`。v4 的运行详情同样显式返回版本，v1 的详情保留历史响应形状。

| 方法和相对路径 | v4 约定 |
| --- | --- |
| POST `/workflow-definitions` | 提交 `contract_version:4`、`request_key` 和类型化定义对象。定义对象包括 `key`、`profile_ref`、`input_slots`、以步骤名索引的 `steps`、可缺省的 `choices` 和 `exports`。 |
| POST `/workflow-definitions/{definition}/versions` | 与创建相同，追加 `expected_revision`。成功发布新版本，早期定义仍可读取和运行。 |
| GET `/workflow-definitions/{definition}/versions/{version}` | 返回已固定版本、摘要、显式合同版本及完整定义，`steps` 在 v4 是对象，在 v1–v3 沿用数组。 |
| POST `/workflow-runs` | `contract_version:4`，十进制字符串 `definition_id` 和 `context_snapshot_id`，整数 `version`，`request_key`，以及形如 `{"reference":[1],"observed":[2]}` 的 `input_bindings`。成员号从 1 开始，每个成员只绑定一次。 |
| GET `/workflow-runs/{run}` | 公共 run 状态、revision、block_reason 和 `choice_decisions`。每个决定包含 choice、case、step、port、attempt 指向有效判据。 |
| GET `/workflow-runs/{run}/steps` | step_key、versioned kind、state、revision、有效 attempt、attempt 历史、needs、output_types、block_reason、公用 gate 决定和最小 checkpoint 视图。v4 项目级视图仅公开 checkpoint 的 attempt、schema_version 和 created_at。 |
| POST `/workflow-runs/{run}/steps/{step}/decisions` | 由当前 owner 使用原具名门禁，提交 request key、run revision、accept 或 return 及 rationale。v4 确认与下游固定输入摘要关联。 |
| POST `/workflow-runs/{run}/steps/{step}/invocation` | 当前发起人显式激活，复用 Core-B CreateRequest，额外提交 `expected_run_revision`、`expected_step_revision`。须提供绑定的 context_snapshot_id；profile 固定的必需来源保持完整。返还既有 Core-B 创建回执与 Invocation ID。 |
| GET `/workflow-runs/{run}/steps/{step}/invocation` | 私有。提供 invocation_id、conversation_id、attempt、Invocation state，已提交时提供 assistant_message_seq。归档步骤完成后可复核 archive_checkpoint_outputs。独立校验当前成员、原代次、调用和能力 grant，其他主体继续读取项目级进度。 |
| POST `/workflow-runs/{run}/actions` | v4 接受原取消合同。中断后继续处理已提交工作属于服务恢复；未知调用不能重派。终态或退回后的用户重新提交需新 request，阶段性限制已提交登记。 |

归档输出的 `result_ref` 固定 Invocation、Schema 全部 pin、assistant message 序号与摘要、真实输入摘要、Context 快照与摘要、有效 step 和 attempt。公共图只处理结果引用类型。首批归档消费者解释 `archive-draft@1` 的 summary 和 citations。后继将原 summary、引用位置及出处写入检查点。结构、事实、引用支持和消费真实性分别验收。

v4 的 `skipped` 指选路后未选中，保留审计且无尝试或输出。普通边必须读取有效上游检查点；汇合只接受选中分支的当前有效输出。判据缺失或无法计算触发 `predicate_invalid`，与条件为 false 独立。缺失输入、执行失败、阻断、取消和结果未知各自保留原因。容量拒绝等终态不会释放分析结果端口。

确认事件、授权事件、步骤接纳、Core-B 派发和 Core-B 结果提交分别落账。invocation 与 step 的关联在接纳事务内提交。派发事务先固化请求并检查 step 围栏，提交后才发送。Core-B 在回执事务再次检查围栏，校验成功时同时写 assistant 消息、结果身份和 invocation 终态。工作流调度器按已提交关联恢复检查点。项目级取消不回写已归档的旧调用结果。

## 迁移与组件职责

基础迁移 v12 加法扩展定义版本、步骤状态、固定输入绑定和选路决定。跨组件的 Invocation／assistant 消息外键在既有 Context、Core-B 关联表后创建，和基础迁移位于同一事务。旧服务的版本检查会拒绝以 v11 二进制开启 v12。完整产品验收还要求 B10 在共同提交上完成真实 v11 历史升级、故障回滚、旧版本复读及数据库和 Blob 配对恢复。

供 B10 对接的字段约定以本文件和正式提交为准。工作台不通过固定步骤键推断业务合同。公共类型元数据和私有结果端点采用不同权限。
