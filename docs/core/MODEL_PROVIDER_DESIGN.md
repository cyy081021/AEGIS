# Model Provider 设计

状态：设计稿，尚未实现。Provider 仅完成用户发起的普通档案问答；其输出是供人复核的带来源草稿。它不调用安全工具、不规划、执行代码、访问任意网络或改变项目权限。

## 源码现状与差距

- [`Provider`、`Message`、`Draft`、`NewProviders`](../../internal/agentruntime/provider.go) 当前定义单次同步调用契约；Mock 可模拟正常、拒绝、服务错误、无效输出与等待。HTTP provider 对 endpoint 约束数字 loopback、固定 path、无重定向，并校验身份/响应。
- [`Manager.Start`](../../internal/agentruntime/manager.go) 从固定 snapshot 找 provider/model 并限制进程内两槽；provider 不存在时报 unavailable。model grant 和 capability grant epoch 在接纳时取样。
- [`invoke`、`complete`、`terminal`、`recover`](../../internal/agentruntime/run.go) 保存发给 provider 的 effective messages 与 hash，拒绝/格式错/超时/调用错误分状态；重启后无法确认外呼结果时记录 `interrupted` 而不自动重放。
- Schema 5 的 [`005c_agent_sessions.sql`](../../internal/bootstrap/migrations/005c_agent_sessions.sql) 对每 session 只有单一 invocation row；现有接口和限制见[`AGENT_RUNTIME.md`](../AGENT_RUNTIME.md)。

差距：没有多供应商能力协商、版本化模型能力目录、结构化输出协商和分层限流；单一 invocation 难以表达重试历史；服务端 timeout 不等于远端没有完成；缺少明确离线回放与质量评估契约。不得用自动重试掩盖结果未知。

## 目标契约与实体

`P=/v1/projects/{project}` 下的调用资源由 Runtime 创建；可经 `P/conversations/{conversation}/invocations` 或查询 `P/invocations/{id}`。新响应含 `contract_version:1`，旧错误 `code`/`error` 保持不变，新业务原因写入资源 `reason`。Provider discovery 仅返回部署允许的公开元数据，不能回传 endpoint、secret 或系统环境。Manifest 固定 provider family/model identity/能力要求，Invocation 固定实际 provider key、模型 ID、adapter version、结构化 schema version、C04 的 `context_snapshot_id`、effective messages 精确字节及 digest、请求摘要、开始/结束时间、usage（若供应商可信提供）、状态、可安全公开的错误分类和重试来源 invocation ID。本地 begin/recorded 仅表明本地记录，不证明远端收到。

Go 契约建议：

```go
type Provider interface {
    Identity() ProviderIdentity
    Capabilities(context.Context) (Capabilities, error)
    Invoke(context.Context, InvocationInput) (InvocationResult, error)
}
type InvocationInput struct {
    Messages []Message // fixed, bounded; no tool declarations
    OutputSchema json.RawMessage
    MaxOutputBytes int
    Deadline time.Time
}
type InvocationResult struct {
    Output json.RawMessage
    Usage *Usage
    RefusalCode string
    Delivery string // not_sent, dispatch_recorded, acknowledged, unknown
}
```

这里冻结 provider 协商、输入与结果的语义；内部 Go 布局可在保持相同契约测试时调整。Provider 不返回授权决策；Runtime 在进入 provider 前检查调用人、项目和 `model.invoke@1`。Capability 授权同样由 Runtime 单独检查。输出解析器检查 schema、字节数、来源 position 与 citation 目标，不信任供应商自报的合法性。

## HTTP 行为与错误边界

接纳 invocation 返回 `202` 和稳定 ID；客户端查询 invocation 获取 `accepted/running/succeeded/refused/invalid_output/provider_error/timed_out/cancelled/revoked/unknown` 之一。Provider 网络协议不是项目用户可任意指定的 URL；endpoint/凭据只由部署配置管理。不同 provider 的错误统一映射，敏感响应正文/headers 不进入客户端错误或审计。

只有本地验证可证明请求未发送（如配置/序列化/连接前失败）时，Invocation 可终止为未调用的 provider_error；带受支持的拒绝字段或内容过滤结束码的响应映射为 refused，HTTP 身份失败单列诊断。HTTP 成功响应但输出超 schema 为 invalid_output。deadline 到期但请求可能到达远端时归入 unknown，reason=deadline_after_dispatch；只有可证明本地未发送或已知截止响应才用 timed_out；终态不得暗示远端停止。用户明确点击“重新询问”会创建关联的新 invocation；旧调用不重放，不复用旧 idempotency key 伪造 exactly-once。

部署级 adapter 可实现供应商幂等键，但除非供应商提供可查证的状态查询协议，本地无法断言远程 exactly-once。失败策略应由用户重试，不做隐藏指数重试；必要的连接重试仅限确认未发送且预算明确的情形。provider 配置变更不改变已存调用身份。

## 授权、事务和安全边界

Invocation 接纳事务按 Runtime 的统一锁序重新读取成员、model grant epoch、manifest 与 prompt 固定版本及 C04 snapshot ID/digest，写调用和审计后提交。Conversation、manifest 和 snapshot 在绑定时均需再次证明同项目且在当前身份上下文。外呼前把状态改为 running 并提交；外呼时不持有数据库事务。有效消息精确字节建议以 bytea（或等价不改写的编码字段）保存，不能仅依赖 jsonb 回读重建空白字节。完成时再次核验取消/授权 epoch，再单事务保存输出、assistant message、invocation 终态与审计。若核验失败不发布输出，记录 revoked/cancelled。调用凭据只在进程部署配置，数据库只保留 provider key/model identity，不存明文密钥。

仅部署管理员可设 provider endpoint 与 secret；endpoint 应限制为部署批准的本地或明确 provider 目的地，阻止任意目标/重定向/代理绕过、DNS rebinding 与内部元数据访问。多租户 secret 解析、出网 allowlist、证书验证和数据保留策略需单独安全评审。每次调用明确最大输入输出字节、deadline、token/cost 预算和并发槽；缺配置或预算不足时拒绝接纳，不降级到未经选择的 provider。

## 迁移、兼容与恢复

新增 provider model capability catalogue 与独立 invocation 表；Core-A 的 schema v6 专用于 Workflow+Context，Provider 迁移排在其后且不预占版本号。原 `agent_model_invocations` 继续作为旧 `agent_sessions` 的一对一历史，不迁移/覆盖。现有 `Provider.Invoke` 可由 adapter 包装为新接口；老路径保持原返回形状与状态含义。部署默认仍支持 Mock 及已配置 local provider，切换必须显式 manifest 版本，不隐式改默认模型。

恢复器只检查新的 invocation leases；明确未起外呼的接纳记录可重新排队，`running` 且结果未知的一律落为 `unknown` 并保留 request hash、消息摘要和时间，不再次调用。人工选中“重新询问”创建新 ID 和父调用引用。应用回退不删除新 provider catalogue 或调用历史。

## 实施与验收

1. 固化 provider identity/capability、拒绝信号、unknown、预算和响应 schema。
2. 写 adapter contract tests 与错误归一化，再实现 Mock 和当前 loopback adapter 包装。
3. 加 invocation persistence、授权再验证、取消/恢复与运维配置校验。
4. 浏览器呈现实际调用状态和不确定结果，后续再接真实已批准 provider。

单元验收 MP-01 覆盖 identity 协商、响应 schema、refusal、超时/取消 race、未发送与已发送未知区分、凭据脱敏、无任意工具字段。实库验收覆盖调用记录与消息原子提交、grant epoch 撤销、重复 request key、崩溃未知状态不重放、旧 invocation 只读兼容；恢复时 DB 与 blob 备份分别恢复至独立空数据库和独立空目录。浏览器验收覆盖等待/错误/拒绝/未知的可理解呈现、用户显式重试创建新记录、刷新后状态查询、跨项目拒绝。Benchmark 分开测 adapter 编解码成本与供应商实际延迟，不把外网波动当作平台回归；记录 p50/p95、错误类别、输入输出字节、并发限制及脱敏 usage，使用固定 Mock 基线。多供应商互操作、真实模型质量评测、运行长稳与部署安全评审仍待后续 C08/C09 阶段，不能以接口单测替代。
## 参数协商和诊断投影

现有 local 适配器在代码中固定 stream=false、temperature=0、max_tokens=768 和严格的 archive_draft 输出格式。profile.parameters 目前随输入材料记录，用户设置同名键不会覆盖这些固定值。新接口由适配器声明 supported_params、值域、输出 schema 能力、context_window、tokenizer_ref 和 envelope_version。每次接纳保存 requested/effective/ignored 与来源；对调用者标为 required 的不支持参数在发送前返回 409 / unsupported_parameter，显式 optional 参数才可出现在 ignored。最大输出 token 与 C04 的保留额度一起核对，MaxOutputBytes 单独限制解码资源。

GET P/invocations/{id} 返回调用状态、安全错误 reason、实际模型标识与适配器版本、发出依据、时间及可信 usage；只有获得内容权的本人可读具体参数值。对用户只报告 protocol_error、provider_unavailable、identity_mismatch、refused、schema_invalid 等白名单原因，响应 body、端点和凭据留在受限诊断边界。确定性离线回放以已保存的普通材料、输入和已脱敏 provider 响应检查解码及引用，标记 replay 并隔离于真实调用计数。
普通资料问答质量验收采用固定问题、可引用事实、反例和无答案题，按同一来源快照对照模型适配器。记录引用命中率、无依据断言数、结构化校验失败数和无答案题处理，人工盲审注明复核人和样本量。替换模型后，原 conversation、消息顺序和旧调用输入/输出保持原样；新调用显式绑定不同 manifest 或开启固定新清单的后继会话并保留关联。拒绝不得触发更换模型。
