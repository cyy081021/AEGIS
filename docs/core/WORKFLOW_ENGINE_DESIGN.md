# C01 · 工作流定义、运行与人工检查点

**冻结对象**为资料处理工作流的公共语义和 Core-A 第一条实现路径。工程基线 f4ac069；本文件的新增路由、表和状态均待实现。P 表示 `/v1/projects/{project}`。

## 1　源码依据与缺口

[启动装配](../../cmd/aegis/main.go)把 `workflow.Store`、`workflow.Mock` 交给 [Dispatch](../../internal/workflow/scheduler.go)。每个槽一次持有一个租约，最多 8 槽。[EnqueueKey、ClaimNext、claim](../../internal/workflow/queue.go)按项目成员权限扫描，使用行锁、SKIP LOCKED、数据库时钟和递增 attempt。[Complete、finish、Transition](../../internal/workflow/transitions.go)在事务外计算、提交时复查租约，以 revision 处理用户命令。[WorkUnit](../../internal/workflow/workflow.go)只接收一项 material 并产出确定性的 SHA-256。现行 `claim` 自己提交事务，`EnqueueKey` 也拥有独立事务。直接从新协调器调用两者无法保证绑定步骤与创建 Job 原子提交。

[队列表及状态约束](../../internal/bootstrap/migrations/002_jobs_v2.sql)没有定义版本、依赖、步骤实例或检查点。[工作流目录](../../internal/server/discovery.go)描述档案预设。[研究判断](../../internal/research/store.go)有独立的 Review、Accept、证据集合变更和 revision。目录选择、Job 完成、会话草稿均不能替代研究判断。

## 2　责任与持久对象

| 新对象 | 项目内的键及与既有对象的关系 |
|---|---|
| workflow_definitions / workflow_definition_versions | 项目内唯一 key，头记录 revision。发布版本主键 (project,definition,version)，固定 contract_version、步骤及类型版本、输入输出 schema、规范化内容摘要。版本不可变，停用只影响新建。 |
| workflow_runs | 唯一 (project,actor,request_key)，存 fingerprint、定义外键及版本、输入引用摘要、发起人、成员代次、状态、revision。run 的定义永远解析至原版本。 |
| workflow_steps / workflow_step_attempts | 每个 run 的 step_key 唯一，记录当前状态、revision、代次及独立 attempt。attempt 历史追加；选用 Job 的步骤同时保留 (project,job_id,job_attempt)。多对一汇合在依赖全部成功后放行。 |
| workflow_checkpoints / workflow_gate_decisions | (project,run,step,attempt) 唯一的已提交输出含 schema 版本、输入/输出摘要及固定引用；人工决定额外记录实际 actor、理由、目标 revision 和时间。检查点引用 snapshot、材料、制品、证据等时，用类型化关联表和含 project 的复合外键。 |

已发布定义拥有一份有向无环步骤图。发布时拒绝空定义、重复步骤、未知类型／版本、悬空输入端、环、跨项目引用及不兼容的输出类型。Core-A 上限 32 步、每步 8 个前置、深度 16；就绪顺序按拓扑层，再按 ASCII step key。独立步骤可并行，结果绑定命名端口，与完成先后无关。停止旧定义后，已开始的 run 仍读原版本。后续通用引擎补有类型分支、子流程和人工修订模板，需各自定义恢复边界。

## 3　普通资料样例与兼容 API

[可复查样例](contracts/document-check.v1.json)从已登记的资料摄取固定引用，分别核对文本及生成可追溯摘录，汇合后展示证据，最后由具名用户验收流程。导入阶段持有材料 ID 和内容摘要；制品必须有版本。核对步骤使用原有 SHA-256 Job，摘要步骤在 Core-A 用固定句子的提取规则，标明抽取算法和出处。证据步骤验证既有 observation/evidence 的关系，只提出关联草稿。人工可将现有具名 review_id 作为决定的材料。通过工作流门禁不会调用 Finding.Review 或 Accept。

| 未来操作 | 请求与结果 | 权限与冲突 |
|---|---|---|
| POST P/workflow-definitions | contract_version、key、steps；返回 201 {id,version,revision,digest}。Core-A 在一次事务中验证并发布。新版本 POST P/workflow-definitions/{id}/versions 需 expected_revision | owner；同版本内容不可修改，冲突 409 |
| GET P/workflow-definitions，GET P/workflow-definitions/{id}/versions/{v} | 摘要页与固定版本详情。分页沿用 v1 排他 after/limit、items/next_after | viewer；定义不可用时显示状态及原因 |
| POST P/workflow-runs | 例如 `{"contract_version":1,"definition_id":"7","version":1,"material_id":"19","request_key":"manual-042"}`；202 {id,state,revision,definition_version} | editor；相同键与规范化载荷返回原 run，重放不增审计；键相同而指纹不同 409 |
| GET P/workflow-runs，GET P/workflow-runs/{id}，GET …/{id}/steps | 列表、固定定义摘要、步骤及检查点分页；Job、会话、研究状态保留各自对象及链接 | viewer，敏感检查点提供按角色投影 |
| POST …/{id}/actions | {action,expected_revision,request_key,reason}；允许 cancel/resume/retry，返回新 revision | editor；未知结果需先对账，普通 retry 拒绝 |
| POST …/{id}/steps/{key}/decisions | {decision: accept 或 return,expected_revision,request_key,rationale,review_id?}；201 {id,actor,run_revision} | owner；项目、固定输入和门禁 revision 任一变化则 409。服务端填写 actor |

只有新增路由采用以上契约。对外错误沿用 v1 的 error/code，新路由可附白名单 reason。旧 /jobs、按 ID 手工领取、档案工作流目录及历史事件响应保持原有行为。

发布定义、启动实例、运行操作、人工决定和接纳响应的字段与类型见[Core-A v1 Schema](contracts/core-a.v1.schema.json)，按路由分别选取 publishDefinition、startRun、runAction、gateDecision 或 runAccepted。定义内容的 request_key 属于提交信封，不计入不可变定义摘要。新建资源的 revision 从 1 起；gateDecision.expected_revision 比较 run revision，同时锁定目标步骤，重复决定只在原键同参时读回。若传 review_id，必须核对所属项目、所审证据／目标和版本。未传时只记录流程验收。

每个 operation 接收具名的带类型引用。material_ref 含项目、material_id 及捕获的字节摘要；verified_material 另含 checksum/job 引用；cited_excerpt 含 context_snapshot_id、源范围、表示和提取器版本；evidence_proposal 含经授权的证据/观察固定引用及理由。资料不足时 blocked，由用户补充既有 evidence/link 后再明确 resume，禁止生成虚构证据。gate_decision 只引用上述流程决定。步骤输出超过配额时存不可变 Artifact 引用，不把正文写入审计。

## 4　状态、事务与恢复

| 对象 / 事件 | 合法效果 |
|---|---|
| Run 提交与推进 | queued → running。还有自动步骤可运行时保持 running；仅剩人工门时 waiting_review；因权限、资料或人工退回不能推进时 blocked；所有步骤与必需门完成后 succeeded。不可重试的步骤错误 → failed。 |
| 步骤 | pending → ready（全部依赖有有效检查点）→ running → succeeded。人工步由 ready → waiting_review → succeeded 或 blocked。失败进入 failed，有界显式 retry 产生新 attempt。阻塞解除重新核对输入、权限及 CAS。 |
| 在途取消及并发 | 非终态 run → cancelling，停止放行新步，围栏递增，活动尝试收敛后 cancelled。取消与最后完成竞争时，以同一 run 锁先提交者为准。已取消、已成功 run 拒绝迟到指令。 |
| 中断 | 已提交检查点只读。已绑定 Job 的步骤先按稳定绑定读 Job 状态。纯读且输入固定的尝试可在租约过期后重算；进程或供应商可能产生副作用而结果未知，进入 blocked，reason=outcome_unknown。用户重试前需有来源的对账；无法核实时保留未知，另起由用户发起的新 run。 |
| 失败或退回后 | failed→queued 仅限可重试的失败，记录原尝试；blocked→queued 需具名处理阻塞原因。退回门可携补充材料重新提交决定。若需更换已锁定输入或定义，创建新 run 并记录 supersedes，旧检查点和决定保留。 |

准入事务锁定成员及代次、定义和版本，创建 run/步骤/幂等记录并写 [项目审计](../../internal/platform/access.go)。相同 key 先重新鉴权，再比较指纹。指纹覆盖固定定义、项目、输入版本和参数，排除生成时间、显示名。每次推进按统一顺序锁成员（多 actor 按 ID）、run、步骤（按 key）、绑定 Job，最后写项目审计。任何审计错误回滚写入。用同库短事务、唯一键及 revision 条件更新避免双重放行；数据库死锁或序列化失败仅重试整笔未提交事务。I/O、模型调用及等待人的时间不占用业务事务。

**WorkUnit 接缝。** 抽出 `EnqueueKey` 内部接受现有事务的插入逻辑，旧入口仍自己鉴权和提交。新入口在同一事务生成受管 Job、唯一的 step↔Job 绑定和审计；内部去重标识与用户 key 采用独立命名空间／索引，避免用户提前占用。受管 Job 保存发起人及代次；扫描、按 ID 领取与完成均复查原发起人和实际执行身份，禁止旧通道绕过围栏。旧无绑定 Job 的语义和执行器保持原样。Core-A 的受管 Job 仅做同一种材料摘要校验。恢复时协调器按绑定读取终态，在新的短事务中最多登记一个检查点并解锁后继；测试覆盖 Job 已提交而协调器尚未提交的崩溃窗口。同一取消事务使受管 Job 租约失效；已完成 Job 的事实保留，迟到的步骤结果不得推进 run。

成员角色变化和删除再加回均须产生新成员代次。系统调度 actor 的项目角色不能代替原发起人和相关独立授权；撤权后在最后提交前再次校验，拒绝迟到结果。核对/摘要输出保持资料等级，事件只记动作、对象 ID 及审计身份。本版数据关系均为描述性，步骤类型由编译期普通文档处理器列举。输入中出现工具名或指令按资料字节处理。

## 5　迁移、实现顺序与验收

预定 Core-A 在 v5 → v6 加表、项目复合键、索引及成员代次；现存 Job 无绑定，无需回填其虚构步骤。静默停写，配对备份 PG 与 Blob；注入末段 DDL 失败后验证 v5 原状，再升级、重启并让旧 HTTP 客户端读历史。原二进制只连接独立恢复的 v5 副本。[迁移和证据总门槛](CORE_ACCEPTANCE_SPEC.md)

先冻结定义校验及规范化编码，再写迁移与授权围栏，随后做运行准入和单步检查点、已有 Job 绑定、可重放协调器、具名门禁，最后接工作台。Core-A 只实现样例所需步骤，后续通用定义编辑、条件分支和长时运行的责任仍属 C01。

| 层级 | WF-01 的测试和过线条件（均待实现） |
|---|---|
| 单元／设计 | 样例两条并行支路正反完成顺序产出相同绑定；环、悬空、重复 key、未知操作、类型冲突均拒绝。相同输入序列化跨进程得相同摘要。 |
| 实库集成／故障 | 16 客户并发启同一 run 只生一个；逐个在准入、Job 绑定、Job 完成和检查点提交边界杀服务，重启后每步最多一个有效输出；取消、撤权再加回、过期 attempt、审计失败均无额外推进。 |
| 浏览器 | 旧 Task Center 与 Agent Console 仍读原对象；逐步进入 waiting_review，viewer 不可决定；owner 退回与接纳均留下历史。另读 Finding 和目标验收，验证它们只响应自己的写操作。 |
| Benchmark | 固定 1/8/32 步拓扑、并发 1/4/8，至少三轮；报准入、就绪到领取、检查点提交的 P50/P95/P99、吞吐、锁等待和重复数。要求重复决定、漏检查点、越权均为零。 |

Core-A 完成以真实 PostgreSQL 和浏览器证据为准；引用本设计或解释器样例不能关闭 C01。
