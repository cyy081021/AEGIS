# 架构、职责与完成度

## 从任务到证据

1. 项目、成员和成员代次确定谁可以访问。目标和材料固定版本，能力、模型或签名资料消费分别核验当次 grant。撤权再授权会得到新的代次。
2. Factory 按组件和依赖版本装配不可变 Manifest，钉住 Profile、Prompt、结果 Schema、Provider 协议和部署设置。运行时按当前授权和部署复核。装配成功仅证明该组合可被描述和复建。
3. Context 准备候选、选集、快照和固定来源。消息装配后，按模型、模板、预算登记实际发送的字节及摘要。可见来源名、已准备快照和模型实收是独立证据。
4. Conversation 维护会话与修订。Invocation 记录一次模型请求、出站检查点、回执、用量和业务校验。结果是否可供下一步使用由版本化发布契约决定。
5. Workflow 管理定义、Run、Step、Attempt、Checkpoint 与具名门禁。既有 Scheduler 管理 WorkUnit。独立授权的 Execution 绑定固定输入和输出成员，将实际进程结果写入 Artifact／Blob。收据和进程退出码说明执行情况，属性满足与否须由证据支持。
6. Observation、Evidence、具名版本化 Finding、Review、Acceptance 各有身份。候选 Finding 须经独立流程确认。项目工作台通过 Gateway 读取权威服务端对象；同一页面中显示的对象也须有记录才能认定存在持久关系。

| 权威范围 | 当前代码入口 | 交接职责与关键文档 |
| --- | --- | --- |
| 装配、启动、身份、基础迁移 | `cmd/aegis/main.go`、`internal/bootstrap/schema.go`、`internal/bootstrap/migrations/`、`internal/platform/`、`internal/server/` | 共享边界按对应契约负责人修改。迁移由一个负责人分配序号。API、权限过滤和事务在服务端生效 |
| 组件／能力／签名资料／MCP | `internal/componentgraph/`、`internal/agentconfig/`、`internal/agentcap/`、`internal/coreb/assembly.go` | B 线。冻结设计 `docs/core/AGENT_FACTORY_DESIGN.md`、`COMPONENT_TRUST_B07.md`、`COMPONENT_USE_B10.md`、`TRUSTED_PROTOCOLS_B08.md` |
| 模型、协议、容量、Prompt | `internal/agentruntime/`、`internal/modelcapacity/`、`internal/coreb/dispatch_contract.go`、`internal/coreb/provider_ledger.go` | B 线维护 Provider／部署。Track-C 维护调用生命周期。见 `docs/core/PROVIDER_RUNTIME_B01_CONTRACT.md`、`PROMPT_SYSTEM_DESIGN.md` |
| Context 与消息内容 | `internal/contextmanager/`、`internal/coreb/input.go`、`internal/coreb/history*.go`、`internal/coreb/progressive_read.go`、`frontend/src/ExperimentEvidence.tsx` | A 线负责来源身份、实际输入和历史投影。见 `docs/core/COMPOSABLE_RESEARCH_CONTEXT_HANDOFF.md`、`CONTEXT_CAPABILITY_MATRIX_A09.md` |
| 会话、调用、发布、恢复 | `internal/coreb/`，尤其 `admission.go`、`invoke.go`、`result_use_capture.go`、`result_use_settle.go` | Track-C 对运行态负责。签名结果从接纳、派发、T1 原件保全到 T2 当前发布判定可分别对账；普通来源沿用原契约 |
| Workflow 与受限运行 | `internal/workflow/`、`internal/exportcheck/`、`internal/server/export_checks.go` | Track-C。v4 的权威类型、分支及私有激活见 `docs/core/WORKFLOW_V4_API.md`、`WORKFLOW_V4_RECOVERY_API.md`。旧研究运行另有 `B03_EXPORT_CHECK_CONTRACT.md`、`B04_RESEARCH_ACTION_CONTRACT.md` |
| 项目、制品、双图和实验出处 | `internal/catalog/`、`internal/artifact/`、`internal/execution/`、`internal/research/`、`ops/blob_backup.py` | 保留输入输出成员、字节范围、原始摘要、表示类别、相应版本和审计。见 `docs/DOMAIN_MODEL.md`、`ARTIFACTS.md`、`GRAPHS.md`、`docs/core/CORE_R1_CONTRACTS.md` |
| 用户界面与私有读取 | `frontend/src/ResearchWorkbench.tsx`、`ResearchReviewReads.tsx`、`ExperimentEvidence.tsx`、`frontend/gateway.mjs` | B 线维护工作台与 Gateway。A 线维护证据内容展示，Track-C 提供 `internal/exportcheck/workbench.go` 权威结果。操作身份、会话更替和缓存须一起验证 |

## 工作台的正式读取契约

现有工作台路由 `#/research-workbench` 提供固定运行、研究依据与复核入口。两个新 HTTP 接口共用 `AEGIS_EXPORT_CHECK`，服务端项目角色最低 `editor`；运行限发起者和相同有效成员代次。

- `GET /v1/projects/{project}/research-checks?after=&limit=` 按 ID 升序分页，返回运行 ID、目标与版本、修订、状态、原因和下一游标。
- `GET /v1/projects/{project}/research-checks/{check}/review-brief` 返回运行及可空草稿。仅在有匹配的已受理结果、固定来源、会话修订及适用终态时给出草稿；证据不足返回 `draft:null`，修订失配返回 409 `review_draft_mismatch`。另一编辑者直读返回 404，项目只读成员访问列表返回 403。
- 草稿含来源 Invocation、快照、结果 Schema、陈述、适用条件、未决事项、停止依据、引用序号和有界原件预览。Gateway 对私有响应使用 `private, no-store`，在缓冲响应送到浏览器前重验原 Web 会话。只读访问新增派发和 Execution 均为零。
- 固定运行目前有历史导出器与计数器版本。正式研究结论以独立 Review／Acceptance 为准。更换 Profile 时必须复核实际 Runtime 和 Provider 支持矩阵。完整字段见 `docs/core/TRACK_C_RESEARCH_WORKBENCH.md`。

## C01–C09 验收地图

各行都保留原未完成条款。基础规范为 `docs/core/CORE_ACCEPTANCE_SPEC.md`，B11 历史矩阵为 `docs/B11_PUBLIC_CORE_MATRIX.md`。以下把后续证据增量记到对应条款。

| 条款 | 已有实证 | 剩余依赖、负责方及判断标准 |
| --- | --- | --- |
| C01 · WF-01／WF-02 | 历史 v1–v3 可读；v4 类型化步骤、固定输入、有限选路、具名门禁和检查点 | Track-C。更多组合或跨事务步骤须以幂等、失败恢复、授权竞争与 API 兼容的实际证据验收 |
| C02 · RT-01／AUD002-RT | 持久会话、独立 Invocation、v4 普通资料分析与后继消费、未知结果恢复；固定导出任务有有界实测 | Track-C。原 27 项完整、3 项部分按原分母保留。第二种任务的完整真实模型反馈和通用研究编排仍待验 |
| C03 · MF-01 | 依赖解析、循环及冲突拒绝、固定配置、历史 Manifest 复建 | B 线。更广的生产版本组合、代表性依赖图及并发装配需另取证 |
| C04 · CX-01 | 真实 Tokenizer、固定来源、容量守卫、历史压缩、授权复用、渐进读取及证据投影有专项记录 | A 线／Track-C。自动检索按语言、版本、无答案及最终事实覆盖的冻结门槛仍开放 |
| C05 · CAP-01 | 能力注册、健康、固定适配、版本与独立授权已有局部证明 | B 线。异构实现、健康过期与依赖变化的生产组合待具体验收 |
| C06 · SK-01 | 本机信任锚、非执行型签名资料治理、两版只读使用；Quartz 的 C 组实际送达并合法消费 | B 线。通用 Skills、外部分发信任链、完整更新生命周期、方法指导和跨项目适用性仍开放 |
| C07 · MCP-01 | 已登记、受信的本机只读 stdio 协议及异常、资源回收有工程记录 | B 线。新增受信适配或传输按各自协议、授权、回执与资源边界验收 |
| C08 · MP-01 | 本机和已固定的云 Provider 有各自协议、Schema、真实回执与用量记录；部分组合明确拒绝 | B 线。新部署的五个层次分别核验，依次是配置、协议、结果契约、供应商实收、任务质量。云端不支持的 `document-feedback` 组合保留其兼容性拒绝。原生工具互操作及所有部署质量均未普遍验收 |
| C09 · UI-01 | 历史 17 页与 v4 恢复有 Chromium 证据；新研究工作台在冻结普通档案和计数读路径完成浏览器验收 | B 线／Track-C。项目通用创建和组合启动、生产身份、跨浏览器、完整无障碍及规模仍需验证 |

PR-01 是横跨 Runtime、Factory、Context、Provider 的 Prompt 契约。历史快照解释依赖原版 Prompt、结果 Schema 和校验器。文档评测 `document-judgment@2` 属于离线评分；生产 `document-review@1` 保留四种状态与 500 Unicode 码点限制。

## 不变量与阶段范围

- 账号在项目中可见、能力已签名、健康检查成功、配置装配兼容、当前调用取得 grant，各有对应的单独判断。缓存、读取预览、历史恢复同样须守住私有数据边界。
- `input_rejected`、`invalid_output`、`refused`、取消和传输后的 `unknown` 应按实际路径登记。已越过派发检查点而结果未知时，恢复须保留原尝试；收到真实回执和当前能否发布分别处理。签名直连的资格失效参见 v14 专项报告。
- `LIM-18` 约束当前 Workflow v4 首批 `archive-draft@1`、v2 Manifest 和既有部署组合。研究运行中的既有 Profile 有各自的运行契约。固定样本、当前模型、资源窗口与页面 16 KiB 预览上限均注明适用范围。
- 原始架构与 Profile 的边界来自 `docs/adr/0007-core-completion-contracts.md`、`docs/adr/0013-research-profile-boundaries.md` 和 `docs/reviews/acr-01/`。变更共享持久化、发布或授权时，应给出旧版本、旧记录、失败事务及恢复的兼容影响。
- Core-C 综合质量未通过；Core-D 正式准入暂缓。正式环境仍按 Schema v12 管理；v14 是隔离联合工程版本。独立自然人签收、延期 2 小时与 4 小时长稳仍有独立的准入和证据。

历史规划、当前源树和晚期验收应同时读取。原 `README.md`、`frontend/README.md` 的 Preview／schema 5 叙述属于早期版本；当前二进制接受的 Schema 由 `internal/bootstrap/schema.go` 及启动检查确定。
