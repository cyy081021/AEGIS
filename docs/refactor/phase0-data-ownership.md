# 阶段 0 清单（一）：首批路径的数据所有权

范围：只覆盖一条路径——**用户提交材料 → 建立研究运行 → 读取资料 → 保存问题和判断 → 展示证据 → 导出报告**。
不在本清单内：全仓库重复职责清查、阶段 2—4 的黑板与并发协作设计。

## 基线（2026-12-09 复核，含缺陷修复批次）

- 仓库：独立副本 `AEGIS-Architecture-Refactor`，分支 `dev/architecture-refactor`，HEAD `44df8f8f966e5b10f9af9002ffb622f09fde2d15`。
- 既有未提交改动（保留，本批不触碰）：`docs/benchmarks/v0.3.0/regression.txt`、`docs/benchmarks/v0.4.0/regression.txt`、`frontend/src/archive/index.tsx` 及 7 个继承的未跟踪专业配置导入文件。
- 本批实际受测版本的逐文件哈希见 [verification-baseline.json](<../../work/verification-20261209/verification-baseline.json>)。
- 依据的用户确认决策：ADR-001—018（见[迁移处置表](<phase0-migration-disposition.md>)的引用说明）。

## 所有权表

| 记录 | 权威写入者 | 主要读取者 | 首批路径中的角色 | 证据 |
|---|---|---|---|---|
| 研究运行（`export_check_runs`：plan + checkpoint） | `exportcheck.Service.Start`、`advance` 内 `saveAndCommit`、`stop` | `List`、`Read`、`ReadReviewBrief`、`Reconcile`、`CommissionBudget` | 一次委托的唯一运行状态所有者；私有于 actor + member_generation | [Start](<../../internal/exportcheck/store.go#L422-L567>)、[saveAndCommit](<../../internal/exportcheck/advance.go#L948-L953>)、[List/ReadReviewBrief](<../../internal/exportcheck/workbench.go#L37-L78>)、[Reconcile](<../../internal/exportcheck/advance.go#L26-L63>) |
| 会话、消息、调用（`coreb_*`） | `coreb.Store.createManifest`、`invoke`、`Resume` | `sendRound`、`readDecision`、`loadReviewDraft` | 模型调用与实际输入事实；研究运行只引用，不复制其状态 | [createManifest](<../../internal/coreb/contract.go#L268>)、[dispatch/Resume/invoke](<../../internal/coreb/invoke.go#L26-L96>)、[sendRound](<../../internal/exportcheck/advance.go#L386>)、[loadReviewDraft](<../../internal/exportcheck/workbench.go#L199-L262>) |
| 工作单元与租约（workflow jobs/runs/attempts） | `workflow.Store.EnqueueKey`、`claim`、`Core.advanceRun` | `enqueueWork`、`readWork`、`Core.Dispatch/RunOnce` | 排队、租约与步骤事实 | [EnqueueKey/claim/Claim](<../../internal/workflow/queue.go#L21-L197>)、[Dispatch/RunOnce](<../../internal/workflow/core_runner.go#L24-L60>)、[enqueueWork/readWork](<../../internal/exportcheck/advance.go#L736-L782>) |
| 执行（`executions`） | `execution.Manager.start`、`Cancel`、`recover` | `admitExecution`、`readExecution`、`Manager.Read` | 本机执行、取消与孤儿恢复的事实 | [start/recover/Cancel](<../../internal/execution/manager.go#L185-L386>)、[admitExecution/readExecution](<../../internal/exportcheck/advance.go#L783-L854>) |
| 问题账本与事件（`r1_questions`、`r1_question_events`） | `saveLedger`（研究运行事务内） | `loadLedger`、`ReadReviewBrief` 的 `correctionNotes` | `(project, run_id)` 范围内的问题、检查与判断变化；不是跨项目知识库 | [loadLedger/loadEvents/saveLedger](<../../internal/exportcheck/question_store.go#L42-L118>)、[correctionNotes](<../../internal/exportcheck/workbench.go#L164-L197>) |
| 观察与固定输出 | `research.RecordFixedExecutionObservationTx`（`observe` 同事务） | 研究状态投影、Finding 引用、图节点 | 证据身份与固定字节；执行成功只说明过程 | [observe](<../../internal/exportcheck/advance.go#L856-L941>)、[artifact Append/putVersion](<../../internal/artifact/store.go#L110-L155>) |
| 候选 Finding 与修订 | `research.RecordAgentFindingTx`（由 `recordModelFinding` 调用） | `research.Store.List/Object`、前端 | 模型候选与修订链；不含正式复核 | [RecordAgentFindingTx](<../../internal/research/agent_finding.go#L56>)、[recordModelFinding](<../../internal/exportcheck/finding.go#L297>) |
| 证据集合、Review、Acceptance | `research.Store.ProposeEvidenceSet`、`Review`、`Accept` | 同上 + 公共 assessment 投影 | 正式复核与签收，独立于模型候选 | [ProposeEvidenceSet/Review/Accept](<../../internal/research/store.go#L143-L331>)、[projectAgentAssessment](<../../internal/research/agent_finding_view.go#L11>) |
| 目标节点（exploration 图 goal） | HTTP 路由 `POST /graphs/{graph}/nodes`；**本批新增 `ensureCommissionGoal` 直接写 `graph_nodes` / `graph_node_versions`（同一事务内 `platform.Authorize(editor)` + `platform.Audit("graph.node.create")`）** | `checkedGoal`（Start 内校验版本）、Finding 目标校验 | 委托目标的固定版本 | [graph 节点创建](<../../internal/server/graph.go#L19-L61>)、[ensureCommissionGoal](<../../internal/exportcheck/commission.go>)、[checkedGoal](<../../internal/exportcheck/store.go#L569-L582>) |
| 固定上下文快照 | `contextmanager.FreezeV2`（HTTP 路由与 `observe`、`freezeCommissionBrief` 调用同一函数） | `loadInitial`、CoreB 研究状态绑定 | 初始来源与每轮新证据的固定版本 | [fixed-context 路由](<../../internal/server/fixed_context.go#L30-L47>)、[observe 内 FreezeV2](<../../internal/exportcheck/advance.go#L929-L939>)、[freezeCommissionBrief](<../../internal/exportcheck/commission.go>) |
| Manifest（合同与容量固定） | `coreb.Store.createManifest`（Factory/agentconfig 参与解析） | `Start` 校验、`loadReviewDraft`、`readManifestPins` | 配置解析与版本固定；运行期再验部署兼容 | [createManifest](<../../internal/coreb/contract.go#L268>)、[Build/BuildPinned](<../../internal/agentconfig/agentconfig.go#L79-L84>)、[Start 校验](<../../internal/exportcheck/store.go#L430-L439>) |
| 研究状态投影（ResearchState） | 无独立写入；由授权读取者渲染 | 模型输入、诊断 | **读视图**，按 revision 绑定；不是第二份账本 | [ResearchState/RenderResearchState](<../../internal/contextmanager/research_state.go#L58-L127>)、[bindResearchState/verifyResearchStateFence](<../../internal/coreb/research_state_binding.go#L30-L79>) |
| 授权、代次与审计 | `platform.Authorize`、`MemberEpoch`、`agentcap.GrantEpoch`、`platform.Audit` | 各读写同一事务、`GET /audit` | 权限在模型之外；变更留痕 | [Authorize/Audit](<../../internal/platform/access.go#L24-L49>)、[Start 内代次](<../../internal/exportcheck/store.go#L492-L502>) |

## 本批新增的数据写入路径与权威归属

| 新写入 | 写入者 | 归属的既有权威 | 说明 |
|---|---|---|---|
| 委托说明材料（`materials`，名称 `research-commission:<request_key>`） | `ensureCommissionBrief` → `catalog.Store.AddMaterial` | Material（catalog） | 每 request_key 一份，重试复用；正文变化返回 `commission_brief_changed` |
| 目标 artifact（`artifacts` / `artifact_versions`，名称 `commission-goal:<request_key>`） | `ensureCommissionGoal` → `artifact.Store.Create` | Artifact | 目标文本的固定字节；图节点版本引用它 |
| 目标节点（`graph_nodes` / `graph_node_versions`，kind=goal，key=`commission-<request_key>`） | `ensureCommissionGoal`（直接 SQL，同事务授权与审计） | 探索图 | 与 HTTP 路由写入同一张权威表；不新增第二套图 |
| 材料正文冻结构件（`artifacts`，名称 `material-<id>-body`） | `freezeMaterialBodies` → `artifact.Store.Create` | Artifact | 仅当用户明确选择“材料正文”时创建；同字节复用，正文变化返回 `material_body_changed` |
| 初始快照（`fixed_context_snapshots` + `fixed_context_source_members`） | `freezeCommissionBrief` → `contextmanager.FreezeV2` | Context Manager | 只含说明材料一个显式 material 来源 |
| 运行计划中的 `cost_budget` | `commissionPlan` 写入 `Plan`，随 `Start` 落入 `export_check_runs.plan` | 研究运行 | 用户配置的费用额度，仅记录不强制 |

新增读取路径（不写入）：`CommissionPresets`（Manifest/定义/工具/授权/容量）、`CommissionMaterials`（Material + Artifact 只读投影）、`CommissionBudget`（运行 + Provider 账本回执只读投影）。

## 首批路径的写入责任（谁在什么时候写）

1. **提交材料**：材料与证据由 `catalog.AddMaterial/AddEvidence` 写；固定字节由 `artifact.Create/Append` 写。
2. **建立研究运行**：目标节点、Manifest、定义、初始快照由服务端解析并固定后，`exportcheck.Start` 一次事务写入运行与审计。
3. **读取资料**：material-read 执行由 `execution` 记录；成功后 `observe` 同事务写观察、冻结新快照并推进 checkpoint。
4. **保存问题和判断**：问题与检查写入账本；候选 Finding 由 `RecordAgentFindingTx` 写，不写正式复核。
5. **展示证据**：`Read`、`ReadReviewBrief` 与公共 assessment 投影只读；不推进运行。
6. **导出报告**：`RenderReviewReport` 由已保存记录渲染，不产生新事实。

## 已登记的重复记录与本批处理方式

| 重复 | 现状 | 本批处理 |
|---|---|---|
| checkpoint 内的 `Action.Observation` 与权威观察 | `observe` 先写权威观察，再把观察身份与摘要复制进 checkpoint，用于构造来源 pins 与复核摘要 | 保留；不迁字段、不删副本，登记为后续批次候选 |
| 复核草稿与问题账本 | 草稿由账本派生，`LedgerCorrections` 明确账本优先 | 保留；界面按账本显示更正，不把草稿当结论 |
| 研究状态投影与权威记录 | 投影按 revision 绑定，无独立存储 | 保留；不新建黑板表 |
| 前端研究读取的多处视图 | 工作台、诊断、findings/reviews 页与新委托详情页各自读取同一对象 | 新详情页复用同一读取与同一权威接口，不新增存储 |

## 未核实项

- 用户原有业务数据库的约束、升级路径与历史读回仍未核实（本批只在隔离新库验证）。
- 未在用户业务库上执行任何写入或迁移。
