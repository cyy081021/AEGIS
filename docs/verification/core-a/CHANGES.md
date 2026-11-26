# Core-A 变更清单

下表按工程提交与 Core-0 的 Git 树比较生成。后续用于验收的测试增强、检索测量器、技术文档和原始记录由独立的验收提交保存。

| 类型 | 文件 |
|---|---|
| 更新 | [.gitattributes](../../../.gitattributes) |
| 更新 | [cmd/aegis/main.go](../../../cmd/aegis/main.go) |
| 新增 | [docs/adr/0008-core-a-document-slice.md](../../../docs/adr/0008-core-a-document-slice.md) |
| 新增 | [frontend/e2e/core-a.mjs](../../../frontend/e2e/core-a.mjs) |
| 新增 | [frontend/src/CoreA.tsx](../../../frontend/src/CoreA.tsx) |
| 更新 | [frontend/src/api.ts](../../../frontend/src/api.ts) |
| 更新 | [frontend/src/archive/index.tsx](../../../frontend/src/archive/index.tsx) |
| 更新 | [integration/acceptance.py](../../../integration/acceptance.py) |
| 新增 | [integration/context_core_a_cases.py](../../../integration/context_core_a_cases.py) |
| 新增 | [integration/core_a_acceptance.py](../../../integration/core_a_acceptance.py) |
| 新增 | [integration/core_a_fixtures.py](../../../integration/core_a_fixtures.py) |
| 更新 | [integration/migration.py](../../../integration/migration.py) |
| 新增 | [integration/migration_core_a.py](../../../integration/migration_core_a.py) |
| 更新 | [integration/migration_v3.py](../../../integration/migration_v3.py) |
| 更新 | [integration/migration_v4.py](../../../integration/migration_v4.py) |
| 更新 | [integration/migration_v5.py](../../../integration/migration_v5.py) |
| 更新 | [integration/platform_contracts_v041.py](../../../integration/platform_contracts_v041.py) |
| 更新 | [integration/verify_v040.sh](../../../integration/verify_v040.sh) |
| 更新 | [integration/workbench_browser_v06.py](../../../integration/workbench_browser_v06.py) |
| 新增 | [integration/workflow_core_a_benchmark.py](../../../integration/workflow_core_a_benchmark.py) |
| 新增 | [integration/workflow_core_a_cases.py](../../../integration/workflow_core_a_cases.py) |
| 新增 | [integration/workflow_core_a_fairness.py](../../../integration/workflow_core_a_fairness.py) |
| 新增 | [internal/bootstrap/migrations/006a_members.sql](../../../internal/bootstrap/migrations/006a_members.sql) |
| 新增 | [internal/bootstrap/migrations/006b_workflow.sql](../../../internal/bootstrap/migrations/006b_workflow.sql) |
| 新增 | [internal/bootstrap/migrations/006c_context.sql](../../../internal/bootstrap/migrations/006c_context.sql) |
| 新增 | [internal/bootstrap/migrations/006d_version.sql](../../../internal/bootstrap/migrations/006d_version.sql) |
| 更新 | [internal/bootstrap/schema.go](../../../internal/bootstrap/schema.go) |
| 新增 | [internal/contextmanager/context.go](../../../internal/contextmanager/context.go) |
| 新增 | [internal/contextmanager/context_test.go](../../../internal/contextmanager/context_test.go) |
| 新增 | [internal/platform/decimal_id.go](../../../internal/platform/decimal_id.go) |
| 新增 | [internal/platform/epoch.go](../../../internal/platform/epoch.go) |
| 更新 | [internal/platform/version.go](../../../internal/platform/version.go) |
| 更新 | [internal/server/api_errors.go](../../../internal/server/api_errors.go) |
| 新增 | [internal/server/core_context.go](../../../internal/server/core_context.go) |
| 新增 | [internal/server/core_workflow.go](../../../internal/server/core_workflow.go) |
| 更新 | [internal/server/discovery.go](../../../internal/server/discovery.go) |
| 更新 | [internal/server/server.go](../../../internal/server/server.go) |
| 新增 | [internal/workflow/core.go](../../../internal/workflow/core.go) |
| 新增 | [internal/workflow/core_commands.go](../../../internal/workflow/core_commands.go) |
| 新增 | [internal/workflow/core_fence_integration_test.go](../../../internal/workflow/core_fence_integration_test.go) |
| 新增 | [internal/workflow/core_runner.go](../../../internal/workflow/core_runner.go) |
| 新增 | [internal/workflow/core_test.go](../../../internal/workflow/core_test.go) |
| 新增 | [internal/workflow/document_evidence.go](../../../internal/workflow/document_evidence.go) |
| 更新 | [internal/workflow/queue.go](../../../internal/workflow/queue.go) |
| 更新 | [internal/workflow/transitions.go](../../../internal/workflow/transitions.go) |
| 更新 | [ops/blob_backup.py](../../../ops/blob_backup.py) |

## 验收提交

验收提交在 [.gitattributes](../../../.gitattributes) 中为原始 JSON、日志、截图和压缩文件保留原始字节，新增 SQL/HTTP 检索基准和大制品资源测量器，更新当前架构、差距、路线、需求追踪、技术债、迁移与测量规范。业务实现对应 `2f299818982165968a27f4eaddfc2de4aa134e0d`，完整验收树取决于包含本清单的提交。

- [integration/context_core_a_benchmark.py](../../../integration/context_core_a_benchmark.py)
- [integration/context_core_a_benchmark_v2.py](../../../integration/context_core_a_benchmark_v2.py)
- [integration/context_core_a_resources.py](../../../integration/context_core_a_resources.py)
- [docs/ARCHITECTURE_CURRENT.md](../../../docs/ARCHITECTURE_CURRENT.md)
- [docs/ARCHITECTURE_GAP_ANALYSIS.md](../../../docs/ARCHITECTURE_GAP_ANALYSIS.md)
- [docs/CORE_COMPLETION_PLAN.md](../../../docs/CORE_COMPLETION_PLAN.md)
- [docs/REQUIREMENTS_TRACEABILITY.md](../../../docs/REQUIREMENTS_TRACEABILITY.md)
- [docs/TECHNICAL_DEBT.md](../../../docs/TECHNICAL_DEBT.md)
- [docs/BENCHMARK_SPEC.md](../../../docs/BENCHMARK_SPEC.md)
- [docs/MIGRATIONS.md](../../../docs/MIGRATIONS.md)
- [docs/VERIFICATION-CORE-A.md](../../../docs/VERIFICATION-CORE-A.md)

[分方法检索评估](context-v2-benchmark-summary.md)列出 SQL 与 HTTP 的固定题集、实际排程、保留集、无答案题和资源数据。原始 JSON、日志、压缩数据和截图的逐文件 SHA-256 见[证据校验清单](SHA256SUMS)。在本目录运行 `sha256sum -c SHA256SUMS` 可核对原始字节。
