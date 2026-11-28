# Track-C02 类型化编排与流程内 Runtime 契约草案

使用 Track-C01 `868ec3038e3105ee2d3641c480a8b43d0d0509c6` 与 B08 `f095986ce1ff903fdcb4cc82dda5462c2dc7792f` 复审。共同祖先为 `3587a127e2bacee2d6f376bf21ed6ef6f1449ae6`。共享代码实施以 B 线封存的联合迁移、恢复验收 HEAD 为起点。本稿提出契约版本 4，迁移编号和工作台接口由联合评审确定。[WF-01、RT-01、CX-01](CORE_ACCEPTANCE_SPEC.md) · [ADR 0013](../adr/0013-research-profile-boundaries.md)

## AUD-002 架构防偏移复审

| 源码依据 | 影响 | 兼容处理 |
| --- | --- | --- |
| [core.go](../../internal/workflow/core.go#L25) 用步骤类型和固定端口表校验 v1。边用上游 `port` 同时命名下游输入。 | 同型的两个上游输出无法可靠绑定到两个不同角色。把现有文档端口表直接扩成全局表会延续 ACR-01 W2。 | v4 使用独立的目标端口名和有版本的类型。旧 `needs`、摘要、顺序与 HTTP 投影原样解释。 |
| [bindings.go](../../internal/workflow/bindings.go#L16) 的 v2 准入固定为 R.1 制品绑定，[context_runs.go](../../internal/workflow/context_runs.go#L20) 的 v3 准入只允许快照绑定和具名确认。 | 这两个版本各自提供完整切片的窄合同。v3 内容检查只接收有正文的 material 或 artifact。 | 保存两份 Profile 的既有约束。公共图合同可描述其他已批准类型。库存字段、文档 MIME 和合成数据类型留在第一批处理器的登记与夹具。 |
| [core_runner.go 就绪判定](../../internal/workflow/core_runner.go#L231) 等全部命名输出出现，[reconcileRun](../../internal/workflow/core_runner.go#L589) 按所有步骤成功结束。 | 条件路径无法有意排除。缺少检查点目前无法区分有意跳过与异常。直接复用“最后的检查点”也无法证明读到本次已提交的输出。 | v4 保留原协调器，增加选路决定、跳过语义和指向有效 attempt 的类型化输入。v1–v3 保持原就绪、报告和终态。 |
| [workflow_draft.go](../../internal/coreb/workflow_draft.go#L26) 要求 run 已 succeeded，[关联表](../../internal/workflow/context_runs_v1.sql#L14) 每 run 最多一次首轮 Invocation。 | 经过验证的 v3 接缝可追溯，可用来核对兼容性。若推广为平台规则，分析结果无法成为正在运行的 Workflow 的输入。 | v4 单独关联步骤 attempt。Workflow 分别记录任务和步骤，Core-B 继续记录调用和会话。保留 v3 路由和外键。 |
| [现有接纳](../../internal/coreb/admission.go#L93)、[派发](../../internal/coreb/dispatch_contract.go)、[终态及持久消息](../../internal/coreb/invoke.go#L272) 已拆开准入、有效输入、派发与回执。 | 若编排器另起调用账本，容易把 Provider 成功误当业务合同通过，也会绕开预算和独立授权。 | 复用 Core-B 中的正式入口和同一事务内的状态更新。后继只接收经版本化结果合同校验且已提交的明确引用。 |

这些设计支持 [原始目标架构](../ARCHITECTURE_TARGET.md) 的通用步骤和明确暂停、恢复、授权。行业 Profile、数据集和人工标准独立登记。[ACR-01 差距](../reviews/acr-01/PUBLIC_CONTRACT_GAP_MATRIX.md) · [领域模型](../DOMAIN_MODEL.md)

## 公共定义及实例输入

- 发布记录固定 `contract_version`、版本化 `profile_ref`、规范化定义摘要、输入槽、步骤及出口。处理器以版本化 ID 指向随程序审阅的登记项。登记项规定输入与输出类型、版本、值或引用形态、激活方式、预算和恢复类别。代码只在已登记的兼容范围内解析。
- 输入槽各自声明类型、角色和 cardinality。运行在准入后保存有序成员的真实引用及摘要。多条来源可以来自同一不可变 Context 快照的不同成员。快照归属、成员代次、精确版本、表示、半开字节范围及摘要沿用 Context。合同上的角色和绑定顺序参与幂等指纹。
- 每个目标端口明确选择运行槽、上游步骤输出或选路汇合结果。两个上游同名端口可绑定到不同目标端口。编译检查必填端口数、同/异类型、类型版本、无效字段和允许的处理器。需要转换时显式指定已登记的转换步骤，其输出有新出处。
- 依赖包括输入边、选路判据边和汇合候选边。发布拒绝环、孤立节点、没有合法入口或出口路径的节点、同一步等待两个互斥分支，以及某个可达 case 下没有供给的必填端口。模型步骤与具名确认的依赖必须在每条可达路径上成立。
- 图结构按稳定 step key 编码。没有语义的对象键顺序不影响摘要。列表类型按声明的成员顺序编码。运行只解析发布时固定的处理器和版本，升级或停用新定义不会改写已经接受的实例。

[草案 JSON Schema](contracts/track-c02.workflow-draft.schema.json) 检查报文形状。[验收夹具](../../integration/fixtures/track_c02/acceptance.json) 记录跨字段预期，图验证属于后续引擎验收。

## 条件与汇合

图合同可描述多个有限选择组。首批编译候选只接纳一个平面、穷尽的选择组，判据为布尔端口。一般选择组可以读取处理器登记的有限枚举，所有 case 由定义显式声明。确定性比较属于处理器，判定输出为已校验的结构化值。库存对比只用于验证句法和调度。

选择决定在业务事务内记录组 ID、固定判据引用、实际值与选中 case。未选步骤取得可审计的 `skipped` 控制结果，保留原因且无执行 attempt 和结果 checkpoint。已选步骤沿用 pending、ready、running 生命周期。一次汇合按命名 case 消费唯一已选且已通过有效检查点的输出，所有备选输出在发布时必须同型。选中分支失败、未知或未提交时，汇合不就绪。无分支的多输入步骤继续等待全部必要上游。

缺失、null、非布尔值或无法映射的判据不得产生选择决定。无法从已提交的有效产物复算时，Run 记录 `blocked` 和候选原因 `predicate_invalid`，分支和汇合均保持未释放。健康的写入路径应在输出校验时就拒绝这类值。恢复测试附加损坏或不兼容的旧产物负例，验证协调器仍能关闭后续入口。

调度从同一个 Run 的数据库锁下计算就绪、排除和汇合。完成 run 时，所有必要出口均应有有效的 checkpoint，且余下节点都有确定的跳过依据。跳过、阻断、模型拒绝和研究结论分别保有各自含义。负例包括选择字段缺失、类型不符、重复和缺失 case、错误候选、不同完成时序、重启前后同一选路。

## 状态权威与恢复责任

| 对象 | 权威状态与接缝 |
| --- | --- |
| Workflow Run / Step | Run 固定定义、起始主体和版本。Step 固定输入、就绪状态、激活方式和当前有效 attempt。调度器复用现有扫描入口。 |
| WorkUnit / Scheduler | 现有 Job 领取、租约和工作单元结果仍由现有机制记录。已登记的确定性步骤可以选择 Job 或现有直接处理方式。模型步骤不以 WorkUnit 状态代写调用终态。 |
| Attempt / Checkpoint | 到达就绪时固定输入引用，开始时记录 attempt 与 generation。只接受当前 attempt 的 checkpoint。v4 唯一有效提交需可由数据库约束和竞态测试独立证实。失败历史可以保留多个 attempt。 |
| Conversation / Invocation | Conversation 持有 Manifest 和消息序列。Invocation 权威记录接受、派发、版本化校验、预算、终态和回执。Workflow 以不可变关联消费该记录。 |
| 人工与研究对象 | 具名确认记录操作者、决定、revision、输入摘要。Evidence 保留出处。Finding、Review 和 Objective Acceptance 由现有领域接口独立写入。 |

确定性纯步骤在租约过期后可以在新 attempt 按同一输入重算。记录型结果先复读既有提交，再通过代次围栏写入。Job 或 Invocation 已接受时按已绑定 ID 对账。在途结果无法确认时阻断对应步骤，保留原 Invocation 的 `unknown`，后续由人处理。程序不从名称、时间、摘要相等推断缺失关联。

## AUD-002 流程内分析步骤

以已登记的普通资料分析步骤作为一个受信的 `explicit` 激活类型。先通过该运行的具名门禁。原发起人再明确提交当前 run/step revision 和 request key。就绪的显式步骤不能被后台调度当作自动发送指令。首批使用已验证的 v2 Manifest、`archive-draft` 版本化结果和同一个固定 Context 快照。该配置作为 Profile 记录。

**接纳与提交。** 现有 Runtime 事务复核 run、step、attempt、确认引用、成员与 grant generation、Manifest 和有效输入。拟在同一事务调用 Core-B 的现有接纳逻辑写入 Conversation、Invocation、来源关联、步骤绑定与审计。实现时只抽取必要的事务接缝，保持原独立入口。请求发送在提交之后。同一次尝试由一个稳定键和一个 Invocation 唯一标识，重复提交读回原引用。

**回执和消费。** Core-B 固定 Policy、Profile、Schema、Provider 协议及容量摘要。实际组装和派发前继续校验 Tokenizer、输出预留、部署窗口与有效消息。结果引用须来自已成功通过现有结果校验的 Invocation，固定 Schema 版本、确切已提交助手消息身份及其摘要、实际 Context/消息摘要和授权代次。下一步骤从该引用解码受信版本字段，登记摘要、引用序号和来源。它用这些字段实际构造可比较的普通资料草稿归档输出。后继仍使用 Core-B 已接纳的结果身份及原始账本，Provider 原始回执保留用于复核。

**失败、撤权和并发。** `invalid_output`、`input_rejected`、`cancelled`、`revoked`、`refused`、`provider_error`、`unknown` 都不能释放结果端口。取消事务先围栏 run/step 的写入，Runtime 在派发前和发表结果前检查对应步骤围栏。Workflow 取消路径避免持有 run 行锁再等待 Conversation/Invocation 行锁。Run 的取消与 Runtime 的回执分别留痕。确认事务、调用接纳和 checkpoint 提交各自复核授权，接受与取消的提交顺序通过故障注入核对。

联合评审采用以下锁方向。新接纳先锁定请求键和调用授权，再锁 Run 与 Step，只插入新会话和调用行。幂等重放通过已有不可变关系读回，持有 Workflow 锁时无需锁定已有会话或调用行。派发和结果提交沿用现有调用所有权，完成原有权限检查后短暂共享锁定当前 Run 与 Step 围栏。Workflow 取消和协调事务只锁 Run 与 Step，读取已提交的调用终态时使用数据库快照。取消不在这些锁内同步调用 Core-B Stop。接受和取消相互竞争、成员或 grant 同时撤回时，需压测提交顺序并验证无重复派发与死锁。若取消晚于已提交的派发检查点，按可能已发送处理。

**重启。** Runtime 对可证明未派发的 accepted 运用现行恢复规则。已派发、回执不明的 Invocation 留在 unknown。工作流重启仅按已绑定 Invocation 对账，成功引用可以补齐唯一后继检查点。禁止通过重新调用同一输入补造回执，也不创建第二个恢复循环。

对账只接受项目、run、step、attempt、generation 与当前有效关联全部匹配的调用。已经归档成功但之后被流程围栏排除的结果仍可依原权属复核。当前后继步骤拒读已失效的旧引用。

## 兼容迁移及 B09 接缝

- v1 用单 material。v2 用 R.1 Artifact 清单。v3 使用一个私有固定快照、具名确认和 run 完成后的独立草稿。新 API 及迁移须在联合验收 HEAD 复算三者请求摘要、旧 revision、对账历史和 HTTP 结果。升级前配对备份，新增字段按版本可空，旧写入进程使用现有版本围栏。
- Track-C 负责图、运行、步骤、持久绑定和调用生命周期接缝。B09 负责 Provider、Manifest、协议和工作台展示合同。共同评审文件包括 `internal/coreb/store.go`、`admission.go`、`invoke.go`、`internal/server`、`cmd/aegis/main.go` 和迁移。正式提交前确定 API 形状、版本及 schema 顺序。
- Context 基础冻结支持按需演进。有缺陷、真实任务暴露的预算/完整性问题或经评审确认的公共缺口时，提交 A 线复现、影响、版本兼容和验收条件。本设计消费 `LoadFixed` 和既有实际输入账本。

[提交到 B09 的限制登记条目](../reviews/aud-002/TRACK_C02_LIMITS_CONTRIBUTION.md) · [准备阶段及 AUD-002 回执](../VERIFICATION-TRACK-C02-PREP.md)
