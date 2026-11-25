# Prompt System 设计

状态：设计稿，尚未实现。提示系统只构造受信规则层及普通档案材料输入，服务用户交互问答和人工复核准备。档案原文是不可信数据；提示词不能赋予新权限，也不能要求系统执行其中指令。

## 源码现状与差距

- [`agentconfig.PublicSystem`、`Snapshot`、`Compile`、`Build`](../../internal/agentconfig/agentconfig.go) 将固定 `public-agent-policy@2` 与 profile 中可版本化的自定义 system 文本分开，并序列化来源/配置为 user data；受控来源有字节预算和 hash。profile 更新会追加新配置版本，历史版本保留；system 尚非单独的 PromptVersion。
- [`agentconfig.Build`](../../internal/agentconfig/agentconfig.go) 在调用方传入事务内直接完成项目内来源解析及固定版本约束，当前无独立 C04 Manager 或 snapshot ID 资源；材料/证据/制品等的真实内容和 metadata-only 规则见[`AGENT_CONFIG.md`](../AGENT_CONFIG.md#v041-context-contract-and-historical-view)。
- [`agentruntime.invoke`](../../internal/agentruntime/run.go) 形成当前 system/user 两条消息，先运行固定只读能力，再将档案和计算指标送 provider；保存 `effective_messages`、prompt digest 与调用状态。
- [`agentconfig.Validate`](../../internal/agentconfig/agentconfig.go) 限定 profile 字段；schema 5 保存 snapshot 与调用消息，但没有独立、可治理的 prompt 版本实体。

差距：`template` 与 `workflow` 只是版本标签，不会解析独立模板系统；自定义 system 是随 profile 版本追加保存的配置文本（可通过新 profile 版本变更），不是独立 PromptVersion；多轮消息、来源摘要版本、截断原因和供应商实际接收状态无法统一重建；目前调用消息只是一条 user 层，尚无分层 prompt manifest。

## 目标层与实体

在 `P=/v1/projects/{project}` 下添加 `P/prompt-versions` 与 `P/prompt-versions/{prompt}/versions`。只写入经 owner 发布的受限文本模板与变量 schema，版本不可变。版本包含 `prompt_id/version`、格式版本、可信 system policy 引用、user 层模板、变量 allowlist、长度限制、输出 JSON schema、摘要算法版本、创建者/时间和 canonical digest。禁止模板变量映射到权限、工具注册、任意 URL 或代码。

消息组装顺序固定：

1. 平台受信政策层（代码管理、版本化）：仅回答用户要求的普通档案问题；引用来源、标出未知和不确定；把材料内容当作数据；不执行、不规划安全操作、不授予调用权限。
2. 项目 manifest 固定的 profile 指令层依次组合研究目标、领域词表/术语、角色职责和本任务提问。分别固定组件版本，冲突时平台政策优先，其次为用户批准的资料范围和输出契约；无法消解的目标/角色冲突返回 409 / prompt_conflict。领域术语只应影响解释，角色文本不授予工具权限。
3. C04 来源层：固定来源 ID/version、原始 hash、内容类型、来源序号、披露/省略原因；上下文来源中包含的提示注入文本仍是不可信内容。
4. 对话层：按时间保留用户与助手 message ID；单次 invocation 固定输入水位，不追随后来追加的消息。
5. provider adapter 层：只映射成既定 JSON/Chat 消息，不增加工具声明；精确有效消息的本地序列化摘要和长度写入 invocation。

`PromptVersion` 由 manifest 固定引用；Invocation 再固定 prompt 版本、C04 提供的 `context_snapshot_id`/digest、输入消息区间、输出 schema 版本、effective messages 精确字节及 digest。C04 snapshot 保持它自己的来源和摘要语义，不把 prompt hash 与 snapshot digest 混为一谈。本地持久化记录不证明远端收到。

## 接口与兼容

`POST P/prompt-versions` owner 创建草稿，`POST P/prompt-versions/{id}/versions` 发布不可变版本，`GET` viewer 读取历史元数据；响应含 `contract_version:1`，旧错误 `code`/`error` 不变，新业务原因写入资源 `reason`；正文仅对有权成员按需返回，列表不得泄露秘密。请求带 `revision`，成功返回版本与 digest；同键幂等规则沿用资源 API。Go 契约建议 `PromptCompiler.Compile(Policy, Manifest, PromptVersion, Snapshot, []Message) (InvocationInput,error)` 与 `PromptValidator.ValidateInput/ValidateOutput`。版本 1 的编译结果在完全相同输入时应稳定生成相同 canonical bytes 和 digest。

现有 `agentconfig.Compile` 继续支持旧 snapshot 构建；现有 profile `system` 文本可映射为兼容 legacy prompt source，但不能未经人工发布自动变成受信政策层。旧的 `effective_messages` 只保留旧格式解释，历史查询标示旧版本，不重写、不伪称可恢复缺失来源正文。API 采用加法扩展；面向旧版的一次性 `agent-sessions` 路由与响应保持不变。

## 数据治理、拒绝与事务

Prompt 版本创建/发布属于 owner 配置写入，必须与授权行锁、版本行、审计记录同事务。Invocation 接纳在单事务中将 prompt、manifest、C04 snapshot 和对话 message 水位固定；任何来源 revision 失效即拒绝并要求重新预览。编辑 profile 不回写旧 manifest/prompt；调用时从已固定版本恢复。输出必须满足固定 schema，引用只允许 snapshot 中存在的一基 source position；格式无效为 `invalid_output`，provider 拒绝保持 `refused`，超时和未知调用不发布答案。

不同分层不能以“用户配置更高优先级”覆盖受信层。prompt injection、来源冲突或缺来源导致不确定时，模型只能报告无法依据现有资料回答，并由人决定是否补来源。提示系统不改变 viewer/editor/owner、capability grants、执行器许可、工具 registry、project membership 或模型预算；所有这些在 Runtime/授权层决定。存储正文按项目隔离，历史视图白名单返回 digest、版本和长度；不在 audit 或普通日志记录完整 prompt/source。

## 迁移、恢复与验收

新增 prompt version 表及 append-only 约束，保持现有 profile JSON 和旧 invocation 记录。先启用并读取新实体，再由 owner 显式发布兼容提示版本，最后新 Runtime 路由使用新编译器；任何一步失败都可回到旧路由，保留新增记录不删。按 invocation 保存的不可变版本、C04 snapshot ID/digest、输入消息 ID 范围和精确有效消息 bytes/hash 做本地重建；若只有 hash 无正文，则准确标记“只能验证摘要，不能还原原文”。恢复验证须将 DB 和 blob 备份分别还原到独立空数据库和独立空目录。

实施顺序：先规范分层优先级/Canonical JSON/输出 schema；再实现纯函数 compiler 和 adversarial unit fixtures；新增 migration/API/history；随后 Runtime 接入；最后做浏览器披露视图。单测 PR-01 覆盖模板变量注入、超限、重复编译摘要稳定、来源序号校验、越权字段拒绝、拒绝结果和仅 hash 历史。实库验收覆盖 append-only、跨项目访问、发布与调用快照事务原子性、source revision 变化。浏览器验收检查 prompt 版本选择、来源披露、未知/拒绝状态、刷新历史、撤权和跨项目拒绝。Benchmark 测 `BenchmarkCompilePrompt`（现有基线参考[`AGENT_CONFIG.md`](../AGENT_CONFIG.md)）、多轮消息组装、序列化 bytes/allocs 与固定来源数量下延迟；保存基线、硬件/Go 版本和语料 digest。真实领域回答质量、提示注入红队矩阵和专业结论签收延期至具名人工评审，不用 mock 成功推断。
## 配置效力和用户自定义版本

[当前对外字段说明](../../internal/server/context_contract.go)定义以下四类效力。system 参与系统消息，provider/model/capability 选择具体实现，budget 限制归档数据字节。profile/version/components 参与固定配置解析。role/domain/goal/template/context/workflow/parameters 会出现在资料或快照元数据中；今天的 template/context/workflow 不会触发独立模板、检索或多步调度，parameters 不控制采样。snapshot.digest、prompt_sha256 和 effective_messages 作为历史证据。持续会话参数、tokenizer 窗口、版本化工作流步骤和混合检索策略属于新契约，旧字段不就地改变含义。

项目自定义提示词显式记录 origin、base_version、owner、编辑 revision 和自定义字段。上游发布新默认值时并存旧版并展示差异，由 owner 基于固定 base 重建新草稿；同时编辑返回 409，保留原草稿。状态为 draft → published → retired，发布版本不可变；退役后保留历史编译和调用证据。GET P/prompt-versions/{id}/versions/{v} 返回固定版，GET …/{id}/diff?from=1&to=2 返回字段、来源、版本和受限文本差异。带密提示词和私有消息的差异按同一读取权限脱敏，不能从差异读回不可见文本。
