# 能力注册表、Skills 与 MCP 可信来源设计（C05–C07）

状态：Core-0 设计稿，不代表实现/验收。基线 `dev/core-completion-design`，`f4ac069a1745450845d84966323ec14bf8282b07`。Core-A 拟 v6 只做 Workflow/Context 薄片及成员代次；本设计主体后续顺延。初始范围仅固定本机只读 MCP adapter 与自制普通软件文档。不得增加任意文件、命令、网络、第三方 server、可写工具、插件代码或领域执行权限。

依据：[当前架构](../ARCHITECTURE_CURRENT.md)、[目标架构](../ARCHITECTURE_TARGET.md)、[差距矩阵](../ARCHITECTURE_GAP_ANALYSIS.md)、[补全计划](../CORE_COMPLETION_PLAN.md)、[能力契约](../AGENT_CAPABILITIES.md)、[Agent Runtime](../AGENT_RUNTIME.md)、[技术债](../TECHNICAL_DEBT.md)。新增契约固定 `contract_version: 1`，错误继续沿用现有 `error`/`code`，新领域原因放可选 `reason`。验收编号 CAP-01（C05）、SK-01（C06）、MCP-01（C07）。

## 现有源码链与缺口

| 当前实现 | 符号/路径 | 现状及目标差距 |
|---|---|---|
| registry | [`internal/agentcap/registry.go`](../../internal/agentcap/registry.go)：`defaults`, `RegisterDefaults`, `ReadRegistryTx`, `PutGrant`, `GrantEpoch`；[`internal/server/agent_cap.go`](../../internal/server/agent_cap.go)：`registerAgentCaps` | `defaults()` 生成编译内置 descriptors；`RegisterDefaults` 插入缺失行并比对固定定义；`ReadRegistryTx` 校验 integrity SHA 与编译定义一致；`PutGrant` 写独立授权，`GrantEpoch` 检查 editor membership 和 grant。需增加签名来源、并列版本、依赖锁定、撤回与兼容解析 |
| MCP adapter | [`internal/agentcap/run.go`](../../internal/agentcap/run.go)：`Run`, `executablePath`, `selfExecutableSHA256`；[`internal/agentcap/mcp.go`](../../internal/agentcap/mcp.go)：`ServeMCP` | 计算父进程自身可执行文件 SHA-256，将该值与子进程 `initialize.serverInfo.binary_sha256` 比较；子进程也报告自身可执行文件 SHA-256。这是运行时父子二进制一致性检查，不是对外部发布签名或预先可信摘要的验证。通过已启动的固定 `archive-mcp` stdio 子进程验证握手；协议常量 `ProtocolVersion = "2025-06-18"`；支持 `initialize`、`notifications/initialized`、`tools/list`、`tools/call`、`resources/list`、`resources/read`；工具包括 `archive_words`、`archive_digest`、`archive_lines`，以及仅供探测的 `archive_probe`；需显式记录协议兼容、进程状态、超时/资源预算和故障原因 |
| Skill | [`internal/agentcap/mcp.go`](../../internal/agentcap/mcp.go)：`DigestSkillText`, `DigestSkillURI`, `DigestSkillSHA256`, `skillHash` | 固定 URI `aegis://skills/archive-digest@1`；`ServeMCP` 在启动与 digest 调用时对嵌入文本比 SHA-256 常量。是固定内容完整性检查，不是来源签名/分发/撤回/签名轮换；目标为签名发布，仍视作数据指引，不执行文本 |
| health | [`internal/agentcap/probe.go`](../../internal/agentcap/probe.go)：`ProbeMCP`, `ProbeMCPKey`, `ProbeModel`，并发上限；[`internal/server/agent_cap.go`](../../internal/server/agent_cap.go) 中的 health handler | 探测同一固定链路；需按版本记录状态、时间、探针版本、过期和故障隔离。health 不授予/撤销授权 |
| session 执行 | [`internal/server/agent_sessions.go`](../../internal/server/agent_sessions.go) → `agentruntime.Manager` → `agentcap.GrantEpoch` / `agentcap.Run` | DB 事务核 membership、独立 grant generation；必须保持此最终授权门，health/签名/兼容均不能代替 grant |
| SQL | [`internal/bootstrap/migrations/005b_agent_caps.sql`](../../internal/bootstrap/migrations/005b_agent_caps.sql)、[`internal/bootstrap/migrations/005c_agent_sessions.sql`](../../internal/bootstrap/migrations/005c_agent_sessions.sql) | schema 5 已有能力/grant/event/session/tool execution；新增迁移不可改旧迁移或改写历史快照 |
| 既有验证 | [`internal/agentcap/registry_test.go`](../../internal/agentcap/registry_test.go)、[`docs/VERIFICATION-v0.4.0.md`](../VERIFICATION-v0.4.0.md) | 覆盖固定 handshake、描述篡改拒绝和 digest resource；补签名、依赖冲突、协议偏差、撤回及真实进程故障证据 |

## 实体与不变量

建议 additive migration 增 `trusted_sources`（公钥 id、用途、有效期、撤回状态、审批审计）、`capability_releases`（id/version、规范化 manifest digest、source、签名、schema 摘要、状态、兼容范围）、`capability_dependencies`（约束、冲突组、optional/required）、`skill_releases`（原文字节 digest/长度、媒体类型、签名、适配 capability 范围）、`mcp_adapter_releases`（固定 stdio、二进制 digest、protocol range、工具/资源 allowlist、schema/limits）、`capability_health_samples`（状态/时间/失败分类）、`capability_use_snapshots`（会话绑定 release/adapter/skill digest、解析依赖、协议、grant generation、资源限值）。release 主键 id+version，内容不可变；更新只 append 新版；撤回不可逆且保留历史。

签名证明来源和字节绑定，不证明安全、兼容、健康或授权。依赖解析必须唯一、无循环并锁定全版本；冲突/歧义/撤回版本 fail closed。注册可见不等于项目授权。调用仍要求当前 editor/owner membership 与独立 grant enabled/generation；角色变化、撤权、撤回使旧在途调用不可发布。默认过期/未知 health 禁止新 admission；禁止静默回退至未 pin 的旧版。

初始信任根随本机发行包，私钥留在发行流水线受控区，服务仅含公钥。MCP 输入仅 schema 限制的普通 UTF-8 文本（现有 32 KiB）；子进程获得固定工具名和文本、清空继承环境、无 DB/identity/secrets、无网络/任意路径/命令。输出、stderr、CPU、内存、墙钟、管道均有限并脱敏。新增远程/可写/领域 adapter 必须另行 threat review 与授权设计。

## 接口与状态

保持由 `registerAgentCaps` 注册的 `/v1/projects/{project}/agent-capabilities`、`/agent-capabilities/health`、`/agent-capability-grants`、session 及其响应语义。新增：`GET /v1/capability-releases?capability=&state=`、`GET /v1/capability-releases/{id}/versions/{version}`、`GET /v1/skill-releases/{id}/versions/{version}`、`GET /v1/mcp-adapters/{id}/versions/{version}`、`GET P/capability-compatibility?profile=&version=`、`GET P/capability-health`。项目读取使用 viewer 授权；兼容查询只读，不探测、不授权。release/key 激活撤回属部署管理员，不属 project owner；有 reason、expected revision、审计。不得返回路径、私钥、环境或原始 stderr。

```json
{"contract_version":1,"capability":{"id":"archive.digest","version":"1.0.0","sha256":"…"},"adapter":{"id":"aegis.archive-mcp","version":"1.0.0","protocol":"2025-06-18","transport":"stdio"},"skills":[{"id":"archive.digest-guidance","version":"1.0.0","sha256":"…"}],"dependencies":[{"id":"archive.text-metrics","version":"1.0.0"}],"health":{"state":"ready","observed_at":"…"},"authorization":{"required":"digest@1","grant_generation":4,"granted":true},"decision":"compatible"}
```

decision=`compatible|blocked|unknown`；`reason` 稳定码包括 `signature_invalid/source_revoked/dependency_conflict/protocol_incompatible/schema_mismatch/resource_budget_exceeded/health_stale/grant_missing`。发布状态 `draft→verified→active→deprecated→revoked`；health 独立 `ready|degraded|unavailable|disabled|unknown`；adapter 生命周期 `starting→ready→draining→stopped`。撤回不可复活。固定 MCP 仅允许既有五类方法及 digest 固定 resource URI；拒绝未知方法/tool/字段/内容块。断线、错协议、畸形/超大输出、超时、超资源都失败关闭并杀进程树；会话工具不自动重试，避免重复副作用。probe 可有限退避，不能暗中触发用户材料。

## 治理、迁移/恢复、实施

1. 新 migration 追加；从旧编译内置列表生成声明快照但不伪造旧签名。旧 rows、grants、session 和 audit 原封保留。
2. shadow 解析并与旧 descriptor 比对，双读新元数据、同版应用的兼容逻辑仍执行；一致后受 feature flag 控制切换。启用失败时由同版应用切回旧 registry 读取逻辑，保留新记录。旧二进制仅在独立恢复的旧 schema 副本运行。
3. 恢复需配对应用 SHA、DB 备份、Blob 副本、配置与信任根。在独立空库／空 Blob 目录模拟恢复，再校验档案源摘要、撤回清单和实际拒绝。若 DB 已有更新的 grant generation/session terminal/audit，不得覆盖；恢复隔离副本并保留新库，必要时事件重放。撤回的 key/release 永不因回滚启用。
4. Core-A v6 只固定引用/上下文薄片与成员代次；后续先 C05 manifest/signature/依赖 read API，再 C06 Skill 发布，后 C07 adapter 生命周期/浏览器。领域适配及 provider 不在此 scope。

## CAP-01 / SK-01 / MCP-01 验收

各编号单独追踪状态、提交 SHA、原始输出、延期原因。

- 单测：规范签名向量/篡改、schema、依赖环和冲突、版本边界、撤回不可逆、协议协商、输出 allowlist、状态转移。
- 实库 HTTP：临时 PostgreSQL 从 schema 5 升级；跨项目 viewer/editor/owner；grant 撤销/再授权 generation、并发撤回/admission、历史 session 原样读回、分页/错误字段兼容、秘密不外泄。
- 真适配器：本机固定 archive-mcp + 自制普通软件文档；握手/tool/resource/退出验证，断管道、提前退出、错协议、畸形和超长响应、超时/资源回收；不联网、不用第三方 MCP。
- 浏览器：17 页 smoke；Capability Center 分开展示描述/签名、健康、兼容、grant；撤权刷新仍被服务拒绝；Context Inspector 显示历史 digest，不把 prepared 当 delivered；桌面 1440×1000 与窄屏 390×844。
- Benchmark：同机同库同自制数据测签名、依赖解析、health cached、冷/热 MCP 的 p50/p95/p99、吞吐、RSS、CPU、清理时间、失败率；存原始 JSON/提交 SHA，mock 不算真实互操作。Core-A 不运行长稳；未测项标 deferred。
