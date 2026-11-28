# B08 受信接入与 Track-C01 交接

## 共同基线

`3587a127e2bacee2d6f376bf21ed6ef6f1449ae6` 是 B08 与 Track-C01 启动时的共同基线。它包含 B07 `989c127`、A09 `2330770` 和 A09.1 `bca8c6f`。A09.1 与 B07 已在 `885a340` 正式整合，双方实库浏览器证据由 `3587a12` 封存。B08 从该提交独立开发。数据库继续使用 schema 10。

## MCP-01 实际协议

| 项目 | 受信边界及验收 |
| --- | --- |
| 连接 | 当前可执行文件的固定本地 stdio 子进程，AEGIS 私有二进制身份校验，精确协议版本 `2025-06-18`。兼容范围以实际握手和声明为准。 |
| 工具与资源 | 固定 `archive_words`、`archive_lines`、`archive_digest`。工具目录应声明固定纯文本输入、能力键和所需摘要。摘要能力固定读取其嵌入 Skill；资源须在握手中声明。 |
| 数据及执行权限 | 工具输入有 32 KiB 字节边界。应用独立检查项目成员、grant 代次、已登记能力及版本状态。B07 的 64 项装配和 1 MiB Skill 资料限制继续用于各自入口。项目签名资料保持文本，部署允许的信任锚由本机设置管理。 |
| 故障语义 | 错误握手或声明拒绝调用。畸形、超限和截断响应均拒绝结果。取消、超时和断线检查实际子进程回收。探针结果、连接状态、当前可用版本、grant 和真实固定工具结果分别记录。 |
| 互操作范围 | 覆盖既有固定本地适配和合成协议对端。远程传输、通用 MCP 协商、动态能力变化和新的执行类型属于独立验收。 |

实际固定运行见 `internal/agentcap/mcp.go`、`run.go`、`probe.go`。项目治理仍通过 `registry.go` 和 `releases.go`。附加签名完整性与时间有效性由项目 Skill 发布端独立校验。

## MP-01 实际 Provider 支持矩阵

| 项目 | 本地 Provider | OpenAI | DeepSeek |
| --- | --- | --- | --- |
| 部署 | 已固定的数字环回地址及部署模型 | 当前声明 `gpt-6.2-sol`，`openai-chat-completions-json-object@1` | 当前声明 `deepseek-flash`，`deepseek-direct-json-object@1` |
| 结果方式 | 通常使用 `json_schema`、`strict:true`。选择器 JSON Object 需要部署显式开启 | 发送 `json_object`。收到后由应用校验既有版本化结果 Schema | 发送 `json_object`。收到后由应用校验既有版本化结果 Schema |
| 生成预算 | 现有 `max_tokens`、输出预留、模板窗口 | `max_completion_tokens`，`reasoning_effort`，`store:false` | `max_tokens`，`thinking.type=disabled`，`temperature:0` |
| 准入计量 | 用固定 Tokenizer 与 Chat Template 计算最终输入。测量绑定部署摘要 | `cloud_message_bytes@1` 记录序列化有效消息的 UTF-8 字节。供应商生成上限单独绑定 | 同 OpenAI |
| 实报用量 | 本机 Token 核算与响应使用量各自解释 | 支持输入、输出、推理、缓存命中和缓存写入。字段齐备时用输入扣除命中与写入得到未缓存量 | 支持输入、输出、缓存命中和未命中。缓存写入及推理缺失时保留空值 |
| 本轮证据 | A09 使用真实本机 Tokenizer，调用由确定性接收者完成。旧本地真实生成留在原归档 | 7 次本地 HTTPS 合成回执，加既有 B01 真实回执 | 7 次本地 HTTPS 合成回执，加既有 B01 真实回执 |

已实现的云端结果 Profile 为 `archive-draft`、`document-review`、`experiment-draft`、`export-field-check`、`counter-comparison`。本轮同条件实测使用既有 `document-review` 与同一合成资料。A09 `document-feedback` 渐进读取使用本地支持路径，服务拒绝将此 Profile 送入未声明支持的云协议。

两条云路径使用 v2 Manifest，固定 `provider_protocol_ref` 和 `capacity_sha256`。不兼容协议在首次发布时报 `provider_protocol_unavailable`，既有清单改协议报 `manifest_protocol_changed`，部署变化报 `deployment_changed`。这些拒绝没有产生新 Provider 请求。接收端请求摘要与 B01 Invocation 账本摘要逐项一致。真实响应的 `reported`、`missing`、`invalid` 用量与 Invocation 业务终态分别解释。未知回执、明确拒绝与结构校验失败分别保留，重复请求键不重发。

现有历史回执的适用范围见 [B01 原验收](../VERIFICATION-PLATFORM-PROVIDER-B01.md) 和 [Core-C.0 本地模型用例](../verification/core-c0/local-model.json)。DeepSeek 既有导出任务由应用判为 `invalid_output`，普通文档任务历史上通过。本轮未向外部供应商发出请求，合成回执不合并到模型质量统计。

## 公共版本及文件归属

| 接口或共享文件 | B 线 | Track-C |
| --- | --- | --- |
| `internal/agentconfig`、`componentgraph`、`agentcap` | `assembly_version:1`、依赖、能力版本、grant 检查、Skill 信任、MCP | 消费固定组件和授权结果 |
| `internal/agentruntime` | `Provider`、`ContractProvider`、请求及响应协议、结果声明 | 会话执行、运行状态和恢复 |
| `internal/coreb/contract.go`、`assembly.go`、`bindings.go` | v2 Manifest、部署摘要和不可变依赖固定。A 线继续维护输入和渐进读取语义 | 调用前后保留固定内容和授权检查 |
| `internal/coreb/admission.go`、`dispatch_contract.go`、`provider_ledger.go` | 容量及 Provider 回执解释 | 保持接纳、派发、终态、取消、重启及幂等记录 |
| `internal/server`、`cmd/aegis`、`internal/bootstrap/migrations` | 信任和协议 API、版本及部署配置 | Workflow、Scheduler 接口及任务生命周期装配 |

共同使用 `/v1` 能力发布和 Skill 发行、Manifest 装配版本 1、Manifest 契约 2、Invocation `provider_dispatch`、A09 `confirmed-ranges@1` 和 PostgreSQL schema 10。B08 的共享服务改动仅在 `internal/server/skill_releases.go` 复核过期时点。B08 不修改 Workflow、Scheduler、Runtime 状态转换、Core-B 账本和迁移。后续共享变更按接口归属先对齐。生产供应商复测、跨进程部署和正式准入继续独立验收。

Track-C01 的独立树已经增加 `011_workflow_context.sql`。当前共同验收仍为 schema 10。两条工程线正式整合后，v11 迁移与 Blob 恢复、Workflow 固定输入和 Provider 准入需要联合验收。B08 的过期时点及协议回归可作为其中的负例。
