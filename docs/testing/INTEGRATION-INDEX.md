# 集成入口索引

本索引逐项列出当前 `integration/` 下的 Python、Shell 脚本及带 build tag 的 Go 测试。脚本存在只表示有该入口；**不等于它在当前工作树已运行或通过**。这里不运行模型、外部工具、探针或数据库试验。历史证据单列在下方；找不到能定位到该入口的归档时记为“未核实”。

## 入口类型、环境与覆盖范围

| 类型 | 环境前提 | 覆盖内容 | 历史状态口径 |
|---|---|---|---|
| 版本短回归 Shell：[`verify_v041.sh`](../../integration/verify_v041.sh)、[`verify_v040.sh`](../../integration/verify_v040.sh)、[`verify_v030.sh`](../../integration/verify_v030.sh) | Linux/WSL、Go、Python、可用本机 PostgreSQL/夹具；具体依赖随子套件变化 | 版本化短套件串联；v0.4.1 继续调用 v0.4.0、v0.3.0 | `verify_v041.sh` 有多份历史日志及报告记录通过；这只证明报告所记录的提交与环境。更早版本的独立状态见对应报告，未逐条复算。 |
| 前端短回归：[`frontend_read_regression.sh`](../../integration/frontend_read_regression.sh) | Node/npm、前端依赖已安装 | 临时 Vitest 单测覆盖私有读取、API 错误及 Pager 边界 | 本次新增，6 项通过，见[执行记录](VERIFICATION-TEST-INFRA.md) |
| 研究短回归：[`verify_research_short.sh`](../../integration/verify_research_short.sh) | 显式运行；需 `AEGIS_RESEARCH_SERVER` 指向可执行的本机 `llama-server`、`AEGIS_RESEARCH_MODEL` 指向可读 GGUF；三个子套件各自建立 PostgreSQL 集群 | 依次运行研究复核 brief、A06 计数器全链（12,288 窗口）、B03 导出故障矩阵；写 JSON 报告到临时报告目录 | 本次新增，实跑见本轮执行记录。 |
| 浏览器工作台入口（`browser_*`、`workbench_browser_*`） | 本地服务/构建、真实浏览器与按脚本声明的测试数据；部分脚本还要求 PostgreSQL、Provider 或本机模型 | UI 导航、权限、工作流、历史、Provider、进度和工作台读路径 | 有些入口在 B07/B09/B10/B11、v0.6 或 Core-C 报告中有明确记录；未被报告点名的脚本均未核实。报告只适用于其记载版本。 |
| 数据库/API 集成（`acceptance.py`、`migration*.py`、`*_acceptance.py`、`*_migration.py`、`track_c*.py`、`b12_*.py`、`*_faults*.py` 等） | Linux/WSL、Go/Python；通常需要隔离 PostgreSQL、Blob 临时目录和本地构建服务/接收端。以各脚本参数及文档为准 | 迁移/配对恢复、授权、工作流、审计、故障、研究产品读写及回执生命周期 | 同名脚本在专项报告或归档中有明确命令时，才可据其记载为通过；其余未核实。helper 不算独立通过。 |
| 本地模型/Provider/真实工具（文件名含 `model`、`provider`、`openai`、`deepseek`、`http`、`native`、`encoder`、`probe` 等） | 依脚本可能需本机模型和 GGUF、Provider/API 凭据、tokenizer/encoder 权重、真实浏览器或受控 loopback 接收端；须读具体脚本参数 | 实际消息、模型质量、协议兼容、HTTP/TLS、工具/夹具调用或本机编码器路径 | 不因静态文件、准备脚本或确定性模拟而记通过。仅接受归档中明确的实际执行记录；未定位者未核实。 |
| 离线数据/评分/报告/fixture（`*_score.py`、`*_report.py`、`*_diagnose.py`、`*_corpus.py`、`fixtures/**` 等） | Python 与指定输入/封存数据；部分 fixture builder 只写仓库内 fixture，需按脚本说明运行 | 数据集构造、封存校验、离线评分/诊断、日志/结果归纳；不自动证明线上集成或研究结论 | 历史报告只证明被报告引用的输入和命令。未找到相应记录时未核实。 |
| 基准/长稳（`*_benchmark.py`、`endurance_*.py`、资源/容量脚本） | 固定 CPU/OS/Go/Python；依目标通常还需隔离 PostgreSQL、服务、Blob、真实本机模型或 tokenizer | 性能、容量、成本、资源或持续运行测量 | 历史结果需按报告中的环境、提交、样本量解释；不作为正确性或研究质量通过。未定位归档者未核实。 |

## 已定位的历史记录

- [`docs/VERIFICATION-B11.md`](../VERIFICATION-B11.md) 记录 `integration/verify_v041.sh` 通过。该报告没有表示本轮索引中所有入口均执行。
- [`docs/VERIFICATION-TRACK-C-RESEARCH-WORKBENCH.md`](../VERIFICATION-TRACK-C-RESEARCH-WORKBENCH.md) 记载 `track_c_research_review_brief.py` 使用私有 PostgreSQL、独立 Blob 和本机服务完成产品路径。其记载不等于当前提交的复测。
- [`docs/VERIFICATION-B04.md`](../VERIFICATION-B04.md)、[`docs/VERIFICATION-B06.md`](../VERIFICATION-B06.md)、[`docs/VERIFICATION-CONTEXT-A04.md`](../VERIFICATION-CONTEXT-A04.md) 记录 `counter_research_b04.py` 的不同固定配置/样本结果；仅适用于对应报告中的参数与环境。
- [`docs/VERIFICATION-B03-EXPORT-CHECK.md`](../VERIFICATION-B03-EXPORT-CHECK.md) 的故障结果表记录 B03 九项故障、执行/重启/未知、撤权及迟到回执路径；报告中的这些故障验证通过，真实模型按观察调整行动则明确未通过。该结论只对应报告固定版本与环境。
- [`docs/VERIFICATION-B09-JOINT.md`](../VERIFICATION-B09-JOINT.md)、[`docs/VERIFICATION-B10-JOINT.md`](../VERIFICATION-B10-JOINT.md)、[`docs/VERIFICATION-B12-AUD012.md`](../VERIFICATION-B12-AUD012.md) 及各专项验收文件只支持其中明确列出的共同短回归或专项脚本，不外推到同类其他入口。
- 本轮执行、失败及原件见[执行记录](VERIFICATION-TEST-INFRA.md)。

## 带 build tag 的 Go 测试

下列 Go 测试不会被普通 `go test ./...` 默认包含或会受平台标签限制。应在满足标签的平台上显式运行；此处只记录存在性与门槛，不启动测试。

| 文件 | 标签 | 环境/覆盖 | 历史状态 |
|---|---|---|---|
| [`internal/workflow/core_fence_integration_test.go`](../../internal/workflow/core_fence_integration_test.go) | `integration` | PostgreSQL/Workflow 围栏集成；需隔离集成环境 | 未核实 |
| [`internal/coreb/result_use_integration_test.go`](../../internal/coreb/result_use_integration_test.go) | `integration` | Core-B 结果使用集成路径；需隔离集成环境 | 未核实 |
| [`integration/audit_test.go`](../../integration/audit_test.go) | `integration` | 项目审计行为；需相应集成夹具 | 未核实 |
| [`integration/execution_test.go`](../../integration/execution_test.go) | `integration` | 执行生命周期集成；需相应集成夹具 | 未核实 |
| [`integration/r1_research_lineage_test.go`](../../integration/r1_research_lineage_test.go) | `integration` | R.1 研究证据谱系；需相应集成夹具 | 未核实 |
| [`internal/r1fixture/fixture_test.go`](../../internal/r1fixture/fixture_test.go) | `linux && amd64` | Linux amd64 隔离/fixture 实现相关测试 | 未核实 |
| [`internal/checktool/checktool_test.go`](../../internal/checktool/checktool_test.go) | `linux` | Linux checktool 实现相关测试 | 未核实 |

## 逐脚本查阅

本表列出目录中全部 Python 和 Shell 文件。脚本名链接到实际实现。基础环境为 Linux/WSL 与 Python 3，表内补充已识别的运行条件。标有多模式的入口按所选模式另需相应输入。历史验收链接只覆盖原文中的版本与参数。本轮实跑结果集中在[执行记录](VERIFICATION-TEST-INFRA.md)。

| 入口 | 运行条件或输入 | 验证对象 | 历史证据 |
|---|---|---|---|
| [acceptance.py](../../integration/acceptance.py) | 私有 PostgreSQL、Go 服务 | Black-box v0.1 acceptance. Run with normal Python 3 on Linux/WSL as a non-root user. | [v0.4.1 历史实跑](../verification/v0.4.1/short-regression.txt) |
| [agent_benchmark.py](../../integration/agent_benchmark.py) | 私有 PostgreSQL | Repeated component and authenticated HTTP timings. Fresh registrations use cloned empty v5 schemas. | 有[报告引用](../VERIFICATION-v0.4.0.md)，未单列通过 |
| [agent_config_v040.py](../../integration/agent_config_v040.py) | 私有 PostgreSQL、Go 服务 | Black-box v0.4 profile, component pinning, CAS and bounded-context acceptance. | [v0.4.1 历史实跑](../verification/v0.4.1/short-regression.txt) |
| [agent_local_model.py](../../integration/agent_local_model.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Send only a synthetic document through AEGIS to an explicitly supplied local llama.cpp model. | 有[报告引用](../VERIFICATION-v0.4.0.md)，未单列通过 |
| [agent_v040.py](../../integration/agent_v040.py) | 私有 PostgreSQL、Go 服务 | Exercise the archive agent through authenticated HTTP and an isolated PostgreSQL instance. | [v0.4.1 历史实跑](../verification/v0.4.1/short-regression.txt) |
| [artifact_cases.py](../../integration/artifact_cases.py) | 调用方传入的夹具/输入 | Focused HTTP assertions for binary artifact storage and version semantics. | 辅助模块，随调用者验收 |
| [b12_aud016_feedback_catalog.py](../../integration/b12_aud016_feedback_catalog.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件、固定 Git 历史或旧二进制 | AUD-016 S04 against an isolated v13 PostgreSQL cluster and local test receiver. | 有[报告引用](../VERIFICATION-AUD016-S04-CONTEXT.md)，未单列通过 |
| [b12_aud016_pair.py](../../integration/b12_aud016_pair.py) | 私有 PostgreSQL、固定 Git 历史或旧二进制 | AUD-016: verify paired restore across the committed T1 boundary. | 未核实 |
| [b12_aud017_cutover.py](../../integration/b12_aud017_cutover.py) | 私有 PostgreSQL | Audit the v13 writer retirement, atomic v14 DDL and exact v13 startup fence. | 未核实 |
| [b12_aud017_p12_context.py](../../integration/b12_aud017_p12_context.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Independent P12 context-consumer regression across the v13/v14 cutover. | 有[报告引用](../VERIFICATION-AUD017-P12-CONTEXT.md)，未单列通过 |
| [b12_aud017_receipts.py](../../integration/b12_aud017_receipts.py) | 私有 PostgreSQL | P08: compare actual HTTP observations with the persisted signed T1 receipt. | 未核实 |
| [b12_authorization.py](../../integration/b12_authorization.py) | 私有 PostgreSQL | AUD-008 non-tool grant and exact legacy startup on a disposable Schema v12. | 未核实 |
| [b12_deployment_fence.py](../../integration/b12_deployment_fence.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Isolated AUD-009 evidence using the exact v12 service and a test-only version marker. | 有[报告引用](../VERIFICATION-B12-AUD009.md)，未单列通过 |
| [b12_reference_baseline.py](../../integration/b12_reference_baseline.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | B12 baseline repro and two existing lawful reference controls on Go/PG. | 未核实 |
| [b12_signed_dispatch.py](../../integration/b12_signed_dispatch.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | AUD-012 isolated signed document admission, old/new recovery and paired restore. | 有[报告引用](../VERIFICATION-B12-AUD012.md)，未单列通过 |
| [b12_v13_cutover.py](../../integration/b12_v13_cutover.py) | 私有 PostgreSQL、固定 Git 历史或旧二进制 | AUD-012 isolated v12/v13 migration, retirement, and paired-restore harness. | 有[报告引用](../VERIFICATION-B12-AUD012.md)，未单列通过 |
| [benchmark_report.py](../../integration/benchmark_report.py) | 命令行指定或随仓库封存的输入 | Render the checked-in v0.2 benchmark report and copy its JSON evidence. | 未核实 |
| [blob_v030.py](../../integration/blob_v030.py) | 私有 PostgreSQL、Go 服务 | Standalone PostgreSQL + HTTP acceptance for v0.3 file-backed artifacts. | [v0.4.1 历史实跑](../verification/v0.4.1/short-regression.txt) |
| [browser_b07.py](../../integration/browser_b07.py) | 浏览器及工作台 | Run B07 configuration and signed resource views against the local service. | 有[报告引用](../VERIFICATION-B07.md)，未单列通过 |
| [browser_capabilities_b02.py](../../integration/browser_capabilities_b02.py) | 浏览器及工作台 | Exercise capability management through an authenticated browser. | 有[报告引用](../VERIFICATION-CAPABILITY-MANAGEMENT-B02.md)，未单列通过 |
| [browser_core_a3.py](../../integration/browser_core_a3.py) | 浏览器及工作台 | Exercise the search panel against the real local encoder and authenticated API. | 有[报告引用](../VERIFICATION-CORE-A3.md)，未单列通过 |
| [browser_core_b.py](../../integration/browser_core_b.py) | 浏览器及工作台 | Verify three ordinary document turns and resume after a browser reload. | 有[报告引用](../VERIFICATION-CORE-B.md)，未单列通过 |
| [browser_core_c0.py](../../integration/browser_core_c0.py) | 浏览器及工作台 | Run real-browser regressions into the integration evidence directory. | 有[报告引用](../VERIFICATION-CORE-C0.md)，未单列通过 |
| [browser_core_c1.py](../../integration/browser_core_c1.py) | 浏览器及工作台、相应模式的本机服务/模型文件 | Inspect the budget of a real local model request through the production workbench. | 有[报告引用](../VERIFICATION-CORE-C1.md)，未单列通过 |
| [browser_core_c2.py](../../integration/browser_core_c2.py) | 私有 PostgreSQL、浏览器及工作台、相应模式的本机服务/模型文件 | Browser check against a real PostgreSQL service, pinned tokenizer and synthetic history. | 有[报告引用](../VERIFICATION-B06.md)，未单列通过 |
| [browser_preview_host.py](../../integration/browser_preview_host.py) | 浏览器及工作台、调用方传入的夹具/输入 | Private bind address for disposable browser fixtures. | 辅助模块，随调用者验收 |
| [browser_product_b06.py](../../integration/browser_product_b06.py) | 浏览器及工作台、相应模式的本机服务/模型文件 | Exercise A07 selection and B05.3 diagnostics in one disposable product service. | 有[报告引用](../VERIFICATION-B06.md)，未单列通过 |
| [browser_progressive_a091.py](../../integration/browser_progressive_a091.py) | 私有 PostgreSQL、浏览器及工作台、相应模式的本机服务/模型文件 | Run the A09.1 confirmed-range workflow in the real browser and capture cost evidence. | 有[报告引用](../VERIFICATION-B09-JOINT.md)，未单列通过 |
| [browser_provider_i01.py](../../integration/browser_provider_i01.py) | 私有 PostgreSQL、浏览器及工作台 | Authenticated Chrome regression for B01 provider dispatch on local fixtures only. | 未核实 |
| [browser_workflow_b09.py](../../integration/browser_workflow_b09.py) | 浏览器及工作台 | Selective browser coverage for Workflow v3 run display and launch. | 有[报告引用](../VERIFICATION-B09.md)，未单列通过 |
| [browser_workflow_b10.py](../../integration/browser_workflow_b10.py) | 浏览器及工作台、相应模式的本机服务/模型文件 | Browser delivery of the public/private Workflow v4 DTOs on real Go/PG. | 有[报告引用](../VERIFICATION-B10-JOINT.md)，未单列通过 |
| [browser_workflow_b11.py](../../integration/browser_workflow_b11.py) | 私有 PostgreSQL、浏览器及工作台、相应模式的本机服务/模型文件 | AUD-004 browser recovery against the Gateway, actual Go service and PostgreSQL. | 有[报告引用](../VERIFICATION-B11.md)，未单列通过 |
| [capability_management_b02.py](../../integration/capability_management_b02.py) | 私有 PostgreSQL | Real server, PostgreSQL, and embedded stdio capability management acceptance. | 有[报告引用](../VERIFICATION-B07.md)，未单列通过 |
| [component_compatibility_b08.py](../../integration/component_compatibility_b08.py) | 私有 PostgreSQL | Exercise B07 trust and dependency contracts against isolated PostgreSQL. | 有[报告引用](../VERIFICATION-B08.md)，未单列通过 |
| [component_trust_b07.py](../../integration/component_trust_b07.py) | 私有 PostgreSQL | B07 HTTP acceptance on real PostgreSQL, using only synthetic documentation. | 有[报告引用](../VERIFICATION-B07.md)，未单列通过 |
| [component_use_b10.py](../../integration/component_use_b10.py) | 私有 PostgreSQL | Consume pinned signed documents through the real local read-only MCP path. | 有[报告引用](../VERIFICATION-B10-JOINT.md)，未单列通过 |
| [container_v030.py](../../integration/container_v030.py) | 本机 Docker、Go | Independent container acceptance against the same fixed input as the host helper. | [v0.4.1 历史实跑](../verification/v0.4.1/short-regression.txt) |
| [container_v030.sh](../../integration/container_v030.sh) | Linux、Go、Docker、Python | 独立校验和容器回归入口 | [历史 Python 子入口](../verification/v0.4.1/short-regression.txt) |
| [context_capacity_a04.py](../../integration/context_capacity_a04.py) | 随仓库夹具/上层传入数据 | Recompute A03 capacity evidence from sealed invocations without dispatch. | 有[报告引用](../VERIFICATION-CONTEXT-A04.md)，未单列通过 |
| [context_compact_a05.py](../../integration/context_compact_a05.py) | 相应模式的本机服务/模型文件 | Measure same-checkpoint A04/A05 inputs with the pinned local tokenizer. | 有[报告引用](../VERIFICATION-CONTEXT-A05.md)，未单列通过 |
| [context_compact_b05_pair.py](../../integration/context_compact_b05_pair.py) | 命令行指定或随仓库封存的输入 | Seal A05 candidates against the already generated B05 full-view receipts. | 未核实 |
| [context_contract_v041.py](../../integration/context_contract_v041.py) | 私有 PostgreSQL、Go 服务 | Black-box checks for the read-only agent context contract and historical view. | [v0.4.1 历史实跑](../verification/v0.4.1/short-regression.txt) |
| [context_core_a1_cases.py](../../integration/context_core_a1_cases.py) | 私有 PostgreSQL | Project-local exact-byte groups, versioned graph pins and immutable alias pagination. | 有[报告引用](../VERIFICATION-CORE-A1.md)，未单列通过 |
| [context_core_a_benchmark.py](../../integration/context_core_a_benchmark.py) | 私有 PostgreSQL | PostgreSQL CX-01 benchmark: exact, FTS, and FTS plus fixed-version edges. | 未核实 |
| [context_core_a_benchmark_v2.py](../../integration/context_core_a_benchmark_v2.py) | 私有 PostgreSQL | Versioned, distinguishable CX-01 benchmark corpus and runner. | 有[报告引用](../VERIFICATION-CORE-A.md)，未单列通过 |
| [context_core_a_cases.py](../../integration/context_core_a_cases.py) | 私有 PostgreSQL | Core-0 format regression, budget threshold and immutable graph provenance on real v6. | 有[报告引用](../VERIFICATION-CORE-A.md)，未单列通过 |
| [context_core_a_resources.py](../../integration/context_core_a_resources.py) | 私有 PostgreSQL | Large-Artifact HTTP/resource probe on an isolated v6 PostgreSQL cluster. | 有[报告引用](../VERIFICATION-CORE-A.md)，未单列通过 |
| [context_delivery_a04.py](../../integration/context_delivery_a04.py) | 命令行指定或随仓库封存的输入 | Independently check saved A04 loopback frames against committed inputs and receipts. | 有[报告引用](../VERIFICATION-CONTEXT-A04.md)，未单列通过 |
| [context_history_a07.py](../../integration/context_history_a07.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | A07 black-box history-source selection using local, deterministic reply fixtures. | 有[报告引用](../VERIFICATION-B06.md)，未单列通过 |
| [context_history_a08.py](../../integration/context_history_a08.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Measure real authorized history reads with local fixtures and test-only probes. | 有[报告引用](../VERIFICATION-CONTEXT-A08.md)，未单列通过 |
| [context_history_a08_catalog.py](../../integration/context_history_a08_catalog.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Verify the A08 history catalog through local HTTP and deterministic replies. | 有[报告引用](../VERIFICATION-B07.md)，未单列通过 |
| [context_history_a08_probe.py](../../integration/context_history_a08_probe.py) | 调用方传入的夹具/输入 | Build a temporary instrumentation overlay for an isolated A08 service. | 辅助模块，随调用者验收 |
| [context_history_parent_a03.py](../../integration/context_history_parent_a03.py) | 私有 PostgreSQL | Exercise raw-history parent integrity after restart in a disposable project. | 有[报告引用](../VERIFICATION-CONTEXT-A03.md)，未单列通过 |
| [context_history_recovery_a02.py](../../integration/context_history_recovery_a02.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Re-run the C.2 history controls on the current schema using ordinary documents. | 有[报告引用](../VERIFICATION-B03-EXPORT-CHECK.md)，未单列通过 |
| [context_lifecycle_a06.py](../../integration/context_lifecycle_a06.py) | 私有 PostgreSQL、调用方传入的夹具/输入 | A06 assertions for the B.04 runner against real local fixtures and PostgreSQL. | 辅助模块，随调用者验收 |
| [context_progressive_a09.py](../../integration/context_progressive_a09.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Exercise confirmed progressive reading over the real Go service and PostgreSQL. | 有[报告引用](../VERIFICATION-B08.md)，未单列通过 |
| [context_progressive_cost_a091.py](../../integration/context_progressive_cost_a091.py) | 命令行指定或随仓库封存的输入 | Reconcile A09's archived effective-message bytes without replaying the requests. | 有[报告引用](../VERIFICATION-CONTEXT-A09.1.md)，未单列通过 |
| [context_quality_a051.py](../../integration/context_quality_a051.py) | jsonschema | Audit two immutable Sol observations and prepare display-only pairs offline. | 有[报告引用](../VERIFICATION-B05.3-JOINT.md)，未单列通过 |
| [context_quality_a051_live.py](../../integration/context_quality_a051_live.py) | jsonschema | Recompute the two approved receipts from sealed bytes, with no Provider call. | 有[报告引用](../VERIFICATION-B05.3-JOINT.md)，未单列通过 |
| [context_selection.py](../../integration/context_selection.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Exercise the new selection lifecycle through real Go HTTP and PostgreSQL. | 有[报告引用](../VERIFICATION-CONTEXT-A01.md)，未单列通过 |
| [context_selection_attribution.py](../../integration/context_selection_attribution.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Attribute frozen Selector failures using an isolated full-stack, zero-generation replay. | 有[报告引用](../VERIFICATION-CONTEXT-SELECTOR-PROTOCOL.md)，未单列通过 |
| [context_selection_diagnostics.py](../../integration/context_selection_diagnostics.py) | 命令行指定或随仓库封存的输入 | Replay raw plans against the production decoder without changing frozen scores. | 有[报告引用](../VERIFICATION-CONTEXT-SELECTOR-LIVE.md)，未单列通过 |
| [context_selection_eval.py](../../integration/context_selection_eval.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Collect Selector engineering preflight or a separately authorized Flash quality run. | 有[报告引用](../VERIFICATION-CONTEXT-SELECTOR-PROTOCOL.md)，未单列通过 |
| [context_selection_explicit_provider.py](../../integration/context_selection_explicit_provider.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Verify the opt-in Selector route through the real application with loopback replies. | 有[报告引用](../VERIFICATION-CONTEXT-SELECTOR-EXPLICIT-PROVIDER.md)，未单列通过 |
| [context_selection_migration.py](../../integration/context_selection_migration.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Validate the fixed-context 5→6 upgrade against a real populated v5 deployment. | 有[报告引用](../VERIFICATION-CONTEXT-SELECTOR.md)，未单列通过 |
| [context_selection_openai_transport.py](../../integration/context_selection_openai_transport.py) | 外部调用模式另需凭据 | Send one sealed text-only OpenAI request through the host network. | 未核实 |
| [context_selection_partial_consumer.py](../../integration/context_selection_partial_consumer.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Offline PostgreSQL/HTTP check of a published partial Selection and its consumer. | 有[报告引用](../VERIFICATION-CONTEXT-SELECTOR-SUFFICIENCY.md)，未单列通过 |
| [context_selection_policy_versions.py](../../integration/context_selection_policy_versions.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Exercise old and new Selector policy pins on the same isolated schema. | 有[报告引用](../VERIFICATION-CONTEXT-SELECTOR-SUFFICIENCY.md)，未单列通过 |
| [context_selection_protocol_migration.py](../../integration/context_selection_protocol_migration.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Verify fixed-context v6→v7 against a real history and paired database/Blob backup. | 有[报告引用](../VERIFICATION-CONTEXT-SELECTOR-EXPLICIT-PROVIDER.md)，未单列通过 |
| [context_selection_score.py](../../integration/context_selection_score.py) | 相应模式的本机服务/模型文件 | Score published Selector snapshots against sealed evidence, including failed cases. | 有[报告引用](../VERIFICATION-CONTEXT-SELECTOR-LIVE.md)，未单列通过 |
| [context_selection_security_devset.py](../../integration/context_selection_security_devset.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件、外部调用模式另需凭据 | Run the sealed, static Security Context Devset through the existing HTTP Runtime. | 有[报告引用](../VERIFICATION-SECURITY-CONTEXT-DEVSET-v1.md)，未单列通过 |
| [context_selection_security_devset_openai.py](../../integration/context_selection_security_devset_openai.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件、外部调用模式另需凭据 | Repeat the frozen Security Context Devset with GPT-6.2 Sol at high reasoning. | 未核实 |
| [context_selection_security_devset_score.py](../../integration/context_selection_security_devset_score.py) | 命令行指定或随仓库封存的输入 | Verify case-isolated input ledgers before scoring the disclosed synthetic devset. | 有[报告引用](../VERIFICATION-SECURITY-CONTEXT-DEVSET-v1.md)，未单列通过 |
| [context_selection_tradeoff.py](../../integration/context_selection_tradeoff.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件、外部调用模式另需凭据 | Preflight or execute one sealed ordinary-document Selector batch. | 未核实 |
| [context_selection_tradeoff_score.py](../../integration/context_selection_tradeoff_score.py) | 相应模式的本机服务/模型文件 | Offline review of the trade-off batch. The application runner never loads this gold. | 有[报告引用](../VERIFICATION-CONTEXT-SELECTOR-SUFFICIENCY.md)，未单列通过 |
| [context_selection_transport_test.py](../../integration/context_selection_transport_test.py) | Python unittest、脚本内的传输替身 | Provider 运输状态分类 | 未核实独立通过 |
| [context_selection_wire_audit.py](../../integration/context_selection_wire_audit.py) | 命令行指定或随仓库封存的输入 | Independently audit the official Context Selector wire and sealed source coverage. | 有[报告引用](../VERIFICATION-CONTEXT-SELECTOR-LIVE.md)，未单列通过 |
| [context_state_live_a03.py](../../integration/context_state_live_a03.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件、外部调用模式另需凭据 | One new A03/B03 fixed exporter run through the official Provider and Runtime. | 有[报告引用](../VERIFICATION-CONTEXT-A03.md)，未单列通过 |
| [context_stderr_sol_a06.py](../../integration/context_stderr_sol_a06.py) | jsonschema | Prepare one read-only Sol diagnostic from the sealed A06 counter archive. | 有[报告引用](../VERIFICATION-A06-SOL-STDERR.md)，未单列通过 |
| [context_working_history_a01.py](../../integration/context_working_history_a01.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | A01 replay of the sealed exporter feedback in a 4,096-token deployment. | 有[报告引用](../VERIFICATION-CONTEXT-A01.md)，未单列通过 |
| [context_working_view_a02.py](../../integration/context_working_view_a02.py) | 相应模式的本机服务/模型文件 | Prepare and score the sealed A01 message pair without running the exporter. | 有[报告引用](../VERIFICATION-CONTEXT-A02.md)，未单列通过 |
| [core_a1_ablation.py](../../integration/core_a1_ablation.py) | 私有 PostgreSQL | Matched, real-HTTP Core-A1 retrieval ablation across policies 1/2/3. | 有[报告引用](../VERIFICATION-CORE-A1.md)，未单列通过 |
| [core_a1_ablation_archive.py](../../integration/core_a1_ablation_archive.py) | 随仓库夹具/上层传入数据 | Recompute historical HTTP retrieval summaries without modifying evidence. | 未核实 |
| [core_a1_blind_corpus.py](../../integration/core_a1_blind_corpus.py) | 随仓库夹具/上层传入数据 | Create and freeze the independent Core-A1 retrieval blind corpus. | 未核实 |
| [core_a1_blind_eval.py](../../integration/core_a1_blind_eval.py) | 私有 PostgreSQL | Matched live-HTTP evaluation for the sealed CORE-A1-BLIND-1 corpus. | 有[报告引用](../VERIFICATION-CORE-A1.md)，未单列通过 |
| [core_a1_blind_stress.py](../../integration/core_a1_blind_stress.py) | 私有 PostgreSQL | Independent small stress set for aliases, directories and rebuttal evidence. | 有[报告引用](../VERIFICATION-CORE-A1.md)，未单列通过 |
| [core_a1_catalog_stress.py](../../integration/core_a1_catalog_stress.py) | 私有 PostgreSQL | Independent, synthetic high-repeat contents pages mixed with near-identical revision notes. | 有[报告引用](../VERIFICATION-CORE-A1.md)，未单列通过 |
| [core_a1_historical_failures.py](../../integration/core_a1_historical_failures.py) | 随仓库夹具/上层传入数据 | Recompute duplicate candidates and missing required sources from the frozen HTTP archive. | 有[报告引用](../VERIFICATION-CORE-A1.md)，未单列通过 |
| [core_a1_prepare_perf.py](../../integration/core_a1_prepare_perf.py) | 私有 PostgreSQL | Counterbalanced prepare-only HTTP timing on the frozen 10k Core-A corpus. | 有[报告引用](../VERIFICATION-CORE-A1.md)，未单列通过 |
| [core_a1_quality_report.py](../../integration/core_a1_quality_report.py) | 随仓库夹具/上层传入数据 | Reconcile the matched HTTP run with its frozen corpus and both quality denominators. | 有[报告引用](../VERIFICATION-CORE-A1.md)，未单列通过 |
| [core_a2_audit.py](../../integration/core_a2_audit.py) | 命令行指定或随仓库封存的输入 | Re-score held-out snapshots from original HTTP bytes and the frozen source corpus. | 有[报告引用](../VERIFICATION-CORE-A2.md)，未单列通过 |
| [core_a2_blind_b2_corpus.py](../../integration/core_a2_blind_b2_corpus.py) | 随仓库夹具/上层传入数据 | Create the corrected, single-language CORE-A2-BLIND-B2 corpus. | 未核实 |
| [core_a2_blind_corpus.py](../../integration/core_a2_blind_corpus.py) | 随仓库夹具/上层传入数据 | Author and seal the independent CORE-A2-BLIND-1 retrieval corpus. | 未核实 |
| [core_a2_blind_eval.py](../../integration/core_a2_blind_eval.py) | 私有 PostgreSQL | Matched live-HTTP evaluation for the sealed CORE-A2-BLIND-B2 corpus. | 有[报告引用](../VERIFICATION-CORE-A2.md)，未单列通过 |
| [core_a2_diagnose.py](../../integration/core_a2_diagnose.py) | 私有 PostgreSQL | Recompute G2 lexical gates with the frozen v6 PostgreSQL functions and original HTTP bytes. | 有[报告引用](../VERIFICATION-CORE-A2.md)，未单列通过 |
| [core_a2_history.py](../../integration/core_a2_history.py) | 私有 PostgreSQL | Replay disclosed manual questions and isolate G2 lexical gates on counterexamples. | 有[报告引用](../VERIFICATION-CORE-A2.md)，未单列通过 |
| [core_a2_language_control.py](../../integration/core_a2_language_control.py) | 私有 PostgreSQL | Hold ranking and B2 text fixed; make only one document language visible per project. | 有[报告引用](../VERIFICATION-CORE-A2.md)，未单列通过 |
| [core_a2_profile.py](../../integration/core_a2_profile.py) | 命令行指定或随仓库封存的输入 | Measure peak process RSS and CPU of the isolated embedding evaluation. | 有[报告引用](../VERIFICATION-CORE-A2.md)，未单列通过 |
| [core_a2_quality_tables.py](../../integration/core_a2_quality_tables.py) | 随仓库夹具/上层传入数据 | Assemble comparable fixed-source units from HTTP and local inference, without rescoring ranks. | 有[报告引用](../VERIFICATION-CORE-A2.md)，未单列通过 |
| [core_a2_read_perf.py](../../integration/core_a2_read_perf.py) | 私有 PostgreSQL、固定 Git 历史或旧二进制 | Real PostgreSQL/HTTP provenance-read regression and paired A/B benchmark. | 有[报告引用](../VERIFICATION-CORE-A2.md)，未单列通过 |
| [core_a2_scale.py](../../integration/core_a2_scale.py) | 私有 PostgreSQL | Regression on the disclosed 10k corpus at identical question/request scheduling. | 有[报告引用](../VERIFICATION-CORE-A2.md)，未单列通过 |
| [core_a2_semantic.py](../../integration/core_a2_semantic.py) | 命令行指定或随仓库封存的输入 | Local CPU-only G5 and G6 evaluation on frozen, synthetic project exports. | 未核实 |
| [core_a3_acceptance.py](../../integration/core_a3_acceptance.py) | 私有 PostgreSQL | Real HTTP, persisted model index, revocation, atomic audit and matched request timings. | 有[报告引用](../VERIFICATION-CORE-A3.md)，未单列通过 |
| [core_a3_capacity.py](../../integration/core_a3_capacity.py) | 私有 PostgreSQL | Measure authenticated G7 reads at growing duplicate-heavy material counts. | 有[报告引用](../VERIFICATION-CORE-A3.md)，未单列通过 |
| [core_a3_diagnose.py](../../integration/core_a3_diagnose.py) | 随仓库夹具/上层传入数据 | Replay frozen score channels without importing the encoder or using new labels. | 有[报告引用](../VERIFICATION-CORE-A3.md)，未单列通过 |
| [core_a3_encoder_fixture.py](../../integration/core_a3_encoder_fixture.py) | 调用方传入的夹具/输入 | Local encoder lifecycle for native Linux or WSL/Windows interoperability tests. | 辅助模块，随调用者验收 |
| [core_a3_encoder_http.py](../../integration/core_a3_encoder_http.py) | 命令行指定或随仓库封存的输入 | Exercise the shipped native loopback HTTP handler with production weights. | 未核实 |
| [core_a3_historical.py](../../integration/core_a3_historical.py) | 私有 PostgreSQL | Replay disclosed B2 questions against deployed G7 with the published catalog editions. | 有[报告引用](../VERIFICATION-CORE-A3.md)，未单列通过 |
| [core_a3_holdout.py](../../integration/core_a3_holdout.py) | 私有 PostgreSQL | Score measured Core-A3 semantic-search responses against a sealed holdout. | 有[报告引用](../VERIFICATION-CORE-A3.md)，未单列通过 |
| [core_a_acceptance.py](../../integration/core_a_acceptance.py) | 私有 PostgreSQL | Real HTTP/PG/Blob tests for WF-01 and CX-01. Kills the service at transaction boundaries. | 有[报告引用](../VERIFICATION-B11.md)，未单列通过 |
| [core_a_fixtures.py](../../integration/core_a_fixtures.py) | jsonschema、调用方传入的夹具/输入 | HTTP fixtures for the frozen Core-A document workflow and prepared sources. | 辅助模块，随调用者验收 |
| [core_b_acceptance.py](../../integration/core_b_acceptance.py) | 私有 PostgreSQL | Exercise fixed-source manifests/conversations without automatic retrieval. | 有[报告引用](../VERIFICATION-CORE-B.md)，未单列通过 |
| [core_b_factory_benchmark.py](../../integration/core_b_factory_benchmark.py) | 私有 PostgreSQL | Measure fixed-version Core-B Factory previews on an isolated PostgreSQL database. | 有[报告引用](../VERIFICATION-CORE-B.md)，未单列通过 |
| [core_b_local_model.py](../../integration/core_b_local_model.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Three fixed-source turns through a deployment-owned loopback llama.cpp endpoint. | 有[报告引用](../VERIFICATION-CORE-B.md)，未单列通过 |
| [core_b_revocation.py](../../integration/core_b_revocation.py) | 私有 PostgreSQL | Hold a loopback provider reply while changing and restoring the actor's grant. | 有[报告引用](../VERIFICATION-CORE-B.md)，未单列通过 |
| [core_c0_joint.py](../../integration/core_c0_joint.py) | 私有 PostgreSQL | Black-box Core-C0 fixed context snapshot and conversation integration acceptance. | 有[报告引用](../VERIFICATION-CORE-C0.md)，未单列通过 |
| [core_c0_model.py](../../integration/core_c0_model.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Capture the actual local model request for an explicitly pinned UTF-8 excerpt. | 有[报告引用](../VERIFICATION-CORE-C0.md)，未单列通过 |
| [core_c1_corrupt_recovery.py](../../integration/core_c1_corrupt_recovery.py) | 私有 PostgreSQL | Lose the process before its send checkpoint, damage the prepared ledger, then restart. | 有[报告引用](../VERIFICATION-CORE-C1.md)，未单列通过 |
| [core_c1_joint.py](../../integration/core_c1_joint.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Real loopback llama.cpp experiment and archive drafts from an upgraded R1 database. | 有[报告引用](../VERIFICATION-CORE-C1.md)，未单列通过 |
| [core_c1_platform_bench.py](../../integration/core_c1_platform_bench.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Single-client C.1 platform benchmark on disposable PostgreSQL and a pinned native model. | 有[报告引用](../VERIFICATION-CORE-C1.md)，未单列通过 |
| [core_c1_sources.py](../../integration/core_c1_sources.py) | 私有 PostgreSQL | Fixed-source v2 through HTTP, using a disposable PostgreSQL and external Blob store. | 有[报告引用](../VERIFICATION-CORE-C1.md)，未单列通过 |
| [core_c1_tokenizer.py](../../integration/core_c1_tokenizer.py) | 相应模式的本机服务/模型文件 | Compare exact Go admission counts with a pinned native template/tokenizer and chat usage. | 有[报告引用](../VERIFICATION-CORE-C1.md)，未单列通过 |
| [core_c2_joint.py](../../integration/core_c2_joint.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Populated C.1 migration, independent restoration, two native arms and lifecycle checks. | 有[报告引用](../VERIFICATION-CORE-C2.md)，未单列通过 |
| [core_c2_outputs.py](../../integration/core_c2_outputs.py) | 私有 PostgreSQL | Private response lifecycle via real AEGIS/HTTP/PostgreSQL and a deterministic wire fixture. | 有[报告引用](../VERIFICATION-CORE-C2.md)，未单列通过 |
| [core_c2_projections.py](../../integration/core_c2_projections.py) | 调用方传入的夹具/输入 | Projection contract on a real project, native tokenizer and captured deterministic reply. | 辅助模块，随调用者验收 |
| [core_c2_quality.py](../../integration/core_c2_quality.py) | 调用方传入的夹具/输入 | Independent extractive retention evaluation on a synthetic document holdout. | 辅助模块，随调用者验收 |
| [core_c2_recovery.py](../../integration/core_c2_recovery.py) | 调用方传入的夹具/输入 | Exercise C.2 requests on both sides of the dispatch checkpoint. | 辅助模块，随调用者验收 |
| [core_c2_reuse.py](../../integration/core_c2_reuse.py) | 调用方传入的夹具/输入 | Ordinary private history consent, tested through authenticated HTTP. | 辅助模块，随调用者验收 |
| [core_c31.py](../../integration/core_c31.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Exercise C.3.1 through PostgreSQL, the real encoder, and local llama.cpp. | 有[报告引用](../VERIFICATION-DOCUMENT-FEEDBACK.md)，未单列通过 |
| [core_c31_expansion.py](../../integration/core_c31_expansion.py) | 私有 PostgreSQL | Build, execute, and independently rescore the frozen C.3.1 retrieval expansion. | 有[报告引用](../VERIFICATION-CORE-C3.1-RETRIEVAL-EXPANSION.md)，未单列通过 |
| [core_c31_expansion_paraphrase.py](../../integration/core_c31_expansion_paraphrase.py) | 随仓库夹具/上层传入数据 | Create the paired natural-phrasing fixture without changing any query or gold label. | 未核实 |
| [core_c31_migration.py](../../integration/core_c31_migration.py) | 私有 PostgreSQL | Exercise an actual component-3 database through failure, cutover and paired restore. | 未核实 |
| [core_c31_public_regression.py](../../integration/core_c31_public_regression.py) | 私有 PostgreSQL | Compare frozen strategies on the five published C.3 misses and two insufficient cases. | 未核实 |
| [core_c31_score.py](../../integration/core_c31_score.py) | 命令行指定或随仓库封存的输入 | Recompute retrieved evidence and grade model deliveries without running services. | 未核实 |
| [core_c31_variants.py](../../integration/core_c31_variants.py) | 相应模式的本机服务/模型文件 | Run one-variable Qwen comparisons on disclosed historical ordinary-document prompts. | 未核实 |
| [core_c3_capacity.py](../../integration/core_c3_capacity.py) | 私有 PostgreSQL | Measure authenticated G8 search, selected-source freeze and exact readback. | 未核实 |
| [core_c3_capacity_replay.py](../../integration/core_c3_capacity_replay.py) | 命令行指定或随仓库封存的输入 | Verify complete cells in split C.3 traces, including an interrupted gzip stream. | 有[报告引用](../VERIFICATION-CORE-C3.md)，未单列通过 |
| [core_c3_cost.py](../../integration/core_c3_cost.py) | 命令行指定或随仓库封存的输入 | Recompute Core-C.3 costs from measured arms and search traces. No access to answers or gold. | 有[报告引用](../VERIFICATION-CORE-C3.md)，未单列通过 |
| [core_c3_flash.py](../../integration/core_c3_flash.py) | 外部调用模式另需凭据 | Replay the sealed synthetic C.3 messages against the named official DeepSeek endpoint. | 有[报告引用](../VERIFICATION-CORE-C3-FLASH.md)，未单列通过 |
| [core_c3_flash_contract.py](../../integration/core_c3_flash_contract.py) | 随仓库夹具/上层传入数据 | Use a temporary Go test overlay to validate stored replies with the production decoder. | 有[报告引用](../VERIFICATION-CORE-C3-FLASH.md)，未单列通过 |
| [core_c3_flash_count.py](../../integration/core_c3_flash_count.py) | 外部调用模式另需凭据 | Replay two disclosed, synthetic count=7 records, outside the ordinary-document denominator. | 未核实 |
| [core_c3_flash_native.py](../../integration/core_c3_flash_native.py) | 命令行指定或随仓库封存的输入 | Supplementary semantic review of raw model text, including protocol-rejected drafts. | 有[报告引用](../VERIFICATION-CORE-C3-FLASH.md)，未单列通过 |
| [core_c3_flash_score.py](../../integration/core_c3_flash_score.py) | 命令行指定或随仓库封存的输入 | Post-hoc Flash comparison on frozen C.3 document inputs. Offline packets and scoring. | 有[报告引用](../VERIFICATION-CORE-C3-FLASH.md)，未单列通过 |
| [core_c3_historical.py](../../integration/core_c3_historical.py) | 私有 PostgreSQL | Replay the disclosed B2/B4 G8 HTTP tests and independently rescore stored rows. | 有[报告引用](../VERIFICATION-CORE-C3.md)，未单列通过 |
| [core_c3_packets.py](../../integration/core_c3_packets.py) | 命令行指定或随仓库封存的输入 | Recreate shuffled, arm-masked reader packets from captured model inputs and outputs. | 有[报告引用](../VERIFICATION-CORE-C3.md)，未单列通过 |
| [core_c3_retrieval.py](../../integration/core_c3_retrieval.py) | 调用方传入的夹具/输入 | Black-box helpers for the frozen G8 ordinary-document evaluation. | 辅助模块，随调用者验收 |
| [core_c3_run.py](../../integration/core_c3_run.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Execute the sealed C.3 comparison on the production API and captured loopback provider. | 有[报告引用](../VERIFICATION-CORE-C3.md)，未单列通过 |
| [core_c3_score.py](../../integration/core_c3_score.py) | 命令行指定或随仓库封存的输入 | Offline independent recomputation from sealed fixtures, actual wire bytes and masked judgments. | 有[报告引用](../VERIFICATION-CORE-C3.md)，未单列通过 |
| [core_c_final_ab1.py](../../integration/core_c_final_ab1.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Prepared fixed-input A and bounded B1 comparison on the already sealed holdout. | 未核实 |
| [core_c_final_ab1_score.py](../../integration/core_c_final_ab1_score.py) | 命令行指定或随仓库封存的输入 | Build arm-masked judging packets from the actual provider traces. | 未核实 |
| [core_c_final_holdout_collect.py](../../integration/core_c_final_holdout_collect.py) | 私有 PostgreSQL | Collect the frozen final holdout through loopback HTTP from public inputs only. | 未核实 |
| [core_c_final_holdout_freeze.py](../../integration/core_c_final_holdout_freeze.py) | 命令行指定或随仓库封存的输入 | Validate independent author packets and freeze public and offline scoring inputs. | 未核实 |
| [core_c_final_holdout_score.py](../../integration/core_c_final_holdout_score.py) | 命令行指定或随仓库封存的输入 | Offline Core-C holdout scoring from frozen inputs and observed HTTP receipts. | 未核实 |
| [core_c_final_holdout_t0.py](../../integration/core_c_final_holdout_t0.py) | 命令行指定或随仓库封存的输入 | Count sealed public complete-source requests locally. This command never dispatches. | 未核实 |
| [core_r1_contracts.py](../../integration/core_r1_contracts.py) | jsonschema | Validate the named frozen design contracts independently of the HTTP slice. | 有[报告引用](../VERIFICATION-CORE-R1.md)，未单列通过 |
| [core_r1_faults.py](../../integration/core_r1_faults.py) | 私有 PostgreSQL | R.1 execution fault controls on a disposable PostgreSQL cluster and HTTP service. | 有[报告引用](../VERIFICATION-CORE-R1.md)，未单列通过 |
| [core_r1_slices.py](../../integration/core_r1_slices.py) | 私有 PostgreSQL、jsonschema | Core R.1 fixed in-house fixtures through the public HTTP API and PostgreSQL. | 有[报告引用](../VERIFICATION-CORE-R1.md)，未单列通过 |
| [counter_prompt_b051.py](../../integration/counter_prompt_b051.py) | 私有 PostgreSQL | Check pinned counter prompt variants over the formal service and a local TLS fixture. | 有[报告引用](../VERIFICATION-B05.1-RESULT-VISIBILITY.md)，未单列通过 |
| [counter_research_b04.py](../../integration/counter_research_b04.py) | 私有 PostgreSQL、Blob、固定分词服务，生成模式取决于命令参数 | 计数输入的真实执行、收据、观察及独立配对恢复 | [B04 分配置结果](../VERIFICATION-B04.md) |
| [declared_action_deepseek.py](../../integration/declared_action_deepseek.py) | 私有 PostgreSQL、外部调用模式另需凭据 | One real declared-action run against a cloud provider. | 未核实 |
| [document_feedback.py](../../integration/document_feedback.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Verify bounded document feedback over the production HTTP, PostgreSQL and native model interface. | 有[报告引用](../VERIFICATION-DOCUMENT-FEEDBACK.md)，未单列通过 |
| [document_feedback_bounds.py](../../integration/document_feedback_bounds.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Verify that foreign snapshots and over-window document feedback never dispatch. | 有[报告引用](../VERIFICATION-DOCUMENT-FEEDBACK.md)，未单列通过 |
| [document_feedback_checkpoint.py](../../integration/document_feedback_checkpoint.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Fork the same successful tool-intent checkpoint into raw and compacted history arms. | 有[报告引用](../VERIFICATION-DOCUMENT-FEEDBACK.md)，未单列通过 |
| [document_feedback_expanded.py](../../integration/document_feedback_expanded.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Collect sealed expanded document-feedback traces through the production Go service. | 未核实 |
| [document_feedback_expanded_reader.py](../../integration/document_feedback_expanded_reader.py) | 随仓库夹具/上层传入数据 | Print compact arm-masked source/answer packets from completed expanded case ledgers. | 未核实 |
| [document_feedback_expanded_score.py](../../integration/document_feedback_expanded_score.py) | 命令行指定或随仓库封存的输入 | Recompute frozen ordinary-document quality from local production ledgers and raw replies. | 有[报告引用](../VERIFICATION-DOCUMENT-FEEDBACK-EXPANDED.md)，未单列通过 |
| [document_feedback_flash_a.py](../../integration/document_feedback_flash_a.py) | 外部调用模式另需凭据 | Prepare, send, and verify only the approved Flash A calibration. | 未核实 |
| [document_feedback_flash_bc.py](../../integration/document_feedback_flash_bc.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件、外部调用模式另需凭据 | Run sealed ordinary-document B/C arms through AEGIS and the metered Flash relay. | 未核实 |
| [document_feedback_holdout.py](../../integration/document_feedback_holdout.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Run the sealed feedback tasks locally and score their persisted raw traces offline. | 有[报告引用](../VERIFICATION-DOCUMENT-FEEDBACK.md)，未单列通过 |
| [document_feedback_migration.py](../../integration/document_feedback_migration.py) | 私有 PostgreSQL | Companion compatibility test for offline component 4→5. | 有[报告引用](../VERIFICATION-DOCUMENT-FEEDBACK.md)，未单列通过 |
| [document_feedback_model_baseline.py](../../integration/document_feedback_model_baseline.py) | 命令行指定或随仓库封存的输入 | Replay the expanded A inputs against Flash without enabling any tools. | 未核实 |
| [document_semantics_v2.py](../../integration/document_semantics_v2.py) | 命令行指定或随仓库封存的输入 | Replay a scoped document semantics revision without rewriting historical evidence. | 未核实 |
| [endurance_status.py](../../integration/endurance_status.py) | 命令行指定或随仓库封存的输入 | Read endurance checkpoints in the same Linux environment that started them. | 有[报告引用](../VERIFICATION-v0.3.0.md)，未单列通过 |
| [endurance_v030.py](../../integration/endurance_v030.py) | 私有 PostgreSQL、独立长稳环境 | Run deterministic executions for real elapsed time. A JSON checkpoint survives each sample. | 有[报告引用](../VERIFICATION-v0.3.0.md)，未单列通过 |
| [endurance_v040.py](../../integration/endurance_v040.py) | 私有 PostgreSQL、独立长稳环境 | Sustained, measurable archive workload; every checkpoint remains readable during the run. | 有[报告引用](../VERIFICATION-v0.4.0.md)，未单列通过 |
| [export_check_b03.py](../../integration/export_check_b03.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Black-box B03 export-check acceptance with a local, content-driven response fixture. | 有[报告引用](../VERIFICATION-B03-EXPORT-CHECK.md)，未单列通过 |
| [export_check_faults_b03.py](../../integration/export_check_faults_b03.py) | 私有 PostgreSQL、固定分词服务、自制导出器、确定性回执 | 故障后的状态、回执、幂等及授权检查 | [B03 定向故障验收](../VERIFICATION-B03-EXPORT-CHECK.md) |
| [export_field_feedback.py](../../integration/export_field_feedback.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件、外部调用模式另需凭据 | Bounded exporter regression using actual R.1 executions and Core-B turns. | 未核实 |
| [export_field_feedback_recovery.py](../../integration/export_field_feedback_recovery.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Verify R.1 exporter feedback products survive a service restart after provider unknown. | 有[报告引用](../VERIFICATION-PLATFORM-PROVIDER-B01.md)，未单列通过 |
| [factory_compatibility_b10.py](../../integration/factory_compatibility_b10.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Fixed Factory compositions tested through Core-B on ordinary inventory text. | 有[报告引用](../VERIFICATION-B10.md)，未单列通过 |
| [feedback_contract_migration.py](../../integration/feedback_contract_migration.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Verify the real fixed-context v7→v8 feedback-contract migration. | 有[报告引用](../VERIFICATION-CONTEXT-A01.md)，未单列通过 |
| [fixture_declaration_authz.py](../../integration/fixture_declaration_authz.py) | 私有 PostgreSQL、两种固定能力声明、本机服务 | 从新库构造历史空摘要授权，检查拒绝、重新授权、适配器变化及恢复原声明时的 HTTP 准入 | [本轮实库对照](VERIFICATION-TEST-INFRA.md)，五项状态符合预期，零执行 |
| [fixtures/context_selection_holdout/build.py](../../integration/fixtures/context_selection_holdout/build.py) | 随仓库夹具/上层传入数据 | Compile hand-authored ordinary-document cases into sealed public and gold data. | 未核实 |
| [fixtures/context_selection_tradeoff/build.py](../../integration/fixtures/context_selection_tradeoff/build.py) | 随仓库夹具/上层传入数据 | Compile original authoring rows into public inputs and separate evidence labels. | 未核实 |
| [fixtures/controlled_feedback_pair/verify.py](../../integration/fixtures/controlled_feedback_pair/verify.py) | 随仓库夹具/上层传入数据 | Validate only the synthetic Core-R.1 feedback receipts. No network or tools run. | 有[报告引用](../VERIFICATION-CONTEXT-SELECTOR-SUFFICIENCY.md)，未单列通过 |
| [fixtures/track_c02/validate_preparation.py](../../integration/fixtures/track_c02/validate_preparation.py) | jsonschema | Verify Track-C02 draft schema and reproducibility of its fixture mutations. | 有[报告引用](../VERIFICATION-TRACK-C02-PREP.md)，未单列通过 |
| [frontend_read_regression.sh](../../integration/frontend_read_regression.sh) | Bash、锁定的前端依赖、Node；内存替身 | 私有读取换代、迟到响应、API 错误和分页回调 | 本次新增 |
| [graph_cases.py](../../integration/graph_cases.py) | 调用方传入的夹具/输入 | Focused HTTP assertions for graph versions, edges, paging, and archival. | 辅助模块，随调用者验收 |
| [http_fixture.py](../../integration/http_fixture.py) | 由调用者提供本机服务、合成账号 | 共享 HTTP 夹具与状态断言 | 辅助模块 |
| [joint_migration_b09.py](../../integration/joint_migration_b09.py) | 私有 PostgreSQL、固定 Git 历史或旧二进制 | Migrate actual B08 records and verify B08/Track-C01 compatibility on schema 11. | 有[报告引用](../VERIFICATION-B09-JOINT.md)，未单列通过 |
| [joint_migration_b10.py](../../integration/joint_migration_b10.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件、固定 Git 历史或旧二进制 | Check a joint successor against exact schema-11 history, with isolated DB/Blob recovery. | 有[报告引用](../VERIFICATION-B10-JOINT.md)，未单列通过 |
| [kernel_cases.py](../../integration/kernel_cases.py) | 调用方传入的夹具/输入 | v0.1.1 assertions against the temporary database and authenticated HTTP API. | 辅助模块，随调用者验收 |
| [large_blob_v030.py](../../integration/large_blob_v030.py) | 私有 PostgreSQL、Go 服务 | Transfer a 64 MiB synthetic document with bounded client memory and fault a real upload filesystem. | [v0.4.1 历史实跑](../verification/v0.4.1/short-regression.txt) |
| [migration.py](../../integration/migration.py) | 私有 PostgreSQL、Go 服务、固定 Git 历史或旧二进制 | 从真实 v1 历史库升至测试指定的当前版本，验证故障回滚及 v1 历史恢复 | [v0.4.1 历史实跑](../verification/v0.4.1/short-regression.txt)；[本次 v15 复核](VERIFICATION-TEST-INFRA.md) |
| [migration_core_a.py](../../integration/migration_core_a.py) | 私有 PostgreSQL、固定 Git 历史或旧二进制 | Upgrade the actual v0.6 Preview database and restore both database/Blob pairs. | 有[报告引用](../VERIFICATION-CORE-A.md)，未单列通过 |
| [migration_core_a1.py](../../integration/migration_core_a1.py) | 私有 PostgreSQL、固定 Git 历史或旧二进制 | Upgrade a v6 database created by the Core-A acceptance binary, including snapshots and Blob data. | 有[报告引用](../VERIFICATION-CORE-A1.md)，未单列通过 |
| [migration_core_a2.py](../../integration/migration_core_a2.py) | 私有 PostgreSQL、固定 Git 历史或旧二进制 | Upgrade and independently restore a v7 service fixture with immutable v3 snapshots and Blob data. | 有[报告引用](../VERIFICATION-CORE-A2.md)，未单列通过 |
| [migration_core_a3.py](../../integration/migration_core_a3.py) | 私有 PostgreSQL、固定 Git 历史或旧二进制 | Exercise the independent component migration on a real populated Core-A.2 database. | 有[报告引用](../VERIFICATION-CORE-A3.md)，未单列通过 |
| [migration_core_b.py](../../integration/migration_core_b.py) | 私有 PostgreSQL、固定 Git 历史或旧二进制 | Exercise the independent component migration on a real populated Core-A.2 database. | 有[报告引用](../VERIFICATION-CORE-B.md)，未单列通过 |
| [migration_core_c0.py](../../integration/migration_core_c0.py) | 私有 PostgreSQL、固定 Git 历史或旧二进制 | Exercise Core-C.0 upgrades from A2, A3 and Core-B histories on real PostgreSQL. | 有[报告引用](../VERIFICATION-CORE-C0.md)，未单列通过 |
| [migration_core_c1.py](../../integration/migration_core_c1.py) | 私有 PostgreSQL、固定 Git 历史或旧二进制 | Offline R1 -> C1, populated by the archived R1 program. All data are synthetic. | 未核实 |
| [migration_core_r1.py](../../integration/migration_core_r1.py) | 私有 PostgreSQL、固定 Git 历史或旧二进制 | Upgrade a populated Core-C.0 schema v8 to R1/v9 with paired recovery checks. | 有[报告引用](../VERIFICATION-CORE-R1.md)，未单列通过 |
| [migration_r1_input_sizes.py](../../integration/migration_r1_input_sizes.py) | 私有 PostgreSQL、固定 Git 历史或旧二进制 | Exercise the R1/v9 fixed-input-size amendment with an archived v9 writer and a real private database. | 有[报告引用](../VERIFICATION-CORE-R1.md)，未单列通过 |
| [migration_v3.py](../../integration/migration_v3.py) | 私有 PostgreSQL、Go 服务、固定 Git 历史或旧二进制 | 从 v2 升级，验证故障回滚、重放、历史数据和恢复兼容 | [v0.4.1 历史实跑](../verification/v0.4.1/short-regression.txt)；[本次 v15 复核](VERIFICATION-TEST-INFRA.md) |
| [migration_v4.py](../../integration/migration_v4.py) | 私有 PostgreSQL、Go 服务、固定 Git 历史或旧二进制 | Upgrade a populated ab2c7a7 database. Restore pre-upgrade dump and v4 DB/file bundle independently. | [v0.4.1 历史实跑](../verification/v0.4.1/short-regression.txt) |
| [migration_v5.py](../../integration/migration_v5.py) | 私有 PostgreSQL、Go 服务、固定 Git 历史或旧二进制 | Upgrade an actual e846c25 project, including real v4 execution/permissions and an external artifact. | [v0.4.1 历史实跑](../verification/v0.4.1/short-regression.txt) |
| [multireview_v030.py](../../integration/multireview_v030.py) | 私有 PostgreSQL、Go 服务 | Black-box v0.3.0 multi-evidence review checks on a disposable PostgreSQL cluster. | [v0.4.1 历史实跑](../verification/v0.4.1/short-regression.txt) |
| [platform_benchmark.py](../../integration/platform_benchmark.py) | 私有 PostgreSQL | Reproducible local end-to-end benchmark for the AEGIS v0.1.1 platform. | 有[报告引用](../VERIFICATION-v0.1.1.md)，未单列通过 |
| [platform_contracts_v041.py](../../integration/platform_contracts_v041.py) | 私有 PostgreSQL、Go 服务、固定 Git 历史或旧二进制、jsonschema | Read an archive produced by the exact v0.4.0 service through the public v0.4.1 API. | [v0.4.1 历史实跑](../verification/v0.4.1/short-regression.txt) |
| [provider_budget_b052.py](../../integration/provider_budget_b052.py) | 私有 PostgreSQL | Cloud byte admission, independent generation budgets and receipt regressions. | 有[报告引用](../VERIFICATION-B05.2-BUDGET-CONTRACT.md)，未单列通过 |
| [provider_compatibility_b08.py](../../integration/provider_compatibility_b08.py) | 私有 PostgreSQL | Matched OpenAI and DeepSeek wire checks against an isolated loopback HTTPS fixture. | 有[报告引用](../VERIFICATION-B08.md)，未单列通过 |
| [provider_pair_restore_i01.py](../../integration/provider_pair_restore_i01.py) | 私有 PostgreSQL | Isolated PostgreSQL+Blob restore for the B01 deterministic provider dispatch fixture. | 有[报告引用](../VERIFICATION-B08.md)，未单列通过 |
| [provider_projection_i01.py](../../integration/provider_projection_i01.py) | 私有 PostgreSQL、外部调用模式另需凭据 | Verify the joint A01 projection and B01 Provider through the normal service. | 有[报告引用](../VERIFICATION-B03-EXPORT-CHECK.md)，未单列通过 |
| [provider_runtime_b01.py](../../integration/provider_runtime_b01.py) | 私有 PostgreSQL、外部调用模式另需凭据 | B01 standalone service invocation and HTTPS transport acceptance on synthetic inputs. | 有[报告引用](../VERIFICATION-B07.md)，未单列通过 |
| [public_lists_v041.py](../../integration/public_lists_v041.py) | 私有 PostgreSQL、Go 服务 | Black-box tests for v0.4.1 public list and material-detail reads. | [v0.4.1 历史实跑](../verification/v0.4.1/short-regression.txt) |
| [public_query_benchmark_v06.py](../../integration/public_query_benchmark_v06.py) | 私有 PostgreSQL | Authenticated loopback reads, repeated against an independently populated schema 5 database. | 有[报告引用](../VERIFICATION-v0.6-PREVIEW.md)，未单列通过 |
| [r1_research_lineage.py](../../integration/r1_research_lineage.py) | 私有 PostgreSQL | Run the focused R1 provenance test in a disposable private PostgreSQL cluster. | 有[报告引用](../VERIFICATION-CORE-R1.md)，未单列通过 |
| [research_acceptance.py](../../integration/research_acceptance.py) | 私有 PostgreSQL、Go 服务 | Black-box research archive and human review flow in a disposable private PostgreSQL cluster. | [v0.4.1 历史实跑](../verification/v0.4.1/short-regression.txt) |
| [research_benchmark.py](../../integration/research_benchmark.py) | 私有 PostgreSQL | Measure localhost HTTP archive operations on three populated PostgreSQL datasets. | 有[报告引用](../VERIFICATION-v0.2.0.md)，未单列通过 |
| [research_pair_restore_b04.py](../../integration/research_pair_restore_b04.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Independent restore of actual B03/A03 product state using synthetic Provider receipts. | 有[报告引用](../VERIFICATION-B04.md)，未单列通过 |
| [research_product_b053.py](../../integration/research_product_b053.py) | 私有 PostgreSQL | Exercise the joint service with archived replies and explicitly confirmed controls. | 有[报告引用](../VERIFICATION-B05.3-JOINT.md)，未单列通过 |
| [runtime_benchmark.py](../../integration/runtime_benchmark.py) | 私有 PostgreSQL | Repeated small batches. Latency endpoints, per-child usage and successful cleanup are measured separately. | 未核实 |
| [runtime_v030.py](../../integration/runtime_v030.py) | 私有 PostgreSQL、Go 服务 | Real checksum execution against an isolated database, filesystem and local process. | [v0.4.1 历史实跑](../verification/v0.4.1/short-regression.txt) |
| [stderr_fixture_b052.py](../../integration/stderr_fixture_b052.py) | 私有 PostgreSQL | Capture a real nonempty stderr member from the existing fixed local counter. | 有[报告引用](../VERIFICATION-B05.2-BUDGET-CONTRACT.md)，未单列通过 |
| [track_c01.py](../../integration/track_c01.py) | 私有 PostgreSQL | Track-C01 real PostgreSQL/Blob acceptance with a deterministic loopback receiver. | 有[报告引用](../VERIFICATION-B09-JOINT.md)，未单列通过 |
| [track_c02.py](../../integration/track_c02.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Track-C02 acceptance with real PostgreSQL, Blob data and existing Core-B transport. | 有[报告引用](../VERIFICATION-B10-JOINT.md)，未单列通过 |
| [track_c021_atomic.py](../../integration/track_c021_atomic.py) | 私有 PostgreSQL | TC021-R01/R03: real PostgreSQL atomic pure-step checkpoint and recovery. | 有[报告引用](../VERIFICATION-TRACK-C02.1.md)，未单列通过 |
| [track_c021_fixed_inputs.py](../../integration/track_c021_fixed_inputs.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Exercise the authoritative LIM-22 projection against Go, PostgreSQL and Blob. | 有[报告引用](../VERIFICATION-B11.md)，未单列通过 |
| [track_c021_lifecycle.py](../../integration/track_c021_lifecycle.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | AUD-004 real locks at delivery, result commit and downstream consumption. | 有[报告引用](../VERIFICATION-TRACK-C02.1.md)，未单列通过 |
| [track_c021_transactions.py](../../integration/track_c021_transactions.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Controlled PostgreSQL transaction-order acceptance for TC021-R02. | 有[报告引用](../VERIFICATION-TRACK-C02.1.md)，未单列通过 |
| [track_c02_legacy_v2.py](../../integration/track_c02_legacy_v2.py) | 私有 PostgreSQL | Verify upgraded v2 fixed-input Workflow history from the exact v11 baseline. | 有[报告引用](../VERIFICATION-B10-JOINT.md)，未单列通过 |
| [track_c02_model_preflight.py](../../integration/track_c02_model_preflight.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Measure one existing v2 Core-B invocation before any Track-C02 shared changes. | 有[报告引用](../VERIFICATION-TRACK-C02-PREP.md)，未单列通过 |
| [track_c02_verify_receipt.py](../../integration/track_c02_verify_receipt.py) | 命令行指定或随仓库封存的输入 | Independently reconcile the saved real Track-C02 request, result and consumption. | 有[报告引用](../VERIFICATION-TRACK-C02.md)，未单列通过 |
| [track_c03_signed_workflow.py](../../integration/track_c03_signed_workflow.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Verify Workflow rejects signed references without changing the ordinary Artifact path. | 有[报告引用](../VERIFICATION-B12-AUD009.md)，未单列通过 |
| [track_c_aud012_cutover.py](../../integration/track_c_aud012_cutover.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Run the ordinary Runtime R02 boundary matrix across an isolated v12/v13 cutover. | 有[报告引用](../VERIFICATION-B12-AUD012.md)，未单列通过 |
| [track_c_aud016_commit_ack.py](../../integration/track_c_aud016_commit_ack.py) | 私有 PostgreSQL | Drop a real PostgreSQL COMMIT acknowledgement on the loopback test wire. | 未核实 |
| [track_c_aud016_faults.py](../../integration/track_c_aud016_faults.py) | 私有 PostgreSQL | AUD-016 signed Runtime faults, using only the B12 deterministic receiver. | 未核实 |
| [track_c_research_review_brief.py](../../integration/track_c_research_review_brief.py) | 私有 PostgreSQL、Blob、固定分词服务、确定性回执 | 计数实验后的草稿、实际来源、私有读取与授权换代 | [工作台实库验收](../VERIFICATION-TRACK-C-RESEARCH-WORKBENCH.md) |
| [verify_research_short.sh](../../integration/verify_research_short.sh) | Linux、PostgreSQL、Go、固定 llama-server/GGUF，仅本机分词 | 复核草稿、计数配对恢复、导出故障，各自保存报告 | 本次新增 |
| [verify_research_wiring.py](../../integration/verify_research_wiring.py) | Python 标准库与 sh；临时命令替身 | 验证开关、子套件退出码和报告留存，未启动服务 | 本次新增 |
| [verify_v030.sh](../../integration/verify_v030.sh) | Linux、Go、Python、PostgreSQL、Docker、历史 Git 对象 | v0.3 累积短回归，检查点文件仅用于读取 | [历史总入口日志](../verification/v0.4.1/short-regression.txt) |
| [verify_v040.sh](../../integration/verify_v040.sh) | 同 v0.3，增加 v4 归档与配置测试 | 调用 v0.3 并验证归档配置与升级 | [历史总入口日志](../verification/v0.4.1/short-regression.txt) |
| [verify_v041.sh](../../integration/verify_v041.sh) | 同 v0.4，另需 Python jsonschema；研究开关默认关闭 | v0.4.1 公共契约与全部下层短回归 | [历史默认路径通过](../verification/v0.4.1/short-regression.txt) |
| [workbench_browser_v06.py](../../integration/workbench_browser_v06.py) | 私有 PostgreSQL、浏览器及工作台 | Run the production SPA in a browser against disposable Go/PostgreSQL fixtures. | 有[报告引用](../VERIFICATION-B06.md)，未单列通过 |
| [workbench_research_b.py](../../integration/workbench_research_b.py) | 私有 PostgreSQL | Isolated browser exercise for the B-line workbench without model invocation. | 有[报告引用](../VERIFICATION-RESEARCH-WORKBENCH-B.md)，未单列通过 |
| [workbench_review_b.py](../../integration/workbench_review_b.py) | 私有 PostgreSQL、相应模式的本机服务/模型文件 | Browser verification of the private run list and the read-only review brief. | 有[报告引用](../VERIFICATION-RESEARCH-WORKBENCH-B-READS.md)，未单列通过 |
| [workflow_core_a_benchmark.py](../../integration/workflow_core_a_benchmark.py) | 私有 PostgreSQL | Benchmark the actual Core-A admission, WorkUnit claims and durable checkpoints. | 有[报告引用](../VERIFICATION-CORE-A.md)，未单列通过 |
| [workflow_core_a_cases.py](../../integration/workflow_core_a_cases.py) | 私有 PostgreSQL | Deterministic faults on the durable Job/step boundary, isolated PostgreSQL only. | 有[报告引用](../VERIFICATION-CORE-A.md)，未单列通过 |
| [workflow_core_a_fairness.py](../../integration/workflow_core_a_fairness.py) | 私有 PostgreSQL | Real API submissions beyond the scheduler's first scan page on an isolated PG. | 有[报告引用](../VERIFICATION-CORE-A.md)，未单列通过 |
