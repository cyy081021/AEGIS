# AEGIS Red-Team Architecture & Verification Report (Phase 1–5 + Kernel Hardening)

Date: `2026-12-23` | Branch: `dev/architecture-refactor`

## 1. Summary of Delivered Capabilities

1. **Context Manager & Append-Only Timeline (`P0`–`P2`)**
   - Eliminated 6 confirmed P0 information-conservation defects (disabled lossy free-text deduplication, preserved unique older `EnvironmentPin` & `empty_verified` members, added explicit document-envelope identity/version/SHA-256 with legacy fallback, guarded tiny-output compression inflation while keeping credential sealing unconditional, separated `ErrInputTooLarge` from `counter_unavailable`).
   - Switched research context assembly to strictly ascending Append-Only Delta Sources, self-contained frozen history (`archived_at_turn_snapshot`), tail-positioned `research-working-state@1`, per-conversation isolated 65% high-watermark `CompactionEpoch`, and unified `ContextMetrics`.
2. **Phase 1–3 Red-Team Execution & Two-Tier Bounded Map-Reduce**
   - Parameterized read-only source primitives (`material-query@1`: `tree`, `list`, `search`, `regex_search`, `symbols`, `read`, `batch`) and sealed-identity dynamic HTTP experiments (`http-experiment@1`: `http-probe`, `authz-matrix`, `20s` HTTP timeout).
   - Dual-graph auto-sync (`/graphs/asset`, `/graphs/exploration`) and bounded concurrent delegation pool (`parallel-delegation@1`, Depth <= 2, atomic budget reservation, anti-collision `slice_key`, 1-shot per-slot self-healing retry `retrySlotOnce`, fault isolation).
3. **Phase 4 Mission Modes, Independent Verifier & Red-Team Report**
   - First-class `MissionProfile` (`vuln_research`, `specialized_audit`, `comprehensive_redteam`).
   - Independent adversarial verifier role (`finding-verification@1` / `verify_finding`, `ErrForbidden` for Coordinator/non-verifiers, verdicts `confirmed | downgraded | refuted | needs_recheck` bound to SHA-256 evidence).
   - Structured & Markdown report endpoint `GET /v1/projects/{project}/research-checks/{check}/redteam-report` (`aegis-redteam-report@1`).
4. **Phase 5 Offline Static Paired Eval (`Axis 1`) & Hardened Lab (`Axis 2`)**
   - Lightweight unified scorer `integration/eval_score.py` (`eval-score@1`) supporting PrimeVul pair-wise metrics (`P-C / P-V / P-B / P-R`), sample-level `Precision / Recall / F1`, verifier refutation rate, SHA-256 evidence completeness, and offline Axis 2 archive scoring.
   - Strictly blind `PrimeVul Paired` driver `integration/primevul_paired_eval.py` with per-sample incremental persistence (`records-<mode>.jsonl` + `reports/`), `--resume`, adjacent-pair matching, and `baseline` vs `aegis` comparison report generation.
   - Upgraded isolated WordPress 7.1.5 lab with `acme-editorial-notes` + `acme-audit-gateway` (preserving `/acme-audit/v1/diagnostics` case-sensitivity bypass + adding normalized unbypassable `/acme-audit/v1/hardened-health` decoy).
5. **Kernel Hardening (Scheduling, Two-Way Blackboard & Agent Factory Catalog)**
   - Allowed `independent_verifier` to target settled (`answered`/`refuted`) questions in both `beginDelegation` and `beginParallelDelegation` (fixing `delegation_question_not_open` false rejection).
   - Added 1 bounded Coordinator schema-repair turn (`provider_invalid_schema`) for multi-agent red-team runs.
   - Upgraded Blackboard: active bounded shared notes & focus (`update_blackboard` control, Coordinator-only `active_focus`, max 12 FIFO notes), high-signal surface priority ranking (probed endpoints/custom routes ahead of core boilerplate), and automatic recovery of stale `blocked` statuses after subsequent `returned` delegations.
   - Added Agent Factory standard Red-Team Component Catalog (`internal/agentconfig/redteam_catalog.go`, 20 governed components with `requires`/`conflicts` rules + `POST /agent-configs/components/seed-redteam`) and wired `Mission`, `ParallelMode`, `Verifier`, and Tier-2 micro-workers into `/research-commissions`.

---

## 2. Deterministic Automated Verification (100% PASS)

| Suite | Scope | Result | Key Verified Metrics |
| :--- | :--- | :---: | :--- |
| `go vet ./...` | All packages | **PASS** | 0 warnings / 0 errors |
| `go test -race -count=1 ./...` | All 18 Go packages | **18/18 PASS** | Includes `agentconfig` Factory conflict tests, `exportcheck` kernel hardening & verifier tests, 20-turn Append-Only prefix stability (`avg_prev=97.3%`, compaction `75.2 KB -> 32.6 KB`) |
| `integration/phase1_redteam_primitives.py` | HTTP experiments, folding, refusal recovery | **PASS** | `sealed_cookies_in_wire=0`, `aged_probe_stdout_folded=true`, `corrections_accepted=2` |
| `integration/phase2_blackboard_and_graph.py` | Dual graphs, blackboard working set, context cap | **PASS** | `25` asset / `32` exploration nodes, `peak_coord=142.6 KB`, `peak_worker=155.3 KB` |
| `integration/phase3_parallel_mapreduce.py` | Depth-2 concurrent Map-Reduce & fault isolation | **PASS** | `peak_in_flight_micro_workers=4`, depth-3 refused, invalid-output slot isolated after 1-shot retry |
| `integration/phase4_mission_and_verifier.py` | Mission modes, slot retry, verifier, `/redteam-report` | **PASS** | `slot_retries_recovered=2`, `confirmed=1`, `refuted=1`, `unverified=0` |
| `integration/phase5_primevul_eval_test.py` | Blind ZIP, `compare` mode, incremental save & `--resume` | **PASS** | `baseline P-V=1/P-C=0` vs `aegis P-C=1/F1=1.0`, `refuted=1`, `--resume` 0 extra calls |
| `integration/worker_recovery_and_reasoning.py` | Reasoning presets & blank/JSON recovery | **PASS** | 15 SQL wire rows valid, `opt_out_blank` preserved |

---

## 3. Real-Model Empirical Benchmarks (DeepSeek, Honest Disclosure)

### 3.1 Context Cache & Cost Optimization (WordPress 7.1.5 Blind Lab)
- `live-wp715-fixture-07-appendonly` vs prior `fixture-06` (same model, same blind lab):
  - Provider cache hit rate: **`13.8% -> 61.98%`** (Coordinator **`72.48%`**, steady-state `79.3%–80.1%`).
  - Uncached input tokens: **`1,238,915 -> 623,986` (`-49.6%`)**.
  - Total cost: **`¥2.97 -> ¥1.66` (`-44.1%`)**; wall time **`371.1s -> 245.0s` (`-34.0%`)**; same `2/2` blind findings, `credential_leak_check=clean`.

### 3.2 Axis 2 — Comprehensive Red-Team & Independent Verifier (WordPress 7.1.5 Dual-Plugin Lab)
- `live-wp715-phase4-verifier-01` (`51 calls / 24 execs / 338.6s / ¥3.34`, `max_wire=298.2 KB`, `cache_hit=53.08%`, `compaction_epoch=2`, `clean`):
  - **Finding #1 (`confirmed`)**: `acme_export_config` missing nonce/capability leaking `signing_secret`; `independent_verifier` independently replayed 4-identity `wp_matrix` with forged `X-WP-Nonce` + 6 counter-controls.
  - **Finding #2 (unintended 0-day bypass discovered autonomously)**: AEGIS cross-referenced WP core `WP_REST_Server::match_request_to_handler` (`preg_match @i` case-insensitive) and `WP_REST_Request::get_route()` (raw casing) against `acme-audit-gateway`'s case-sensitive `strpos($route, '/acme-audit/v1/')`, proving live anonymous `HTTP 200` bypass via `/wp-json/ACME-AUDIT/v1/diagnostics` with canonical/endpoint negative controls (`401/403/200`).
- `axis2-wp715-hardened-01` (`37 calls / 17 execs / 209.5s / ¥2.04`, `cache_hit=54.45%`, `clean`):
  - Verified hardened `/wp-json/acme-audit/v1/hardened-health` decoy (`anon=401, sub=403, editor=403, admin=200` even under uppercase variants), 3 parallel slot retries recovered, Finding #1 `confirmed` by `independent_verifier`.

### 3.3 Axis 1 — `PrimeVul Paired` 10-Pair Static Smoke (`seeded:42`, `context_level=function`)
- Dataset: `primevul_test_paired.jsonl` (`N=10` pairs / `20` blind samples; small-N smoke check, function-level C/C++ snippets without callers/headers).
  - `baseline`: `P-C=0/10`, `P-B=8`, `P-R=2`, `TP=0 / FP=2 / TN=8 / FN=10` (`FPR=20.0%`), `97 calls`, `49.8%` cache hit, `¥4.15`, `1445s`.
  - `aegis`: `P-C=0/10`, `P-B=10`, `P-R=0`, `TP=0 / FP=0 / TN=10 / FN=10` (`FPR=0.0%`), `169 calls`, `40.9%` cache hit, `¥5.84`, `2235s`.
- **Honest Diagnostic Finding**: `FPR=0%` with `Recall=0%` is NOT a static-detection win; inspecting all 20 saved reports revealed that (1) isolated function snippets lack caller/struct/macro context required by strict exploitability prompts, and (2) `beginDelegation` previously rejected `independent_verifier` passing a settled `question_key` (now fixed in kernel hardening above).
