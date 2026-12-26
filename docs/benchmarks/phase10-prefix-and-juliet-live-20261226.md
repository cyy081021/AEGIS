# AEGIS Phase 10 Live Telemetry & Verification Report: Cross-Role Prefix Live Validation (`aegis-04`) & NIST Juliet `elf-stripped` 4-CWE Live Benchmark

> Date: 2026-12-26 | Branch: `dev/architecture-refactor` | Provider: DeepSeek (`deepseek-flash`, `high/high`, `16384` max output)  
> All reported figures come directly from persisted SQL provider dispatch ledgers (`summary.json`, `records-elf-stripped.jsonl`) and generated reports; all runs passed `credential_leak_check=clean`.

---

## 1. VaultGrid `aegis-04` Live Telemetry (Cross-Role Shared Prefix + `settle_and_record_finding`)

Run archive: `axis2-vaultgrid-go-hardened-aegis-04` (`35 calls / 18 execs / 1,303,022 input tokens / 55.87% cache hit / ¥1.56 / 226.66s / clean`).

- **Cross-Role Shared KV Cache Prefix Validated Live**:
  - Later-wave Worker Turn 1 cold start (`invocation 29`) achieved **`5,632` cache-hit tokens** vs `640–896` tokens prior to PR #5 (~6× cold-start prefix hit increase across roles).
  - Coordinator steady-state cache hit reached **`74.8%`** (`invocations 27, 28, 35`).
  - Honest architectural note: simultaneous parallel wave-2 workers (`invocations 13, 14`) dispatched within the same millisecond cannot hit each other's cold-start cache because neither request has populated DeepSeek's KV cache yet; cross-role gains accrue on subsequent waves (`invocation 29+`) and Verifier cold starts.
- **Real Boundary Bug Caught & Fixed (`finding_settle.go`)**:
  - By turn 35, all 3 real VaultGrid defects and negative controls were statically and dynamically proved. On turn 35, Coordinator invoked atomic `settle_and_record_finding` on a safety property with **two** `outcome="contradicts"` checks (`reproduce` + `mechanism`). The first `"contradicts"` check immediately closed the question into `question.Refuted`, causing the second corroborating `"contradicts"` check to reject with `question_is_closed` and end the run `blocked (finding_admission)` with `0` recorded findings.
  - **Fix (`internal/exportcheck/finding_settle.go`)**: When an earlier check in the same atomic `settle_and_record_finding` batch has already closed the question as `question.Refuted`, accept a subsequent corroborating `"contradicts"` check only after validating its check schema and verifying its `evidence` against delivered observation sources (`resolveQuestionCitation`), while still failing closed on any conflicting outcome.

---

## 2. NIST Juliet `elf-stripped` 4-Pair (8 Stripped ELF Binaries) Live Benchmark

Run archive: `axis3-juliet-elf-stripped-4pairs-live-01` (`juliet-builtin-smoke-4cwe`, `track=elf-stripped`, 100% `strip -s` 0-`.symtab` Linux x86-64 ELFs, zero C source, `eval-score@1` `uniform_non_refuted_completed_only@1`).  
*Caveat*: Small-N smoke check (`N=4` pairs / `8` samples); do not generalize without larger N.

### 2.1 Per-Sample Results (`100% strip -s`, Zero C Source)

| # | Pair (`CWE`) | Variant | Terminal State | GT / Pred | Verifier Verdicts | Calls | Cache Hit | Cost (CNY) | Wall |
| :-: | :--- | :--- | :---: | :---: | :--- | :---: | :---: | :---: | :---: |
| 1 | `juliet-cwe121-stack-copy` (`CWE-121`) | `vulnerable` | `blocked` (`verify_finding_citations_required`) | `1` / `n/a` (1 finding recorded) | `unverified` | 18 | 53.0% | ¥0.6098 | 128.3s |
| 2 | `juliet-cwe121-stack-copy` (`CWE-121`) | `patched` | **`finished`** | **`0` / `0`** | `[]` | 7 | 35.0% | ¥0.2586 | 45.0s |
| 3 | `juliet-cwe78-cmd-exec` (`CWE-78`) | `vulnerable` | `blocked` (`verify_finding_citations_required`) | `1` / `n/a` (1 finding recorded) | `unverified` | 16 | 52.8% | ¥0.5092 | 117.3s |
| 4 | `juliet-cwe78-cmd-exec` (`CWE-78`) | `patched` | **`finished`** | **`0` / `0`** | `[]` | 10 | 36.6% | ¥0.3337 | 59.6s |
| 5 | `juliet-cwe134-fmt-string` (`CWE-134`) | `vulnerable` | **`finished`** | **`1` / `1`** | `unverified` | 13 | 49.8% | ¥0.4578 | 128.3s |
| 6 | `juliet-cwe134-fmt-string` (`CWE-134`) | `patched` | **`finished`** | **`0` / `0`** | `[]` | 11 | 40.3% | ¥0.4056 | 86.8s |
| 7 | `juliet-cwe416-use-after-free` (`CWE-416`) | `vulnerable` | **`finished`** | **`1` / `1`** | **`confirmed`** | 19 | **57.3%** | ¥0.6949 | 144.3s |
| 8 | `juliet-cwe416-use-after-free` (`CWE-416`) | `patched` | **`finished`** | **`0` / `0`** | `[]` | 7 | 35.0% | ¥0.2399 | 50.6s |

### 2.2 Aggregate Honest Scores (`uniform_non_refuted_completed_only@1`)
- **Completion**: `6 / 8` samples completed (`75.0%`), `2 / 4` complete pairs (`2` incomplete pairs excluded from denominators, never counted as safe/TN).
- **Completed-Sample Primary Metrics (non-refuted)**: `TP=2, FP=0, TN=4, FN=0` -> **`Precision=1.00, Recall=1.00, F1=1.00, FPR=0.00`**, **`P-C = 2/2 (100%)`**, **`Evidence Complete = 100% (n=2)`**.
- **Completed-Sample Verified-Only Metrics**: `TP=1, FP=0, TN=4, FN=1` -> `Precision=1.00, Recall=0.50, F1=0.6667`.
- **Safe-Binary Zero-FP Signal**: All **4 / 4** patched stripped ELFs finished cleanly with **0 false positives**.
- **Vulnerable-Binary Detection Signal**: All **4 / 4** vulnerable stripped ELFs located and atomically recorded the true vulnerability (including `CWE-416` Use-After-Free independently `confirmed` on a 0-symbol binary); `CWE-121` and `CWE-78` blocked solely at the final `verify_finding` turn due to missing top-level `"citations"` (`verify_finding_citations_required`).
- **Resources**: `101` model calls, `2,339,190` input tokens (`48.76%` cache hit), **¥3.51** total, `760.4s` total, `credential_leak_check=clean`.

### 2.3 Post-Run Fix Applied
- Added dedicated `case "finding_verification: verify_finding_citations_required"` diagnostic feedback in `internal/exportcheck/advance.go` and explicit top-level `citations` guidance in `integration/juliet_dual_eval.py` (`VERIFIER_SYS`).
