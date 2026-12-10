# 阶段 0 清单（二）：迁移处置表

范围：只登记与首批路径（提交材料 → 建立研究运行 → 读取资料 → 保存问题和判断 → 展示证据 → 导出报告）直接相关的接口、数据与实验配置。
不在本清单内：全仓库退役评估、阶段 2—4 的结构调整。

## 基线与受测版本

- 仓库：独立副本 `AEGIS-Architecture-Refactor`，分支 `dev/architecture-refactor`，HEAD `44df8f8f966e5b10f9af9002ffb622f09fde2d15`。
- 既有未提交改动（保留，本批不触碰）：`docs/benchmarks/v0.3.0/regression.txt`、`docs/benchmarks/v0.4.0/regression.txt`、`frontend/src/archive/index.tsx`，以及 7 个继承的未跟踪专业配置导入文件。
- 本批实际受测版本（逐文件哈希）：[verification-baseline.json](<../../work/verification-20261209/verification-baseline.json>)。
- 本批**没有** schema 修改或迁移；所有数据库验证都在一次性隔离集群上进行。

## 处置表

| 对象 / 接口 | 处置 | 依据 | 本批处理方式 | 可核验退出条件 |
|---|---|---|---|---|
| `POST /v1/projects/{p}/research-checks` | **保留**（有真实调用者） | 仓内 20 余个 integration 脚本直接调用（如 `specialist_deepseek.py:544`、`research_product_b053.py:59`、`http_response_research.py:422`、`question_context_evidence.py:235`、`specialist_live.py:340`）；前端无调用者 | 新委托入口与该路由共用同一 `exportcheck.Start` 与同一权威记录，无双写、无平行运行库 | ① 列出全部调用脚本并逐个改为调用新入口或标记为归档回归；② 用同一批历史 run id 验证旧记录仍可由 `GET /research-checks/{id}` 与 `review-brief` 读回；③ 确认新入口承担全部前端写入后停止旧路由写入；④ 在获得授权的删除批次中移除旧 POST 路由 |
| `POST /v1/projects/{p}/export-checks` | **保留不动** | 历史 counter / 固定工具路径，仍有回归脚本（`export_check_b03.py:207`、`context_state_live_a03.py:125` 等） | 本批不改 | 与上一行相同的四步；本批不启动 |
| 前端 TaskPage 模拟 Job | **保留 API，导航降级** | `frontend/src/archive/index.tsx:1991-2028` 明确是模拟调度 | 委托页与详情页不依赖它；本批未删除接口 | 确认真实调用者与回归依赖后再定 |
| 历史 profile / fixture 适配（`exportcheck/profile.go`、`context_a03.go` 历史分支） | **保留** | 仍有运行资产与回归路径 | 本批不迁移、不改写 | 阶段 2 职责拆分时按调用者逐项退出 |
| 研究运行、问题账本、会话与调用、执行、制品版本、图节点、Finding/复核/验收、审计 | **必须保留** | 首批路径的权威记录，见[数据所有权表](<phase0-data-ownership.md>) | 不迁移、不改写、不覆盖失败原件 | 无 |
| 数据库容量约束（`coreb_messages`、`coreb_invocations`、`fixed_context_snapshots`、`coreb_provider_dispatches`） | **本批不迁移** | 升级路径在 `44df8f8` 仍只校验对象与约束名，不校验数值定义（[schema.go:43-47](<../../internal/coreb/schema.go#L43-L47>)、[c31_schema.go:23-54](<../../internal/coreb/c31_schema.go#L23-L54>)）；历史验证件显示旧库曾以 16 为上限 | 派发前预检：实际约束低于源码常量或无法按规范形式读取时拒绝派发 | 后续批次做版本化迁移，需备份、副本验证与恢复演练 |
| 研究委托入口、预设、材料选择、预算视图 | **新增（加法）** | 方案要求服务端完成配置解析与版本固定，用户不手填底层编号；ADR-009 要求普通用户无需理解底层概念 | 只解析 owner 已预置对象并新建每次运行的对象，不提升权限 | 阶段 1 验收后评估是否替换 `research-checks` |
| `execution.FixtureProtocolSHA256` | **新增（加法）** | 委托入口需要把部署实际使用的协议文档绑定为固定构件 | 仅新增导出方法，不改既有行为 | 无（随入口保留） |
| `Plan.cost_budget` | **新增字段（加法）** | ADR-016 要求用户层面预算以总费用、运行时间、计算资源为主 | 记录用户配置的费用额度，不强制；界面区分配置、生效限制、计量与未实现 | 精确计量与结算机制在规范中仍属待定事项，需用户另行决议 |

## 数据库容量约束的验证范围

| 范围 | 状态 | 证据 |
|---|---|---|
| 一次性隔离新库（当前源码迁移） | **已验证**：四项约束与源码常量一致（200000 / 256 / 256 / 1049600），预设接口返回 `recognized=true, enforced=true` | [presets-editor.json](<../../work/verification-20261209/presets-editor.json>)、[db-capacity-check 记录](<../../work/verification-20261209/presets-editor.json>) |
| 旧库升级路径（版本已越过 3 的既有库） | **未修复、未验证**：源码仍不重写数值约束 | [schema.go](<../../internal/coreb/schema.go#L43-L47>)、[c31_schema.go](<../../internal/coreb/c31_schema.go#L23-L54>) |
| 用户业务数据库 | **未核实**：本批无连接凭证，未连接 | [check_coreb_constraints.py](<../../ops/check_coreb_constraints.py>) 可由持凭证者执行 |

## 已确认的十八项架构决策引用

本批实施与文档以用户确认的 ADR-001—018 为约束（来源：独立审查提供的《顶层产品与架构规范》）。与本批直接相关的引用：

- ADR-001 保留底座、实质调整；ADR-005 研究档案；ADR-006 分层知识与统一上下文；ADR-007 研究生命周期；ADR-008 权限控制与人工监督；ADR-009 前端产品形态；ADR-010 迁移与渐进替换；ADR-012 模型解耦；ADR-013 研究工作区域；ADR-015 三层交付；ADR-016 资源与费用管理。
- 本批**未**实施 ADR-003（Worker 协作）、ADR-004（共享黑板）、ADR-017（知识沉淀）、ADR-018（一致性机制）的新能力；ADR-002/011/014 的能力评价不在本批范围。

## 本批不退役的说明

当前没有足够证据批准删除任何核心模块或实验配置。退役需要同时核对静态调用者、外部 API 消费者、持久记录、旧版本读回与测试依赖；本批只登记候选（模拟 Job 入口、旧 profile 分支），不做删除。

## 未核实项

- 用户业务数据库的约束实际值、升级路径与历史证据读回。
- 仓库外是否存在 `research-checks` 调用者；本表只覆盖仓内可见调用者。
