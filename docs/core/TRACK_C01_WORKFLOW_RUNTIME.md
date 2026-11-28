# Track-C01 工作流与档案草稿契约

## 基线与范围

工程从共同验收 `3587a127e2bacee2d6f376bf21ed6ef6f1449ae6` 开始。联合代码为 `885a340c9f332197bb0cfa4ee1604eb60e2ed8cc`。共同分支采用 Schema v10。Track-C01 在独立工作树中验证 v11 候选。仓库里的 C01、C02 和 C04 仍分别对应 WF-01、RT-01 和 CX-01。

本切片用普通文档与非执行型合成清单验证固定输入、具名确认和独立的档案草稿调用。入口沿用当前 Workflow 和 Core-B。Context 读取沿用 A 线冻结的 v2 固定来源。现有 Execution、Validation、Finding、Review 和 Acceptance 保留各自的状态与写入权限。[架构复审](../TRACK_C01_ARCHITECTURE_REVIEW.md)

## 写入和读取

所有路径以 `/v1/projects/{project}` 为前缀，固定快照先通过既有 `/v2/projects/{project}/fixed-context-snapshots` 建立。

1. owner 发布 `POST /workflow-definitions`，显式选择 `contract_version: 3`。当前 Profile 使用一个 `context.bind_snapshot@1` 步骤和一个 `human.confirm_inputs@1` 步骤。第二步依赖前一步的 `context_binding`，输出 `gate_decision`。两种步骤共享已有 attempt、checkpoint 及 gate 表。
2. editor 调用 `POST /workflow-runs`。提交 `contract_version: 3`、`definition_id`、`version`、`request_key` 和字符串 `context_snapshot_id`。v3 请求采用一个已有私有快照，快照可含一个或多个具名、带正文的 material 或 artifact 固定来源。沿用 Context 对版本、表示、字节范围、摘要及成员代次的校验。准备视图只显示固定快照摘要及来源数量。私有来源原件继续通过原入口读回。
3. worker 通过原调度器验证固定来源后提交检查点。owner 使用既有 `/workflow-runs/{run}/steps/{step}/decisions` 路由记录接受或退回。工作流确认的用途是复核本轮输入，v3 门禁不接收 Finding Review ID。workflow 的 cancel/resume 继续通过原 `actions` 路由。
4. 已完成确认的 run 进入 `succeeded`。原发起人用 `POST /workflow-runs/{run}/invocation` 显式提交一个 `archive-draft` 首轮请求，复用 `CreateRequest` 的 Manifest 版本、快照、Message 和 request key。另提交 run 的 `expected_revision` 和可选 `evidence_id`，后者是同项目既有 Evidence 的显式关联。证据关联不注入原文、不推断派生关系、不触发 Evidence 或 Finding 写入。模型收到的来源完全由固定快照和既有实际输入装配决定。
5. 同项目原发起人可用 `GET /workflow-runs/{run}/invocation` 读取当前 run 的状态、revision、快照 ID 及可空的关联 Invocation。成员代次变化使原私有入口失效。项目 viewer 继续使用原工作流读取接口并看到流程记录。

v1 的 material_id 工作流及 v2 的 R.1 Artifact 清单保持各自契约。v3 的 `definition_id`、启动时的 `context_snapshot_id` 和可选 `evidence_id` 沿用对应路由的十进制字符串 ID。草稿其余字段沿用现有 Core-B 请求。

## 事务、状态及恢复

- 工作流启动在同一事务写 run、快照关联、步骤和审计。同键同固定指纹只产生原 run；同键异参冲突。确定性检查使用现有租约与 attempt fence，取消或撤权拦截迟到的检查点。
- 草稿接纳在同一事务写 Conversation、首条消息、Invocation、固定来源关联、run/evidence 关联与审计。发送发生在提交之后。一个 run 最多关联一次初始调用；旧键重放沿用模型、能力及成员代次校验。已完成门禁后依然检查 Manifest、授权和容量。
- Invocation 的结果由 Runtime 自己持久化。accepted 可在重启后继续派发。已经 running 的调用经重启记录 unknown，保持单次发送。取消已经派发的调用保留 unknown，拒绝迟到的草稿。一个失败或 unknown 草稿不会改变已完成的流程状态或批准新的尝试。会话仍可通过原 Runtime 入口按原规则管理。
- 显式关联的 Evidence 只记录引用。运行和草稿均不改变具名 Review、Finding 或 Acceptance。该 Profile 不提交 Job 或 Execution，原文档 Profile 的受管 Job 检查及 R.1 执行边界继续各自适用。

## 迁移与分线接口

`011_workflow_context.sql` 扩展 Workflow Definition 的版本约束。接缝 DDL 在现有 Core-B 与固定快照结构就绪后执行，与基础迁移同事务。新表以复合外键保证 run、Invocation、固定快照和 Evidence 在同一项目，且联结的 Invocation 实际固定了同一个快照。停写后升级，旧程序不能进入新版库。备份脚本保持旧备份兼容并接受 Schema v11。

A 线继续拥有快照、渐进读取、历史投影和来源装配。Track-C 拥有流程状态、人工门禁及 `workflow_context_runs`、`workflow_invocation_links`。B08 从相同 v10 工作树独立推进。本线所需的共享接缝是 Core-B 的接纳、固定来源和独立授权调用，装配与 Provider 协议维护归 B 线。正式整合时应先比对两边迁移编号、`cmd/aegis/main.go` 和 HTTP 注册。若两线占用同一版本，由共同整合记录指定追加顺序和实库验证结果。
