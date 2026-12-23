# AEGIS 本地测试源码全量目录（2026-12-23）

本目录是文件级盘点，说明测试分布与版本差异。**没有把每个文件、函数或脚本当作一次已通过的测试。**
结果、首次失败和证据强度见[测试说明与执行记录](LOCAL_TEST_STATUS_2026-12-23.md)。逐文件字节摘要见[机器可读清单](local-test-inventory-20261223.json)。

开发基线：`54e95aa4b32167e549fd8de3e7981422507a3e3b`；推送前 main：`b4ae53057d9991e7249c415d453a1ef46029d851`。存在于 main 不表示文件字节相同。

版本列：`同 main`＝本地文件与 main 基线字节相同；`main 中版本不同`＝路径已存在但字节不同；`仅开发分支`＝已提交到本地开发分支但 main 无此路径；`本地未跟踪`＝仅在工作树中。新文档提交不携带后三类产品代码。

## Go 测试

共 155 个 `_test.go`：154 个已跟踪，1 个本地未跟踪。文件内的静态函数数不包含动态子测试，不能代替覆盖率或运行结果。

### `integration`（3 文件）

带标签的跨包、事务与审计检查

| 文件 | 构建条件 | 静态 Test 函数数 | 版本 |
|---|---|---:|---|
| `audit_test.go` | `integration` | 1 | 同 main |
| `execution_test.go` | `integration` | 1 | 同 main |
| `r1_research_lineage_test.go` | `integration` | 1 | 同 main |

### `internal/agentcap`（4 文件）

能力标识、会话、协议帧与信任

| 文件 | 构建条件 | 静态 Test 函数数 | 版本 |
|---|---|---:|---|
| `frame_test.go` | `无显式 build tag` | 1 | 同 main |
| `registry_test.go` | `无显式 build tag` | 6 | 同 main |
| `session_test.go` | `无显式 build tag` | 7 | 同 main |
| `skill_trust_test.go` | `无显式 build tag` | 2 | 同 main |

### `internal/agentconfig`（2 文件）

配置、目录与快照

| 文件 | 构建条件 | 静态 Test 函数数 | 版本 |
|---|---|---:|---|
| `agentconfig_test.go` | `无显式 build tag` | 3 | 同 main |
| `redteam_catalog_test.go` | `无显式 build tag` | 1 | 同 main |

### `internal/agentruntime`（19 文件）

Provider、协议、结果格式与拒绝分类

| 文件 | 构建条件 | 静态 Test 函数数 | 版本 |
|---|---|---:|---|
| `cloud_test.go` | `无显式 build tag` | 7 | 同 main |
| `cloud_wire_capacity_test.go` | `无显式 build tag` | 1 | 同 main |
| `context_selection_test.go` | `无显式 build tag` | 8 | 同 main |
| `contract_test.go` | `无显式 build tag` | 3 | 同 main |
| `document_test.go` | `无显式 build tag` | 2 | 同 main |
| `export_field_check_test.go` | `无显式 build tag` | 2 | 同 main |
| `output_issue_test.go` | `无显式 build tag` | 3 | 同 main |
| `provider_test.go` | `无显式 build tag` | 2 | 同 main |
| `question_check_test.go` | `无显式 build tag` | 5 | 同 main |
| `question_proposal_test.go` | `无显式 build tag` | 6 | 同 main |
| `redteam_action_test.go` | `无显式 build tag` | 10 | 同 main |
| `research_step_correction_test.go` | `无显式 build tag` | 1 | 同 main |
| `research_step_diagnose_test.go` | `无显式 build tag` | 3 | 仅开发分支 |
| `research_step_guidance_test.go` | `无显式 build tag` | 2 | 同 main |
| `research_step_test.go` | `无显式 build tag` | 6 | 同 main |
| `research_wire_test.go` | `无显式 build tag` | 2 | 同 main |
| `selection_json_object_test.go` | `无显式 build tag` | 2 | 同 main |
| `signed_http_test.go` | `无显式 build tag` | 2 | 同 main |
| `transport_outcome_test.go` | `无显式 build tag` | 1 | 同 main |

### `internal/artifact`（1 文件）

制品流与字节完整性

| 文件 | 构建条件 | 静态 Test 函数数 | 版本 |
|---|---|---:|---|
| `stream_test.go` | `无显式 build tag` | 2 | 同 main |

### `internal/bootstrap`（1 文件）

迁移文件与版本结构

| 文件 | 构建条件 | 静态 Test 函数数 | 版本 |
|---|---|---:|---|
| `schema_test.go` | `无显式 build tag` | 1 | 同 main |

### `internal/catalog`（1 文件）

材料和成员输入边界

| 文件 | 构建条件 | 静态 Test 函数数 | 版本 |
|---|---|---:|---|
| `catalog_test.go` | `无显式 build tag` | 2 | 同 main |

### `internal/checktool`（1 文件）

本地校验器与取消收敛

| 文件 | 构建条件 | 静态 Test 函数数 | 版本 |
|---|---|---:|---|
| `checktool_test.go` | `linux` | 4 | 同 main |

### `internal/componentgraph`（1 文件）

组件依赖图

| 文件 | 构建条件 | 静态 Test 函数数 | 版本 |
|---|---|---:|---|
| `graph_test.go` | `无显式 build tag` | 1 | 同 main |

### `internal/contextmanager`（10 文件）

固定来源、上下文投影与紧凑视图

| 文件 | 构建条件 | 静态 Test 函数数 | 版本 |
|---|---|---:|---|
| `context_test.go` | `无显式 build tag` | 6 | 同 main |
| `experiment_evidence_test.go` | `无显式 build tag` | 6 | 同 main |
| `fixed_test.go` | `无显式 build tag` | 1 | 同 main |
| `fixed_v2_test.go` | `无显式 build tag` | 3 | 同 main |
| `history_test.go` | `无显式 build tag` | 1 | 同 main |
| `research_compact_replay_test.go` | `无显式 build tag` | 1 | 同 main |
| `research_compact_test.go` | `无显式 build tag` | 4 | 同 main |
| `research_handoff_test.go` | `无显式 build tag` | 1 | 同 main |
| `research_state_test.go` | `无显式 build tag` | 1 | 同 main |
| `selection_test.go` | `无显式 build tag` | 5 | 同 main |

### `internal/coreb`（27 文件）

消息、计量、历史、回执与调用生命周期

| 文件 | 构建条件 | 静态 Test 函数数 | 版本 |
|---|---|---:|---|
| `admission_test.go` | `无显式 build tag` | 3 | 同 main |
| `c1_bench_test.go` | `无显式 build tag` | 1 | 同 main |
| `context_selection_fixed_test.go` | `无显式 build tag` | 3 | 同 main |
| `context_selection_profile_test.go` | `无显式 build tag` | 1 | 同 main |
| `context_window_policy_test.go` | `无显式 build tag` | 5 | 同 main |
| `contract_redteam_test.go` | `无显式 build tag` | 4 | 同 main |
| `counter_prompt_test.go` | `无显式 build tag` | 2 | 同 main |
| `dispatch_fault_test.go` | `无显式 build tag` | 1 | 同 main |
| `dispatch_trace_integration_test.go` | `integration` | 1 | 同 main |
| `dispatch_trace_test.go` | `无显式 build tag` | 2 | 同 main |
| `document_feedback_profile_test.go` | `无显式 build tag` | 1 | 同 main |
| `history_catalog_test.go` | `无显式 build tag` | 1 | 同 main |
| `history_sources_test.go` | `无显式 build tag` | 1 | 同 main |
| `history_test.go` | `无显式 build tag` | 2 | 同 main |
| `invoke_timeout_test.go` | `无显式 build tag` | 1 | 同 main |
| `provider_ledger_integration_test.go` | `integration` | 1 | 同 main |
| `rejected_output_test.go` | `无显式 build tag` | 5 | 同 main |
| `research_history_capacity_test.go` | `无显式 build tag` | 1 | 同 main |
| `research_source_prompt_test.go` | `无显式 build tag` | 1 | main 中版本不同 |
| `research_state_binding_test.go` | `无显式 build tag` | 3 | 同 main |
| `research_timeline_test.go` | `无显式 build tag` | 1 | 同 main |
| `result_use_integration_test.go` | `integration` | 1 | 同 main |
| `result_use_test.go` | `无显式 build tag` | 2 | 同 main |
| `review_history_test.go` | `无显式 build tag` | 4 | 同 main |
| `state_test.go` | `无显式 build tag` | 2 | 同 main |
| `working_history_dedupe_test.go` | `无显式 build tag` | 9 | 同 main |
| `working_history_test.go` | `无显式 build tag` | 10 | 同 main |

### `internal/execution`（1 文件）

执行接口契约

| 文件 | 构建条件 | 静态 Test 函数数 | 版本 |
|---|---|---:|---|
| `contracts_test.go` | `无显式 build tag` | 5 | 同 main |

### `internal/exportcheck`（54 文件）

委托、问题、引用、成果、黑板与恢复契约

| 文件 | 构建条件 | 静态 Test 函数数 | 版本 |
|---|---|---:|---|
| `accepted_expiry_integration_test.go` | `integration` | 1 | 同 main |
| `blackboard_test.go` | `无显式 build tag` | 2 | 同 main |
| `commission_budget_test.go` | `无显式 build tag` | 7 | 同 main |
| `commission_counter_test.go` | `无显式 build tag` | 5 | 同 main |
| `commission_delivery_test.go` | `无显式 build tag` | 22 | 同 main |
| `commission_quotes_test.go` | `无显式 build tag` | 1 | 同 main |
| `commission_source_test.go` | `无显式 build tag` | 6 | 同 main |
| `commission_test.go` | `无显式 build tag` | 15 | 同 main |
| `context_capability_scope_test.go` | `无显式 build tag` | 4 | 同 main |
| `context_selection_test.go` | `无显式 build tag` | 3 | 同 main |
| `control_inputs_assembly_test.go` | `无显式 build tag` | 1 | 同 main |
| `control_inputs_contract_test.go` | `无显式 build tag` | 4 | 同 main |
| `coordinator_controls_test.go` | `无显式 build tag` | 3 | 同 main |
| `corpus_test.go` | `无显式 build tag` | 7 | 同 main |
| `correction_state_test.go` | `无显式 build tag` | 6 | 同 main |
| `correction_test.go` | `无显式 build tag` | 5 | 同 main |
| `delegation_state_test.go` | `无显式 build tag` | 3 | 同 main |
| `delegation_test.go` | `无显式 build tag` | 20 | 同 main |
| `dsml_correction_test.go` | `无显式 build tag` | 3 | 同 main |
| `finding_brief_test.go` | `无显式 build tag` | 2 | 同 main |
| `finding_claim_evidence_test.go` | `无显式 build tag` | 5 | main 中版本不同 |
| `finding_guidance_scope_test.go` | `无显式 build tag` | 2 | 同 main |
| `finding_reminder_test.go` | `无显式 build tag` | 2 | 同 main |
| `finding_revision_test.go` | `无显式 build tag` | 5 | 同 main |
| `finding_terminal_wording_test.go` | `无显式 build tag` | 2 | 同 main |
| `finding_test.go` | `无显式 build tag` | 6 | 同 main |
| `graph_sync_test.go` | `无显式 build tag` | 3 | 同 main |
| `http_experiment_test.go` | `无显式 build tag` | 2 | 同 main |
| `http_response_citations_test.go` | `无显式 build tag` | 3 | 同 main |
| `http_response_input_guidance_test.go` | `无显式 build tag` | 2 | 同 main |
| `http_response_input_test.go` | `无显式 build tag` | 7 | 同 main |
| `kernel_hardening_test.go` | `无显式 build tag` | 4 | main 中版本不同 |
| `material_query_test.go` | `无显式 build tag` | 6 | 同 main |
| `observation_citation_test.go` | `无显式 build tag` | 3 | 同 main |
| `parallel_delegation_test.go` | `无显式 build tag` | 2 | 同 main |
| `phase4_mission_verifier_test.go` | `无显式 build tag` | 4 | 同 main |
| `plan_decode_test.go` | `无显式 build tag` | 1 | 同 main |
| `profile_test.go` | `无显式 build tag` | 11 | 同 main |
| `question_brief_outcome_test.go` | `无显式 build tag` | 6 | 同 main |
| `question_citation_guidance_test.go` | `无显式 build tag` | 2 | 同 main |
| `question_evidence_test.go` | `无显式 build tag` | 9 | 同 main |
| `question_source_contract_test.go` | `无显式 build tag` | 1 | 同 main |
| `question_state_view_test.go` | `无显式 build tag` | 6 | 同 main |
| `question_step_test.go` | `无显式 build tag` | 8 | 同 main |
| `question_store_integration_test.go` | `integration` | 2 | 同 main |
| `record_question_check_test.go` | `无显式 build tag` | 8 | 同 main |
| `refusal_feedback_scope_test.go` | `无显式 build tag` | 3 | 同 main |
| `refusal_retry_test.go` | `无显式 build tag` | 7 | 同 main |
| `report_test.go` | `无显式 build tag` | 9 | 同 main |
| `review_draft_test.go` | `无显式 build tag` | 4 | 同 main |
| `review_followup_test.go` | `无显式 build tag` | 3 | 同 main |
| `review_sources_test.go` | `无显式 build tag` | 4 | 同 main |
| `supplemental_check_integration_test.go` | `integration` | 1 | 同 main |
| `supplemental_check_test.go` | `无显式 build tag` | 3 | 同 main |

### `internal/modelcapacity`（2 文件）

容量和 Token 计量

| 文件 | 构建条件 | 静态 Test 函数数 | 版本 |
|---|---|---:|---|
| `capacity_test.go` | `无显式 build tag` | 3 | 同 main |
| `token_meter_test.go` | `无显式 build tag` | 7 | 同 main |

### `internal/platform`（1 文件）

权限与错误类型

| 文件 | 构建条件 | 静态 Test 函数数 | 版本 |
|---|---|---:|---|
| `platform_test.go` | `无显式 build tag` | 3 | 同 main |

### `internal/question`（6 文件）

问题账本、证据及更正

| 文件 | 构建条件 | 静态 Test 函数数 | 版本 |
|---|---|---:|---|
| `correct_test.go` | `无显式 build tag` | 2 | 同 main |
| `duplicate_check_test.go` | `无显式 build tag` | 5 | 同 main |
| `evidence_test.go` | `无显式 build tag` | 7 | 同 main |
| `proposal_test.go` | `无显式 build tag` | 8 | 同 main |
| `question_test.go` | `无显式 build tag` | 20 | 同 main |
| `restore_test.go` | `无显式 build tag` | 5 | 同 main |

### `internal/r1fixture`（7 文件）

受控夹具、声明与回执

| 文件 | 构建条件 | 静态 Test 函数数 | 版本 |
|---|---|---:|---|
| `authz_probe_test.go` | `无显式 build tag` | 10 | 同 main |
| `declaration_test.go` | `无显式 build tag` | 5 | 同 main |
| `envelope_test.go` | `无显式 build tag` | 6 | 同 main |
| `fixture_test.go` | `linux && amd64` | 9 | 同 main |
| `ledger_case_test.go` | `无显式 build tag` | 4 | 同 main |
| `material_test.go` | `无显式 build tag` | 2 | 同 main |
| `probe_test.go` | `无显式 build tag` | 6 | 同 main |

### `internal/research`（5 文件）

成果、修订、证据关系与图

| 文件 | 构建条件 | 静态 Test 函数数 | 版本 |
|---|---|---:|---|
| `agent_finding_revision_integration_test.go` | `integration` | 1 | 同 main |
| `agent_finding_revision_test.go` | `无显式 build tag` | 3 | 同 main |
| `agent_finding_test.go` | `无显式 build tag` | 2 | 同 main |
| `graph_test.go` | `无显式 build tag` | 3 | 同 main |
| `research_test.go` | `无显式 build tag` | 6 | 同 main |

### `internal/server`（3 文件）

查询、分页与 Context 接口

| 文件 | 构建条件 | 静态 Test 函数数 | 版本 |
|---|---|---:|---|
| `context_contract_test.go` | `无显式 build tag` | 1 | 同 main |
| `list_page_test.go` | `无显式 build tag` | 2 | 同 main |
| `semantic_rank_test.go` | `无显式 build tag` | 1 | 同 main |

### `internal/workflow`（5 文件）

工作单元、调度与围栏

| 文件 | 构建条件 | 静态 Test 函数数 | 版本 |
|---|---|---:|---|
| `core_fence_integration_test.go` | `integration` | 1 | 同 main |
| `core_test.go` | `无显式 build tag` | 4 | 同 main |
| `mock_test.go` | `无显式 build tag` | 2 | 同 main |
| `scheduler_test.go` | `无显式 build tag` | 1 | 同 main |
| `typed_definition_test.go` | `无显式 build tag` | 4 | 同 main |

### `labs/vaultgrid/internal/handlers`（1 文件）

本地未跟踪夹具的处理器检查；本次未发布其代码

| 文件 | 构建条件 | 静态 Test 函数数 | 版本 |
|---|---|---:|---|
| `handlers_test.go` | `无显式 build tag` | 1 | 本地未跟踪 |

## 前端测试

共 23 个测试文件，含 Gateway。类型检查、lint、生产构建和真实浏览器验收是不同检查，不能由 Vitest 的项数代替。

| 路径 | 版本 |
|---|---|
| `frontend/gateway.test.mjs` | 同 main |
| `frontend/src/CommissionDelivery.test.tsx` | 同 main |
| `frontend/src/CommissionLocalCheck.test.tsx` | 同 main |
| `frontend/src/CommissionResources.test.tsx` | 同 main |
| `frontend/src/CommissionSource.test.ts` | main 中版本不同 |
| `frontend/src/CommissionSourceMode.test.tsx` | 同 main |
| `frontend/src/DocumentConversation.test.ts` | 同 main |
| `frontend/src/FixedArtifactPreview.test.tsx` | 同 main |
| `frontend/src/InvocationCompression.test.tsx` | 同 main |
| `frontend/src/InvocationTokenSummary.test.tsx` | 同 main |
| `frontend/src/ProgressiveRead.test.ts` | 同 main |
| `frontend/src/RedTeamReportPanel.test.tsx` | 仅开发分支 |
| `frontend/src/ResearchActivity.test.tsx` | 同 main |
| `frontend/src/ResearchBlackboard.test.tsx` | main 中版本不同 |
| `frontend/src/ResearchReviewCards.test.tsx` | 同 main |
| `frontend/src/ResearchReviewExport.test.tsx` | 同 main |
| `frontend/src/ResearchReviewReads.test.ts` | 同 main |
| `frontend/src/ResearchWorkbench.test.ts` | 同 main |
| `frontend/src/RuntimeStatus.test.ts` | 同 main |
| `frontend/src/archive/professional-config.test.ts` | 同 main |
| `frontend/src/commissionSelection.test.ts` | 同 main |
| `frontend/src/core.test.ts` | 同 main |
| `frontend/src/research/AgentAssessmentStatus.test.tsx` | 同 main |

## Python / Shell 集成入口与辅助文件

共 301 个文件：300 个已跟踪，1 个本地未跟踪。包含驱动、夹具、数据准备、评分和报告助手，**不是 301 项独立测试，也不表示这些脚本都已运行。** 分类按文件名组织，具体测试语义以代码和有版本的原件为准。
旧入口的逐项说明保留在[集成索引](INTEGRATION-INDEX.md)。本次只补全目录和证据，不新增测试执行命令。

### 浏览器与工作台（17 文件）

页面导航、读取与控件状态；真实浏览器、后端和身份配置需单独满足。

| 路径 | 版本 |
|---|---|
| `integration/browser_b07.py` | 同 main |
| `integration/browser_capabilities_b02.py` | 同 main |
| `integration/browser_core_a3.py` | 同 main |
| `integration/browser_core_b.py` | 同 main |
| `integration/browser_core_c0.py` | 同 main |
| `integration/browser_core_c1.py` | 同 main |
| `integration/browser_core_c2.py` | 同 main |
| `integration/browser_preview_host.py` | 同 main |
| `integration/browser_product_b06.py` | 同 main |
| `integration/browser_progressive_a091.py` | 同 main |
| `integration/browser_provider_i01.py` | 同 main |
| `integration/browser_workflow_b09.py` | 同 main |
| `integration/browser_workflow_b10.py` | 同 main |
| `integration/browser_workflow_b11.py` | 同 main |
| `integration/workbench_browser_v06.py` | 同 main |
| `integration/workbench_research_b.py` | 同 main |
| `integration/workbench_review_b.py` | 同 main |

### 夹具与夹具自身检查（14 文件）

固定数据、合成环境、准备和自检助手；不等同独立产品验收。

| 路径 | 版本 |
|---|---|
| `integration/fixtures/context_selection_holdout/build.py` | 同 main |
| `integration/fixtures/context_selection_tradeoff/build.py` | 同 main |
| `integration/fixtures/controlled_feedback_pair/verify.py` | 同 main |
| `integration/fixtures/http_docs_lab.py` | 同 main |
| `integration/fixtures/http_identity_lab.py` | 同 main |
| `integration/fixtures/http_shared_reports_lab.py` | 同 main |
| `integration/fixtures/http_transfer_lab.py` | 同 main |
| `integration/fixtures/source_lab.py` | 同 main |
| `integration/fixtures/source_multi_lab.py` | 同 main |
| `integration/fixtures/test_http_docs_lab.py` | 同 main |
| `integration/fixtures/test_http_shared_reports_lab.py` | 同 main |
| `integration/fixtures/test_http_transfer_lab.py` | 同 main |
| `integration/fixtures/test_source_lab.py` | 同 main |
| `integration/fixtures/track_c02/validate_preparation.py` | 同 main |

### 短套件与入口接线（8 文件）

串联历史子套件、开关、失败传播、报告生成及前端读取回归。

| 路径 | 版本 |
|---|---|
| `integration/container_v030.sh` | 同 main |
| `integration/frontend_read_regression.sh` | 同 main |
| `integration/verify_question_context_evidence.py` | 同 main |
| `integration/verify_research_short.sh` | 同 main |
| `integration/verify_research_wiring.py` | 同 main |
| `integration/verify_v030.sh` | 同 main |
| `integration/verify_v040.sh` | 同 main |
| `integration/verify_v041.sh` | 同 main |

### 上下文、文档与计量（126 文件）

来源选择、固定交付、历史与压缩、Token/容量、文档反馈及相关评分助手。

| 路径 | 版本 |
|---|---|
| `integration/context_capacity_a04.py` | 同 main |
| `integration/context_compact_a05.py` | 同 main |
| `integration/context_compact_b05_pair.py` | 同 main |
| `integration/context_contract_v041.py` | 同 main |
| `integration/context_core_a1_cases.py` | 同 main |
| `integration/context_core_a_benchmark.py` | 同 main |
| `integration/context_core_a_benchmark_v2.py` | 同 main |
| `integration/context_core_a_cases.py` | 同 main |
| `integration/context_core_a_resources.py` | 同 main |
| `integration/context_delivery_a04.py` | 同 main |
| `integration/context_history_a07.py` | 同 main |
| `integration/context_history_a08.py` | 同 main |
| `integration/context_history_a08_catalog.py` | 同 main |
| `integration/context_history_a08_probe.py` | 同 main |
| `integration/context_history_parent_a03.py` | 同 main |
| `integration/context_history_recovery_a02.py` | 同 main |
| `integration/context_lifecycle_a06.py` | 同 main |
| `integration/context_progressive_a09.py` | 同 main |
| `integration/context_progressive_cost_a091.py` | 同 main |
| `integration/context_quality_a051.py` | 同 main |
| `integration/context_quality_a051_live.py` | 同 main |
| `integration/context_research_window.py` | 同 main |
| `integration/context_selection.py` | 同 main |
| `integration/context_selection_attribution.py` | 同 main |
| `integration/context_selection_diagnostics.py` | 同 main |
| `integration/context_selection_eval.py` | 同 main |
| `integration/context_selection_explicit_provider.py` | 同 main |
| `integration/context_selection_migration.py` | 同 main |
| `integration/context_selection_openai_transport.py` | 同 main |
| `integration/context_selection_partial_consumer.py` | 同 main |
| `integration/context_selection_policy_versions.py` | 同 main |
| `integration/context_selection_protocol_migration.py` | 同 main |
| `integration/context_selection_score.py` | 同 main |
| `integration/context_selection_security_devset.py` | 同 main |
| `integration/context_selection_security_devset_openai.py` | 同 main |
| `integration/context_selection_security_devset_score.py` | 同 main |
| `integration/context_selection_tradeoff.py` | 同 main |
| `integration/context_selection_tradeoff_score.py` | 同 main |
| `integration/context_selection_transport_test.py` | 同 main |
| `integration/context_selection_wire_audit.py` | 同 main |
| `integration/context_state_live_a03.py` | 同 main |
| `integration/context_stderr_sol_a06.py` | 同 main |
| `integration/context_working_history_a01.py` | 同 main |
| `integration/context_working_view_a02.py` | 同 main |
| `integration/core_a1_ablation.py` | 同 main |
| `integration/core_a1_ablation_archive.py` | 同 main |
| `integration/core_a1_blind_corpus.py` | 同 main |
| `integration/core_a1_blind_eval.py` | 同 main |
| `integration/core_a1_blind_stress.py` | 同 main |
| `integration/core_a1_catalog_stress.py` | 同 main |
| `integration/core_a1_historical_failures.py` | 同 main |
| `integration/core_a1_prepare_perf.py` | 同 main |
| `integration/core_a1_quality_report.py` | 同 main |
| `integration/core_a2_audit.py` | 同 main |
| `integration/core_a2_blind_b2_corpus.py` | 同 main |
| `integration/core_a2_blind_corpus.py` | 同 main |
| `integration/core_a2_blind_eval.py` | 同 main |
| `integration/core_a2_diagnose.py` | 同 main |
| `integration/core_a2_history.py` | 同 main |
| `integration/core_a2_language_control.py` | 同 main |
| `integration/core_a2_profile.py` | 同 main |
| `integration/core_a2_quality_tables.py` | 同 main |
| `integration/core_a2_read_perf.py` | 同 main |
| `integration/core_a2_scale.py` | 同 main |
| `integration/core_a2_semantic.py` | 同 main |
| `integration/core_a3_acceptance.py` | 同 main |
| `integration/core_a3_capacity.py` | 同 main |
| `integration/core_a3_diagnose.py` | 同 main |
| `integration/core_a3_encoder_fixture.py` | 同 main |
| `integration/core_a3_encoder_http.py` | 同 main |
| `integration/core_a3_historical.py` | 同 main |
| `integration/core_a3_holdout.py` | 同 main |
| `integration/core_a_acceptance.py` | 同 main |
| `integration/core_a_fixtures.py` | 同 main |
| `integration/core_c0_joint.py` | 同 main |
| `integration/core_c0_model.py` | 同 main |
| `integration/core_c1_corrupt_recovery.py` | 同 main |
| `integration/core_c1_joint.py` | 同 main |
| `integration/core_c1_platform_bench.py` | 同 main |
| `integration/core_c1_sources.py` | 同 main |
| `integration/core_c1_tokenizer.py` | 同 main |
| `integration/core_c2_joint.py` | 同 main |
| `integration/core_c2_outputs.py` | 同 main |
| `integration/core_c2_projections.py` | 同 main |
| `integration/core_c2_quality.py` | 同 main |
| `integration/core_c2_recovery.py` | 同 main |
| `integration/core_c2_reuse.py` | 同 main |
| `integration/core_c31.py` | 同 main |
| `integration/core_c31_expansion.py` | 同 main |
| `integration/core_c31_expansion_paraphrase.py` | 同 main |
| `integration/core_c31_migration.py` | 同 main |
| `integration/core_c31_public_regression.py` | 同 main |
| `integration/core_c31_score.py` | 同 main |
| `integration/core_c31_variants.py` | 同 main |
| `integration/core_c3_capacity.py` | 同 main |
| `integration/core_c3_capacity_replay.py` | 同 main |
| `integration/core_c3_cost.py` | 同 main |
| `integration/core_c3_flash.py` | 同 main |
| `integration/core_c3_flash_contract.py` | 同 main |
| `integration/core_c3_flash_count.py` | 同 main |
| `integration/core_c3_flash_native.py` | 同 main |
| `integration/core_c3_flash_score.py` | 同 main |
| `integration/core_c3_historical.py` | 同 main |
| `integration/core_c3_packets.py` | 同 main |
| `integration/core_c3_retrieval.py` | 同 main |
| `integration/core_c3_run.py` | 同 main |
| `integration/core_c3_score.py` | 同 main |
| `integration/core_c_final_ab1.py` | 同 main |
| `integration/core_c_final_ab1_score.py` | 同 main |
| `integration/core_c_final_holdout_collect.py` | 同 main |
| `integration/core_c_final_holdout_freeze.py` | 同 main |
| `integration/core_c_final_holdout_score.py` | 同 main |
| `integration/core_c_final_holdout_t0.py` | 同 main |
| `integration/document_context_window.py` | 同 main |
| `integration/document_feedback.py` | 同 main |
| `integration/document_feedback_bounds.py` | 同 main |
| `integration/document_feedback_checkpoint.py` | 同 main |
| `integration/document_feedback_expanded.py` | 同 main |
| `integration/document_feedback_expanded_reader.py` | 同 main |
| `integration/document_feedback_expanded_score.py` | 同 main |
| `integration/document_feedback_flash_a.py` | 同 main |
| `integration/document_feedback_flash_bc.py` | 同 main |
| `integration/document_feedback_holdout.py` | 同 main |
| `integration/document_feedback_migration.py` | 同 main |
| `integration/document_feedback_model_baseline.py` | 同 main |
| `integration/document_semantics_v2.py` | 同 main |

### 数据库迁移与恢复（15 文件）

历史 schema、DDL、旧数据读取、配对恢复；需要隔离数据库。

| 路径 | 版本 |
|---|---|
| `integration/joint_migration_b09.py` | 同 main |
| `integration/joint_migration_b10.py` | 同 main |
| `integration/migration.py` | 同 main |
| `integration/migration_core_a.py` | 同 main |
| `integration/migration_core_a1.py` | 同 main |
| `integration/migration_core_a2.py` | 同 main |
| `integration/migration_core_a3.py` | 同 main |
| `integration/migration_core_b.py` | 同 main |
| `integration/migration_core_c0.py` | 同 main |
| `integration/migration_core_c1.py` | 同 main |
| `integration/migration_core_r1.py` | 同 main |
| `integration/migration_r1_input_sizes.py` | 同 main |
| `integration/migration_v3.py` | 同 main |
| `integration/migration_v4.py` | 同 main |
| `integration/migration_v5.py` | 同 main |

### Runtime、Provider 与 Factory（13 文件）

配置、模型协议、回执、代次与运行生命周期；不同入口可能使用模拟或真实 Provider。

| 路径 | 版本 |
|---|---|
| `integration/agent_benchmark.py` | 同 main |
| `integration/agent_config_v040.py` | 同 main |
| `integration/agent_local_model.py` | 同 main |
| `integration/agent_v040.py` | 同 main |
| `integration/core_b_acceptance.py` | 同 main |
| `integration/core_b_factory_benchmark.py` | 同 main |
| `integration/core_b_local_model.py` | 同 main |
| `integration/core_b_revocation.py` | 同 main |
| `integration/provider_budget_b052.py` | 同 main |
| `integration/provider_compatibility_b08.py` | 同 main |
| `integration/provider_pair_restore_i01.py` | 同 main |
| `integration/provider_projection_i01.py` | 同 main |
| `integration/provider_runtime_b01.py` | 同 main |

### 评估驱动与评分（9 文件）

已有 Phase 与数据集评估入口、汇总评分；文件存在不能证明模型质量。

| 路径 | 版本 |
|---|---|
| `integration/eval_score.py` | main 中版本不同 |
| `integration/phase1_redteam_primitives.py` | 同 main |
| `integration/phase2_blackboard_and_graph.py` | 同 main |
| `integration/phase3_parallel_mapreduce.py` | 同 main |
| `integration/phase4_mission_and_verifier.py` | 同 main |
| `integration/phase5_primevul_eval_test.py` | main 中版本不同 |
| `integration/primevul_paired_eval.py` | main 中版本不同 |
| `integration/vaultgrid_lab_live.py` | 本地未跟踪 |
| `integration/wordpress_lab_live.py` | main 中版本不同 |

### 性能与长稳（9 文件）

基准、吞吐、耗时及长时运行；需明确环境、负载和完整持续时间。

| 路径 | 版本 |
|---|---|
| `integration/benchmark_report.py` | 同 main |
| `integration/endurance_status.py` | 同 main |
| `integration/endurance_v030.py` | 同 main |
| `integration/endurance_v040.py` | 同 main |
| `integration/platform_benchmark.py` | 同 main |
| `integration/public_query_benchmark_v06.py` | 同 main |
| `integration/research_benchmark.py` | 同 main |
| `integration/runtime_benchmark.py` | 同 main |
| `integration/workflow_core_a_benchmark.py` | 同 main |

### 委托、源码与协作（10 文件）

普通委托、来源归档、分工及恢复的工程路径；实际自主贡献另行评价。

| 路径 | 版本 |
|---|---|
| `integration/commission_local_check.py` | 同 main |
| `integration/commission_start.py` | 同 main |
| `integration/source_archive_recovery.py` | 同 main |
| `integration/source_archive_research.py` | 同 main |
| `integration/source_commission.py` | 同 main |
| `integration/source_team_commission.py` | 同 main |
| `integration/source_tree_and_folding.py` | 同 main |
| `integration/team_collaboration.py` | 同 main |
| `integration/team_collaboration_live.py` | 同 main |
| `integration/worker_recovery_and_reasoning.py` | 同 main |

### 研究数据契约与恢复（29 文件）

问题、证据、成果、引用、纠正与恢复的既有检查；不以状态接纳等同结论成立。

| 路径 | 版本 |
|---|---|
| `integration/counter_prompt_b051.py` | 同 main |
| `integration/counter_research_b04.py` | 同 main |
| `integration/export_check_b03.py` | 同 main |
| `integration/export_check_faults_b03.py` | 同 main |
| `integration/export_field_feedback.py` | 同 main |
| `integration/export_field_feedback_recovery.py` | 同 main |
| `integration/http_fixture.py` | 同 main |
| `integration/http_identity_deepseek.py` | 同 main |
| `integration/http_response_research.py` | 同 main |
| `integration/question_context_evidence.py` | 同 main |
| `integration/question_ledger_roundtrip.py` | 同 main |
| `integration/question_ledger_schema.py` | 同 main |
| `integration/refusal_case_recovery.py` | 同 main |
| `integration/research_acceptance.py` | 同 main |
| `integration/research_correction.py` | 同 main |
| `integration/research_correction_recovery.py` | 同 main |
| `integration/research_pair_restore_b04.py` | 同 main |
| `integration/research_product_b053.py` | 同 main |
| `integration/research_step_deepseek.py` | 同 main |
| `integration/shared_reports_deepseek.py` | 同 main |
| `integration/specialist_capacity_preflight.py` | 同 main |
| `integration/specialist_deepseek.py` | 同 main |
| `integration/specialist_delegation.py` | 同 main |
| `integration/specialist_finding.py` | 同 main |
| `integration/specialist_initial_source.py` | 同 main |
| `integration/specialist_live.py` | 同 main |
| `integration/specialist_recovery.py` | 同 main |
| `integration/specialist_revision.py` | 同 main |
| `integration/stalled_dispatch_replay.py` | 同 main |

### 授权、工作流与组件（32 文件）

声明、组件信任、权限代次、持久化工作单元及历史兼容。

| 路径 | 版本 |
|---|---|
| `integration/b12_aud016_feedback_catalog.py` | 同 main |
| `integration/b12_aud016_pair.py` | 同 main |
| `integration/b12_aud017_cutover.py` | 同 main |
| `integration/b12_aud017_p12_context.py` | 同 main |
| `integration/b12_aud017_receipts.py` | 同 main |
| `integration/b12_authorization.py` | 同 main |
| `integration/b12_deployment_fence.py` | 同 main |
| `integration/b12_reference_baseline.py` | 同 main |
| `integration/b12_signed_dispatch.py` | 同 main |
| `integration/b12_v13_cutover.py` | 同 main |
| `integration/capability_management_b02.py` | 同 main |
| `integration/component_compatibility_b08.py` | 同 main |
| `integration/component_trust_b07.py` | 同 main |
| `integration/component_use_b10.py` | 同 main |
| `integration/factory_compatibility_b10.py` | 同 main |
| `integration/fixture_declaration_authz.py` | 同 main |
| `integration/track_c01.py` | 同 main |
| `integration/track_c02.py` | 同 main |
| `integration/track_c021_atomic.py` | 同 main |
| `integration/track_c021_fixed_inputs.py` | 同 main |
| `integration/track_c021_lifecycle.py` | 同 main |
| `integration/track_c021_transactions.py` | 同 main |
| `integration/track_c02_legacy_v2.py` | 同 main |
| `integration/track_c02_model_preflight.py` | 同 main |
| `integration/track_c02_verify_receipt.py` | 同 main |
| `integration/track_c03_signed_workflow.py` | 同 main |
| `integration/track_c_aud012_cutover.py` | 同 main |
| `integration/track_c_aud016_commit_ack.py` | 同 main |
| `integration/track_c_aud016_faults.py` | 同 main |
| `integration/track_c_research_review_brief.py` | 同 main |
| `integration/workflow_core_a_cases.py` | 同 main |
| `integration/workflow_core_a_fairness.py` | 同 main |

### 平台、制品及通用助手（19 文件）

基础 API、Blob、图、校验器与报告辅助；具体入口边界以历史文档为准。

| 路径 | 版本 |
|---|---|
| `integration/acceptance.py` | 同 main |
| `integration/artifact_cases.py` | 同 main |
| `integration/blob_v030.py` | 同 main |
| `integration/container_v030.py` | 同 main |
| `integration/core_r1_contracts.py` | 同 main |
| `integration/core_r1_faults.py` | 同 main |
| `integration/core_r1_slices.py` | 同 main |
| `integration/declared_action_deepseek.py` | 同 main |
| `integration/feedback_contract_migration.py` | 同 main |
| `integration/graph_cases.py` | 同 main |
| `integration/kernel_cases.py` | 同 main |
| `integration/large_blob_v030.py` | 同 main |
| `integration/multireview_v030.py` | 同 main |
| `integration/platform_contracts_v041.py` | 同 main |
| `integration/public_lists_v041.py` | 同 main |
| `integration/r1_research_lineage.py` | 同 main |
| `integration/review_history_capacity.py` | 同 main |
| `integration/runtime_v030.py` | 同 main |
| `integration/stderr_fixture_b052.py` | 同 main |

## 文件级全量与结果核验的区别

上表列完了本次识别规则命中的测试源码。每条记录在 JSON 中都标为本次 `not_run`。有历史通过记录的批次，单独在结果报告中标注，不能把它们传播到同目录的所有文件或当前 HEAD。
无测试文件的命令包没有在此冒充已测试包；集成入口也可能间接构建这些包。操作系统后缀、显式 build tag、环境前提和动态 Skip 仍会影响实际执行集合。
