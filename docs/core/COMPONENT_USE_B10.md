# B10 签名资料消费契约

AEGIS 保持独立、红队导向、AI Agent 驱动、目标驱动及面向多领域授权安全研究的定位。普通资料用于 B10 的组件工程验收。任务范围、能力权限和影响边界继续由服务端与独立复核决定。

## 使用请求与证据

`POST /v1/projects/{project}/skill-releases/{release}/analyze-lines` 接受 JSON `{"revision":1}`。调用明确选择固定发布及当前 revision。该接口复用现有编译内置 `lines@1` 与本机 MCP 2025-06-18，传递经验证原件的全部 UTF-8 字节。Markdown 和声明式 JSON 按原始文本处理，文件中的说明无权改变操作、授权或策略。

1. 按当前项目、主体和成员代次检查 editor 或 owner，独立检查 `lines@1` grant 及该能力当前生效的发布依赖。
2. 锁定发布与签名密钥，读取由发布固定的 Artifact ID、版本、摘要和长度，从 Blob 校验实际字节，复验 Ed25519 签名及媒体类型。当前版本采用 B07 已发行密钥退役规则。撤回、撤销、过期和 stale revision 显式拒绝。
3. 交付原始字节给既有只读子进程，验证现有 MCP 返回 Schema。独立活跃 grant 和成员代次保持到提交。本机接口有 5 秒预算，服务内至多四个分析事务，消费上限为 32 KiB。读入较大有效资料时拒绝分析，原件和历史签名仍可依权限查看。
4. 审计以 `skill_release.lines_analyzed` 记录项目、主体和不可变 release ID。回执返回 `audit_event_id`、`release` 固定来源、`source_representation: original`、`key_state`、`verification`、主体及代次、能力版本和实际 `result.lines`。审计失败或期限经过时回滚成功记录，调用者无法取得成功结果。分析结果随回执保存和导出，数据库保留发布、原件及成功使用事件。

`GET /skill-releases/{release}?history=1` 可以按原有项目读取权限复核历史签名和固定原件。当前消费使用单独的写入入口及独立 grant。旧 API 的回执结构、目录和历史状态语义继续适用。[B07 原契约](COMPONENT_TRUST_B07.md) · [服务端实现](../../internal/server/skill_use.go)

## 与其他模块的接缝

- Factory 的版本闭包与历史复建使用现有 `agentconfig`、Manifest、能力发布和 Provider 容量绑定。配置允许及 assembly 成功记录与实际授权分列。
- Track-C02 的流程内 Runtime 采用自己的权威 Run、Step、Attempt、检查点和关联数据。B10 的签名原件行数分析属于独立只读使用证据。Workflow v4 的步骤结果消费须提供各自的真实轨迹。
- B10 复用现有 Schema v11 记录和审计事务。Track-C02 的 v4 表结构与单写者迁移单独按实际共同提交验收。[联合接口及迁移责任](TRACK_C02_B10_HANDOFF.md)
