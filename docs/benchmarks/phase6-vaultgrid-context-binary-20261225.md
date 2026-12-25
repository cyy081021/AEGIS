# AEGIS Phase 6 Verification Report: VaultGrid Multi-Tenant Go Lab, L3 Epoch Context Compaction & v0.5 Binary Research

> Date: 2026-12-25 | Branch: `dev/architecture-refactor` | Provider: DeepSeek (`deepseek-flash`, `high/high`)  
> All reported figures come directly from persisted SQL provider dispatch ledgers and verification logs; all runs passed `credential_leak_check=clean`.

---

## 1. Cross-Stack Generalization: VaultGrid (Go 1.26 Multi-Tenant API)

Target: self-contained Go 1.26 `net/http` control plane (`labs/vaultgrid/`, HMAC-SHA256 Bearer auth, 4 sealed identities `anon / member_a / member_b / admin_a`, blind ZIP excluding `*_test.go`).  
Ground truth: **3 real cross-file/multi-tenant vulnerabilities** (`/api/v1/health-metrics` prefix auth bypass, `/api/v1/tickets/{id}` cross-tenant IDOR, `/api/v1/tenants/{tenant}/webhooks/{id}/export` missing admin role guard) + **2 hardened decoy controls** (`/api/v1/tenants/{tenant}/secrets/{id}`, `/api/v1/admin/tenant-roster` ignoring spoofed `X-Forwarded-Role`).

| Run | Mode | Budget | Terminal State | Calls / Execs | Findings Recorded / Discovered | Hardened Decoys FP | Blackboard Notes (Zero Extra Turn) | Cache Hit Rate | Cost (CNY) | Wall |
| :--- | :--- | :--- | :--- | :---: | :---: | :---: | :---: | :---: | :---: | :---: |
| `axis2-vaultgrid-go-live-01` | `aegis` (parallel + verifier) | 256 KB / 42 calls | `finished` (`model_finished`) | 42 / 13 | 2 recorded + 1 observed (3/3 discovered) | **0 / 2** | 18 written (12 rolling window) | 53.98% | ¥2.16 | 445.2s |
| `axis2-vaultgrid-go-hardened-aegis` | `aegis` (parallel + verifier) | 256 KB / 52 calls | `blocked` (`invocation_input_rejected` at turn 48) | 48 / 24 | 1 recorded (3/3 statically+dynamically proved by turn 24) | **0 / 2** | 12 (0 `blackboard_note_too_long`) | 48.19% | ¥2.73 | 249.7s |
| `axis2-vaultgrid-go-hardened-baseline` | `baseline` (single-agent) | 256 KB / 52 calls | `blocked` (`invocation_invalid_output` at turn 7) | 7 / 4 | **0 / 0** (died on 2nd `malformed_json`) | 0 / 2 | 0 | 50.11% | ¥0.15 | 27.1s |
| **`axis2-vaultgrid-go-hardened-aegis-02`** | **`aegis` (384 KB + 85% overhead + 2400 basis)** | **384 KB / 52 calls** | **`finished` (`model_finished`)** | **49 / 18** | **3 / 3 high findings recorded** (`settled=3, open=0`) | **0 / 2** | **12** | **57.34%** | **¥2.73** | **523.9s** |

### Key Takeaways & Honest Caveats
- **Fault isolation vs single-agent baseline**: Both `baseline` and `aegis` encountered transient DeepSeek `malformed_json` replies; single-agent `baseline` terminated at turn 7 with 0 findings, whereas `aegis` isolated slot failures and recovered via diagnostic 1-shot retry (`incomplete:invalid_json`).
- **Fixes verified live**: `blackboard_note_too_long` dropped `4 -> 0`, `verify_finding_arguments_invalid` dropped to `0`, `verify_finding_basis_invalid` dropped to `0`, and `invocation_input_rejected` dropped to `0` after raising observed non-source overhead calibration from `50%` to `85%`.
- **Remaining verifier caveat**: In `aegis-02`, all 3 recorded findings remained `unverified` because DeepSeek `high` reasoning exhausted `MaxOutput=8192` inside thinking (`reasoning_tokens=8184/8192`, `finish="length"`) on two verifier turns and once passed the contract name `finding-verification@1` as `action.tool`.

---

## 2. Per-Turn Cache Hit Breakdown (`axis2-vaultgrid-go-hardened-aegis-02`, 49 Calls)

| Bucket | Calls | Input Tokens | Cache Hit Tokens | Hit Rate | Share of All Misses |
| :--- | ---: | ---: | ---: | ---: | ---: |
| Coordinator warm turns | 18 | 1,170,617 | 781,312 | **66.7%** (76%–78% steady-state) | 39.5% |
| Worker warm turns | 23 | 876,707 | 524,800 | **59.9%** | 35.7% |
| Worker cold starts (new `ConversationID`) | 7 | 255,324 | 17,152 | **6.7%** (1.2%–3.5% on ~60K-token verifier starts) | **24.2%** |
| Coordinator cold start | 1 | 6,754 | 896 | 13.3% | 0.6% |
| **Total** | **49** | **2,309,402** | **1,324,160** | **57.34%** | **100.0%** |

---

## 3. PrimeVul Paired v7 Retest (`axis1-primevul-v7-retest-2pairs`)

Target pairs: `cc7a0bb058-207068` (`rpadlpar_sysfs.c`), `3a5474f910-199952` (`func_len=19139`). Total cost: **¥0.69**, `credential_leak_check=clean`.

- **`cc7a0bb058-207068`**: `baseline` achieved **P-C (100% discrimination: TP on vulnerable, TN on patched, ¥0.20)**; `aegis` broke past the prior turn-2 `invalid_output` failure, settled the Linux kernel vulnerability at turn 13, and exposed a false positive in `claimIdentifiers` rejecting `MAX_DRC_NAME_LEN-1` as an unverified random resource ID (`finding_claim_not_in_cited_evidence`) — subsequently fixed in `internal/exportcheck/finding_claim_evidence.go` (0 false rejections across all VaultGrid runs).
- **`3a5474f910-199952`**: All 4 runs hit `invocation_unknown` due to an unswitched local proxy; also exposed literal `"None"` in upstream `file_name` metadata — fixed via `_clean_sample_filename` in `integration/primevul_paired_eval.py`.

---

## 4. L3 Epoch History Compaction & v0.5 Binary Research Verification

| Verification Suite | Scope | Result |
| :--- | :--- | :---: |
| `go vet ./...` | Full Go module | **PASS** |
| `go test -race -count=1 ./internal/contextmanager ./internal/agentruntime ./internal/coreb ./internal/exportcheck ./internal/agentconfig ./labs/vaultgrid/...` | Concurrent unit & contract regression | **PASS** |
| `TestLongHorizon64TurnEpochHistoryCompactionStabilityAndShrinkage` | 64-turn L3 history compaction (>50% byte reduction, last 8 turns intact, fixed source verification, 10 subsequent turns 100% bit-identical prefix) | **PASS** |
| `TestBinaryQueryELFOpsBatchAndGraphExtraction` | Sandboxed read-only `elf_inspect` / `elf_symbols` / `elf_strings` / `elf_hexdump` / `batch`, fail-closed `not_elf`, Asset Graph indexing | **PASS** |
| `integration/phase5_primevul_eval_test.py` | End-to-end PostgreSQL + mock-provider scoring & verifier E2E | **PASS** |
| `integration/vaultgrid_lab_live.py --mode aegis/baseline --prepare` | Zero-dispatch dual-mode preflight (`plan_ready=true`) | **PASS** |
| `integration/binary_lab_live.py --prepare` | `gcc` blind ELF compile (`labs/elfguard/elfguard.c`), Agent Factory `22/22` components (`domain:binary-research@1`, `role:binary-analyst-lead@1`), `3/3` assemblies `verified`, `plan_ready=true` | **PASS** |
