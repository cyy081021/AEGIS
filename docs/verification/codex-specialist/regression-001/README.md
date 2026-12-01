# Short regression continuation

All command records, exit codes, and captured output are kept as adjacent `.command.txt`, `.exit-code.txt`, and `.log` files. Tests used the isolated PostgreSQL database helpers in the suites. No long-stability suite or real-model run was started.

## Earlier continuation before fix commit 587d5a4

These completed items are the previously run portion of `verify_v030.sh` and `verify_v040.sh`. Their logs are preserved. They were run before commit `587d5a48715751e24b7bae573b5c371e575158b5`; do not treat them as an independent rerun of that later commit.

| Suite | Result | Evidence files |
| --- | --- | --- |
| `migration.py` initial attempt | Exit 1 before tests: WSL `PATH` omitted `go`. | `migration.command.txt`, `migration.exit-code.txt`, `migration.log` |
| `migration.py` with Go PATH | Passed; v1 migration, rollback, restore, and schema refusal checks. | `migration-pathfix.*` |
| `migration_v3.py` | Passed. | `migration_v3.*` |
| `migration_v4.py` | Passed; its log includes an expected negative restore SQL error before pass summaries. | `migration_v4.*` |
| `multireview_v030.py` | Passed; its log includes an expected immutable-record SQL error before pass summary. | `multireview_v030.*` |
| `runtime_v030.py` with `GOFLAGS=-race` | Passed. | `runtime_v030.*` |
| `blob_v030.py` initial attempt | Exit 1 before tests: `PGBIN` was absent. | `blob_v030.*` |
| `blob_v030.py` with `PGBIN=/usr/lib/postgresql/18/bin` | Passed. | `blob_v030-pgbin.*` |
| `large_blob_v030.py` | Passed. | `large_blob_v030.*` |
| `container_v030.py` | Passed; built and removed the local scratch image. | `container_v030.*` |
| `agent_config_v040.py` | Passed. | `agent_config_v040.*` |
| `agent_v040.py` | Passed. | `agent_v040.*` |

The first `migration_v5.py` attempt before the fix is retained as `migration_v5.*`. It failed to compile `question_step.go` because it referenced `ledger0.Questions`. This is an intermediate failure record, not the final result for the fixed source.

## Continuation at commit 587d5a4

Before these commands, `git rev-parse HEAD` returned `587d5a48715751e24b7bae573b5c371e575158b5`; WSL resolved the work tree to this checkout. Commands set `GIT_DIR` to the linked work-tree metadata, `GIT_WORK_TREE` to this checkout, `PATH=/usr/lib/go-1.26/bin:/usr/bin:/bin`, and `PGBIN=/usr/lib/postgresql/18/bin`.

| Suite | Result | Evidence files |
| --- | --- | --- |
| `migration_v5.py` | Passed: v4/v5 migration, role guard, old/new binary restore and exact archive/invocation/draft checks. | `migration_v5-587d5a4.*` |
| `public_lists_v041.py` | Passed. | `public_lists_v041-587d5a4.*` |
| `context_contract_v041.py` | Passed. | `context_contract_v041-587d5a4.*` |
| `platform_contracts_v041.py` | Passed. | `platform_contracts_v041-587d5a4.*` |

`verify_v041.sh` defaults to skipping `verify_research_short.sh`; that optional set was not run here. The already completed `go vet`, full race suite, `acceptance.py`, and `research_acceptance.py` were not rerun. No production source was edited for this regression task.
