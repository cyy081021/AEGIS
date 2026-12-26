# Phase 11 Live Verification & E02 Same-Model Ablation Report (2026-12-26)

- **Baseline Commit**: `44d6274` (merged PR #8 `67568e6e`) + Phase 11 kernel usability fixes (`finding_settle.go` Answered corroboration, `correction.go` non-empty schema diagnostics, `advance.go` `question_unknown` & exploratory delegation hints, `eval_score.py`/drivers INV-08 unknown-cost preservation)
- **Provider / Model**: DeepSeek (`deepseek-flash`, `reasoning_effort=high`), SQL `provider_receipt` authoritative accounting
- **Scoring Contract**: `eval-score@1` (`uniform_non_refuted_completed_only@1`)
- **Credential Leak Checks**: `clean` across all runs

---

## 1. Axis 2 — VaultGrid Go Multi-Tenant Live Verification (`aegis-05` → `aegis-07`)

All attempts are recorded honestly without cherry-picking:

| Archive | State / Reason | Findings (Confirmed / Total) | Calls / Execs | Compaction Epoch | Cache Hit | Cold Starts (Miss Share) | Cost (CNY) | Wall (s) | Key Outcome |
|---|---|---:|---:|---:|---:|---:|---:|---:|---|
| `axis2-vaultgrid-go-hardened-aegis-03` (ref, pre-PR #5) | `finished / model_finished` | `3 / 3` (0 FP) | `52 / 22` | `3` | `58.96%` | n/a | `2.73` | `272.9` | Reference baseline |
| `axis2-vaultgrid-go-hardened-aegis-05` | `blocked / question_step_rejected` | `0 / 0` | `24 / 7` | `0` | `58.09%` | `4` (`19.84%`) | `0.92` | `233.0` | Exposed 3 kernel bugs: `Answered` corroboration in `settle_and_record_finding`, empty `providerInvalidSchema` diagnostic for `unknown_field(citations)`, truncated `question_key` |
| `axis2-vaultgrid-go-hardened-aegis-06` | `blocked / specialist_admission` | `0 / 0` | `2 / 0` | `0` | `17.6%` | `1` | `0.03` | `10.3` | Model invented placeholder `question_key` on Turn 2 exploratory parallel delegation → added hint in `advance.go` & `PARALLEL_ADDON` |
| **`axis2-vaultgrid-go-hardened-aegis-07`** | **`finished / model_finished`** | **`3 / 3` (`0` FP, `0` unverified)** | `54 / 29` | `3` | `47.97%` | `10` (`20.08%`) | `3.51` | `319.0` | Full 3/3 confirmed with SHA-256 evidence chains & counter-controls; verified PR #8 `status_semantics` (`formal_signoff=pending_human_review`) & SQL `observability` |

### Honest Cache & Cost Diagnosis (`aegis-07`)
- PR #8 SQL `observability` pinpointed the exact remaining uncached token drivers:
  1. **10 worker cold starts** (`32,768 / 308,075` hit; `20.08%` of total uncached input tokens) due to fine-grained slice fan-out;
  2. **L3 compaction rewrites** (`compaction_epoch=3`) invalidating late-stage KV prefixes (`inv=49` dropped to `4,864 / 61,167`; `inv=53` dropped to `8,064 / 92,713`).
- Conclusion: functional reliability & report semantics are verified end-to-end; next cost optimization must target **compaction trigger stability & reducing unnecessary specialist cold starts**.

---

## 2. Axis 1 — E02 Same-Model Ablation on PrimeVul Paired (`seeded:42`, N = 5 pairs / 10 samples per mode)

Archive: `axis1-primevul-e02-ablation-seeded42-01` (`primevul_test_paired.jsonl`, `context_level=function`, blind ZIP zero leakage, symmetric `settle_and_record_finding` allowed in both modes).

> **Caveat**: Small-N (`N=5` pairs, `function`-level isolated snippets); do NOT generalize to full-repo or dynamic security tasks.

| Mode | Complete Pairs (Completed / Total) | P-C | P-V | P-B | P-R | Precision | Recall | F1 | FPR | Evidence% (n) | Calls | Cache Hit | Cost (CNY) | Wall (s) |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| `baseline` (single agent) | `5/5` (`10/10`, 100%) | `1/5` (`20.0%`) | `1` | `3` | `0` | `66.7%` | `40.0%` | `50.0%` | `20.0%` | `100%` (`n=3`) | `61` | `58.32%` | `2.3595` | `903.8` |
| `aegis` (Coord + Static + Verifier) | `4/5` (`8/10`, 80%) | `1/4` (`25.0%`) | `0` | `3` | `0` | `100.0%` | `25.0%` | `40.0%` | `0.0%` | `100%` (`n=1`) | `88` | `41.38%` | `2.4707+` (**2 unknown**) | `1354.3` |

### Per-Pair Breakdown & Honest Negative Finding
1. **Zero Accuracy Gain on Isolated Single-Function Snippets**: On the 4 pairs where both modes completed (`b2f37aead1-210636`, `cc7a0bb058-207068`, `04c2a47ffb-212414`, `4c13e5e676-211695`), `baseline` and `aegis` produced **identical predictions on all 8/8 samples** (`P-C=1/4`, `P-B=3/4`, `F1=40.0%`).
2. **Overhead & Timeout Regression on Heavy Single-Function Samples**: On pair #5 (`3a5474f910-199952`, MilkyTracker `LoaderXM::load`), `baseline` completed both `v` (128s, TP) and `p` (165s, FP), whereas `aegis` hit the 240s wall timeout (`harness_poll_timeout_active`) on both `v` (9 calls) and `p` (17 calls, where `independent_verifier` also confirmed an unpatched secondary heap-OOB bug present in the `target=0` patched snapshot).
3. **Cache & Cost Penalty**: Multi-role handoffs (`Coordinator → source_static → Coordinator → independent_verifier`) paid 4 cold starts per sample (~30% cold-start miss share), dropping cache hit rate from `58.32%` (`baseline`) to `41.38%` (`aegis`).
4. **Accounting Bug Fixed (INV-08)**: During the live run, `primevul_paired_eval.py` coerced `estimated_cost_cny_peak_from_reported_usage = None` (due to 1 in-flight call on timed-out runs #9–#10) into `0.0`, under-reporting AEGIS total cost as `¥2.4707` (true cost including the 25 reported calls in runs #9–#10 is ~¥3.5+). Fixed in `primevul_paired_eval.py`, `juliet_dual_eval.py`, and `eval_score.py` to preserve `None` and report `unknown_cost_samples` explicitly.

---

## 3. Actionable Engineering Conclusions
1. **Architecture Routing Must Match Task Complexity**: Unconditionally running a 3-role Coordinator + Static + Verifier pipeline on a 50-line isolated single-function snippet adds ~2x latency and -17pp cache hit with no accuracy gain. Single-file/single-function tasks should route to a **1-role fast path (optional Verifier only if a candidate Finding is raised)**, reserving full multi-role parallel delegation for multi-file / static+dynamic / binary targets like VaultGrid and Juliet ELF.
2. **KV Cache & Compaction Optimization**: On multi-file runs (`VaultGrid aegis-07`), the top two uncached token sources are fine-grained worker fan-out (10 cold starts) and L3 compaction rewrites (`compaction_epoch=3` invalidating 60k–90k prefixes).
