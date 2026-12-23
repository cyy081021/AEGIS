# AEGIS 本地测试说明与执行记录（2026-12-23）

## 1. 这份记录解决什么问题

这是本地测试的总入口，覆盖源码清单、工程检查、前端、数据库/API、上下文、生命周期、历史验收、真实模型批次、数据集评分、首次失败、复测及未核实项。**它是一份证据盘点，不是“最新版本全量测试通过”的声明。**

本次只整理文档、核对文件/日志/摘要和提交文档。没有重新执行产品测试，没有启动目标服务，没有追加模型调用，没有改写原始失败或旧评分。

- [逐文件测试目录](LOCAL_TEST_CATALOG_2026-12-23.md)：所有识别到的本地测试源码及版本差异。
- [机器可读清单](local-test-inventory-20261223.json)：479 个源码文件条目、5,829 个报告/日志/回执等文件条目、33 个本地归档根目录和近期批次摘要。
- [历史测试地图](TEST-MAP.md)、[历史集成索引](INTEGRATION-INDEX.md)、[历史测试建设记录](VERIFICATION-TEST-INFRA.md)、[历史索引独立复核](INDEX-AUDIT.md)：保留当时的范围与首次失败，不能视为当前快照结论。

### 1.1 版本与盘点边界

| 对象 | 本次固定值 | 解释 |
|---|---|---|
| 本地开发分支 | `dev/architecture-refactor` | 产品代码由原开发工作区维护 |
| 本地开发 HEAD | `54e95aa4b32167e549fd8de3e7981422507a3e3b` | 盘点时还有本地修改和未跟踪文件，不是干净快照 |
| 文档提交前 main | `b4ae53057d9991e7249c415d453a1ef46029d851` | 本次从这个 main 建独立工作树，仅提交说明文件 |
| 本次新增验证 | 文档结构、清单计数、文件摘要、链接和提交范围检查 | 不代替 Go、浏览器、数据库或真实模型复测 |

本地还有 `internal/exportcheck/material_query.go` 修改，以及未跟踪的 VaultGrid 驱动与夹具、既有外部日志。这些文件没有随文档提交。清单为每个测试源码记录 `present_on_main_baseline` 和 `same_bytes_as_main_baseline`：路径存在与内容相同是两回事。

盘点覆盖指定开发检出的已跟踪测试和相关报告、其 `work/` 目录，以及当前工作目录下 33 个 AEGIS 归档目录。归档定位按明确的报告、日志、退出码和结果文件名进行；排除了依赖、源码副本、数据库和构建目录。清单写明规则及排除目录。**未声称扫描整台电脑、云端、仅在 WSL 内的目录或每个其他检出；任意命名的未识别材料可能不在清单中。**

`modified_utc` 只是文件修改时间，不当作执行时间。SHA-256 证明本次读到的文件字节身份，不自动证明报告真实、数据完整或测试通过。不同路径下的同内容副本仍分别登记，因此文件条目数不是独立测试次数。

### 1.2 结论强度

| 标记 | 本报告中的含义 |
|---|---|
| 原件支持 | 找到了对应输出、收据或退出码；仅支持记录中明确写出的版本和范围 |
| 日志支持、版本/退出码不全 | 能看到实际输出，但受测提交、独立退出码等缺件，不补造这些信息 |
| 报告声明 | 实施报告写了通过，尚未定位同批原始输出 |
| 文件存在，执行未核实 | 只确认源码或归档存在，没有将其判为通过 |
| 首次失败 / 复测通过 | 两次运行分别记录，后者不覆盖前者 |
| SKIP / 未运行 / 未验证 | 不算 PASS；普通测试命令也可能没有选中带标签的文件 |

## 2. 测试源码覆盖范围

| 类型 | 已跟踪 | 本地未跟踪 | 总数 | 不应怎样理解 |
|---|---:|---:|---:|---|
| Go `_test.go` | 154 | 1 | 155 | 文件数不等于测试用例数或通过数 |
| 前端 `test/spec` 文件 | 23 | 0 | 23 | 包含 Gateway；不能替代真实浏览器验收 |
| 集成 Python / Shell | 300 | 1 | 301 | 包含辅助、评分和夹具，不是 301 项独立验收 |
| 合计 | 477 | 2 | 479 | 没有给这 479 项统一盖 PASS |

### 2.1 Go：模块、目的与边界

| 包目录 | 文件数 | 主要检查内容 |
|---|---:|---|
| `integration` | 3 | 带标签的跨包、事务与审计检查 |
| `internal/agentcap` | 4 | 能力标识、会话、协议帧与信任 |
| `internal/agentconfig` | 2 | 配置、目录与快照 |
| `internal/agentruntime` | 19 | Provider、协议、结果格式与拒绝分类 |
| `internal/artifact` | 1 | 制品流与字节完整性 |
| `internal/bootstrap` | 1 | 迁移文件与版本结构 |
| `internal/catalog` | 1 | 材料和成员输入边界 |
| `internal/checktool` | 1 | 本地校验器与取消收敛 |
| `internal/componentgraph` | 1 | 组件依赖图 |
| `internal/contextmanager` | 10 | 固定来源、上下文投影与紧凑视图 |
| `internal/coreb` | 27 | 消息、计量、历史、回执与调用生命周期 |
| `internal/execution` | 1 | 执行接口契约 |
| `internal/exportcheck` | 54 | 委托、问题、引用、成果、黑板与恢复契约 |
| `internal/modelcapacity` | 2 | 容量和 Token 计量 |
| `internal/platform` | 1 | 权限与错误类型 |
| `internal/question` | 6 | 问题账本、证据及更正 |
| `internal/r1fixture` | 7 | 受控夹具、声明与回执 |
| `internal/research` | 5 | 成果、修订、证据关系与图 |
| `internal/server` | 3 | 查询、分页与 Context 接口 |
| `internal/workflow` | 5 | 工作单元、调度与围栏 |
| `labs/vaultgrid/internal/handlers` | 1 | 本地未跟踪夹具的处理器检查；本次未发布其代码 |

单测主要验证确定性规则与接口。数据库事务、实际权限代次、审计回滚、调用未知结果、重启、真实进程取消和浏览器交互，需要对应集成记录，不能由 `go test` 的 `ok` 推导全部成立。

以下 13 个文件有显式构建条件。其中 11 个带 `integration`，不会被普通无标签命令覆盖；2 个受 Linux/架构条件限制。历史上已有“命令返回 ok，但目标文件未被选中”的误判，本次明确保留这条边界。

| 文件 | 显式条件 |
|---|---|
| `integration/audit_test.go` | `integration` |
| `integration/execution_test.go` | `integration` |
| `integration/r1_research_lineage_test.go` | `integration` |
| `internal/checktool/checktool_test.go` | `linux` |
| `internal/coreb/dispatch_trace_integration_test.go` | `integration` |
| `internal/coreb/provider_ledger_integration_test.go` | `integration` |
| `internal/coreb/result_use_integration_test.go` | `integration` |
| `internal/exportcheck/accepted_expiry_integration_test.go` | `integration` |
| `internal/exportcheck/question_store_integration_test.go` | `integration` |
| `internal/exportcheck/supplemental_check_integration_test.go` | `integration` |
| `internal/r1fixture/fixture_test.go` | `linux && amd64` |
| `internal/research/agent_finding_revision_integration_test.go` | `integration` |
| `internal/workflow/core_fence_integration_test.go` | `integration` |

### 2.2 前端：各类检查分别说明

| 检查 | 检查内容 | 不覆盖 |
|---|---|---|
| TypeScript 类型检查 | 前端类型及接口使用是否能编译 | 后端行为、浏览器交互 |
| ESLint | 静态规范与部分代码问题 | 功能正确性 |
| Vitest | 组件、读取、状态、引用和展示的受控测试 | 完整真实后端和真实浏览器 |
| Node Gateway 测试 | 网关代理和访问处理的测试 | 所有部署网络行为 |
| 生产 build | 类型与生产资源构建 | 端到端成功 |
| 真实浏览器验收 | 页面操作、导航、状态和后端实际结果 | 未执行的页面/身份/异常路径 |

当前目录含委托、源码选择、材料预览、渐进读取、上下文计量/压缩、研究活动/黑板/复核、报告、运行状态、配置归档和 Gateway 测试。逐文件列在目录中。现有 package scripts 将 Vitest 和 Gateway 串联；报告若只给 Vitest 数字，不能自动认定 Gateway 也执行。

### 2.3 集成入口按职责组织

| 类别 | 文件数 | 目的与限制 |
|---|---:|---|
| 浏览器与工作台 | 17 | 页面导航、读取与控件状态；真实浏览器、后端和身份配置需单独满足。 |
| 夹具与夹具自身检查 | 14 | 固定数据、合成环境、准备和自检助手；不等同独立产品验收。 |
| 短套件与入口接线 | 8 | 串联历史子套件、开关、失败传播、报告生成及前端读取回归。 |
| 上下文、文档与计量 | 126 | 来源选择、固定交付、历史与压缩、Token/容量、文档反馈及相关评分助手。 |
| 数据库迁移与恢复 | 15 | 历史 schema、DDL、旧数据读取、配对恢复；需要隔离数据库。 |
| Runtime、Provider 与 Factory | 13 | 配置、模型协议、回执、代次与运行生命周期；不同入口可能使用模拟或真实 Provider。 |
| 评估驱动与评分 | 9 | 已有 Phase 与数据集评估入口、汇总评分；文件存在不能证明模型质量。 |
| 性能与长稳 | 9 | 基准、吞吐、耗时及长时运行；需明确环境、负载和完整持续时间。 |
| 委托、源码与协作 | 10 | 普通委托、来源归档、分工及恢复的工程路径；实际自主贡献另行评价。 |
| 研究数据契约与恢复 | 29 | 问题、证据、成果、引用、纠正与恢复的既有检查；不以状态接纳等同结论成立。 |
| 授权、工作流与组件 | 32 | 声明、组件信任、权限代次、持久化工作单元及历史兼容。 |
| 平台、制品及通用助手 | 19 | 基础 API、Blob、图、校验器与报告辅助；具体入口边界以历史文档为准。 |

各入口的具体依赖与历史记录沿用旧集成索引，本次不重写现有执行方式。真实 Provider、浏览器、数据库、容器和纯评分助手应分别计数；离线评分完成不等于又执行了一次研究。

## 3. 工程与前端已有执行记录

### 3.1 2026-12-23：最新工程报告的证据强度

入口：[Phase 1–5 报告](../benchmarks/phase1-5-redteam-verification-20261223.md)。本地该报告最后修改提交为 `162ccb0`；其工程表没有固定独立受测 SHA，不能直接继承给当前 `54e95aa` 工作树。

| 报告中的检查 | 报告结果 | 本次可确认的事实 |
|---|---|---|
| 全仓 Go vet | PASS | 仅报告声明；已查位置未定位同批原始命令输出/退出码 |
| 全仓 Go race | 19/19 包 PASS | 仅报告声明，不能把包数当作单测用例数 |
| Phase 1 primitives | PASS | 脚本存在；同批运行原件未定位 |
| Phase 2 blackboard / graph | PASS | 同上 |
| Phase 3 parallel | PASS | 同上 |
| Phase 4 mission / verifier | PASS | 同上 |
| Phase 5 deterministic evaluation | PASS | 同上；不等于真实模型质量通过 |
| Worker recovery / reasoning | PASS | 同上 |
| 同批前端检查 | 未列入该工程表 | 不借其他日期的前端项数代替 |

查过本地 `work/`、仓库报告、前端结果目录及外部 Phase5 归档；该外部目录的 `service.log` 是各运行的服务日志，不能充当以上整个工程套件的输出。当前检出没有 `frontend/test-results/`。这里的“未定位”不是声称历史上从未运行。

### 3.2 2026-12-21：普通委托与协作工程检查

仓库入口：[源码协作交付](../refactor/source-team-commission-20261221.md)、[协作交付](../refactor/team-collaboration-20261221.md)、[源码委托交付](../refactor/source-commission-20261221.md)。本机原件根目录：`AEGIS-协作回路-20261221` 和 `AEGIS-源码委托切片-20261221`。

| 检查 | 原件 | 核查结果与限制 |
|---|---|---|
| 全仓 race | `go-race-after-team-mode.log` | 19 条有耗时的包 `ok`；缺独立受测提交收据 |
| 普通 Go | `full-go-after-team-mode.log`、`go-checks-per-role.log` | 有通过输出，部分结果为缓存 |
| vet | 报告与组合检查日志 | 缺单独数字退出码，不冒充独立完整回执 |
| 最后分角色 Vitest | `frontend-per-role.log` | 21 个测试文件、152 项通过 |
| 较早前端快照 | `frontend-after-team-mode.log`、`frontend-blackboard.log` | 分别 151 和 147 项；不是同一次结果，不相加 |
| 生产构建 | `frontend-build-per-role.log` | 明确构建完成 |
| TypeScript / ESLint | 同期报告 | 报告声明；未单独绑定原始退出码 |
| 四项确定性集成 | `source-team-roles-integration-2.log`、`regressions-per-role.log` | source-team、source-commission、commission-start、team-collaboration 输出支持 PASS |
| 同批 Gateway | 未找到独立原件 | 未核实，不用其他时期 6/6 代替 |

相关档案关联该时期代码切片和 `d33b25c` 附近开发，但缺能一一绑定每条工程命令的源码快照收据。因此没有把这些日志写成最新 HEAD 全量通过。

### 3.3 2026-12-09：阶段 0–1 首次验收与修复复验

入口：[阶段 0–1 修复再交付报告](../refactor/phase01-fix-redelivery-report.md)。原件分属外部 `AEGIS-阶段01独立验收-20261209`、`AEGIS-阶段01复验-20261209` 及开发检出 `work/verification-20261209/`。后者被本地 Git 排除规则忽略，不能假定克隆仓库就能取得。

| 阶段 / 检查 | 实际结果 | 解释 |
|---|---|---|
| 更早独立验收：定向 race | 首次 exit 1 | 失败原件保留 |
| 更早独立验收：干净 HEAD 定向复现 | exit 1 | 不能归咎于之后的文档改动 |
| 更早独立验收：WSL Vitest / build | exit 1 | 与 Windows 依赖平台不匹配的失败独立保留 |
| Windows 补测 | Vitest 43/43、Gateway 6/6、build exit 0 | 只能证明对应 Windows 环境 |
| 修复复验 vet / 三包 race | 退出 0 | 有日志和命令收据 |
| 修复复验全仓普通 Go 首次 | exit 1，`TestAuthzMatrixReportsIdenticalResponses` | 这是首次结果，不删掉 |
| 定向与全仓复测 | 定向三次各 exit 0，后续全仓 exit 0 | `r1fixture-repeat.log` 保留；全仓输出只有尾部，完整性应注明 |
| 修复复验前端 | 类型检查 exit 0、Vitest 43/43、Gateway 6/6 | 当时版本结果 |
| Chrome 交互 | 24 项、failed=[]、页面错误 0 | `browser-results.json`；真实浏览器与后端 |
| API/工程汇总 | 56/57 | 唯一 false 是首次全仓 Go 命令，不能写成 57/57 |

该复验以 `44df8f8` 加有摘要记录的本地差异为基线，不描述成纯净提交。浏览器通过不自动代表暂停、硬费用预算、动态研究或其他未实现功能已完成，具体范围仍以原验收报告为准。

### 3.4 更早版本与恢复回归

| 记录入口 | 已定位内容 | 保留的限制 |
|---|---|---|
| [final-engineering-checks-001](../verification/codex-specialist/final-engineering-checks-001/README.md) | `9b12c2b` 的 race 19 个包通过；check-summary 记退出 0 | vet 退出 0 来源是执行摘要；不是当前 HEAD |
| [capacity-engineering-001](../verification/codex-specialist/capacity-engineering-001/README.md) | 历史短套件日志末尾 PASS，同时明确 research suites SKIP | SKIP 不能记为研究套件通过 |
| [finding-v2-ui-001](../verification/codex-specialist/finding-v2-ui-001/README.md) | 类型检查、Vitest 27/27、Gateway 6/6 输出 | README 明示无独立数字退出码 |
| [v0.3 回归原件](../benchmarks/v0.3.0/regression.txt)、[v0.4 回归原件](../benchmarks/v0.4.0/regression.txt) | 对应发布线的工程短回归输出 | 只说明各自版本与依赖环境 |
| [旧测试建设记录](VERIFICATION-TEST-INFRA.md) | 初始 Go 断言失败、迁移版本断言失败、最终短回归与前端记录 | [独立索引复核](INDEX-AUDIT.md) 当时无法取得部分提交和 ZIP；不能忽略这项缺件 |
| v0.4 长稳档案 | 仓库有 stopped/stop 与中间采样文件 | 中止记录不等于完成计划的长稳时长 |

## 4. 近期真实模型批次：运行状态与研究质量分开

以下只读保存的结果、运行状态和费用元数据，不重放请求、不追加模型调用。`finished` 代表运行终态；不少原结果还明确标为 `NOT_ASSESSED`。Finding 数量和模型内部 verifier 标签均不等于独立专业复核。

归档来自 `AEGIS-Phase5-Evals`、`AEGIS-WordPress-盲测验收-20261222`、`AEGIS-协作回路实测-20261222`、`AEGIS-WordPress-动静实测-20261222`。完整根目录与结果文件摘要见 JSON。工具次数为原汇总字段，可能包含最终超时的执行；不能全部写成成功实验。费用是原回执用量估算，不是核实账单。

| 批次 | 运行终态 / 原因 | 实际发送数 | 记录工具次数 | 委派 returned / 总数 | Finding 数 | 估算元 | 源码身份 |
|---|---|---:|---:|---|---:|---:|---|
| `axis2-vaultgrid-go-live-01` | finished / `model_finished` | 42 | — | 见下文独立核查 | 2 | 2.161100 | 未定位版本收据 |
| `axis2-wp715-hardened-01` | blocked / `invocation_invalid_output` | 37 | 17 | 5/7 | 1 | 2.035767 | 6a36281（tracked diff 0） |
| `axis2-wp715-kernel-hardened-01` | unknown / `invocation_unknown` | 19 | 13 | 0/3 | 0 | 未知 | 88ff238 + 本地差异 |
| `axis2-wp715-kernel-hardened-02` | finished / `model_finished` | 56 | 18 | 6/15 | 3 | 3.220455 | 跳过版本冻结 |
| `live-wp715-fixture-01` | blocked / `control_arguments_unsupported` | 21 | 10 | 2/3 | 0 | 1.872310 | 31cf429（tracked diff 0） |
| `live-wp715-fixture-02` | blocked / `specialist_admission` | 12 | 3 | 1/2 | 0 | 0.459517 | 5aa3d8f（tracked diff 0） |
| `live-wp715-fixture-03` | blocked / `invocation_input_rejected` | 24 | 9 | 4/4 | 1 | 2.145126 | 71348cb（tracked diff 0） |
| `live-wp715-fixture-04` | finished / `model_finished` | 35 | 14 | 5/5 | 2 | 2.703434 | 跳过版本冻结 |
| `live-wp715-fixture-05` | finished / `model_finished` | 36 | 15 | 2/5 | 2 | 3.367174 | 31b3e26（tracked diff 0） |
| `live-wp715-fixture-06-parallel` | budget_exhausted / `model_calls` | 36 | 14 | 3/8 | 2 | 2.973671 | 6a2be3d + 本地差异 |
| `live-wp715-fixture-07-appendonly` | budget_exhausted / `model_calls` | 36 | 15 | 3/6 | 2 | 1.662922 | 8cdd0b2（tracked diff 0） |
| `live-wp715-phase4-verifier-01` | blocked / `specialist_admission` | 51 | 24 | 7/8 | 2 | 3.342247 | a270c07（tracked diff 0） |
| `live-deepseek-01` | finished / `model_finished` | 14 | 4 | 2/3 | 未统计 | 0.403280 | d33b25c + 本地差异 |
| `live-deepseek-02-all-max` | blocked / `invocation_invalid_output` | 15 | 4 | 3/3 | 未统计 | 0.493757 | d33b25c + 本地差异 |
| `live-wp715-01` | blocked / `invocation_input_rejected` | 23 | 10 | 3/4 | 0 | 1.724242 | 78ee70c（tracked diff 0） |

不同批次的提示、参数、代码或选样可能变化。这张表不构成同条件重复实验，不能将其简单求平均后宣称稳定性或泛化达标。版本缺失和 dirty diff 单独写明；文件时间不能替代受测提交。

### 4.1 VaultGrid：本轮统计修正与未完成项

`axis2-vaultgrid-go-live-01` 的归档事实：42 次发送、42 份 HTTP 回执、32 次模型结果 `succeeded`、10 次 `invalid_output`；保存的运行终态是 `finished/model_finished`。有 13 条实际观察记录（5 次源码读取、8 次运行时观察）；7 个委派中 1 个 returned、5 个 invalid_output、1 个 failed。两条 Finding 仍为 unverified，没有 verifier 落库记录。**因此不能写成完整独立复核通过。**

日志中可定位 6 次 `malformed_json` 和 4 次 `blackboard_note_too_long`。后四次实际字数为 357、306、315、310，阈值为 280。相关 HTTP 200、finish=stop 和用量回执不能代替动作被接纳。截图提出的 verifier 参数错误，不应仅凭截图或某次模型成功状态确认为唯一应用失败根因；本批未重新验证这一归因。

本次已做的局部变更只有**汇总统计读取路径**：本地未跟踪驱动原来从 `board.shared_notes` 读取，现读取 `board.working_set.shared_notes`。离线核对保存的 `blackboard.json`，当前工作集保留 12 条、编号 7–18；这不是历史总数 18。旧 `summary.json` 的计数 0 没有改写。

| 离线检查 | 结果 | 能证明什么 |
|---|---|---|
| Python AST 语法解析 | 通过 | 驱动文本语法可解析，没有导入/执行驱动 |
| 从真实保存快照抽取计数 | 12 条 | 修正后的字段路径对应保存的工作集 |
| 缺失 / 空 / null 工作集 | 空列表 | 统计容错，不涉及运行恢复 |
| 改前改后差异检查 | 仅预期统计变更 | 没改模型协议、权限、次数或派发 |

原件摘要：

- `blackboard.json`：`bd1be695fd42f16665bad23cf0c8da4ea45d998ef81688cb16034303bc4e9c10`。
- 原 `summary.json`：`58da690ceb8a341979d9530365c9cff8ff5739999a44e559ee4c5e110013b3e2`。

**尚未做，也未宣称修好：** 黑板长度规则调整、并行纠错诊断接线、verifier 参数处理，以及这些行为的端到端复验。统计修正留在本地；`main` 基线没有该驱动，无法把三行修改作为针对现存文件的补丁提交。本次没有为了发布统计修正而把整个未审查驱动和夹具一起推上 main。

### 4.2 PrimeVul 配对评估及评分口径变化

记录只说明有限函数级样本上的观察，不能等同完整代码仓库研究，也不能外推到所有安全领域。

| 批次 / 组 | 样本 | 完成样本 | 完成配对 | 模型调用 | 主要边界 |
|---|---:|---:|---:|---:|---|
| 10 pairs / AEGIS | 20 | 15（原运行记录） | 旧分数把 10 都当完整，不沿用 | 169 | 4 blocked、1 budget_exhausted；旧评分规则有缺陷 |
| 10 pairs / baseline | 20 | 16（原运行记录） | 同上 | 97 | 2 blocked、2 budget_exhausted；与 AEGIS 阳性规则不对称 |
| calibrated 5 pairs / AEGIS | 10 | 7 | 3 | 53 | 2 blocked、1 unknown；完成样本 TP0/FN3/TN4/FP0 |
| calibrated 5 pairs / baseline | 10 | 9 | 4 | 50 | 1 blocked；TP2/FN3/TN3/FP1；3 条未独立验证候选 |
| v7 retest 2 pairs / AEGIS | 4 | 1 | 0 | 35 | 1 blocked、2 unknown；唯一完成样本是阴性 |
| v7 retest 2 pairs / baseline | 4 | 2 | 1 | 22 | 2 unknown；TP1/TN1，只完成一对 |

两份较新 score 文件明确采用 `uniform_non_refuted_completed_only@1`，把未完成运行从质量分母分开。最早 10-pair 原 score 仍保留旧规则：把未完成算阴性、没有 Finding 也可能给 evidence_complete_rate=1、不同组对阳性的要求不一致。这些旧数字不能当作现行公平比较结论。

v7 选样为 `first`，之前是 `seeded:42`，不是严格同样本修前修后比较。AEGIS v7 的已完成阳性样本分母为 0，即使 JSON 序列化了 recall=0，也不能解释为实际测得“漏报率 100%”。baseline 的 100% 只来自一个完整配对，不能宣称普遍可靠。

这些批次归档有汇总、逐样本状态、评分和服务日志；未保存足够完整的原始响应文本/实际请求消息，无法仅凭 `invalid_output` 倒推出每次具体语法错误。未知结果、无完整回执和根因缺件仍为未查清，不编造“模型错了”或“平台错了”的单一结论。

## 5. 全部已发现本地证据目录

以下表格列出本次范围内 33 个目录。数字是命中归档规则的文件条目数，不是测试次数或 PASS 数。JSON 另有仓库内 4,044 条报告/原件、开发检出 work 下 141 条、外部归档 1,644 条，总计 5,829 条；副本没有去重为所谓“独立实验”。

| 本机归档根目录（相对当前工作目录） | 文件条目 | 核查状态 |
|---|---:|---|
| `aegis-analysis-continuation-20261201` | 14 | 文件与摘要已索引；结果不逐条默认通过 |
| `aegis-build-supervision-20261201` | 3 | 文件与摘要已索引；结果不逐条默认通过 |
| `AEGIS-commission-dev-20261213` | 56 | 文件与摘要已索引；结果不逐条默认通过 |
| `AEGIS-main-20261215-2324` | 0 | 仅登记目录，未命中本次文件规则 |
| `AEGIS-main-完整推送-20261215-2327` | 0 | 仅登记目录，未命中本次文件规则 |
| `AEGIS-Phase5-Evals` | 20 | 文件与摘要已索引；结果不逐条默认通过 |
| `aegis-professional-config-20261208` | 24 | 文件与摘要已索引；结果不逐条默认通过 |
| `AEGIS-WordPress-715-20261213-2221` | 0 | 仅登记目录，未命中本次文件规则 |
| `AEGIS-WordPress-动静实测-20261222` | 2 | 文件与摘要已索引；结果不逐条默认通过 |
| `AEGIS-WordPress-恢复-20261214` | 32 | 文件与摘要已索引；结果不逐条默认通过 |
| `AEGIS-WordPress-接手-20261213` | 17 | 文件与摘要已索引；结果不逐条默认通过 |
| `AEGIS-WordPress-新研究-20261215-2335` | 12 | 文件与摘要已索引；结果不逐条默认通过 |
| `AEGIS-WordPress-盲测验收-20261222` | 16 | 文件与摘要已索引；结果不逐条默认通过 |
| `AEGIS-上下文Token核对-20261215-1236` | 1 | 文件与摘要已索引；结果不逐条默认通过 |
| `AEGIS-协作回路-20261221` | 22 | 文件与摘要已索引；结果不逐条默认通过 |
| `AEGIS-协作回路实测-20261222` | 4 | 文件与摘要已索引；结果不逐条默认通过 |
| `AEGIS-发布复核-20261213-1850` | 12 | 文件与摘要已索引；结果不逐条默认通过 |
| `AEGIS-只读委托修复-20261213` | 49 | 文件与摘要已索引；结果不逐条默认通过 |
| `AEGIS-委托回答实测-20261213` | 12 | 文件与摘要已索引；结果不逐条默认通过 |
| `AEGIS-委托覆盖-20261213-1750` | 40 | 文件与摘要已索引；结果不逐条默认通过 |
| `AEGIS-委托重构-20261213-0455` | 817 | 文件与摘要已索引；结果不逐条默认通过 |
| `AEGIS-委托重构-20261213-1100` | 328 | 文件与摘要已索引；结果不逐条默认通过 |
| `AEGIS-委托重构-20261213-1413` | 36 | 文件与摘要已索引；结果不逐条默认通过 |
| `AEGIS-平台上下文统一-20261215` | 1 | 文件与摘要已索引；结果不逐条默认通过 |
| `AEGIS-平台上下文统一-20261215-2` | 1 | 文件与摘要已索引；结果不逐条默认通过 |
| `AEGIS-本地权限复核-20261213-2205` | 0 | 仅登记目录，未命中本次文件规则 |
| `AEGIS-源码委托切片-20261221` | 6 | 文件与摘要已索引；结果不逐条默认通过 |
| `AEGIS-综合只读委托盲测-20261213` | 48 | 文件与摘要已索引；结果不逐条默认通过 |
| `AEGIS-运行记录复核-20261213-2259` | 1 | 文件与摘要已索引；结果不逐条默认通过 |
| `AEGIS-通用上下文-计量复核-20261215-1051` | 1 | 文件与摘要已索引；结果不逐条默认通过 |
| `AEGIS-通用上下文-阶段1` | 10 | 文件与摘要已索引；结果不逐条默认通过 |
| `AEGIS-阶段01复验-20261209` | 21 | 文件与摘要已索引；结果不逐条默认通过 |
| `AEGIS-阶段01独立验收-20261209` | 38 | 文件与摘要已索引；结果不逐条默认通过 |

目录中的工程回归、文档分析、Token 核对、专业配置导入、运行复核、源码访问、协作与真实模型批次各有不同目的。没有逐一独立判读的日志，在 JSON 中明确写为 `indexed_not_individually_adjudicated`，不因为目录名包含“验收”就记 PASS。

本次推送的是完整说明、源码目录及证据元数据索引。**本机原始日志、模型回执、源码快照和目标数据没有整体复制到 GitHub。** 仓库内已有原件继续保留；仓库外原件按目录和 SHA-256 定位。没有本机原件的远端读者可阅读结论和证据缺口，但不能声称完成了逐字节独立复算。

## 6. 当前不能下的结论

1. 不能说当前 HEAD 全量工程验收已通过：最近工程报告原件未齐，且本次没有复跑。
2. 不能把所有集成脚本、辅助文件或动态子测试的存在当作测试通过。
3. 不能把 Windows 补测覆盖 WSL 首次失败，或用后续绿色覆盖首次失败。
4. 不能把带 integration 标签的测试算进未带标签的普通命令。
5. 不能把 finished、HTTP 200、Provider 成功或内部 verifier 标签当作独立研究质量通过。
6. 不能把计数器、材料复核、有限函数评估或单个合成对象替代完整专业研究能力。
7. 不能把估算费用当核实账单，或把缺失用量填成零。
8. 不能把缺失原始回执、源码冻结或受测差异的批次描述成完全可重现。

## 7. 本次交付与后续维护

本次交付：README 测试入口、本说明、全量文件目录、含字节摘要的 JSON 清单。历史文档与失败原件没有改写。源码清单和报告引用对应盘点快照；后续代码变动应追加有日期/版本的新测试记录。

本轮文档检查实际记录：

| 检查 | 结果 |
|---|---|
| JSON 解析、分类汇总、路径去重 | 479 个源码条目、5,829 个原件条目、33 个归档根、18 个近期批次；收集错误 0 |
| 新说明及 README 的本地链接 | 57 个全部存在 |
| 本次四个文件的常见凭据格式检查 | 未匹配到密钥、访问令牌或私钥正文；只扫描本次提交文件 |
| 独立复核工程历史记录 | 对照已核实原件，未发现本报告第 1、3 节的事实错误或超范围通过声明 |
| 首次文档差异检查 | 失败：Windows 写入的 CRLF 被 Git 视为行尾空白；改为 LF 后通过，没有产品代码变动 |

这些是文档一致性检查，没有把它们计入任何产品功能测试的通过数。

后续每次测试至少记录：受测提交与未提交差异、实际环境、命令/参数、首次退出码、原始输出、结果文件、Skip/未运行、费用与未知计量；需要复测时另建记录，不回填旧记录。涉及模型任务的“运行完成”“引用完整”“结论正确”“独立复核”分别评价。

**文档发布完成不意味着本地开发分支已合入 main，也不意味着未完成的修复已实现。**
