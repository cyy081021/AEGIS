# Phase 12–13 KV Cache Stability, Verifier Batching & 3-Track E02 Ablation Report (2026-12-26)

- **Commits Verified**:
  - **PR #10** (`e9e33f43`): Parent-prefix folding inheritance for fresh workers/verifiers, `52%–68%` compaction hysteresis + no-op guard, transparent `aegis-lite` ablation track (`--mode ablation`).
  - **PR #11** (`47a5a8e5`): `proposal.go` `maxStatementRunes` aligned to `2000`, redundant nested `"citations"` tolerance (top-level `step.Citations` still strictly verified), `normalizeRefusalNotice` + slot format/refusal retry isolation, single-session batched Verifier convergence & earlier budget reserve.
- **Provider / Model**: DeepSeek (`deepseek-flash`, `reasoning_effort=high`), authoritative SQL `provider_receipt` ledger.
- **Scoring Contract**: `eval-score@1` (`uniform_non_refuted_completed_only@1`).
- **Credential Leak Checks**: `clean` across all 5 archives (`aegis-07`, `aegis-08`, `aegis-09`, `seeded42-01`, `seeded42-02`).

---

## 1. Axis 2 — VaultGrid Go Multi-Tenant Progression (`aegis-03` → `aegis-09`)

All runs are archived under `E:\codex thing\新建文件夹\AEGIS-Phase5-Evals\` and reported without cherry-picking:

| Archive (Phase) | State / Reason | Findings (Conf / Unver / Total) | Calls / Execs | Verifier Dels / Total Dels | Compaction Epoch | Cache Hit (Tokens) | Cold Starts (Hit / In, Miss Share) | Output / Reasoning Tok | Cost (CNY) | Wall (s) | Status Semantics (`delivery` / `model_verif` / `signoff`) |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---|
| `aegis-03` (ref, pre-PR #5) | `finished / model_finished` | `3 / 0 / 3` (0 FP) | `52 / 22` | n/a | `3` | `58.96%` | n/a | `63,457 / n/a` | `2.73` | `272.9` | legacy (pre-PR #8) |
| `aegis-07` (PR #8 + Phase 11) | `finished / model_finished` | `3 / 0 / 3` (0 FP) | `54 / 29` | `1 / 9` | `3` | `47.97%` (`1,264,256 / 2,635,493`) | `10` (`32,768 / 308,075`, `10.6%`, `20.08%` miss share) | `89,066 / 54,402` | `3.5056` | `319.0` | `complete` / `verified` / `pending_human_review` |
| `aegis-08` (PR #10) | `finished / model_finished` | `2 / 1 / 3` (0 FP) | `60 / 27` | `7 / 11` | `2` | `50.78%` (`1,584,256 / 3,119,963`) | `12` (`152,704 / 507,641`, `30.1%`, `23.11%` miss share) | `104,858 / 74,555` | `3.9736` | `453.6` | `partial_with_findings` / `partial` / `pending_human_review` |
| **`aegis-09` (PR #11)** | **`finished / model_finished`** | **`3 / 0 / 3` (0 FP)** | `55 / 31` | **`1 / 9`** | **`2`** | `49.65%` (`1,316,864 / 2,652,529`) | `10` (`41,088 / 297,412`, `13.8%`, `19.19%` miss share) | **`79,045 / 46,709`** | **`3.3564`** | `341.3` | `complete` / `verified` / `pending_human_review` |

### Key Verified Findings (Axis 2)
1. **PR #10 KV Cache & Hysteresis**:
   - `compaction_epoch` dropped from `3` (`aegis-07`) to **`2`** (`aegis-08` & `aegis-09`), eliminating late-turn 8% cache-flush thrashing (`aegis-08` tail stabilized at ~65%–71%).
   - In `aegis-08`, parent-prefix inheritance lifted aggregate cold-start cache hit rate nearly 3× (`10.6% → 30.1%`), with fresh Verifier Turn-1 hitting **`65,920 / 72,574` (90.8%)** on `inv=48`.
   - However, in `aegis-08` the model fanned out **7 verifier delegations** (11 total delegations), hitting the 60-call cap and leaving Finding #3 `unverified` (`status_semantics` honestly reported `delivery=partial_with_findings`, `model_verification=partial`).
2. **PR #11 Single-Session Verifier Batching**:
   - In `aegis-09`, `verifier_delegations` converged back from **`7` → `1`**, achieving **`3/3 confirmed, 0 unverified, 0 refuted`** with the highest execution coverage (`31` tool execs; `verified=11, probed=12, unclaimed=7, blocked=0`), lowest output/reasoning tokens (`79,045 / 46,709`), and lower cost (`¥3.3564` vs `¥3.5056` in `aegis-07` and `¥3.9736` in `aegis-08`).
   - All 3 runs (`aegis-07/08/09`) recorded `usage_complete=true`, `missing_usage_calls=0`, `invalid_usage_calls=0`, `credential_leak_check=clean`.
3. **Remaining Cost Gap vs `aegis-03` (`¥2.73`)**:
   - `aegis-09` performed more dynamic checks (`31` vs `22` tool execs) and generated more output tokens (`79k` vs `63k`). Variance across single runs (`N=1` per commit) is non-trivial; repeated multi-seed trials are needed before claiming statistical cost superiority.

---

## 2. Axis 1 — Transparent 3-Track E02 Ablation on PrimeVul Paired (`seeded:42`, N = 5 pairs)

Archives:
- `axis1-primevul-e02-ablation-seeded42-01` (`baseline`, `aegis-lite` v1 / PR #10, `aegis` Full)
- `axis1-primevul-e02-ablation-seeded42-02` (`aegis-lite` v2 / PR #11 merged with identical `baseline` and `aegis` records)

Dataset: `primevul_test_paired.jsonl` (`context_level=function`, blind ZIP zero leakage, symmetric `settle_and_record_finding` enabled across all tracks).

> **Caveat**: Small-N (`N=5` pairs, `function`-level isolated snippets); do NOT generalize to multi-file repos or dynamic assessments. `aegis-lite` (direct read + on-demand `independent_verifier`) is reported separately from `aegis` (Full 3-role pipeline) — never substituted for it.

| Track (Archive / PR) | Completed Samples (Complete Pairs) | Incomplete States | P-C | P-V | P-B | P-R | Precision | Recall | F1 | FPR | Verifier (`conf`/`ref`/`unv`) | Evidence% (n) | Calls | Cache Hit | Cost (CNY) | Wall (s) |
|---|---:|---|---:|---:|---:|---:|---:|---:|---:|---:|---|---:|---:|---:|---:|---:|
| `baseline` (`seeded42-01`) | `10/10` (`5/5`, 100%) | none | `1/5` (`20.0%`) | `1` | `3` | `0` | `66.7%` | `40.0%` | `50.0%` | `20.0%` | `0 / 0 / 3` | `100%` (`n=3`) | `61` | `58.32%` | `2.3595` | `903.8` |
| `aegis-lite` v1 (`seeded42-01`, PR #10) | `7/10` (`2/5`, 70%) | `blocked: 2`, `harness_poll_timeout_active: 1` | `0/2` (`0.0%`) | `0` | `2` | `0` | `100.0%` | `25.0%` | `40.0%` | `0.0%` | `0 / 0 / 2` | `100%` (`n=1`) | `55` | `62.23%` | `1.6260+` (`1 unknown`) | `740.1` |
| **`aegis-lite` v2 (`seeded42-02`, PR #11)** | **`9/10` (`4/5`, 90%)** | `budget_exhausted: 1` (`tool_deadline`), **`blocked: 0`** | `1/4` (`25.0%`) | `0` | `3` | `0` | `50.0%` | `25.0%` | `33.3%` | `20.0%` | **`2 / 0 / 0`** | `100%` (`n=2`) | **`61`** | **`59.27%`** | **`2.2101`** (`cost_complete=true`) | **`877.8`** |
| `aegis` Full (`seeded42-01`) | `8/10` (`4/5`, 80%) | `harness_poll_timeout_active: 2` | `1/4` (`25.0%`) | `0` | `3` | `0` | `100.0%` | `25.0%` | `40.0%` | `0.0%` | `2 / 0 / 0` | `100%` (`n=1`) | `88` | `41.38%` | `2.4707+` (`2 unknown` legacy `0.0000`) | `1354.3` |

### Per-Sample Breakdown (`seeded:42`, exact JSON records)

| Pair / Variant (gt) | `baseline` | `aegis-lite` v1 (PR #10) | `aegis-lite` v2 (PR #11) | `aegis` Full |
|---|---|---|---|---|
| `b2f37aead1-210636` `v` (`1`) | `finished` pred=`0` `[-]` `4c` `¥0.1285` `51.5s` | `finished` pred=`0` `[-]` `2c` `¥0.0517` `8.9s` | `finished` pred=`0` `[-]` `2c` `¥0.0398` `7.7s` | `finished` pred=`0` `[-]` `7c` `¥0.3120` `116.1s` |
| `b2f37aead1-210636` `p` (`0`) | `finished` pred=`0` `[-]` `3c` `¥0.1322` `55.5s` | `finished` pred=`0` `[-]` `4c` `¥0.1170` `37.2s` | `finished` pred=`0` `[-]` `4c` `¥0.0760` `24.3s` | `finished` pred=`0` `[-]` `4c` `¥0.1087` `31.2s` |
| `cc7a0bb058-207068` `v` (`1`) | `finished` pred=`1` `[unv]` `9c` `¥0.4163` `187.8s` | `blocked` (`question_step_rejected`) `4c` `¥0.1193` `41.7s` | **`finished` pred=`1` `[conf]` `10c` `¥0.2669` `99.9s`** | `finished` pred=`1` `[conf]` `17c` `¥0.5290` `199.1s` |
| `cc7a0bb058-207068` `p` (`0`) | `finished` pred=`0` `[-]` `4c` `¥0.1128` `30.1s` | `finished` pred=`0` `[-]` `2c` `¥0.0498` `11.9s` | `finished` pred=`0` `[-]` `5c` `¥0.0886` `23.0s` | `finished` pred=`0` `[-]` `8c` `¥0.2354` `61.1s` |
| `04c2a47ffb-212414` `v` (`1`) | `finished` pred=`0` `[-]` `8c` `¥0.2008` `52.8s` | `finished` pred=`0` `[-]` `3c` `¥0.0895` `24.5s` | `finished` pred=`0` `[-]` `3c` `¥0.2590` `158.9s` | `finished` pred=`0` `[-]` `7c` `¥0.4368` `168.8s` |
| `04c2a47ffb-212414` `p` (`0`) | `finished` pred=`0` `[-]` `3c` `¥0.1003` `30.1s` | `finished` pred=`0` `[-]` `5c` `¥0.1584` `52.4s` | `finished` pred=`0` `[-]` `5c` `¥0.0963` `22.0s` | `finished` pred=`0` `[-]` `8c` `¥0.3982` `132.9s` |
| `4c13e5e676-211695` `v` (`1`) | `finished` pred=`0` `[-]` `6c` `¥0.2672` `116.9s` | `finished` pred=`0` `[-]` `2c` `¥0.0657` `21.4s` | `finished` pred=`0` `[-]` `4c` `¥0.1123` `37.4s` | `finished` pred=`0` `[-]` `4c` `¥0.1179` `34.5s` |
| `4c13e5e676-211695` `p` (`0`) | `finished` pred=`0` `[-]` `3c` `¥0.1792` `86.1s` | `harness_poll_timeout_active` `[unv]` `7c` `unk` `240.1s` | `finished` pred=`0` `[-]` `4c` `¥0.1046` `51.0s` | `finished` pred=`0` `[-]` `7c` `¥0.3326` `130.4s` |
| `3a5474f910-199952` `v` (`1`) | `finished` pred=`1` `[unv]` `11c` `¥0.4079` `128.2s` | `finished` pred=`1` `[unv]` `16c` `¥0.6508` `206.7s` | `budget_exhausted` (`tool_deadline`) `10c` `¥0.5126` `231.5s` | `harness_poll_timeout_active` `9c` `unk` `240.1s` |
| `3a5474f910-199952` `p` (`0`) | `finished` pred=`1` `[unv]` `10c` `¥0.4143` `164.9s` | `blocked` (`finding_admission`) `10c` `¥0.3238` `95.4s` | `finished` pred=`1` `[conf]` `14c` `¥0.6540` `222.0s` | `harness_poll_timeout_active` `[conf]` `17c` `unk` `240.1s` |

### Honest Takeaways (Axis 1)
1. **PR #11 Eliminated Ledger-Friction `blocked` Failures**: `aegis-lite` dropped from **`2 blocked → 0 blocked`**, completion rate rose **`70% → 90%`** (complete pairs `2/5 → 4/5`), `unverified` verdicts dropped **`2 → 0`**, and `cost_complete` reached **`true`** (`0` unknown).
2. **`aegis-lite` Matches Single-Agent Efficiency While Keeping Independent Verification**: With PR #11, `aegis-lite` v2 matched `baseline` on model calls (`61` vs `61`), slightly beat `baseline` on cache hit (`59.27%` vs `58.32%`), cost (`¥2.2101` vs `¥2.3595`), and wall time (`877.8s` vs `903.8s`), while independently confirming findings on every sample that raised one (`2/2 confirmed`).
3. **Why Isolated Function-Level F1 Remains Low Across ALL Modes**:
   - Three vulnerable samples (`b2f37aead1`, `04c2a47ffb`, `4c13e5e676`) were missed by **every** track (`baseline`, `aegis-lite` v1/v2, `aegis` Full), consistent with isolated single-function context lacking callers/callees.
   - On `3a5474f910-199952` (`LoaderXM::load`), the `target=0` patched snapshot still contains a secondary heap-OOB bug that both `baseline` and `independent_verifier` flagged, showing dataset label noise at function granularity.
   - Therefore, this `N=5` experiment validates **engineering reliability, cache stability, and zero-friction ledger accounting** — it does **not** prove multi-agent recall superiority on isolated single functions. Larger-N (`N>=50`) and multi-file / dynamic evaluations remain required for quality claims.
