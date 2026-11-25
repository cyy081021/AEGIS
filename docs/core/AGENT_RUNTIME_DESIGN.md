# Agent Runtime 设计

状态：设计稿，尚未实现。本设计限定于用户主动发起的普通档案问答与人工复核材料准备；产物始终是待人判断的草稿。它不创建自主规划、漏洞挖掘、命令执行、环境操作或扩大授权的路径。总览及准入边界见[目标架构](../ARCHITECTURE_TARGET.md)、[差距登记 C02](../ARCHITECTURE_GAP_ANALYSIS.md#core-completion-差距登记)和[补全计划](../CORE_COMPLETION_PLAN.md)。

## 源码现状与差距

- [`Manager.Start`](../../internal/agentruntime/manager.go) 检查请求键、同项目 WorkUnit、profile 来源快照、`model.invoke@1` 与能力 grant epoch；同一进程最多两个运行槽，并以 `(project, actor, request_key)` 幂等。接纳事务写入会话和子记录，专用数据库连接的 advisory lock 标识进程所有权。
- [`Manager.Read` / `Manager.Cancel`](../../internal/agentruntime/manager.go) 只服务旧 `agent-sessions` 路由；读请求按 viewer 授权，取消按 revision 比较并审计。
- [`check`、`transition`、`execute`、`invoke`、`complete`、`terminal`、`recover`](../../internal/agentruntime/run.go) 逐段检查成员能力 epoch，在独立事务写入工具和模型状态；重启对无锁持有者的未结束记录标记 `interrupted`。模型外呼结果未知时不具备可安全重放证据。
- [`Provider`](../../internal/agentruntime/provider.go) 只提供 `Identity` 和单次 `Invoke`；`NewProviders` 限定部署配置的 loopback endpoint、关闭重定向并验证响应。`Draft` 当前只有摘要和一基来源序号。
- [`agentconfig.Build`、`Compile`、`Validate`](../../internal/agentconfig/agentconfig.go) 在调用方提供的事务中由 `agentconfig` 包解析固定 profile、组件、同项目来源与有界 snapshot；现代码没有独立 C04 Manager 或 `context_snapshot_id` 持久资源。目标 C04 服务的固定来源快照将成为本设计唯一 context 输入边界。
- [`registerAgentSessions`](../../internal/server/agent_sessions.go) 注册 `/agent-sessions`，而[`registerAgentConfigs`](../../internal/server/agent_config.go) 管理可变配置及快照。Schema 5 的 [`005c_agent_sessions.sql`](../../internal/bootstrap/migrations/005c_agent_sessions.sql) 每 session 恰好一条工具记录和一条 invocation，约束 session 与终态 draft。
- [`platform.Authorize`](../../internal/platform/access.go) 在事务中锁定成员授权行；[`GrantEpoch`](../../internal/agentcap/registry.go) 与能力版本行控制独立授权代次。

差距：当前 session 同时承载对话、调用、单工具生命周期，无法表达多条用户/助手消息和独立重试/拒绝/未知调用；只有 profile snapshot 可查阅，没有耐久对话资源；接纳容量是进程级而非项目/全局持久预算；调用中断只能标成未知结果，不可从外部服务确认是否执行。C02 的扩展不得将未知外呼重放成第二次调用。

## 目标资源与关系

所有新资源以 `P=/v1/projects/{project}` 为根，响应含 `contract_version:1`。后续采用加法 v1 路由：`P/conversations`、`P/conversations/{conversation}`、`P/conversations/{conversation}/messages`、`P/conversations/{conversation}/invocations`、`P/invocations/{invocation}`；发起新轮统一通过追加用户消息，对话的 invocations 子资源只读。清单与提示词版本分别由 Factory、Prompt 子设计定义。此为目标路径而非现存路由。旧版错误 `code`/`error` 保持不变，新业务原因仅进入资源 `reason`。

```text
Project 1 ── N Conversation 1 ── N Message
     │              └────────── 1 ── N Invocation
     ├── N AgentManifestVersion ── pinned PromptVersion
     └── N CapabilityGrant / model.invoke grant
Invocation ── 1 Snapshot(C04) ── N pinned SourceRef
Conversation ── optional WorkUnit reference (same project)
```

Conversation 保存创建者、revision、状态、manifest ID+版本、可选 WorkUnit ID、创建/更新时间和停止原因；message 保存稳定 ID、递增序号、`user|assistant` 角色、正文、关联 invocation（可空）、时间戳。Invocation 是独立实体：独立请求键/幂等指纹、attempt、provider/model ID、固定 prompt 版本、C04 提供的 `context_snapshot_id`/digest、输入消息 ID 水位、effective messages 精确字节及 digest、授权 epoch、started/finished、状态和安全的错误分类。消息不可被调用结果覆盖；同一会话的新用户输入创建新 message 与新 invocation。本地 begin/recorded 仅证明本地记录，不证明远端收到。

Manifest 只描述 profile/角色/模型和 capability 版本引用，不承载 grant、授权代次或可执行权限。绑定新会话和新调用时分别验证 conversation、manifest、snapshot 在同一项目且属于当前身份上下文。每次调用先在同一 DB 事务内重新授权 actor 是项目 editor/owner、重新核验 `model.invoke@1` 与被选 capability 的当前 grant/epoch、重新检查 conversation 所在项目、manifest 和来源版本；之后才冻结调用快照。授权变化使已接纳但尚未外呼的 invocation 进入 `revoked`。不允许 manifest 自我授予、继承或缓存授权。profile 的 `parameters` 当前仅被记录，不得把此事实误写成 sampling 控制已生效。

## HTTP 与 Go 契约（目标）

请求与返回均为 JSON，沿用现有错误码及 `/v1`。对话创建为 `POST P/conversations`，请求含 `request_key`、可选 `work_unit_id`、固定 `manifest:{id,version}`、首条 `message`；成功 `201` 返回 `{contract_version:1,id,revision,state}`。继续对话 `POST P/conversations/{id}/messages` 含 `request_key`、当前 `revision`、`content` 及可选固定 C04 `refs`；成功 `202` 返回 message/invocation IDs 与状态。`GET` 返回消息分页及已脱敏调用元数据；停止用 revision CAS。旧错误 `code`/`error` 不变，新业务原因写入资源 `reason`。实现以本文冻结的资源、状态和消息顺序生成路由级 Schema。

核心 Go 端口按能力分离：`ConversationStore.Create/Append/Read/Stop`；`InvocationStore.Accept/MarkRunning/Complete/Fail/MarkUnknown`；`ContextProvider.Bind(ctx, tx, project, contextSnapshotID) (InputBinding,error)`；`ManifestResolver.Resolve(ctx, tx, project, id, version) (Manifest,error)`；`Authorizer.Revalidate(ctx, tx, actor, project, capability, expectedEpoch) error`；`Invoker.Invoke(ctx, InvocationInput) (InvocationResult,error)`。HTTP 层只解码、限制请求和映射错误，存储及授权层负责同事务边界。现有 `Provider.Invoke(context.Context, []Message,int)` 作为适配器迁移入口，不要求一次性替换 provider 实现。

按 actor+project+request_key 唯一约束做请求幂等：同指纹返回已创建资源；不同指纹 `409`。写入 message、invocation、conversation revision、快照引用和审计事件须在一个接纳事务提交。唯一键冲突后读取并比较指纹。外呼开始前持久化 `running` 与 attempt；成功结果、助手 message、调用终态及会话 revision 在一个终态事务提交。外呼失败可分类为 `refused`、`invalid_output`、`provider_error`、`timed_out`、`revoked`、`cancelled`；已发出请求但未确认响应时必须记为新状态 `unknown`（旧表仍保留 `interrupted`）。只有原调用确定未发送或有可信终态，才允许用户显式提交具有关联 ID 的新尝试；绝不重放结果未知的 invocation。

## 状态、异常、授权与事务

Conversation 为 `open|stopping|closed`；Invocation 为 `accepted|running|succeeded|refused|invalid_output|provider_error|timed_out|cancelled|revoked|unknown`。唯一成功终态可产生 assistant message；拒绝和错误保留 invocation 元数据且不伪造答案。DB 提交结果丢失时先按稳定 ID/request_key 读回；事务回滚则没有接纳。worker 租约失效且外部请求是否发生不明，必须置 `unknown` 并要求用户明确发起新调用。

`GET` 需 viewer；创建、发消息、停止需 editor 或 owner。所有读取和写入都将 `platform.Authorize` 放在事务内，项目隔离查询同时约束 project ID。接纳事务先锁成员授权行，再校验 grant epoch、conversation revision、来源版本和资源预算；状态变更与 audit 同事务。不得把来源正文、系统提示词、凭据或完整供应商请求写入普通审计日志；调用历史仅向授权成员提供按字段白名单的视图。取消与完成竞争时按 conversation/invocation 行锁顺序串行化；取消先提交则不得发布后续草稿。

## 迁移与独立恢复

Schema 5 保持不改。Core-A 只交付 Workflow+Context thin slice，迁移 v6 专用；后续 Runtime 等迁移顺延且不预占版本号。新表带 project 复合外键，避免跨项目引用；唯一约束覆盖项目、actor、request key；版本快照不可变。旧 `agent_sessions`、`agent_tool_executions`、`agent_model_invocations` 保持独立读取与原状态解释，禁止将旧记录自动拆成新 message/invocation。历史数据无需回填。

恢复器只认新 invocation 表和 owner/lease epoch：已接纳且可证明从未开始外呼的记录可重新排队；外呼中/响应未知时置 `unknown` 并保留原输入摘要；只有确定性本地事务可幂等续做。旧 agent runtime recovery 继续仅处理旧表。应用先部署向后兼容迁移，再逐项启用新写路由；旧二进制拒绝升级库，只在独立恢复的旧 schema 与对应 Blob 副本上验证旧程序。恢复验收将 DB 与 blob 备份还原到独立空库、独立空目录。支持按 conversation 独立导出其消息、manifest/prompt 固定版本引用、snapshot digest 和调用终态供审阅恢复。

## 实施顺序与验收

1. 冻结实体、JSON Schema、状态表、唯一键和锁顺序；先完成 schema/恢复 ADR。
2. 实现事务存储、幂等与授权再核验，加入单元和 PostgreSQL 集成用例。
3. 适配既有 provider 的单次交互，再接 C04 snapshot；最后添加 UI/浏览器路由。
4. 对普通自制档案文件验证人工发问、引用草稿和人工复核；不接入自主工具规划。

单元验收 RT-01 覆盖状态转换、CAS、重复键同参/异参、未知调用不重放、权限 epoch 变化、消息顺序和错误映射。实库验收在隔离 PostgreSQL 检查外键、事务回滚、并发重复接纳、成员撤权竞争、崩溃恢复和旧 schema 数据只读兼容。浏览器验收检查刷新后会话/历史读取、消息重复提交、断线重读、拒绝/未知状态提示、跨项目及撤权拒绝。Benchmark 记录 `BenchmarkConversationAppend`、快照装配和 invocation 接纳的 `ns/op`、`allocs/op`、DB 往返、并发队列等待及消息分页延迟；与固定普通资料、相同环境基线对比。服务级长稳与专业判断质量延期到 C09/专业签收阶段，不作为 Core-A 完成的推断。
## 消息顺序、检查点与结构化验收

新会话创建事务在有首条问题时同时登记该轮用户消息和 accepted invocation，201 响应附两者 ID；追加下一轮返回 202。固定序列规则为每个会话最多一个非终态调用，(project,conversation,seq) 唯一；事务先查请求键，再锁会话与 revision 并分配 seq。同键重发返回原结果，另一键在忙时返回 409 / turn_in_progress。关会话拒绝新消息，保留旧文字与未确定的调用结果。停止公开入口为 POST P/conversations/{id}/actions，body 含 action=stop、expected_revision、request_key。读/停在本人会话权限内复核项目成员身份。项目 viewer 的公共投影限元数据，私有消息正文另验当前所有者及读取范围。

每轮在计算来源和模型输入前固定消息水位。在同一事务存 (project,conversation,turn,invocation,phase,last_seq,prompt_version,context_snapshot_id,input_sha256,owner_epoch)。phase 依次为 accepted、dispatch_started、result_committed。dispatch_started 的检查点先持久化再外呼；崩溃时即使请求可能尚未到达，也按 unknown 处理，除非有可信对账凭据。结果提交以 invocation id 和当前代次为围栏。确认取消／权限撤销的本地终态单独记录外部结果是否未知；保留旧输入记录，不向未授权者显示其内容。无需等待 DB 事务构建大段上下文；先在 C04 准备，接纳事务仅绑定、重新授权和核对摘要。

普通问答输出以固定 schema 接收 answer、引用位置和判断类型。不存在于当次快照的 citation、额外行动字段或类型不符均为 invalid_output。消息序号、可验证片段及最后成功交付的检查点随重启保留。至少用三轮普通手册问答核对消息顺序、第二轮拒绝仍可开始第三轮、重复提交、跨会话私有消息拒绝及历史来源可重建。
