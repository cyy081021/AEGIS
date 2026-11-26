# Core Completion 差距登记

## Core-A 差距更新

| 模块 | 本阶段交付 | 保持开放的范围 |
|---|---|---|
| C01 | 五种文档步骤、不可变定义、稳定 Job 绑定、可回放检查点、具名门禁，以及不同故障的恢复条件 | 新步骤类型、条件分支、一般化工作流编辑和跨工作流恢复 |
| C04 | 项目内固定来源、精确与全文检索、一跳关系、必要来源成组选择、可核验摘录及准备快照 | 规模语料中近似目录挤占候选、真实模型窗口与分词器、跨会话动态来源、外部人员复核的检索金标 |
| C09 | 工作流目录与 Context Inspector 接入新的真实 API，保持原有深链 | 新增 Studio、更大部署和跨浏览器专项 |

逐项执行与性能结论见[Core-A 验收矩阵](VERIFICATION-CORE-A.md)。下列历史差距表保留其评审日期和基线。


下表各项在 v0.6 Preview 仍处于开放状态。界面只改变已有能力的可见性。

| 编号 / 模块 | 当前可复核的行为 | 待补核心契约与验证 |
|---|---|---|
| C01 Workflow Engine | Job 持久化调度、租约、有限状态与审计 | 通用资料工作流的步骤依赖、版本化实例、人工暂停及逐步恢复；用普通文档流程检验崩溃与幂等 |
| C02 Agent Runtime | 单次档案 Session、一次工具和一次模型调用，独立错误状态 | 持续会话/多轮生命周期，步骤预算、取消、重启和可重放边界 |
| C03 Agent Factory | 四个固定预设、版本化项目配置与可复用组件 | 工厂产物的可验证装配清单，组合约束、角色/组件变更兼容性与授权代次 |
| C04 Context Manager | 明确选择的固定来源、有界快照和实际调用披露 | 动态选择、混合检索、带来源的摘要、预算分配及检索质量验证 |
| C05 Capability Registry | 固定受信工具清单、完整性/健康检查、独立授权 | 可扩展版本解析、依赖冲突、升级/撤销生命周期与实测资源契约 |
| C06 Skills | 内置材料处理能力的来源、版本和完整性 | 受控分发、签名信任与更新撤回，运行授权需独立复核 |
| C07 MCP | 一个受控只读材料处理适配器及其协议/退出验证 | 多适配器兼容性、断线、健康降级、超时隔离及最小权限映射 |
| C08 Model Provider | Mock 与本机模型适配器，历史有效调用、拒绝和错误分类 | 多供应商能力协商、结构化输出互操作、离线回放与质量评估；拒绝保持独立终态 |
| C09 浏览器与运行接入 | 已接入公共查询、工作台页面与本机身份网关 | 生产部署身份、持续无障碍与跨浏览器验收、端到端容量和长时稳定性 |

维护者改变某项状态时应附实现提交、测试命令、故障边界及原始证据。专业签收由具名研究人员提出。[补全计划](CORE_COMPLETION_PLAN.md)
## Core-0 源码依赖复核（f4ac069）

| 差距 | 实际入口与约束 | 上游依赖 → 下游消费者 | 本次冻结的完成门 |
|---|---|---|---|
| C01 | [Dispatch](../internal/workflow/scheduler.go) → [ClaimNext](../internal/workflow/queue.go) → [Complete/finish](../internal/workflow/transitions.go)。一项 Job 对一份材料，缺步骤和定义。 | 既有成员、Job、审计；固定来源 → 工作流投影 | WF-01 在实库验证确定性依赖、幂等、检查点、人工门、恢复。 |
| C02 | [Manager.Start](../internal/agentruntime/manager.go) → [execute/invoke/recover](../internal/agentruntime/run.go)；[两个子表](../internal/bootstrap/migrations/005c_agent_sessions.sql)各以 session_id 作 PK。 | C03/C04、Prompt、C08 → Agent Console | RT-01 多轮消息、独立调用、崩溃不重放、旧档案兼容。 |
| C03 | [ResolveComponents/Build](../internal/agentconfig/agentconfig.go)组装既有 profile/component，未持久化独立实例清单。 | 固定组件、Prompt、C05/C08 描述 → C02 | MF-01 三个角色复用、变更一个组件可解释，授权与意图分开。 |
| C04 | [readRef/Compile](../internal/agentconfig/agentconfig.go)按显式来源和字节预算；[StreamTo](../internal/artifact/stream.go)可验证原件；[历史视图](../internal/server/context_contract.go)只投影已存档字段。 | 档案、版本、访问控制、模型窗口 → C01/C02/Inspector | CX-01 按版本命中、支持/反驳共存、准确来源、token 守界、权限变更及跨会话事实可核对。 |
| C05 | [RegisterDefaults/GrantEpoch](../internal/agentcap/registry.go)核对编译期清单和独立 grant；依赖字段存在，缺生命周期解析。 | 可信发布、权限 → C03/C06/C07 | CAP-01 依赖冲突、撤回和过时代次拒绝。 |
| C06 | [Skill 资源与摘要](../internal/agentcap/mcp.go)为内嵌固定内容，缺受信分发/轮换。 | C05、签名信任根 → 只读档案处理 | SK-01 签名、篡改、撤回及双版本出处实证。 |
| C07 | [Run](../internal/agentcap/run.go) → [ServeMCP](../internal/agentcap/mcp.go)；[ProbeMCPKey](../internal/agentcap/probe.go)走固定本机只读处理链。 | C05/C06、资源约束 → C02 | MCP-01 多适配器兼容、功能健康、断线及回收。 |
| C08 | [NewProviders/localModel.Invoke](../internal/agentruntime/provider.go)限定 Mock 和本机；固定响应协议与参数。 | 模型目录和 Prompt → C02/C04 | MP-01 参数协商、真实与模拟互操作、独立拒绝/未知、离线回放。 |
| C09 | [工作台导航](../frontend/src/navigation.ts)、[身份与页面](../frontend/src/main.tsx)、[事件](../frontend/src/events.ts)、[网关](../frontend/gateway.mjs)已通过本机 Preview；托管/SSO、跨浏览器、容量和长稳待验。 | 所有版本化公开投影 → 17 页和可选 Studio | UI-01 旧/新服务兼容、撤权、事件恢复、可访问性、部署范围、实际性能证据。 |

核心阶段目标分别由[实施计划](CORE_COMPLETION_PLAN.md)和[验收规范](core/CORE_ACCEPTANCE_SPEC.md)承接；本轮没有关闭上述任何差距。

## Core-A.1 的 C04 差距

材料候选支持按精确正文分组、固定来源清单和按策略重放。语义不同的证据判断与不同版本的图引用沿用各自身份。独立盲测与固定排程分别检查词法排序在新手册族上的覆盖；其结果见 `VERIFICATION-CORE-A1.md`。本切片沿用 `fixture-codepoint@1` 和固定窗口。模型专用计数、动态预算、会话间检索和可追溯历史压缩仍待实现与独立验收。

独立集 G2 的 51 个遗漏均在候选生成阶段。另有 99 道有答案题同时选入旧版材料，15 道无答案题中 4 道返回了内容。引用完整性与资料相关性分别跟踪。

## C04 · Core-A.2

历史中文遗漏已落实到分块词项交集与候选门槛。真实跨语言质量、无答案误选、旧版共选和来源读取的验收按本轮独立证据判断。生产模型窗口 Tokenizer、跨会话上下文、动态预算、历史压缩继续开放。[验收](VERIFICATION-CORE-A2.md)

## 双线阶段进展

C04 的新增可运行入口为项目级语义索引与固定查询快照。Context Inspector 显示选入、版次和预算原因。G7/G8 的留出成绩、剩余误选与适用范围见[本分支验收](VERIFICATION-CORE-A3.md)。

C02/C03 已有独立的固定来源多轮会话和不可变清单。Agent Console 可恢复历史并查看每轮实际输入。真实模型、确定性模型、归档兼容及剩余边界见[本分支验收](VERIFICATION-CORE-B.md)。

## Core-C.0 对差距的影响

C02、C03、C04、C09 已将两条线的显式来源接口接通，每轮可追溯到有效消息与固定字节。C04 尚须验证部署模型的 Tokenizer、动态预算、历史消息压缩和跨会话授权。G8 在 B2 英文和 B4 无答案题上的缺口独立追踪。C01、C05–C08 的完整模块仍按 Core-0 冻结标准验收。[分期实施与验收](core/CORE_C_IMPLEMENTATION_PLAN.md)

## Core-R.1 的实测范围

C01 已验证固定实验的多输入绑定与调度。C04 已验证制品固定身份、历史字节与限权读取。C02、C03、C05–C09 的通用目标继续开放；新版 Policy、Profile、Provider 的形状和结果选择通过设计检查，真实 v2 派发与 C.1 组合升级仍待验证。两条自制程序的属性只适用于冻结协议和输入。独立自然人签收保留待办。[工程验收](VERIFICATION-CORE-R1.md)
