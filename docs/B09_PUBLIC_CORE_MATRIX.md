# B09 公共支持及 C01–C09 差距矩阵

依据 [冻结验收规范](core/CORE_ACCEPTANCE_SPEC.md)。当前共同验收 schema 为 11，B09 的实库、浏览器和恢复证据见[联合验收](VERIFICATION-B09-JOINT.md)与[阶段验收](VERIFICATION-B09.md)。

## 公共组件支持层次

| 组件及条款 | 已实现和声明支持 | 已实测的层次 | 未完成的完整验收 |
| --- | --- | --- | --- |
| Factory / MF-01 | 项目固定版本、依赖闭包、Manifest 装配及历史复建 | B07 三角色、循环和冲突，B08 规模查询，B09 原历史清单复建 | B 线扩大可注册版本组合与兼容矩阵，逐组证明装配和部署 |
| Capability / CAP-01 | 描述登记、发布状态、固定运行绑定和独立项目 grant | B08/B09 固定 Digest 真本机执行，失效授权返回 403，历史不变 | B 线补不同适配器兼容、健康过期和并发授权测量 |
| Skills / SK-01 | 固定版本、Ed25519 资料完整性、本地信任锚、撤回与过期 | B07 两版、轮换和撤回，B08/B09 真数据库过期及配对概况 | B 线补可信发行、外部链路和更新生命周期 |
| MCP / MCP-01 | 固定本机只读适配器、版本握手及目录 Schema | B08 协议正负例和进程回收，B09 固定工具与独立授权实测，其余采用历史证据 | B 线补其他受信适配器与传输兼容 |
| Provider / MP-01 | 版本化结果、Prompt、部署及实际请求账本 | B09 OpenAI/DeepSeek 合成 HTTPS 协议和拒绝，已封存 B01 三份真实回执独立保留 | B 线补真实部署及增量 Profile 的完整互操作。质量按固定部署、真实回执与冻结指标另验 |

描述、装配、签名与资料完整性、连接兼容、实际能力调用、真实模型质量和完整契约各有证据。B09 新增外部 Provider 调用为零。

### Profile、Prompt、结果与部署

| 路径 | 固定契约 | 拒绝与兼容边界 |
| --- | --- | --- |
| 普通档案和文档审阅 | v2 Manifest 保留 `policy_ref`、`profile_ref`、`result_schema_ref`、`provider_protocol_ref` 与 `capacity_sha256`。本地通常发送严格 JSON Schema，云 Provider 发送 JSON Object 并在服务端验证结果。 | 新清单协议不兼容返回 `provider_protocol_unavailable`，已有清单换协议返回 `manifest_protocol_changed`，实际派发前部署变化返回 `deployment_changed`。 |
| 渐进读取 | 本机 `document-feedback`、`confirmed-ranges@1` 与版本固定目录。每次确认按快照版本、字节范围和成员代次核验。 | B09 OpenAI、DeepSeek 均以 `unsupported_result_contract` 拒绝云端清单。现有本地实际路径见 A09.1 浏览器和调用记录。 |
| Workflow v3 草稿 | 同一个固定快照、一条显式请求及 v2 `archive-draft`。运行先通过门禁并成功，Invocation 及可选 Evidence 关联可读。 | 跨项目或已失效的私有调用保持既有读取边界。模型步骤与后续消费属于 Track-C02。 |
| 云端已有实验和资料 Profile | 现有白名单包括 `archive-draft`、`document-review`、`experiment-draft`、`export-field-check` 与 `counter-comparison`。固定 Profile、Schema 和实际生效参数见清单及账本。 | 不兼容模型、协议、结果或部署走已有显式拒绝。Profile 的语义和预算按各自版本解释。 |

[Provider 原契约](core/TRUSTED_PROTOCOLS_B08.md) · [实际实现与架构边界](reviews/aud-002/B09_ARCHITECTURE_AUDIT.md)


### 版本固定与证据层级

| 组合 | Profile 与 Prompt | 结果和部署证据 |
| --- | --- | --- |
| `document-review` | Profile v1。新清单默认公共 Policy v4。已存 Policy v3 按原字节复建 | Result Schema v1。B09 在 OpenAI 与 DeepSeek 合成 HTTPS 分别核对 JSON Object、服务端校验及实际参数 |
| `archive-draft` | Profile v1。Workflow v3 关联入口要求 Manifest v2 | Result Schema v1。Track-C01 和 B09 用真实服务与本地 HTTPS 接收端验证 |
| `experiment-draft`、`export-field-check` | 各自 Profile v1。具名发布 | 各自 Result Schema v1。本轮仅审查支持声明和固定条件，历史实验按证据原版本解释 |
| `counter-comparison` | Profile v1–v3。v2 写明枚举，v3 写明观察对象 | Result Schema v1 保持。B05 系列历史回执与 360 码点上限依原 Schema 和配置解释，B09 不复测模型质量 |
| `document-feedback` | Profile v1。现有确认范围的渐进读取 | Result Schema v1 与本地 `local-chat-json@2`。两条正式云部署均在传输前返回 `unsupported_result_contract` |
| `context-selection` 与 `context-selection-v2` | 由所选本地／显式 Selector 协议和已固定 Policy 确定。原版 Profile v1–v3，第二版 Profile v4 | Result pin 按既有结果 key 解释。显式 Selector 协议与 OpenAI/DeepSeek 常驻 JSON Object 部署分开，保留历史质量判定 |

实际编译见 [Policy、Profile 及 Prompt](../internal/coreb/contract.go)，结果 Schema 的 canonical pin 见[结果注册](../internal/agentruntime/contract.go)，云部署和结果白名单见[正式适配器](../internal/agentruntime/cloud.go)。调用账本保留最终请求摘要、部署摘要及实报使用量。MCP 竞态和回收复跑见[原始日志](verification/b09/mcp-race.log)，Provider 状态与未知调用复跑见[原始 JSON](verification/b09/provider-lifecycle.json)。

## 剩余事项、负责线与准入条件

| 编号 | 本轮依据 | 剩余类别、负责线与条件 |
| --- | --- | --- |
| C01 / WF-01 | v1 历史与 v3 门禁、检查点、恢复实库通过 | 公共内核，Track-C02。多步、条件分支、通用类型端口和恢复 |
| C02 / RT-01 | v3 挂接已有 Invocation，unknown 保留且零重派 | 公共内核，Track-C02。独立验收类型化模型步骤、后续实际消费、拒绝及重启，真实推理单列 |
| C03 / MF-01 | 固定装配和历史复建，保留 B08 规模证据 | 公共内核与规模化，B 线 Factory。组合兼容和代表性生产图 |
| C04 / CX-01 | A09.1 工作台和历史交付复跑。Context 基础冻结 | 质量及专项，A 线。真实需求、影响、向后兼容、验收先登记 |
| C05 / CAP-01 | 固定能力的授权门禁、版本治理和历史 | 公共内核与规模化，B 线 Capability。异构能力兼容、授权和探活并发 |
| C06 / SK-01 | 本地签名、过期、回滚及恢复 | 公共内核，B 线 Skills。外部分发和完整发行生命周期 |
| C07 / MCP-01 | 固定本地适配器协议及进程。schema v11 授权复跑 | 公共内核和部署，B 线 MCP。其他受信适配和传输按类型验收 |
| C08 / MP-01 | 双 Provider 合成 HTTPS、本地计量、历史真实回执 | 生产部署与质量，B 线 Provider。真实新部署兼容与模型判断证据 |
| C09 / UI-01 | 17 页路径核查与 Workflow v3 定向验收见最终报告 | 公共内核和生产，工作台。完整无障碍、浏览器部署、容量及长稳 |

原准入和质量状态继续按原标准追踪。专业能力接入依赖专项授权、领域责任方及具名验收。[统一限制登记](core/PUBLIC_LIMITS_REGISTER.md)
