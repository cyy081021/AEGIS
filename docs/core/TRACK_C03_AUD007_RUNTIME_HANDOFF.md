# AUD-007 Track-C 共享契约交接

共同开发提交为 `d7c7727b7449bb8e860c7133ea5a8710d6bc7340`，原被测工程为 `ca63e4a6259eb72845ecab2997ee82ad95c283c3`。本次核查以 Schema v12 原代码为准。Track-C03 的只读计数试验独立于 B12 签名来源。

## CR01–CR03 来源兼容和授权

| 条款 | 现有实现与结论 | 联合验证条件 |
| --- | --- | --- |
| CR01 旧解析器 | [固定来源请求](../../internal/contextmanager/fixed_v2.go#L65)使用必需字段和可选字段白名单。B12 实库已报告旧版写入拒绝新字段。持久化加载用 `json.Unmarshal` 后重算 `typedDigest`，纳入新身份的快照会在旧版重算时失配。旧普通派发恢复直接使用已保存的有效消息，普通 `document-review`／`archive-draft` 可不经该快照读取。 | 使用最终实现和真实旧二进制证明旧进程处理新 `accepted` 时零发送，再由新进程接续。快照读取拒绝无法单独证明派发恢复安全。普通输入的 JSON、摘要、历史装配，以及新记录的备份恢复均需验证。 |
| CR02 身份与信任 | [发布验签](../../internal/agentcap/skill_trust.go#L35)绑定项目、逻辑版本、原件版本、摘要、长度和签名密钥。[服务端验证](../../internal/server/skill_releases.go#L455)从权威行读取发布及密钥状态并核对原件。 | B12 固定 release ID、逻辑版本及 revision。客户端引用定位发布，由服务端检查签名和当前状态。固定版本、撤回、过期、退役及轮换保留各自语义。 |
| CR03 权限 | [words@1](../../internal/agentcap/registry.go#L117)是 Unicode 文本词数操作。B10 的 [签名资料消费](../../internal/server/skill_use.go#L42)检查 `lines@1` grant 并实际执行行数操作。普通 Core-B 同时检查模型及固定配置的 capability grant。现有权威源码没有授予 `words@1` 签名资料模型消费权。 | 保留成员、Artifact 读取、签名来源消费和 `model.invoke@1` 的独立判定。B12 候选 `skill.reference.model-use@1` 待监察确认。本线认可审批顺序，未启用新写路径或安排该路径的正式模型试验。 |

## CR04–CR06 接纳、派发与结果

| 时点 | 权威状态及事务 |
| --- | --- |
| 固定来源及接纳 | Core-B 接纳事务核对当前成员、grant、Manifest 和固定来源，登记 Conversation、Invocation、快照绑定和审计。v4 还锁定运行、校验 revision 和具名决定，把当前 attempt 与 Invocation 一起提交。接纳返回证明该事务已提交。[绑定](../../internal/coreb/bindings.go#L41) · [接纳](../../internal/coreb/store.go#L329) · [v4 接纳](../../internal/workflow/typed_analysis.go#L29) |
| 接纳后、派发检查点前 | 每个 Invocation 先取会话级 PostgreSQL advisory lock，再在事务内依次锁定 Conversation、Invocation，检查模型 grant、配置能力 grant、成员代次、历史及装配，关联 v4 再取 Run/Step 围栏。普通 `archive-draft` Conversation 的 `preflight` 不进入固定研究 Profile 的来源重验分支。B12 需在其支持的签名组合中显式复核，普通来源无需签名查询。[派发事务](../../internal/coreb/invoke.go#L65) · [准备](../../internal/coreb/dispatch_contract.go#L93) · [步骤围栏](../../internal/coreb/workflow_step.go#L99) |
| 检查点和实际请求 | 事务提交 `running`、派发审计和适用的请求摘要后，才调用 Provider HTTP。云端还持久化 `coreb_provider_dispatches`。数据库事务及发布／密钥行锁在 HTTP 前结束。Invocation advisory lock 继续覆盖该轮派发和完成处理。提交到 HTTP 之间仍有竞争窗口，越过检查点后依据实收记录解释。[派发与 HTTP](../../internal/coreb/invoke.go#L201) |
| 完成及恢复 | 完成处理使用独立事务，重查 Invocation、Conversation、权限代次和关联步骤。现有部分早退在 `recordResponse` 之前，因此 B12 须单独验证签名请求实际收到的回执是否保存，以及结果是否具备当前使用资格。签名信任变化的处理待独立评审。重启将遗留 `running` 记为 `unknown`，不会再发送旧请求。[完成处理](../../internal/coreb/invoke.go#L245) · [重启](../../internal/coreb/invoke.go#L39) |
| 过期及锁序 | [既有信任判定](../../internal/server/skill_releases.go#L404)以进程 `time.Now()` 比较 `expires_at`。[签名读取](../../internal/server/skill_releases.go#L465)锁定发布与密钥，[已有消费](../../internal/server/skill_use.go#L42)先检查成员与操作 grant。B12 沿用该方向，避免持发布或密钥锁后反向进入 Conversation。需在相关锁之后、接纳或提交派发检查点前按实际时间重查。受容量预检等待影响的场景应覆盖在实际竞争测试中。 |

派发后信任变化的评审意见是保留原请求、已收到回执及历史输入，分开判断有效结果和未来复用资格。新的签名资料使用需验证当前信任。历史已提交结果如何使用、在途结果是否成为有效结果，仍需权威契约和实际验证。

## Workflow 和文件归属

- Track-C 负责 `internal/workflow/typed_*.go`、`internal/coreb/workflow_step.go` 的 Run、Step、Attempt、Checkpoint 权威语义。B12 负责签名资料及 `internal/server/skill_*`。A 线专项复核 `internal/contextmanager/fixed*.go` 的规范化、历史摘要与恢复。`internal/coreb/bindings.go`、`dispatch_contract.go`、`invoke.go` 为交接审查文件，Track-C03 无生产改动。
- 在 Workflow v4 最早的权威来源入口显式拒绝已识别的签名成员，返回明确原因，保持零有效 Invocation 或分析结果。普通来源保持原路径及 LIM-22 权限边界。B12 提供最终字段、版本和错误表达后执行联合负例。Track-C03 已使用普通 Artifact 实跑两条 v4 归档流程。
- 签名兼容拒绝、旧进程零发送及恢复、新授权、两阶段实际过期竞争、派发后信任变化均待最终共同树实测。原有普通流程补验与签名路径的验收分别记录。
- 沿用 Schema v12。若最终编码无法完整保存并恢复签名身份，先提交复现和联合兼容方案。本轮保持 LIM-16／17／18。Workflow 未来的签名资料消费依具体需求独立评审。
