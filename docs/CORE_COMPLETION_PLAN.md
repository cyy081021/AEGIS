# 公共内核补全计划

## Core-C 收口评审

采用 `document-judgment@2` 审查普通文档，原 v1 继续用于历史复算。建议结束当前局部修复周期，准入独立留出准备和既有边界内的离线工程回归。Core-C 综合质量维持未通过，Core-D 正式准入暂缓。[能力矩阵、剩余依赖和新留出预案](CORE_C_CLOSURE_REVIEW.md)

## Core-A 交付及 Core-B 依赖

Core-A 已落地 schema v6、文档工作流和项目级准备快照。后续可以用固定定义运行普通资料，读取选入来源和不可变检查点。Core-B 的 Manifest、提示词及多轮会话应引用这些对象，并在每次实际模型调用前重新校验授权、供应商预算与上下文版本。实际发送的消息字节、模型响应和供应商状态由 Invocation 单独存档。阶段准入和待补证据见[Core-A 报告](VERIFICATION-CORE-A.md)。

Core-B 的首个开发切片可消费由任务契约显式给定的固定来源。盲检准备自动送入模型之前须复核金标，在规模语料上重测必要来源遗漏并通过供应商预算校验。

C01 的通用扩展、C04 的跨会话动态检索及真实 tokenizer 仍保留各自的 Core-B/C/D 计划。2 小时、4 小时长稳和人工专业签收沿用原状态。


| 次序 | 交付范围 | 进入条件 | 完成判据 |
|---|---|---|---|
| 1 语义和兼容 | 为 C01–C04 冻结 WorkUnit、步骤、Session、来源计划的对象关系和版本 | 审阅现有数据库及 HTTP 记录 | ADR、迁移/恢复用例和跨项目拒绝用例通过设计复核 |
| 2 通用资料处理 | 用文档核对实验验证步骤调度、独立人工决策和有限多轮会话 | 数据/授权契约获批准 | 逐步故障注入、幂等重放、取消与权限撤销通过；候选结论由具名流程复核 |
| 3 受信接入 | C05–C08 的版本解析、只读适配器生命周期、供应商契约和预算计量 | 来源、环境、授权和资源限制明确 | 对固定的正常资料给出真实互操作、拒绝、超时、资源回收和恢复记录 |
| 4 工作台正式验收 | C09、跨浏览器/无障碍、运行时性能、部署与用户验收 | 公共接口稳定且核心准入通过 | 设计评审、完整长稳结果、人工专业签收与发布决策分别归档 |

本次完成的是已有公共 API 的前端 Preview。v0.4.0 的 2 小时和 4 小时长稳在后续获得明确安排时使用新输出目录执行。本阶段没有启动这两项任务。v0.5 的专业能力及 v0.7 领域适配保持独立审批；前端目录不创建执行能力。[技术债](TECHNICAL_DEBT.md)
## Core-0 契约冻结与依赖

本节追加于 v0.6 Preview 计划，基线 f4ac069。目标和差距状态分别见[目标架构](ARCHITECTURE_TARGET.md)、[差距审阅](ARCHITECTURE_GAP_ANALYSIS.md)。普通手册和文档问答是首批验收资料。本次切片限定当期实现和测量范围，最终平台能力仍以 ARCHITECTURE_TARGET 及 C01–C09 的完整判据为准。优先级表示实施依赖，验收结果按切片记录。[架构决策](adr/0007-core-completion-contracts.md) · [统一验收规范](core/CORE_ACCEPTANCE_SPEC.md)

| 阶段 | 优先级与依赖 | 可独立验证的交付 |
|---|---|---|
| Core-A · 定义、资料上下文与人工门 | P0；以既有项目、WorkUnit、档案版本、授权及审计为根。C01 与 C04 分别开发，通过固定引用合流。 | 一个真实资料导入→校验/带出处的抽取摘要→证据关联草稿→具名门的本机运行。完成 v5→v6 历史升级、两套配对恢复、晚期 DDL 回滚与 17 页旧路径回归。 |
| Core-B · 装配、提示与交互会话 | P0；消费 A 的来源契约、现有能力描述及明确的 Mock provider。先做 MF-01/PR-01，再做 RT-01/MP-01 的最小闭环。 | 至少三个角色在同一运行时处理普通问答、材料理解、证据复核；多轮消息和调用、checkpoint、拒绝/未知治理、用户自定义提示词差异及精确输入可读回。 |
| Core-C · 受信接入与检索扩展 | P1；在 A 的身份代次及 B 的调用接口上实现 C05–C08 生命周期、C04 跨会话分层来源与真实 tokenizer。 | 固定普通资料完成签名/撤回、MCP 断线与回收、供应商能力协商与参数对照。真实输入预算及盲评检索 Benchmark 分开验收。 |
| Core-D · 平台完整性与前端验收 | P1；版本与字段稳定后，C01 完成通用文档工作流扩展、C02 完成连续交互恢复；C09 针对每阶段小步接入。 | 17 页保持兼容，按模块上线 Studio 和 Inspector。独立做跨浏览器/无障碍、真实身份部署、容量、整链恢复和后续被授权的长稳；再交专业人员签收。 |

### Core-A 开发范围

1. **A1 迁移和围栏**。新增 v6 SQL，项目内外键、索引、版本唯一键、成员代次与删除墓碑。先从 f4ac069 建历史 v5 库与 Blob；验证迁移失败完全回滚和独立恢复。旧 API 写入成员也触发代次变化。验收时做一次撤权、同角色重加、旧 attempt 到达的 ABA 竞争。
2. **A2 定义与 Job 接缝**。一个固定类型目录、不可变定义和实例/步骤/检查点表。支持发布新定义版本、并行校验与抽取汇合、具名人工门、取消／阻塞／重试；工作单元只执行现有普通材料摘要。受管 Job 的产生与步骤绑定在同一事务，既有手工领取及后台扫描走同一权限围栏。输入输出类型与依赖以[样例](core/contracts/document-check.v1.json)为准。
3. **A3 Context P0 切片**。固定版本/摘要读取、可复核的检索计划和索引水位；在自制资料使用 PG 精确/全文/描述性一跳检索。采用受限的大文件流式摘录、原文/转换/摘要/元数据投影、测试 tokenizer 预算、可审计选集、prepared 快照及按项目读取。A 阶段没有新增模型外呼，实际调用 ledger 接缝在 B 启用，A 只验 prepared。B/C 继续承担多轮历史、跨会话私有摘要和真实供应商 tokenizer。
4. **A4 打通纵向流程与验证**。新功能经版本化发现开放；保留现有 17 页以及公开只读事件游标。仅为 Catalog 的 run 详情和 Inspector 的新快照增加最小组件，旧服务与功能关闭时仍可操作。真实 Go+PG+浏览器证明一次成功、一次拒绝/退回、API 兼容和重启续读，短批次报告和实际命令写到独立输出目录。

### Core-A 的源码接触面

| 现有入口／文件 | 预期改动及不能破坏的旧行为 |
|---|---|
| [schema.go](../internal/bootstrap/schema.go)、[v2 Job 约束](../internal/bootstrap/migrations/002_jobs_v2.sql)、[v5 授权约束](../internal/bootstrap/migrations/005b_agent_caps.sql) | 在 steps 列表追加 v6 及 checkSchema 的结构校验；旧迁移文件只作为依据。用新增的 v6 文件实现表与触发器。 |
| [catalog.go](../internal/catalog/catalog.go)、[access.go](../internal/platform/access.go) | Grant、Authorize 及成员行锁是权限接缝。新对象验证成员代次；保留项目事务审计和现行事件顺序。 |
| [queue.go](../internal/workflow/queue.go)、[transitions.go](../internal/workflow/transitions.go)、[scheduler.go](../internal/workflow/scheduler.go)、[workflow.go](../internal/workflow/workflow.go) | 复用入队、attempt、租约和 terminal 检查；在绑定 Job 上额外校验原主体。新增工作流定义与协调代码放在 workflow 模块内独立文件。旧无绑定 Job 的调度与返回保持兼容。 |
| [agentconfig.go](../internal/agentconfig/agentconfig.go)、[stream.go](../internal/artifact/stream.go)、[store.go](../internal/research/store.go)、[graph.go](../internal/server/graph.go) | 作为现有来源读取与语义依据。在拟新增 internal/contextmanager 实现编排与索引；抽取可共用固定读取接口时保持旧 Build、StreamTo、Review/Accept 和图边的行为。 |
| [server.go](../internal/server/server.go)、[discovery.go](../internal/server/discovery.go)、[context_contract.go](../internal/server/context_contract.go)、[main.go](../cmd/aegis/main.go) | 在新 Go 文件注册 workflow-definitions、workflow-runs、context-snapshots 路由，装配服务和特性状态；旧路由、错误及部署权限原样测试。 |
| [archive/index.tsx](../frontend/src/archive/index.tsx)、[api.ts](../frontend/src/api.ts)、[shared.tsx](../frontend/src/shared.tsx)、[events.ts](../frontend/src/events.ts) | 用独立子组件消费新增投影；继续复用现有查询、错误、事件和撤权处理。保留真实来源披露，界面不自行推导授权。 |
| [migration_v5.py](../integration/migration_v5.py)、[kernel_cases.py](../integration/kernel_cases.py)、[context_contract_v041.py](../integration/context_contract_v041.py)、[workbench_browser_v06.py](../integration/workbench_browser_v06.py) | 新增隔离的 Core-A 迁移、故障和浏览器用例，沿用旧夹具与短回归作为对照。禁止覆盖既有验收/测量归档。 |

**准入与交付边界**：Core-0 提交即可进入 Core-A 的独立设计评审和估算；本提交只冻结本轮工程建议。Core-A 达到 A1–A4 实测条件后才登记已实现切片。尚未实现的核心差距、专业能力主线、2 小时和 4 小时长稳及人工签收继续独立记录。

## Core-A.1 与 Core-B 交接

Core-A.1 的工程输入是 `c9d36ba`，检索策略冻结于 `0e68628`。先重放原始失败，再核验材料组出处、版本化图关系、独立盲测及 10,000 份材料的实际 HTTP 排程。Core-B 准入以 `VERIFICATION-CORE-A1.md` 中逐项结论为准。真实 tokenizer、动态预算、跨会话检索和历史压缩分别保留验收项，C04 保持开放。

本次历史排程达到遗漏门槛，独立盲测 G2 仍遗漏 51/150。Core-B 整体准入暂缓，后续优先验证固定版本相关性、无答案弃答与新手册族的检索覆盖；已冻结的数据继续用于回归。

## Core-A.2 与 Core-B

按[独立盲测、来源读取与准入结论](VERIFICATION-CORE-A2.md)推进。生产目录保留既有默认策略；C04 的真实模型 Tokenizer、跨会话、动态预算及历史压缩仍有独立实施与验收依赖。

## Core-A.3 与 Core-B 并行

RT-01/MF-01 的本次开发准入以固定来源接口为前提。自动检索的部署须单独通过 CX-01。双线完成后再以同库双向迁移、配对恢复、兼容性和授权证据评审 Core-C。 [架构决策](adr/0011-independent-document-tracks.md) · [Core-A.3 验收](VERIFICATION-CORE-A3.md) · [Core-B 验收](VERIFICATION-CORE-B.md)

## Core-C 的实施次序

C.0 将 Core-A.3 的准备记录与 Core-B 显式会话接通，基线及五条旧库路径见[联调验收](VERIFICATION-CORE-C0.md)。C.1 先做模型容量契约、真实计数与动态预算。C.2 在实际输入可复算后增加历史压缩、独立大输出与跨会话资料。C.3 在冻结的留出集上分别评测信息保留率、自动检索和生成答案正确性，同时复核 C01–C09 剩余需求。[实施顺序、数据依赖及分期门槛](core/CORE_C_IMPLEMENTATION_PLAN.md)

## ACR-01 架构复审

[公共契约修改与兼容迁移草案](adr/0013-research-profile-boundaries.md)列明工作流输入、模型返回、固定来源及实验结果的修改候选。原 Core-C 准入与实施次序继续有效。

## 已签批的 Core-R.1

[ADR 0013](adr/0013-research-profile-boundaries.md)批准公共契约的加法演进。固定本地实验的来源和复测先经工程验收，下一步协调 C.1 的快照与实际输入账本，待真实提交出现再安排交叉迁移。具名独立审阅、C.3 检索和回答质量验收另行保留。[本阶段准入结论](VERIFICATION-CORE-R1.md)

## Core-C.2 实施记录

已按 [Core-C 路线](core/CORE_C_IMPLEMENTATION_PLAN.md)完成普通资料的历史管理与私有重用切片。C.3 的输入应同时保留未压缩、压缩与实际回答，分开评估来源保留和答案正确性。[C.2 设计](core/CORE_C2_DESIGN.md) · [验收](VERIFICATION-CORE-C2.md)

## Core-C.3 决定

在固定 C.2 基线、G8 和同一文本模型上完成五组成对测量。当前版与历史版联查、弱相关阈值的错误拒绝、无答案时的资料选择和最终回答均有逐题证据。修正后应在新批次留出问题上重新冻结并评审，另保留已有三代失败集作回归。Core-C 综合质量未通过，Core-D 正式开发准入待定。[结果与条件](VERIFICATION-CORE-C3.md)

## Core-C 独立评测完成情况

120 道新留出题的离线自动选材已经完成。三种冻结策略均通过前五召回门槛，总体及中英文最终遗漏和无答案误选均未达标。完整固定资料 T0 输入预算已离线核对，模型生成质量仍待独立评估。维持生产实现冻结，结束局部修复周期。Core-D 正式准入暂缓，C01–C09、独立人工签收与延期长稳继续开放。[最终质量核查与依赖](CORE_C_FINAL_HOLDOUT_REVIEW.md)
