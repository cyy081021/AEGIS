# Agent Factory 设计

状态：设计稿，尚未实现。Factory 负责可版本化、可解释的档案交互配置装配；不签发 capability grant、不授予模型调用权，也不把角色设定转成额外行动。执行范围限普通档案问答和人工复核草稿。

## 源码现状与差距

- [`agentconfig.Config`、`ComponentRef`、`Snapshot`](../../internal/agentconfig/agentconfig.go) 定义 system/provider/capability/role/domain/goal/model/template/context/budget/workflow/parameters 与固定组件引用；`Builtins` 内有四个固定预设。`Validate` 做字段和预算边界校验。
- [`Load`、`ResolveComponents`、`Build`、`Compile`](../../internal/agentconfig/agentconfig.go) 从项目版本表加载配置、解析组件，并在同一函数包内解析来源、生成有界 snapshot。当前仓库没有独立 C04 Manager；新设计中的 C04 snapshot ID 是未来资源边界。`parameters` 被校验/记录到 snapshot，但当前不作为 sampling controls 执行。当前能力字段只是版本引用，执行 grant 检查发生在 [`Manager.Start`](../../internal/agentruntime/manager.go)。
- [`registerAgentConfigs`](../../internal/server/agent_config.go) 提供 profile 创建、读取、追加版本、history/diff、组件版本写入和快照 preview；profile/组件历史由 [`005a_agent_config.sql`](../../internal/bootstrap/migrations/005a_agent_config.sql) append-only 触发器保留。
- 现有 session 路由和模型接纳见 [`registerAgentSessions`](../../internal/server/agent_sessions.go) 与 [`Manager.Start`](../../internal/agentruntime/manager.go)。

差距：没有工厂产物自身的不可变 manifest、依赖图、装配报告、兼容矩阵和输入/授权边界说明；既有 profile 与 component 可组合，但版本引用和组合有效性在调用时才被动解析。当前 profile 具备 capability 字段，容易被误读为授权，目标设计须显式区分配置意图和运行时授权事实。

## 目标实体、装配和 API

在 `P=/v1/projects/{project}` 下新增 `P/agent-manifests`、`P/agent-manifests/{manifest}`、`P/agent-manifests/{manifest}/versions`。响应含 `contract_version:1`；旧错误 `code`/`error` 保持不变，新业务原因仅写入资源 `reason`。manifest 为项目内不可变发布版本，指向现有 profile version 和其依赖的 role/domain/goal/template/context/workflow/provider/model 等精确版本，并包含 Factory schema 版本、装配器版本、有效配置摘要、预期输入类型/大小、普通档案问答目的标签、输出约束及依赖清单。不得嵌入秘密、token、授权 grant 或 capability 可执行代码。既有 profile 的 `system` 文本可随 profile 新版本变更，旧版本由历史表保留；manifest 只固定所选 profile 版本，不将 `system` 独立视作当前不可变 prompt 实体。

```text
ProfileVersion ── pins ── ComponentVersion(s)
       └───────────────> AgentManifestVersion (immutable assembly)
AgentManifestVersion ── references ── PromptVersion
       └── declares desired capability key/version (not a grant)
Conversation ── pins ── AgentManifestVersion
Invocation ── records ── manifest + prompt + C04 snapshot digests
ProjectMember ── separately owns ── CapabilityGrant / model.invoke@1
```

`POST P/agent-manifests` 接收 `{profile,version}` 与必填 `request_key`；成功 `201 {id,version,digest,validation}`。`GET` 列出/读取固定版本，`POST .../{id}/versions` 仅 owner 可基于新的 profile/component 版本追加新 manifest version，需 `revision` CAS。`POST .../{id}/validate` 为只读装配预览，返回依赖闭包、版本、摘要、错误和 warning，不执行来源工具或模型。已被 conversation 引用的 manifest 版本不可变且不可删除。列表需分页并限制只返回必要公开字段。

Go 接口建议 `Factory.Assemble(ctx, tx, project, Selector) (Manifest,error)`、`Factory.Validate(Manifest) []Diagnostic`、`ManifestStore.Create/Append/Read/List`。解析必须固定 project+ID+version，不接受任意 URL、shell、动态代码、可写工具或未解析版本。profile 更新后已发布 manifest 不漂移；新版本须显式发布。

## 授权、事务与错误行为

预览要求 viewer，创建/发布要求 owner。每个接口先在事务调用 [`platform.Authorize`](../../internal/platform/access.go)；装配配置不得因 `capability` 字段而访问 grant 或修改权限。Runtime 在每次 invocation 接纳事务内独立复核 `model.invoke@1`、所选 capability、角色与 epoch。授权缺失返回 403，请求结构或类型无效 400 / invalid_request；依赖版本已撤回或与固定清单不兼容 409 / conflict，reason 分别为 dependency_revoked、dependency_incompatible，过期 revision 409，项目外引用视为无此记录且不得泄漏存在性。发布 manifest、version、审计事件同事务提交；重复 `request_key` 同指纹返回原版本，异参冲突。

并发发布用 manifest 行锁和 revision CAS；依赖解析、digest 计算与新版本写入在同一事务快照中完成，避免读后写漂移。数据库故障回滚整次发布。Manifest 对“想使用什么”作记录，不代表用户可用；调用前授权代次再次核验并冻结至 invocation。

## 迁移与恢复

Core-A 的 schema v6 专用于 Workflow+Context thin slice；Factory 后续迁移顺延，不预占版本。新增迁移保存 manifest 头、不可变版本、依赖行及审计引用；复合外键包含 project ID。旧 `agent_profiles` 和组件版本保留并继续读写。可按确定的 profile+component 固定版本只读生成初始 manifest，但不自动把历史 session 反向绑定到 manifest，也不改变旧会话的含义。旧二进制会拒绝更高 schema。兼容是新版服务继续提供旧 HTTP 契约；恢复旧二进制时应让它连接独立恢复的旧 schema 与对应 Blob 副本。单个 manifest 可由固定版本依赖清单和 digest 独立重建、核对；恢复时数据库与 blob 备份分别还原到独立空库、空目录。缺失组件时标为不可解析，不静默替换最新版。

## 实施顺序与验收

1. 先定 manifest JSON Schema、兼容规则、digest canonicalization 和授权分层。
2. 加迁移及纯函数装配/校验，覆盖固定版本引用与拒绝动态执行字段。
3. 接事务 API、owner 发布和历史读取；随后 Runtime 消费 manifest。
4. 在普通档案材料上通过人工评审确认角色/goal 是提示意图，不改变授权或执行范围。

单元验收 MF-01 覆盖依赖闭包、未知/循环/版本不匹配、digest 稳定性、profile 后续修改不漂移及拒绝未支持能力。实库验收覆盖并发 CAS、审计原子性、跨项目外键、撤权不受 manifest 影响、历史版本恢复。浏览器验收覆盖创建/验证/发布流程、历史 diff、viewer/editor/owner 可见性和跨项目拒绝。Benchmark 记录 `BenchmarkAssembleManifest` 的耗时/分配、依赖数增加曲线、DB 查询数与列表分页延迟；结果按固定 schema 与数据集复测。真实 capability 生命周期与多 provider 互操作延期至 C05/C08 验收。
## 实例清单的生命周期

草拟装配可多次预览；正式发布以 (project,manifest_id,version) 追加，停用头记录后拒绝新会话，已发布版本可按原身份读取。依赖撤回时独立兼容检查把使用结果标为 blocked；旧清单摘要、历史消息与授权记录均保留。角色说明、领域词表版本、任务目标、model profile、prompt_version、context_policy_version、能力描述及输出 schema 被分别固定。每次发布保存所解析的完整依赖清单，预览报告列出哪个字段只进提示元数据、哪个实际驱动路由。以材料理解、文档问答、复核草稿三种实例互换单一组件，验证其余输入与授权行没有漂移。
