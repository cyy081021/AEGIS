# B09 架构监察 AUD-002

核查基线为 B08 与 Track-C01 的正式合并 `061c096`，依据 [ACR-01](../acr-01/ARCHITECTURE_REVIEW_ACR01.md)、[ADR 0013](../../adr/0013-research-profile-boundaries.md)、[目标架构](../../ARCHITECTURE_TARGET.md) 和 [领域模型](../../DOMAIN_MODEL.md)。库存、文档和签名合成资料的适用范围为本轮验证夹具。公共平台的长期职责沿用方案 C 的项目隔离、可追溯研究和版本化契约。

## 固定样例与公共接口

| 检查 | 源码位置和实际行为 | 影响与兼容处理 |
| --- | --- | --- |
| Workflow v3 固定步骤 | [validateContextSteps 与 loadContext](../../../internal/workflow/context_runs.go#L20) 接受恰好两步 `context.bind_snapshot@1`、`human.confirm_inputs@1`。快照须为有实际正文的 material 或 artifact。 | 限制当前 v3 门禁切片。超出该形状的定义返回拒绝。Track-C02 通过版本化步骤和类型化端口独立验收多步骤组合，保留历史 v1/v2/v3。 |
| 完成后挂草稿 | [CreateWorkflowDraft 与 lockWorkflowDraft](../../../internal/coreb/workflow_draft.go#L18) 要求运行已成功、同一代发起人和固定快照。[Manifest 检查](../../../internal/coreb/store.go#L318) 固定 v2 的 `archive-draft`。 | v3 可挂接真实 Invocation 账本。模型进入流水线及后续实际消费仍是 Track-C02 独立验收，已有关联启动约束依旧保留。 |
| 文档反馈部署限制 | [CloudResult](../../../internal/agentruntime/cloud.go#L42) 固定当前云端结果白名单。[Manifest 发布](../../../internal/coreb/contract.go#L188) 拒绝云端 `document-feedback`。[本地结构化请求](../../../internal/agentruntime/contract.go#L98) 构造已固定的反馈结果 Schema。 | 本地渐进读取兼容既有 Prompt、Schema 和计量。扩大部署支持时先登记兼容的 Provider 协议及结果契约。B09 实测两条云路径均按 `unsupported_result_contract` 拒绝，接收端收到零次新增请求。 |
| 固定配置集合 | [Agent 配置验证](../../../internal/agentconfig/agentconfig.go#L386) 使用当前内置 Provider 和模型集合。[装配器](../../../internal/agentconfig/assembly.go#L39) 解析项目内固定版本。 | Factory 仍缺完整可插拔组合。保留历史固定清单和显式拒绝。新增注册形状须隔离描述登记、装配和运行授权。 |
| 可信资料与固定适配 | [签名资料](../../../internal/agentcap/skill_trust.go) 固定项目、资料版本、摘要和密钥。[MCP](../../../internal/agentcap/run.go) 启动既有同二进制只读子进程并验证握手。[能力 grant](../../../internal/agentcap/registry.go) 独立校验成员和能力。 | 签名与连接结果供验证和追溯。引入另一个受信适配或资料分发渠道需独立验收。目前包装能力范围登记在限制台账。 |
| 公共领域假设 | `ARCHITECTURE_TARGET.md` 的文档工具用于验收举例，`DOMAIN_MODEL.md` 明示 v0.1 已实现对象。ADR 0013 仍使用版本、类型、表示和出处定义扩展边界。 | 当前目标文档继续有效。新增 Profile、提示词及结果 Schema 各有明确身份。历史材料字段和档案提示词按原版本解释。 |

模型判断、程序运行状态、具名人工决定和研究验收分别保存。权限、确认、隔离、审计、完整性及独立复核沿用现有服务端契约。


### 配置的固定方式

v3 定义版本的读取接口返回已登记步骤，当前 workbench 据 `context.bind_snapshot@1` 和 `human.confirm_inputs@1` 选择固定快照表单。启动时服务端校验契约版本、步骤和来源，再保存运行。工作台从实际运行读取契约版本和状态。未来的通用工作流若复用这些步骤，需要显式的定义契约发现字段。届时保留 v1–v3 的旧读法，并以新版本接口或加法字段提供类型元数据。


v3 绑定仍受 [固定快照读取](../../../internal/contextmanager/fixed.go#L164) 的当前项目、发起身份和有效成员代次约束。即使身份同属一个项目，也不能使用他人的固定快照 ID。工作台检查点展示已固定摘要，私有快照和调用详情继续按服务端原可见范围读取。

## Track-C02 交接

RT-01 独立验收要求在已登记 Workflow 中使用类型化模型步骤，实际调用复用 Manifest、Provider、Context 和 Invocation。结果经版本化 Schema 校验后由后续资料处理步骤实际消费。核对步骤输入输出、来源、检查点及调用账本。结构错误、容量拒绝、取消、撤权和 unknown 均须阻止有效结果流入下一步，重启后以已提交状态恢复。Track-C02 分别登记真实本地推理与确定性工程证据。

本轮保留 Context 基础冻结。可复现缺陷、经评审的公共契约缺口和任务暴露的信息完整性、容量或生命周期问题可以按专项提交 A 线。提交记录须包含现有机制不足、影响范围、兼容要求及验收依据。

[统一限制登记](../../core/PUBLIC_LIMITS_REGISTER.md) · [公共支持矩阵](../../B09_PUBLIC_CORE_MATRIX.md) · [B09 专项回执](../../VERIFICATION-B09.md)
