# 公共限制登记

B09 按 AUD-002 登记当前限制。作用域、证据和负责人决定可据此作出的验收判断。

自主研究分支增量：2026-12-01 的 [HTTP 观察到后继输入](../development/HTTP_RESPONSE_RESEARCH.md) 登记 AUTO-HTTP-01–04，分别覆盖新模式正文捕获、受限路径参数、合成身份与真实凭据缺口、同请求复现实验范围。编号属于独立增量，不覆盖既有 LIM 条目；当前工程和模型质量分别验收。

| 编号与名称 | 位置与作用域 | 原因与类型 | 对目标架构的影响 | 验收依据与后续责任 |
| --- | --- | --- | --- | --- |
| LIM-01 固定步骤 | `internal/workflow/context_runs.go` 的 v3 | 固定快照接入和具名确认的阶段切片 | 多步、有分支或不同类型步骤仍待通用化 | Track-C01 运行及恢复。Track-C02 负责 WF-01 后续 |
| LIM-02 内容形状 | `loadContext` 的 v3 快照 | 以有正文的 material/artifact 验证已准备输入，阶段限制 | 当前 v3 拒绝纯元数据、未解析来源和其他内容类型 | 拒绝及混合输入，后续按版本增加类型。Track-C02 与 A 线 |
| LIM-03 完成态草稿 | `internal/coreb/workflow_draft.go`、`store.go` 的 linked draft | 验证固定来源、访问代次、同一已完成 run 和首个 archive-draft，阶段限制 | 现入口只有一次独立关联，流水线模型步骤和下游消费待实现及验收 | Track-C01 同键只发一次、unknown 保留。Track-C02 负责 RT-01 独立证据 |
| LIM-04 装配规模 | `internal/componentgraph/graph.go`，每次装配 64 项 | 限制有限版本图的资源消耗，当前实现边界 | 有限图可复建，较大图及高并发部署单独测量 | B08 1/8/32/64 项和第 65 项拒绝。B 线 Factory |
| LIM-05 描述和授权 | `internal/agentcap/registry.go`、`releases.go` | 成员与 grant 代次独立校验，长期不变量 | 设备可见、签名、兼容、启用或探活均不能替代实际授权判定 | B08、B09 的发布、停用及撤权负例。B 线 Capability |
| LIM-06 签名资源 | `internal/agentcap/skill_trust.go`、`internal/server/skill_releases.go` | 项目本地信任锚、1 MiB 非执行型资料，当前实施边界 | 固定版本及历史可验证。外部分发、同步和发行链继续开放 | B07 双版本、轮换、撤回与 B08/B09 过期。B 线 Skills |
| LIM-07 只读 MCP | `internal/agentcap/run.go`、`mcp.go` | 同二进制本机固定适配器，32 KiB 输入和接收限制，阶段兼容范围 | 已验证固定目录、协议和生命周期，新增传输/适配器另验 | MCP-01 的 B08 错误帧、握手、回收及 B09 授权。B 线 MCP |
| LIM-08 Provider 白名单 | `internal/agentruntime/cloud.go`、`internal/coreb/contract.go` | 保护当前部署及已验证结果形状，阶段兼容范围 | `document-feedback` 当前本地接入。扩大支持须审查协议、结果、预算及历史 | B09 两家云协议拒绝与 A09.1 本地链路。B 线 Provider |
| LIM-09 计量与回执 | `internal/coreb/dispatch_contract.go`、`provider_ledger.go` | 固定摘要、独立授权、计量与原始回执，长期不变量 | 不同 Token 和 byte 计量由部署定义，缺量保留空值，unknown 留待对账 | MP-01 B08/B09、本地和云端计量及配对恢复。B 线与 Track-C |
| LIM-10 旧写者围栏 | `internal/bootstrap/schema.go`、`internal/bootstrap/migrations/011_workflow_context.sql` | 停写升级并防止旧写者误读新增关联，当前迁移约束 | 旧 HTTP 历史继续读，退回部署时使用对应版本的独立配对快照 | B09 v10→v11、故障回滚、旧实例拒绝、独立恢复。联合发布责任方 |
| LIM-11 工作台权限 | `internal/coreb/workflow_draft.go` 的 linked draft 私有读取 | 保留同一发起人和成员代次，长期不变量 | 公共工作流状态与私有调用记录有不同可见性。浏览器使用已有权威投影 | UI-01、Track-C01 旧代次 404、B09 工作台验证。工作台与 Track-C |
| LIM-12 Context 冻结 | `docs/VERIFICATION-CONTEXT-A09.1-B07-JOINT.md` 与 AUD-002 | 避免无实际需求的持续扩建，阶段约束 | 可复现缺陷、公共契约缺口及实际任务的容量或生命周期问题可由专项进入 | 每项须有复现、影响、兼容及验收依据。A 线与 Track-C |
| LIM-13 浏览器测试传输 | `integration/browser_preview_host.py` | Windows 与 WSL 的本地预览需要可控传输，测试环境约束 | 私有 IPv4 选项和临时浏览器回环转发仅用于隔离夹具，生产网关继续执行本机源检查 | B09 A09.1、B07、UI-01 浏览器运行。工作台测试责任方 |
| LIM-14 专业任务准入 | `docs/ARCHITECTURE_TARGET.md`、ADR 0013 | 普通资料只用于工程验收，专业研究须独立评审，长期职责 | 专业判断、实际执行权限范围和独立签收各有证据 | 具名领域责任方、授权审查及专项验收 |
| LIM-15 工作台识别 v3 | `frontend/src/CoreA.tsx` 固定版本表单，定义读取见 `internal/server/core_workflow.go` | 当前读接口返回步骤，预览按两个已登记的 v3 步骤识别，阶段兼容限制 | 新版本若复用相同步骤，须提供显式定义契约字段。当前启动始终由服务端校验 | 工作台 v3 夹具和历史短回归。工作台与 Track-C |
| LIM-16 v4 首批选路 | `internal/workflow/typed_definition.go:CompileTyped` | 首批为一个平面穷尽选择组，判据消费版本化结构化值。32 步、每步 8 个输入和 8 个输出端口 | 阶段性编译与资源范围。多组、嵌套、子流程及运行中任务修订需要独立设计及验收 | WF-02 有真假分支、互斥汇合、缺项和无环联合实测。Track-C |
| LIM-17 首批显式分析 | 同一准备契约的 AUD-002 流程内分析段，[接口确认](TRACK_C02_B10_HANDOFF.md) | 具名决定、显式激活、grant、接纳与派发各有权威证据。首批限一个显式分析步骤 | 当前 Profile 的阶段条件。其他获准 Profile 可以有独立的激活策略 | AUD002-RT-01 至 08，覆盖取消、撤权、重启。Track-C |
| LIM-18 首批结果版本 | `internal/agentruntime/contract.go:ResultContract`、`internal/coreb/store.go` 的 typed 路径 | v4 首批固定 `archive-draft@1`、v2 Manifest、本地 Provider 与已登记的版本化 Schema | 首批结果与部署组合。新增结果或 Provider 须验证版本、来源和真实消费，保持独立研究判断 | B10 现有 Core-B 和 v4 流程内消费的真实本地与确定性对照。Track-C 与 B 线 Provider |
| LIM-19 普通资料样本 | Track-C02 `integration/fixtures/track_c02/acceptance.json`、`integration/component_use_b10.py` | 文档、库存和非执行型合成资料用于工程验证 | 阶段性验证范围。尊重既有红队导向及专业准入，保持领域配置与基础合同独立 | B10-R02、WF-02、RT-01。B 线、Track-C 与独立评审者 |
| LIM-20 公共组件阶段收口 | [B10 待验矩阵](../B10_PUBLIC_CORE_MATRIX.md) | 专注实际使用、兼容及接缝，沿用已有发行、装配与 Provider | 开发阶段划分。保留 C03/C05–C08 原验收标准、责任人与启动条件 | AUD-002 V、AUD003-L05、B10-R06。B 线及独立架构监察 |
| LIM-21 签名资料行数分析 | `internal/server/skill_use.go` | 复用编译内置 `lines@1`，最多 32 KiB 正文、每服务 4 个并行事务、5 秒预算，独立项目 grant | 当前同步只读消费者的本机资源范围。以固定原件作为数据，保留现有发行 1 MiB 边界 | B10 两种文档表示、真实 MCP 结果、审计事件、过期撤回和撤权。B 线 Capability/Skills |
| LIM-22 v4 首次激活的私有输入复读 | `internal/workflow/typed_recovery.go`、`internal/coreb/workflow_recovery.go`、`internal/server/core_workflow_typed.go`、`frontend/src/TypedWorkflow.tsx` | B10 的发起者重开时需重输快照编号。B11／Track-C02.1 通过私有 API 复读原绑定和分析状态，原件登记元数据与运行时原件校验分别表达 | 当前 Workflow v4 首次激活私有输入复读缺口已解决，经联合工程验收及 AUD-005 文档复审批准限定关闭。私有绑定读取、独立调用授权、显式激活及项目公开投影继续各自校验 | [联合实测](../VERIFICATION-B11.md)及[AUD-005 裁决](../reviews/AUD005_B12_BASELINE.md)。B 线与 Track-C 对新增 Profile、投影或缓存变化复测 |

C01–C09 保持开放。新增约束在实施时登记，解除约束须引用兼容和验收证据。

## AUD-001 至 AUD-003 映射及变化历史

原始监察编号按语义比对，代码、接受范围与证据保持各自版本。AUD-001 已有的专项数据和 Profile 限制继续由原记录维护。B10 合入的是跨线约束和当前新增范围。

| 监察与准备来源 | 当前登记或既有证据 | 变化历史 |
| --- | --- | --- |
| AUD-001 T01–T09、AUD-002 T04/T08 | [固定研究任务](B03_EXPORT_CHECK_CONTRACT.md)、[原阶段限制](../VERIFICATION-CONTROLLED-EXPORT-FEEDBACK.md)、LIM-05、LIM-14 | 原任务输入、预算、实际执行边界和人工复核继续按各自版本解释 |
| AUD-001 T10–T22、AUD-002 T39、TC02-L05 | [历史生命周期](CONTEXT_LIFECYCLE_A06.md)、[历史授权](CONTEXT_HISTORY_REUSE_A07.md)、[渐进读取](CONTEXT_PROGRESSIVE_READ_A09.md)、[Selector](CONTEXT_SELECTOR.md)、LIM-12 | AUD-002 明确复现缺陷、实际任务预算/完整性问题或经评审的公共缺口均可提出修订。原数值及作用域继续登记于专项 |
| AUD-001 T23/T25–T27、AUD-002 T25 | LIM-08、LIM-09、[Provider 版本与证据分级](../B10_PUBLIC_CORE_MATRIX.md) | 历史 Profile 的字段长度与结果解释仍按原版本，云端当前白名单继续显式拒绝未知组合 |
| AUD-001 T24、AUD-002 T24 | [公共能力差距矩阵](../B10_PUBLIC_CORE_MATRIX.md) 的 C07/C08 | 原生 `tool_calls` 仍是独立协议缺口，各既有受信操作沿用原范围 |
| AUD-001 T28–T33 | LIM-04–LIM-07、LIM-21 | 64 项装配、1 MiB 文件、内置绑定、本地信任锚及签名治理为继承范围。B10 新增既有行数能力的受信文档消费路径 |
| AUD-001 T34、AUD-002 T34 | LIM-10、[联合迁移职责](TRACK_C02_B10_HANDOFF.md) | v11 的停写与恢复证据来自 B09。v4 编排合同与后端 Schema 变更单独验证 |
| AUD-002 T35/T36、TC02-L01 | LIM-01–LIM-03、LIM-15、LIM-22 | 保留 v3 旧行为与证据。v12 工作台从服务端显式字段读版本。旧服务缺字段时使用用户明确选择 |
| AUD-002 T37、TC02-L02、AUD003-L01 | LIM-16 | 结构化确定性判据用于程序控制。首批平面单组与候选资源范围按新版本复核，保留多组选路演进 |
| AUD-002 T38、TC02-L03/L06、AUD003-L04 | LIM-19、LIM-14 | 普通资料是工程与试验数据。真实模型判断、长期产品范围及专业准入分别验收 |
| TC02-L04、AUD003-L02/L03 | LIM-17、LIM-18 | 同一准备条目拆分激活生命周期与结果语义两个不同限制 |
| AUD-002 T40、AUD003-L05 | LIM-20 | 保留所有未完成公共验收条款及归属 |
| TC02-I01/I02/I03 | LIM-05、LIM-09、LIM-11、LIM-14 与[领域模型](../DOMAIN_MODEL.md) | 授权、结果未知、程序状态与研究签收分离为既有不变量，按 Track-C02 的字段和有效 attempt 单独复验 |

## AUD-004 增量

| 监察来源 | 现有登记 | 变化及作用域 |
| --- | --- | --- |
| LIM22-R01 至 R03、B11-R02/R03 | LIM-11、LIM-22 | 加入权威恢复阶段、当前成员和 grant 隔离、浏览器在途核验、事件最小投影。仅登记元数据的读取明确为 `not_rechecked`。 |
| B11-R01、B11-R04 | LIM-05–LIM-08、LIM-20、LIM-21 | 签名、原件只读消费、模型内容交付、质量及通用生命周期分别归档。32 KiB 消费与 1 MiB 发行仍是不同资源界限。[开放条款](../B11_PUBLIC_CORE_MATRIX.md) |
| TC021-R01 至 R03 | LIM-09、LIM-16–LIM-18 | 纯步骤原子提交、异步 Invocation 及 WorkUnit 租约分别取证。保留原 27 完整／3 部分历史成绩。 |
| AUD-004 共同实施范围 | LIM-12、LIM-19 | Context 缺陷按专项处理。普通资料作为本轮样本，受信适配器、更多 Profile 和原生工具调用仍按原条款追踪。 |

## AUD-005 与 AUD-006 增量

| 监察来源 | 现有登记 | 作用域及变化 |
| --- | --- | --- |
| AUD-005 限定裁决 | LIM-11、LIM-16–LIM-18、LIM-22 | LIM-22 限定关闭，AUD002-RT-09 限定补齐。两项纯步骤跨事务条件继续开放。原 27 完整／3 部分不回写。 |
| AUD005-E01 | LIM-09、LIM-20 及证据治理记录 | 对可恢复摘要、遗失的试运行输出和最终被测源码分别登记。每次运行使用独立输出路径。 |
| AUD006-L01 | LIM-05、LIM-06、LIM-19、LIM-21 | 仅本轮非执行型签名参考资料消费，内容始终按资料权限解释。签名、信任、当前使用和模型调用授权独立。 |
| AUD006-L02 | LIM-11、LIM-12 | 首批证据限定为用户明确选择的固定资料。资料选取方式和适配范围按验证阶段登记。 |
| AUD006-L03 | LIM-09、LIM-19 | 无新增付费预算。已批准本机环境进行有限真实生成。 |
| AUD006-L05、L06 | LIM-05、LIM-08、LIM-14、LIM-18–LIM-20 | 保留已有结果、部署及实际操作边界，扩大范围前另行评审。 |
| AUD007-L01–L03 | LIM-08、LIM-12、LIM-18、LIM-19 | 候选签名引用仅限显式 Artifact、本机已登记直接分析。补读、Workflow 及未验证组合拒绝。启用仍须通过独立授权与兼容前置核对。 |
| AUD007-L04 | LIM-05、LIM-09、LIM-11 | 固定签名发布、原件和片段身份及当前信任复核是产品完整性与授权要求。[共享契约](B12_AUD007_COORDINATION.md) |
| AUD008-L01、L02 | LIM-05、LIM-08、LIM-18、LIM-19 | 附加 `skill.reference.model-use@1` 约束签名资料消费。保留原能力、普通 Artifact 权限和模型调用独立 grant。受控工程构建之外的写路径关闭。 |
| AUD008-L03、L04 | LIM-09–LIM-11 | 新旧服务混合同库的保护须实证。原发布 revision 不符时拒绝固定选择，当前发布及密钥状态由权威记录判断。 |
| AUD-009，V04／V05 | LIM-09–LIM-11 | 分别验证部署级版本兼容与逐 Invocation 派发契约。Registry-only 原 V04 未通过；只改 Schema 标记无法阻止已运行旧实例写入。候选停写、身份隔离、版本升级、恢复及出站边界由 B12 与 Track-C 复核，正式迁移与启用仍需独立批准。[专项与证据](B12_AUD009_DEPLOYMENT_FENCE.md) |
| AUD-009，Workflow 来源范围 | LIM-12、LIM-18、LIM-19 | 首批签名参考资料为本机直接分析候选，Workflow v3/v4 对签名绑定在权威入口明确拒绝。同一 Artifact 的普通绑定走原契约。后续支持需有明确来源、权限和归档合同，由 Track-C 与固定来源负责人联合验收。[本轮验收](../VERIFICATION-B12-AUD009.md) |
| AUD-011／012，V04／V05 和 CR03–CR06 | LIM-09–LIM-12、LIM-18–LIM-19 | 最小 Schema v13 仅在隔离工程迁移。旧写者退场与逐调用兼容独立取证，自动恢复仍禁止重派结果未知的调用。签名消费仅在实验构建启用，禁止历史隐式再装配。生产部署、签名消费及签名结果使用契约分别等待审批。B12、Track-C 及 A 线按原分工复核。[工程和证据](../VERIFICATION-B12-AUD012.md) |

## AUD-015 拟议架构风险

| 监察风险 | 相关登记及作用域 | 原因、影响和验收依据 | 评审责任与记录 |
| --- | --- | --- | --- |
| AUD015-L01 把正式部署设为所有质量试验的前提 | LIM-09、LIM-19。实验室签名资料交付及正式部署。 | 全局串行会让实验室评价等待无直接依赖的目标环境。本机隔离实验须先有共享契约、授权、工程证据和专项批准。正式部署按独立清单验收。 [实验准备](B12_AUD006_LAB_QUALITY_PLAN.md) · [部署待验](B12_AUD015_TARGET_DEPLOYMENT.md) | B12 牵头，Track-C 复核 Runtime。AUD-015 登记为拟议架构风险，未发现相应生产代码限制。 |
| AUD015-L02 将签名失效扩至全部历史成果 | LIM-05、LIM-11、LIM-20。历史合法读取、实际派生和当前签名消费。 | 全局失效会抹去既有结果的发布事实并误伤独立普通 Artifact。只在当前使用入口按精确来源、权限和用途判断。验收分别覆盖历史、续用和无签名普通读取。 [共享候选及源码](SIGNED_RESULT_USE_AUD015.md) · [消费者清单](SIGNED_RESULT_USE_CONSUMERS_AUD015.md) | B12、Track-C、A 线按入口复核。AUD-015 登记为拟议架构风险，未发现相应生产代码限制。 |

## 可组合研究工作台增量

| 临时标识 | 作用域和性质 | 现状及扩大条件 | 责任 |
| --- | --- | --- | --- |
| COMPOSABLE-C-L01 私有运行发现 | 复核读取和运行列表。沿用既有编辑器读取、发起者及成员代次授权。 | 工作台不得以项目角色推断可见范围。共享复核若需要跨发起者读，应先建立明确授权和私有 Invocation 隔离的验收。对应 LIM-22 的权限分离语义，复用原边界。 | Track-C，B 线负责界面消费 |
| COMPOSABLE-C-L02 已受理普通结果的复核投影 | 当前 `bounded_model_stop` 和固定普通研究 Profile 的只读工作台。 | 草稿使用原版本化契约、正式 Invocation 和当前修订。其他终态仍可读取状态。新 Profile 或签名结果须有自身发布资格和独立验收。Finding、Review、Acceptance 保持独立。LIM-18 范围原样。 | Track-C，A 线负责来源身份，B 线负责前端接入 |
| COMPOSABLE-C-L03 确定性工程与本机夹具 | 本线受控计数程序、样本和结构元数据。 | 确定性 Provider 数据只用于工程查验。后续真实模型与费用各自按批次授权。合成样本、现有固定适配器和部署不是长期能力定义。 | Track-C 验证，联合产品另验 |

## 研究运行工作台 · B 线候选限制增量

以下为本次接线的临时标识，正式编号及联合验收仍沿用原登记流程。

| 临时标识 | 来源与作用域 | 性质、影响与现状 | 责任及后续触发 |
| --- | --- | --- | --- |
| B-RW-01 | 研究工作台的固定制品读取，复用项目级 Artifact Range | 页面默认选择 1、4 或 16 KiB。固定引用预览可从具体字节范围起点按引用长度读取，最大 16 KiB，显示区间、内容表示、原件及片段摘要。非 UTF-8 字节可下载固定原件。此为页面资源上限，历史 Artifacts 契约和权限保持原判定。 | B 线。真实研究需要连续查看大文件时再补导航或格式支持，验收版本固定、空正文、权限拒绝与有界读取。 |
| B-RW-02 | 此工作台使用当前固定研究运行、Execution、Finding 与 Review 读取接口 | 现有运行状态由服务端决定。列表和复核草稿仅按当前发起者及成员代次读取。独立复核通过明确录入的 Finding 编号进入。通用研究运行及 Finding 的自动关联仍需权威接口。LIM-16、LIM-17、LIM-18 原范围保持。 | Track-C 提供版本化接口及有效结果语义，B 线接线。验收需证明运行与复核的持久关系、权限和故障行为。 |
| B-RW-03 | 本机合成文档与固定计数程序 | 受控工程验证。页面读取程序实际执行收据、固定输入和输出，仅反映对应测试样本。没有新模型质量成绩、专业工具通过或通用 Skills/MCP 通过。 | B 线。任何扩大测试对象或新模型试验均按具体授权和冻结样本独立验收。 |
