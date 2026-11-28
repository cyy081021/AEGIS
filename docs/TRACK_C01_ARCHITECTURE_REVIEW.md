# Track-C01 架构审查与普通档案草稿工作流

## 审查范围与结论

本审查以已发布联合提交 `3587a127e2bacee2d6f376bf21ed6ef6f1449ae6` 所代表的源树为依据；其中包含 A09.1 与 B07 联合工作台证据。本文提出 Track-C01 的架构实现 v3，不表示该方案已实现、合并或验收。范围限于普通档案文件与合成资料：通过既有工作流机制，在一次明确的人工放行之后，允许用户显式发起一次 `archive-draft` Conversation/Invocation。不得把流程解释为通用 Agent 自动化：不跑攻击、漏洞利用、真实目标、外部网络或外部执行工作流，也不自动串接模型与工具。

建议继续以既有对象为权威来源：Workflow Definition/Run/Step/Checkpoint 描述编排；Scheduler 和 WorkUnit 负责其既有工作单元调度；Core-B Conversation、Manifest 与 Invocation 描述唯一模型调用及其可恢复生命周期；Execution、Validation、Evidence、Finding、Review 和 Acceptance 保持各自领域契约。Workflow 成功或门禁接受不能替代研究复核或目标 Acceptance。

本方案存在一个需要显式承认的来源契约差距：C.0 `Fixed Context Snapshot` 只接收从检索收据中选定的材料摘录；要绑定混合材料与 Artifact 的私有、类型化不可变快照，v3 必须使用已经定义的 C.1 固定来源契约及其可用来源类型，或先满足相应来源注册条件，不能把 C.0 的材料-only 入口假定成支持 Artifact。C.1 规格确实列有 `material`、`artifact`、`execution_output`、`observation` 四类及版本、角色、表示、摘要和字节范围约束，但它不因此证明本 Track 的工作流接入或全套 C.04/C.02 验收已完成。[C.0 快照边界](core/CORE_C0_FIXED_CONTEXT.md#L14)、[C.1 类型化固定来源](core/CORE_C1_FIXED_CONVERSATION.md#L5)。

## 命名与编号：Track-C01 不等于 Core-C 的 C01

“Track-C01”在本文中是本次普通档案流程工作轨的名称；Core Completion 中的“C01”是 `Workflow Definition / Run / Step / Checkpoint` 的通用工作流内核验收项（WF-01）。不得以名称相似将两者合并追踪：本 Track 只提出一个受约束的工作流 Profile 和一次人工批准后的显式模型草稿调用；它不能关闭 C01/WF-01，也不能关闭 Core-C 的其他 C02、C04 或跨模块验收。[Core-C01 追踪定义](REQUIREMENTS_TRACEABILITY.md#L31)、[C01 工作流设计的实现边界](core/WORKFLOW_ENGINE_DESIGN.md#L57)、[整体 C01–C09 均开放](REQUIREMENTS_TRACEABILITY.md#L3)。

## 角色与权威记录矩阵

| 概念 | 负责什么 | 权威记录与本方案边界 |
|---|---|---|
| Workflow Definition / version | 描述经审核的步骤、依赖、类型、输入输出和固定版本。 | Workflow Core 的不可变定义版本；运行固定绑定该版本。该定义不是执行会话、模型提示历史或研究结论。通用定义在设计上要求 DAG、类型检查与版本固定。[定义及版本模型](core/WORKFLOW_ENGINE_DESIGN.md#L13) |
| Workflow Run | 记录一次具名请求、输入摘要、actor/成员代次、定义版本、状态和 revision。 | Workflow Core 的 run。幂等键相同且请求指纹相同才读回原 run；同键异参冲突。其成功只表示流程完成。[Run 与操作契约](core/WORKFLOW_ENGINE_DESIGN.md#L15) |
| Workflow Step / Attempt / Checkpoint | 记录步骤状态、尝试代次、绑定对象、已提交输出及恢复点。 | 每步由其 checkpoint 固定输入输出摘要和类型化引用；不得用 Job 状态、Invocation 回执或文件草稿代替 checkpoint。未知副作用保持阻塞并要求对账。[步骤与检查点对象](core/WORKFLOW_ENGINE_DESIGN.md#L17)、[恢复规则](core/WORKFLOW_ENGINE_DESIGN.md#L41) |
| Scheduler / WorkUnit (Job) | Scheduler 对持久工作单元排队、领取、租约与 attempt 负责；WorkUnit 执行现有确定性单材料摘要工作。 | Job/attempt 是 Workflow 某步骤可绑定的调度对象，不等同 Workflow Run/Step。事务接缝及恢复绑定必须遵循既有设计；不应重建一个并行队列或将模型调用塞进 Job。[当前基础职责](ARCHITECTURE.md#L7)、[旧 Scheduler/WorkUnit 接缝及风险](core/WORKFLOW_ENGINE_DESIGN.md#L5) |
| Core-B Manifest | 固定应用策略、Profile、模型别名、能力与版本闭包。 | 复用一个既有私有 Manifest；`archive-draft` 明确是固定结果契约。Manifest 描述配置，不是已获授权的调用，也不是 Workflow 定义。[Manifest 与 Conversation API](core/CORE_B_FIXED_SESSIONS.md#L7)、[清单语义](core/CORE_B_FIXED_SESSIONS.md#L17) |
| Core-B Conversation / Invocation | Conversation 承载固定清单下的会话；Invocation 是一次接纳及实际派发/响应生命周期。 | Run succeeded 且命名门由 owner 接受后，只有一个显式用户操作可创建一次首轮 Invocation。记账、拒绝、取消、失败、未知和晚到响应沿用 Core-B 原规则。无后台自动补发、无工具链。[接纳与调用详情](core/CORE_B_FIXED_SESSIONS.md#L10)、[生命周期与恢复](core/CORE_B_FIXED_SESSIONS.md#L19) |
| Execution / Validation | Execution 是独立授权的本机执行对象；Validation 是针对固定输入、协议和输出的显式校验。 | 本 Track v3 不启动 Execution。未来若新增，只能由独立授权和独立工作流设计接入，不能由门禁通过或模型文本触发。[架构中 Execution 分界](ARCHITECTURE.md#L19)、[Core-R1 对执行与校验的记录](VERIFICATION-CORE-R1.md#L21) |
| Evidence / Finding / Review / Acceptance | 证据固定出处；Finding 表达研究判断；具名 Review 和目标 Acceptance 是独立人工决策。 | Workflow 仅可产生带出处的档案草稿或经批准的流程检查点；模型草稿与流程完成不改写 Finding、Review、GoalAcceptance。证据、检查点、研究复核分属不同语义。[领域权威状态](DOMAIN_MODEL.md#L7)、[C01 门禁不替代 Finding/Accept](core/WORKFLOW_ENGINE_DESIGN.md#L22) |
| Context Manager / Fixed Context Snapshot | 准备和固定本轮实际来源，保存来源顺序、身份、版本、表示及完整性信息。 | 本方案只引用一个既有私有、类型化固定快照作为 Run 的输入；混合材料与 Artifact 必须按 C.1 来源契约校验。Run 不复制或重解释原始材料，也不把相同整数 ID 跨命名空间混同。[C.1 来源身份](core/CORE_C1_FIXED_CONVERSATION.md#L7)、[C.0 ID 空间与权限代次](core/CORE_C0_FIXED_CONTEXT.md#L32) |

## v3 运行顺序

1. 用户显式选择一个已发布 Workflow Definition 版本，绑定同项目既有私有固定 Context Snapshot 的 ID、digest 和固定顺序；仅普通档案材料/Artifact 来源。服务检查项目、actor、当前成员代次、来源确切版本、表示、摘要及可见范围。不得从文件名、自由文本中的“命令”或相同数值 ID 猜对象类型。
2. 创建一个 Workflow Run 及步骤实例。使用既有调度和检查点机制；必要的 WorkUnit 仍只是现有普通资料校验，不扩大其职责。已完成步骤依 checkpoint 恢复；绑定 Job 的步骤按绑定 Job 状态对账。遇未知副作用则保持 blocked，不盲目重放。
3. 进入唯一具名人工门时，状态为 `waiting_review`。只有授权 owner 通过既有门禁提交带 expected revision、幂等键及理由的决定，才允许该 run 到达 `succeeded`。接受只表示流程输入和档案步骤已通过该门，不表示模型质量、研究结论或 Finding 得到确认。门禁退回或取消不创建 Invocation。
4. Run succeeded 后，用户显式提交档案草稿请求，以既有 Core-B Manifest 中 `archive-draft` Profile 发起一次首轮 Conversation/Invocation。用户可附加一个同项目的既有 Evidence 引用。这个引用只记录关联，模型资料仍来自已固定的 Context 快照。
5. Invocation 接纳前再次检查 Manifest 版本、`model.invoke` grant、会话/项目/成员代次以及快照状态。调用结果只能作为普通档案草稿保存；拒绝、错误、取消和结果未知分别按 Core-B 留痕。无自动追加轮次，无模型提出工具后系统自动执行，无模型回复触发 Workflow 推进。后续任何模型调用均是新的用户操作。
6. 人工若希望把草稿用于研究记录，仍须通过现有 Evidence/Finding/Review/Acceptance 契约另行提交并显式复核；该流程不预先替用户写入 Finding 或 Acceptance。

这一顺序符合现有领域边界：定义、Run、门禁与 Job 是不同对象；完成 Job、完成会话和研究结论彼此独立。[领域模型的状态解释](DOMAIN_MODEL.md#L5)、[Workflow 示例与不得隐式 Review/Accept](core/WORKFLOW_ENGINE_DESIGN.md#L22)、[Core-B 草稿与研究判断边界](core/CORE_B_FIXED_SESSIONS.md#L17)。

## 历史约束及设计理由

- **保留旧流程与对象身份。** 已有 Workflow/Scheduler、Job、Conversation 和研究档案都在生产路径或历史中各有权威语义。ACR-01 明确建议沿用 Scheduler、Context Manager、Conversation 和研究档案 API；其审查指出单材料入口及硬编码端口不能表达多角色输入，Context 准备器与旧会话绑定类型不对齐。因此新切片需采用加法式新契约，并逐一标明版本与对象命名空间，不能把旧 Job 回填成虚构 Workflow Step。[ACR-01 结论](reviews/acr-01/ARCHITECTURE_REVIEW_ACR01.md#L15)、[公共契约差距](reviews/acr-01/PUBLIC_CONTRACT_GAP_MATRIX.md#L7)。
- **采用显式固定快照而非自动选材。** 既有 C.0 的私有快照要求用户从已选材料摘录中明确选择；C.1 再扩展到 Artifact、Execution 输出和 Observation 类型。此演进是为了解决多来源的身份/版本/表示问题，不能退化成按名称猜选或允许模型自行扩大上下文。[C.0 创建约束](core/CORE_C0_FIXED_CONTEXT.md#L16)、[C.1 来源类别](core/CORE_C1_FIXED_CONVERSATION.md#L9)。
- **保留一次明确的模型调用及不确定性。** Core-B 已把接纳、派发 checkpoint、对端回执及模型草稿分开，并规定 running 调用恢复为 unknown 时不得自动重发。已有 B04 也记录真实本机模型可能在首轮结束并给出资料不足，未自动派发工具；确定性工具闭环成功不能替代真实模型引导的质量证据。[Core-B 生命周期](core/CORE_B_FIXED_SESSIONS.md#L19)、[B04 真实与确定性路径差异](VERIFICATION-B04.md#L1)。
- **人工门保持显式且与 Acceptance 分离。** Workflow 门禁只记录流程决定；研究 Acceptance 只能由 Finding/Review 领域契约建立。旧架构和 Core-A 设计都强调任何 Job 成功、草稿或流程结束不自动成为研究结论。[C01 gate 请求](core/WORKFLOW_ENGINE_DESIGN.md#L33)、[研究状态与历史](ARCHITECTURE.md#L51)。
- **采用已存在的用户交互入口。** B06 已把 Workflow Studio 接到现有 run/step/具名 gate，把 Agent Console 接到 Conversation/Invocation，把 Context Inspector 接到实际输入账本，并明确工具执行和能力授权独立。A09.1+B07 联合验收沿用固定 Manifest、渐进读取、Invocation 和能力装配状态；不需要用新的自动化 UI 绕过这些授权点。[B06 接口归属](VERIFICATION-B06.md#L17)、[联合工作台验收范围](VERIFICATION-CONTEXT-A09.1-B07-JOINT.md#L21)。

## 关键来源证据与非结论

- **A09.1+B07 已联合验收的事实：** 固定 Manifest 读取、渐进原文确认、撤权与过期拒绝、容量拒绝、服务重启，以及不可运行但可重建的 Manifest 展示均有封存证据；联合跑的是确定性接收端，真实模型生成数为 0。这证明相关界面和组件协作基础已存在，不证明 Track-C01 的 Workflow→Invocation 路径已经实现。[联合验收的测试结果与边界](VERIFICATION-CONTEXT-A09.1-B07-JOINT.md#L21)。
- **A09/B07 组件作用：** A09 是用户确认原文读取范围后把确切范围交给下一轮；B07 是组件版本、依赖状态及固定 Manifest 装配。它们分别治理读取和装配，不能代替 Workflow 人工门，也不授权自动模型/工具链。[A09 操作语义](VERIFICATION-CONTEXT-A09.md#L7)、[B07 能力版本语义](VERIFICATION-B07.md#L23)。
- **Core-C C01 仍开放：** 当前追踪表把 C01 描述为通用流程和步骤扩展，并明确 C01–C09 全部保持开放。C01 专项设计本身也说明引用设计或解释器样例不能关闭验收。[追踪矩阵](REQUIREMENTS_TRACEABILITY.md#L3)、[C01 验收限制](core/WORKFLOW_ENGINE_DESIGN.md#L63)。
- **C02 依赖仍需逐项接受：** 本方案依赖一个现有 Manifest、一次真实 Invocation 和 Core-B 的拒绝/未知/取消/恢复语义；B07 的固定 Manifest 重建证据、A09.1 的确定性接收不证明 `archive-draft` 新路径在目标配置和真实 Runtime 下已验收。所需证据需按 Core-B/C02 真实运行、取消、权限变化、故障恢复和有效输入账本的验收条件补齐。[Core-B 调用接口](core/CORE_B_FIXED_SESSIONS.md#L10)、[C02 验收判据](core/CORE_ACCEPTANCE_SPEC.md#L15)。
- **C04 依赖仍需逐项接受：** 混合来源快照的完整性、权限代次、Artifact Blob 校验、表示/字节范围、固定顺序和实际送达链都要对本 Track 的实源类型进行接受测试；C.1 文档契约不能替代 C04 质量与预算判据。A3 验收明确自动检索质量仍开放，且 8/16 无答案题误选；本提案选择用户显式固定快照，不能据此宣称自动选材合格。[C.1 来源契约](core/CORE_C1_FIXED_CONVERSATION.md#L5)、[A3 留出边界](VERIFICATION-CORE-A3.md#L5)、[C04 仍开放](VERIFICATION-CORE-A3.md#L71)。
- **C01 验收所需的具体剩余项：** 需针对新 Workflow Profile 完成实际定义发布、版本固定、Run 幂等、检查点提交与崩溃恢复、受管 WorkUnit 对账、撤权/成员代次变化、门禁冲突与取消竞争；随后提供真实 PostgreSQL 和浏览器的可复核原始记录。C01 规格要求完整批次和人工门测试，设计文档不是验收凭据。[WF-01 验收矩阵](core/CORE_ACCEPTANCE_SPEC.md#L15)、[运行故障与浏览器门槛](core/WORKFLOW_ENGINE_DESIGN.md#L63)。
- **Core-R1/B04 的限制：** Core-R1 报告列出与 C.1 的共享快照、真实调用和组合升级仍未验证；B04 的确定性多步用例成功，但真实 Qwen 两个样本均首轮结束并标资料不足。因此不能把“现成模块可连接”外推为真实用户任务的完整闭环或质量正确性。[R1 限制](VERIFICATION-CORE-R1.md#L3)、[B04 结果](VERIFICATION-B04.md#L3)。

## 源码落点与后续验收

| 实际接缝 | 源码位置与责任 |
| --- | --- |
| 单材料与既有多制品 | [v1/v2 准入](../internal/workflow/core_commands.go#L15)记录材料或 Artifact 清单。[R.1 v2 定义检查](../internal/workflow/bindings.go#L16)只接受制品绑定步骤。 |
| v3 快照与人工门 | [context_runs.go](../internal/workflow/context_runs.go#L19)校验步骤类型、固定正文及摘要，[core_runner.go](../internal/workflow/core_runner.go#L60)推进原状态与检查点，[DecideGate](../internal/workflow/core_commands.go#L267)记录具名决定。 |
| 草稿与固定来源 | [workflow_draft.go](../internal/coreb/workflow_draft.go#L18)锁定已完成的流程和发起人权限。[store.go](../internal/coreb/store.go#L239)在原接纳事务中写链接。[invoke.go](../internal/coreb/invoke.go#L40)保留 accepted 恢复与 running→unknown。 |
| 执行与研究对象 | [execution/manager.go](../internal/execution/manager.go)承接独立执行授权。[research/store.go](../internal/research/store.go)承接人工研究决策。本 Profile 仅关联已登记 Evidence。 |

在实施前先确认本 Track 可消费的类型化 Snapshot 契约、Manifest 版本和 Profile schema 与当前源树相容；禁止自行复用相似数值 ID。实施后至少分开提交三组结果：

1. **C01：** run/step/checkpoint 与同事务 WorkUnit 绑定、幂等、重复推进为零、崩溃窗口恢复、取消、撤权和具名门决定；旧任务历史及旧路由保持兼容。
2. **C02：** owner gate 之后的一个明确用户动作最多创建一次首轮 Invocation；完整检查 Manifest/grant/member epoch；显式取消和重启恢复；unknown 不重发；档案草稿只以独立草稿保存，不更新 Finding/Acceptance。
3. **C04：** 混合来源按项目、材料/Artifact ID 与版次、表示、摘要、范围和来源顺序绑定；Blob 损坏、撤权/重加、跨项目和来源变更均拒绝；预算拒绝有装配账本而不发生派发；Inspector 能把准备、派发检查点、回执与草稿对应起来。

还需保留 C02/C04 的实际来源接收证据与独立语义质量判断。A09.1+B07 的工程验收不关闭这三项；Core-C 总体质量、专业人员签收和延期长稳也各自维持原状态。本文不对上述缺失项目作推测性关闭。
