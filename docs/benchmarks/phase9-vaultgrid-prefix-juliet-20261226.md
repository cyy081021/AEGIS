# AEGIS Phase 9 Verification Report: VaultGrid `aegis-03` Full Confirmation, Cross-Role Shared KV Prefix & NIST Juliet Dual-Build Regression

> Date: 2026-12-26 | Branch: `dev/architecture-refactor` | Provider: DeepSeek (`deepseek-flash`, `high/high`, `16384` max output)  
> All live figures come directly from persisted SQL provider dispatch ledgers (`summary.json`) and generated reports; all runs passed `credential_leak_check=clean`.

---

## 1. VaultGrid Multi-Tenant Go Lab Live Progression (`baseline` vs `aegis-02` vs `aegis-03`)

Target: `labs/vaultgrid/` (Go 1.26 multi-tenant SaaS control plane, 4 sealed identities `anon / member_a / member_b / admin_a`, blind ZIP excluding `*_test.go`).  
Ground truth: **3 real cross-file/multi-tenant vulnerabilities** (`/api/v1/health-metrics` prefix auth bypass + `hasClaims` short-circuit, `/api/v1/tickets/{id}` cross-tenant IDOR, `/api/v1/tenants/{tenant}/webhooks/{id}/export` missing `RequireRole("admin")`) + **hardened decoy controls** (`secrets`, `admin/tenant-roster`, spoofed `X-Forwarded-Role` / `X-Tenant-ID`, sanitized `webhooks` list).

| Run | Mode | Terminal State | Calls / Execs | Findings Recorded / Confirmed | Hardened Decoy FP | Input Tokens / Cache Hit Rate | Output Tokens | Compaction Epochs | Cost (CNY) | Wall |
| :--- | :--- | :--- | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: |
| `axis2-vaultgrid-go-hardened-baseline` | `baseline` (single-agent) | `blocked` (`invocation_invalid_output` turn 7) | 7 / 4 | 0 / 0 | 0 / 2 | 50.11% | — | 0 | ¥0.15 | 27.1s |
| `axis2-vaultgrid-go-hardened-aegis-02` | `aegis` (pre-Phase A/B, `8192` cap) | `finished` (`model_finished`) | 49 / 18 | 3 / 0 (`3 unverified`) | 0 / 2 | 2,309,402 / 57.34% | 87,858 | 3 | ¥2.73 | 523.9s |
| **`axis2-vaultgrid-go-hardened-aegis-03`** | **`aegis` (PR #4: `16384` cap + batch `verify_finding` + correction hardening)** | **`finished` (`model_finished`)** | **52 / 22** | **3 / 3 (`3 confirmed`, `0 unverified`, `0 disagreements`)** | **0 / 2** | **2,635,382 / 58.96%** | **63,457 (-27.8%)** | **3** | **¥2.73** | **272.93s (-47.9%)** |

### Independent Verifier & Honest Engineering Takeaways (`aegis-03`)
- **Full Adversarial Verification Closed Loop**: Upgraded from `0/3 confirmed (3 unverified)` in `aegis-02` to **`3/3 confirmed (0 unverified)`** with independent 4-identity replays (including `wh-beta-1/export` proving `member_b=200` while `member_a/admin_a=403` and `anon=401`), explicit counter-control checks (`X-Forwarded-Role`, `X-Tenant-ID`, `secrets`, `tenant-roster`, sanitized `webhooks` list), and `47.9%` faster wall-clock completion (`523.9s -> 272.93s`).
- **Two Remaining Cost Bottlenecks Observed Directly in `aegis-03`**:
  1. `vaultgrid_lab_live.py` `COORD_SYS` had not yet instructed Coordinator to prefer atomic `settle_and_record_finding`, spending 9 turns on `propose -> check -> record_finding` instead of 3 turns — updated in `integration/vaultgrid_lab_live.py`.
  2. `aegis-03` ran prior to the cross-role shared KV cache prefix patch below; Verifier Turn 1 (`invocation 47`) still showed a `6,400 / 65,617` (`9.7%`) cold-start cache hit because `messages[0]` carried the role-specific persona before shared observations.

---

## 2. Core-B Cross-Role Shared KV Cache Prefix (`internal/coreb/`)

In `research-step` `prompt_profile_version >= 7` with `ResearchState != nil` (`researchSourceAliases` mode):
- `splitSharedResearchSystem` (`internal/coreb/input.go`, wired in `admission.go` & `history_ledger.go`) keeps **only the role-invariant contract (`policy + task`)** in `messages[0]` (`role="system"`, persisted in `coreb_invocations.prompt` so `invoke.go` integrity verification stays 100% strict) and emits the role-specific persona as `[role_persona]\nRole: ...` **immediately after Turn 1's shared fixed sources** (and before `researchView` / Turn 1 question).
- Added explicit `historySourceBlock.questionIdx` (`working_history.go`, `research_timeline.go`) so append-only historical freezing and L3 compaction (`historyCompactThroughSeq`) rewrite Turn 1's question without touching `[role_persona]` or degrading intra-conversation prefix stability.
- Legacy `v1..v6` profiles and manifest hashes remain byte-for-byte unchanged.
- Verified at both unit level (`internal/coreb/shared_prefix_test.go`, `>= 90%` cross-role Turn 1 shared prefix & append-only verification) and real PostgreSQL E2E level (`integration/juliet_dual_eval_test.py`).

---

## 3. NIST Juliet 1.3 Dual-Build Regression Harness (`integration/juliet_dual_eval.py`)

Added an offline-compilable, zero-leakage paired CWE regression harness supporting:
- Official NIST Juliet 1.3 C/C++ trees (`--juliet-dir`) and a built-in 4-CWE smoke suite (`CWE-121`, `CWE-78`, `CWE-134`, `CWE-416`) with neutral symbol names.
- Three blind tracks on the same pairs: `source`, `elf-symbolic`, and `elf-stripped` (`gcc -O0 -fno-stack-protector` + `strip -s`, 0 `.symtab` symbols, optional Docker `binary-replay@1` + `crash_triage`).
- Strictly scored under `eval-score@1` (`uniform_non_refuted_completed_only@1`) with explicit N, sampling, track, and small-N caveat disclosure.

---

## 4. Verification Matrix (PR #5)

| Suite | Scope | Result |
| :--- | :--- | :---: |
| `go vet ./...` | Full Go module | **PASS** |
| `go test -race -count=1 ./internal/coreb ./internal/exportcheck ./internal/agentruntime ./internal/agentconfig` | Cross-role shared prefix, `questionIdx` append-only stability, L3 compaction, binary ELF/PE/Mach-O + Docker/GDB replay | **PASS (4/4 packages)** |
| `python3 integration/juliet_dual_eval_test.py` | Dual-build `gcc + strip -s` blind hygiene (0 `.symtab`, 0 label leaks), real PostgreSQL `elf-stripped` E2E (`P-C=1/1`, `F1=1.0`, `confirmed=1`, `refuted=1`), real PostgreSQL cross-role shared prefix wire verification | **PASS** |
| `python3 integration/phase5_primevul_eval_test.py` | PrimeVul Paired E2E (`baseline` vs `aegis` + `--resume` + `uniform_non_refuted_completed_only@1`) | **PASS** |
