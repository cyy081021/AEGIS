# 公共内核与 v0.6 Preview 需求追踪

## Core-C 收口最新状态

C01–C09 共九项保持开放。C01–C04、C08、C09 已有各自的限定工程证据，C05–C07 的历史切片按各自完整条件继续追踪。C04 的固定来源与运行时工程证据、自动检索质量结论分别维护。C09 的文档结果展示已补定向前端测试与构建证据。逐项最新状态、证据及关闭条件见 [Core-C 收口矩阵](CORE_C_CLOSURE_REVIEW.md)。

## Core-A 工程追踪

| 冻结项 | 实现入口 | 验收入口 | 剩余范围 |
|---|---|---|---|
| WF-01 / C01 | [运行命令](../internal/workflow/core_commands.go)、[协调器](../internal/workflow/core_runner.go)、[旧队列](../internal/workflow/queue.go) | [崩溃与汇合](../integration/core_a_acceptance.py)、[故障和门禁](../integration/workflow_core_a_cases.py)、[容量](../integration/workflow_core_a_benchmark.py) | 通用流程和步骤扩展持续开放 |
| CX-01 / C04 | [资料索引](../internal/bootstrap/migrations/006c_context.sql)、[检索与快照](../internal/contextmanager/context.go) | [格式题、预算、版本](../integration/context_core_a_cases.py)、[Blob 尾部损坏及撤权](../integration/core_a_acceptance.py)、[语料与基准](verification/core-a/) | 规模检索排程必要遗漏率、真实 tokenizer、跨会话动态检索、人工金标复核 |
| 共同基础 | [成员代次](../internal/platform/epoch.go)、[迁移校验](../internal/bootstrap/schema.go) | [真实旧库与两组恢复](../integration/migration_core_a.py) | 后续 schema 需重新验证同一套兼容条件 |
| C09 本轮页面 | [工作台组件](../frontend/src/CoreA.tsx) | [真实浏览器交互](../frontend/e2e/core-a.mjs) | 保留 Preview 阶段签收状态 |

详细分母、报错和执行环境见[验收报告](VERIFICATION-CORE-A.md)。


| 需求 | 对应实现与设计 | 验证入口 |
|---|---|---|
| 1 分支、基线和历史 | 基线 51a0142 → ff6c503，前端单独分支 | 验收报告列工程提交、历史记录差异与未签收项目 |
| 2 前端基础 | React、TypeScript、Vite、同源网关、共享读取与分页、中文桌面及小窗布局 | [运行与设计约定](../frontend/README.md)、[客户端测试](../frontend/src/core.test.ts)、[网关测试](../frontend/gateway.test.mjs) |
| 3 公共平台 17 页 | 每页映射真实接口或离线测量归档 | [覆盖矩阵](WORKBENCH_API.md)、[浏览器用例](../frontend/e2e/browser.mjs) |
| 4 双图与证据 | 按图类型、版本和项目读取，证据集合、具名复核及目标验收 | 实库来源与两类有向边、独立复核、目标验收、分页测量 |
| 5 会话与上下文 | 固定预设、模型与工具状态、来源披露、历史配置和草稿报告 | 实库内置档案会话、固定来源、草稿下载、与 Job / Finding 状态独立 |
| 6 工作流与未来领域 | 后端正式预设与描述项，前端规划条目 | 浏览器检查四个预设入口，未实现条目无启动动作 |
| 7 实时与授权 | 回环网关、项目隔离、会话 cookie、事件游标、缓存移除 | 真实身份、刷新、撤权、跨项目拒绝、断线恢复及网关单测 |
| 8 Core Completion | [目标](ARCHITECTURE_TARGET.md)、[当前](ARCHITECTURE_CURRENT.md)、[差距](ARCHITECTURE_GAP_ANALYSIS.md)、[补全计划](CORE_COMPLETION_PLAN.md)、本表、[技术债](TECHNICAL_DEBT.md) | C01–C09 保持开放，人工专业签收独立记录 |
| 9 工程验证 | [浏览器与数据库夹具](../integration/workbench_browser_v06.py)、[公共查询基准](../integration/public_query_benchmark_v06.py)、历版短回归 | 使用实际提交的输出，验收状态以[本版报告](VERIFICATION-v0.6-PREVIEW.md)为准 |
| 10 交付及双线准入 | 启动说明、截图、原始日志、版本路线图和本地提交 | [路线图](ROADMAP.md)，正式发布与前端工程准入分别决定 |
## Core-0 冻结追踪

状态仅为“设计已登记／实现待验收”。基线上的能力与工程证据保留于上表；以下编号用于未来测试结果、失败记录和人工复审的一对一追踪。

| 差距 | 专项规范 | 首次落地与仍须完成的部分 | 验收编号 |
|---|---|---|---|
| C01 Workflow | [工作流](core/WORKFLOW_ENGINE_DESIGN.md) | A 的普通文档 DAG、恢复及具名门；D 的通用步骤配置与恢复扩展 | WF-01 |
| C02 Runtime | [持续会话](core/AGENT_RUNTIME_DESIGN.md)、[提示](core/PROMPT_SYSTEM_DESIGN.md) | B 的消息及多次调用；D 继续连续交互、长时恢复 | RT-01、PR-01 |
| C03 Factory | [清单](core/AGENT_FACTORY_DESIGN.md)、[提示](core/PROMPT_SYSTEM_DESIGN.md) | B 的三角色复用、不可变实例装配及用户模板保护 | MF-01、PR-01 |
| C04 Context | [上下文 P0](core/CONTEXT_MANAGER_DESIGN.md) | A 的检索与 prepared 快照；B/C 的实际输入、历史摘要和跨会话治理 | CX-01、PR-01 |
| C05 Registry | [能力契约](core/CAPABILITY_SYSTEM_DESIGN.md) | C 的受信版本、依赖、资源与独立授权 | CAP-01 |
| C06 Skills | [来源与 Skill](core/CAPABILITY_SYSTEM_DESIGN.md) | C 的签名、分发、更新／撤回及兼容验证 | SK-01 |
| C07 MCP | [适配器](core/CAPABILITY_SYSTEM_DESIGN.md) | C 的只读适配器互操作、断线与清理 | MCP-01 |
| C08 Provider | [模型接口](core/MODEL_PROVIDER_DESIGN.md)、[提示](core/PROMPT_SYSTEM_DESIGN.md) | B 的 Mock 互操作；C 的真实参数和预算协商、质量评估 | MP-01、PR-01 |
| C09 工作台 | [17 页接入](core/FRONTEND_INTEGRATION_DESIGN.md) | A–C 小步接入，D 做部署、无障碍、容量、稳定性与用户验收 | UI-01 |

各编号的门槛、原始输出与独立恢复要求以[验收规范](core/CORE_ACCEPTANCE_SPEC.md)为准。新增路由、故障状态或字段含义需同步更新[ADR](adr/0007-core-completion-contracts.md)、专项规范、对应验收编号和前端矩阵。

## Core-A.1 补充追踪

| 需求 | 工程依据 | 核验口径 |
|---|---|---|
| C04 / CX-01 内容分组与排名 | `internal/contextmanager/grouped.go`、ADR 0009 | G0/G1/G2 同请求消融，原六题逐项回归。固定题与实际请求分别报告遗漏。 |
| C04 / 固定出处和隔离 | `007_context_quality.sql`、`internal/server/core_retrieval.go` | 同文材料的名称、ID 和摘要，固定版本邻居，旧快照重读与代次撤销。 |
| C04 / 独立泛化 | `docs/verification/core-a1/blind/` | 独立语料的实际引用、版本、区间与预算；保留无答案误命中及所有失败。 |
| C04 / Inspector | `frontend/src/CoreA.tsx`、`frontend/e2e/core-a.mjs` | 浏览器逐项查看名次、排序依据、同文出处、摘录和遗漏状态。 |

本切片的完成范围与剩余验收条件见 `VERIFICATION-CORE-A1.md`。真实 tokenizer、跨会话上下文、动态预算与历史压缩继续开放。

CX-01 的历史重复占位回归已验证。独立集 G2 Recall@5 为 66.00%，必要来源遗漏 34.00%，通用检索质量验收保留开放状态。

## C04 · Core-A.2 追踪

G2 失败复算对应 `integration/core_a2_diagnose.py`；语言与数字对照对应 `core_a2_history.py`；新手册族与来源覆盖对应 `core_a2_blind_eval.py`；本地 Embedding 和混合对应 `core_a2_semantic.py`；等量来源读取对应 `core_a2_read_perf.py`。C04 保持开放。[验收矩阵](VERIFICATION-CORE-A2.md)

## Core-A.3 与 Core-B 并行

C02/C03 用显式材料及普通多轮会话单独验收；C04 用封存手册族、固定/等价来源、版本适用性和无答案分母验收；C09 分别核查 Agent Console 与 Context Inspector。C01、C05–C08 仍按冻结的模块判据追踪。 [架构决策](adr/0011-independent-document-tracks.md) · [Core-A.3 验收](VERIFICATION-CORE-A3.md) · [Core-B 验收](VERIFICATION-CORE-B.md)

## Core-C.0 工程追踪

| 编号 | 本次证据 | 开放项 |
|---|---|---|
| C01 / WF-01 | 旧工作单元、工作流、崩溃恢复与人工门禁短回归 | 通用流程步骤扩展 |
| C02 / RT-01、C03 / MF-01 | [绑定事务](../internal/coreb/bindings.go)、[多轮与派发恢复](../integration/core_c0_joint.py) | 持续运行生命周期和完整 Factory 契约 |
| C04 / CX-01、PR-01 | [固定来源](../internal/contextmanager/fixed.go)、[真实模型实收](../integration/core_c0_model.py) | 容量、动态预算、摘要、跨会话与自动选材质量 |
| C05–C07 / CAP-01、SK-01、MCP-01 | 授权与受信适配器走原短回归，固定来源使用已有能力 | 完整能力依赖契约、Skills 生命周期、MCP 互操作 |
| C08 / MP-01 | 本机 Qwen 收到的消息、单条结构化答复、模型故障与撤权 | 供应商容量协商与多场景答案正确率 |
| C09 / UI | [固定摘录→调用记录的浏览器测试](../frontend/e2e/fixed-context.mjs) | 逐段 token、历史压缩前后及遗漏展示 |

C01–C09 均保持开放。本次迁移和测试的运行条件与结果见[阶段验收](VERIFICATION-CORE-C0.md)。

## ACR-01 架构复审

[ACR-01 研究目标追踪](reviews/acr-01/RESEARCH_OBJECTIVE_TRACEABILITY.md)将 C01–C09 映射到研究属性、实验出处与独立复核。各项现行验收状态沿用上表。

## Core-R.1 切片证据

C01 的新增实测范围为有序制品输入、绑定检查点及显式请求既有 Execution。C04 共用项目内版本和摘要校验，模型侧仍由原 Core-B 调用账本保管实际消息。C02、C03、C05–C09 延续原验收边界。六组公共契约的实现、设计冻结、历史兼容与人员签收状态分别见[本期报告](VERIFICATION-CORE-R1.md)。C01–C09 保持开放。

## Core-C.1 切片

C02/C03/C08 的新证据覆盖普通档案和固定实验结果两种 Profile 的实际派发与独立结果校验。C04/C09 的新证据覆盖原生模板、固定 Tokenizer、按部署窗口选择必要和可选来源、逐轮输入账本与 Inspector。C01、C05–C07 继续沿用既有工作流和授权。九项需求均开放；历史压缩、跨会话知识、自动选材及回答质量在后续独立验收。[本期报告](VERIFICATION-CORE-C1.md)

## Core-C.2 切片

C02/C04/C09 增加版本化历史摘要、双输入计数、私有跨会话授权、产物归档和恢复的工程证据。C04 的自动选材与实际回答正确性仍需 C.3 独立评测。C01–C09 继续开放。[C.2 验收报告](VERIFICATION-CORE-C2.md)

## Core-C.3 综合评测

| 需求 | 本轮增量证据 | 保留的缺口 |
| --- | --- | --- |
| C01 工作流 | 普通文档工作流、绑定、并发、崩溃和人工门禁短回归 | 通用多步骤和完整流程验收 |
| C02 会话运行时 | T0–T4 共 80 次真实最终派发，逐次保存回答和账本。撤权、取消、结果未知有短测 | 多场景持续会话质量 |
| C03 Factory | 五组固定同一模型、Profile 与部署契约以控制变量 | 更广的实例与供应商组合 |
| C04 上下文 | 实测 G8、精确输入账本、压缩原文恢复和最终选材 | 总体及中英文遗漏、跨版本比较、资料不足判别未通过 |
| C05 能力、C06 Skills、C07 MCP | 沿用已有能力与授权契约和历史短回归 | 各自完整依赖、生命周期与互操作验收 |
| C08 Provider | 原生计数、输出状态、引用有效性、结构和实际答对的事实分别复算 | 固定完整资料时的回答、近窗输出、其他部署对照 |
| C09 工作台 | 17 个页面、固定来源、会话和带权限的历史检查器真实浏览器回归 | 独立人员签收与更广工作台验收 |

C01–C09 保持开放。各项实测的适用范围、失败样本与准入结论见[综合验收](VERIFICATION-CORE-C3.md)。

## Core-C.3.1 普通文档修复

C04 新增结构化多版本范围、候选和选集独立记录、证据支持试验及零来源快照。C02/C08 新增独立文档结果版本，保留真实输入、原始输出及触发器权限。C09 的前端专门结果展示待验证。新留出集的必要来源遗漏、无答案资料误选、结构与答题质量未达准出门槛。C01–C09 保持开放。[验收](VERIFICATION-CORE-C3.1.md)

## Core-C 独立留出与最终质量核查

| 需求 | 本轮新证据 | 当前判定 |
| --- | --- | --- |
| C04 · CX-01/PR-01 | 120 个独立文档族，三组各 120 次 HTTP 搜索和快照。规范候选 Recall@5 均为 100%，G8 末端漏选 59/110，无答案误选 16/40。另两组同样未通过全部冻结门槛。来源身份、版本范围、快照字节、跨项目和预算异常均为 0。 | 开放。固定输入、预算、压缩与同项目授权沿用历史限定工程验收。自动选材和相关组合质量未通过。 |
| C08 · MP-01/PR-01 | 固定完整资料 T0 的 120 份公开输入已按固定模板和 Tokenizer 离线核对，保留每题摘要及预算。生成调用 0 次。 | 开放。新留出的模型答题、实际供应商接收与计量待独立实测。 |
| C01–C03、C05–C07、C09 | 各自沿用历史工程与兼容证据。本轮未开展新功能验收。 | 开放。完整接入边界及关闭条件见当前矩阵。 |

生产实现冻结，Core-C 综合质量维持未通过，Core-D 正式准入暂缓。独立人工签收和延期长稳继续开放。[最新完整矩阵](CORE_C_FINAL_HOLDOUT_REVIEW.md#能力与需求当前状态) · [留出协议](core/CORE_C_FINAL_HOLDOUT_PROTOCOL.md) · [逐题评测证据](verification/core-c-final-holdout/scored/per-question.json)

## Core-C 完整资料与按需补读实测

C04/C08 增加同题 A/B1 的 300 次官方真实回执。完整资料 A 的 76/80 可交付正确达到本批质量门槛，B1 的 36/80 未通过。64 道读取动作超出每次两句柄原契约，关联全部 60 个 B1 末端规范来源遗漏。实际内容、回执、费用和未验边界已归档。Core-C 综合质量仍未通过，Core-D 和 R.1 联合切片正式准入暂缓。C01–C09、自然人签收及延期长稳继续开放。[真实对照](CORE_C_FINAL_AB1_LIVE.md)

## B03 固定导出检查

| 需求 | 本次新证据 | 当前判定 |
| --- | --- | --- |
| C01 · Workflow | 同一行动绑定既有 WorkUnit、Workflow 运行及 R.1 Execution。成功执行后、观察登记前服务重启可沿原收据恢复。 | 有界合成导出检查工程通过，通用工作流范围仍开放。 |
| C02/C03 · Runtime 与 Factory | 同一 Core-B Conversation 复用固定 Manifest、记录行动与调用 revision，保留拒绝、无效输出、未知和重复提议。 | 本机真实模型组合质量见验收，C02/C03 继续开放。 |
| C04 · Context | 最新观察以固定来源及精确字节范围送入下一轮实际请求，发布只读版本化 A03 状态。 | 固定来源接线有证据。A03 投影联合试验和自动检索质量继续开放。 |
| C05/C06 · Capability 与 Skills | 模型请求含现有合成导出技能和固定已登记能力；程序独立校验授权代次及实际运行范围。 | 仅该受控切片。本阶段未引入新的 Skill 安装、MCP 或执行范围。 |
| C08/C09 · Provider 与工作台 | 复用已有 Provider 和账本，保存本机生成真实回执、精确输入及运行证据。 | 云端组合路径及 A03 展示待实测，保留历史独立验收。 |

见[B03 验收记录](VERIFICATION-B03-EXPORT-CHECK.md)及[A03 读取契约](core/B03_EXPORT_CHECK_CONTRACT.md)。C01–C09、Core-C 综合质量、Core-D 正式准入、自然人签收及延期长稳维持原状态。

## B04 固定研究行动与恢复

| 需求 | 新证据 | 当前判定 |
| --- | --- | --- |
| C01/C02 | 同一调度和 Core-B 记录承载导出与自制计数任务，固定 Profile 选择有限控制。 | 两种任务共享链路的工程验证通过。第二任务两次真实模型均在工具派发前结束，真实反馈质量仍开放。 |
| C03/C04 | 两种版本化结果 Profile、状态 v2、固定输入与输出来源对账。 | A04 可消费确定性夹具，投影联合与跨任务质量待验。 |
| C05/C06/C07 | 独立结构读取授权和固定计数器实际运行。 | 限定本地能力范围。通用注册、技能和 MCP 完整验收保持开放。 |
| C08/C09 | 原 Provider 账本保留真实模型回执，正式 API 提供新旧状态。 | 指定云配置的新 Profile 与 A04 工作台联合未验。 |

A03 旧库和 B04 新状态完成独立 PostgreSQL／Blob 恢复，unknown 与实际回执一致。Core-C、Core-D、专业签收和延期长稳按原门槛维护。[B04 验收](VERIFICATION-B04.md)

## C04 / C09 · A04 实验上下文

固定导出任务与自制计数器共享显式 `experiment-evidence@1`。真实执行成员、原始输出、Observation 和续轮输入完成账本复算。实测模型状态使用失败，资料正文覆盖、引用身份与模型正确使用分别追踪。仍开放自动选材、跨会话 unknown 续接、运行内目标修订和独立人工签收。复用原权威执行与研究状态。见 [A04 实际验收](VERIFICATION-CONTEXT-A04.md)。

## B05.3 联合验证

A05.1 和 B05.2 已在独立分支联合。固定研究草稿的 `request_evidence` 由既有状态机消费，账本与工作台可并排复核原行动标签及说明。人工确认后，两项固定工具取得真实收据，C04 已核对非空 stderr 经 v2 固定来源会话进入实际本地 Provider 请求。v3／2048 精简视图质量及该路径下的 stderr 投影继续开放。C09 继续区分结构接纳、研究状态、真实执行、人工确认及独立签收。[B05.3 联合核查](VERIFICATION-B05.3-JOINT.md) · [人工确认的产品验收](VERIFICATION-B05.3-OPERATOR.md)

## B06 公共产品路径

C04、C08 和 C09 在同一联合分支核对 A07 资料选择、A06 精简状态与输出原件、B05.3 正式结果及待复核投影。固定源会话与已授权历史分开组装。工作台复用现有运行、Invocation、执行及观察接口。B06 的工程、历史真实运行、单样本 Sol 判断和正式 Runtime 闭环分别登记。各 C 编号的剩余条件仍按冻结验收规范追踪。 [验收报告](VERIFICATION-B06.md) · [状态与差距矩阵](B06_PUBLIC_CORE_MATRIX.md)

## B09 联合验收与 AUD-002

Schema v11 通过 v10 历史库停写升级、DDL 回滚、旧服务启动围栏及 PostgreSQL／Blob 独立配对恢复。固定的共同验收分支为 `dev/b09-v11-joint-accepted`，提交 `17b2e35a5cd096393ecb3c4b0ed74e07a895a794`。[联合验收与证据](VERIFICATION-B09-JOINT.md)

C01–C09 的新证据、缺口、责任方和后续验收条件见 [B09 公共支持及差距矩阵](B09_PUBLIC_CORE_MATRIX.md)。[AUD-002 审查](reviews/aud-002/B09_ARCHITECTURE_AUDIT.md)记录公共契约与阶段形状，[限制台账](core/PUBLIC_LIMITS_REGISTER.md)登记作用域与复核责任。Track-C02 负责独立 RT-01，须证明类型化模型步骤和结果实际被下游消费。Core-C 综合质量、Core-D 正式准入、专业签收及延期长稳由各自验收记录继续追踪。[B09 阶段验收](VERIFICATION-B09.md)

## B10 公共组件实际使用与 AUD-003

C03、C05–C08 已新增固定组件装配复建、独立授权的签名原件实际分析、本地模型与双云协议证据。C09 的现有 v3 工作台权限在浏览器以公共读取、私有读取和写入负例分别验证。v4 与新的 Schema 按 Track-C02 正式接口及实际联合运行单独验收。每项余缺及责任见 [B10 公共条款表](B10_PUBLIC_CORE_MATRIX.md) 和 [AUD-002／003 回执](VERIFICATION-B10.md)。[公共限制登记](core/PUBLIC_LIMITS_REGISTER.md) 保留历史编号及语义映射。

Schema v12 联合工程验证了 v11 升级、有效尝试、流程内真实本地分析、后继消费、v4 工作台和配对恢复。C01/C02/C09 的限定证据与其余完整验收条款分列。[联合报告](VERIFICATION-B10-JOINT.md)
