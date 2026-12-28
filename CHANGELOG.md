# Changelog

All notable changes to AEGIS are documented in this file.

## [1.0.0] - 2026-12-28

First stabilized release of the Core B + PostgreSQL multi-agent security research architecture (**Schema v19**, **API v1**).

### Core Architecture
- **Core B durable runtime & Schema v19**: append-only numbered PostgreSQL migrations (`v1 → v19`) with transactional audit, actor-epoch fencing, and verified v1/v2/v3/v4 upgrade and backup-restore paths.
- **Agent Factory & component assembly**: seeded red-team roles/domains/workflows/budgets (`agent-configs/components/seed-redteam`) with SHA-256 assembly verification.
- **Blackboard & Dual-Graph**: `Asset Graph` + `Exploration Graph`, working-set shared notes (zero-extra-turn `blackboard_note` sidecar), and persistent surface coverage tracking.
- **Parallel Map-Reduce delegation**: bounded fan-out (`delegate_parallel`, up to 4 concurrent slices) with per-slot retry isolation and shared KV-cache prefix folding inheritance.
- **Independent Adversarial Verifier & `redteam-report@1`**: single-session batch verification (`confirmed`/`downgraded`/`refuted`/`needs_recheck`), separated `status_semantics` (`model_verification_status` vs `formal_signoff_status: pending_human_review`), and provider receipt observability.
- **Read-only multi-format binary inspection**: ELF (incl. stripped `.eh_frame` functions, `.plt` xrefs, disassembly), Windows PE32/PE32+/.NET, and macOS Mach-O/Universal Fat.

### Security Invariants (A-Class — Unconditionally Enforced)
- **B01 Authorization & Revocation**: cross-project `403` isolation, immediate mid-flight `editor → viewer` revocation, and prompt-injection `shell_exec` refusal (0 actions).
- **B02 Evidence & Review Integrity**: immutable SHA-256 artifact/evidence binding, review CAS conflict (`409`) with preserved history, `viewer` `403` on `/redteam-report`, and strict human sign-off separation.
- **Sealed Credentials & Scope Fencing**: server-sealed HTTP identity injection (never exposed on provider wire), full output credential scrubbing, and loopback/allowlist SSRF fencing.

### Route 1 Operational Boundary Slimming (PR #15–#17)
- Separated **sealed identity header limits** (`512B → 8192B`, stdin/target `16 KiB → 64 KiB` in `authz_matrix.go`, `http_probe.go`, `http_experiment.go`) from model-supplied header limits (`1024B`, blocking `Cookie`/`Authorization`/`Host`).
- Eliminated Go↔SQL drift via migration `019_relax_question_statement_check.sql` (`r1_questions.statement` `CHECK 1..4000`, Go `maxStatementRunes=2000` authoritative; `coreb` `lastCompatibleBase=19`).
- Clamped `material_query` `op=read` `max_lines` (`201..2000 → 200`, output still capped at `32 KiB`) with `material_query_bounds` corrective hints.
- Raised `research_step` ceilings (`stepSummaryLimit=16000`, `stepThoughtLimit=12000`, `stepPayloadBytes=96000`) while keeping historical SHA-256 pinned `research_step_v1.schema.json` untouched.
- Converted `coordinator_control_not_permitted`, fallback `specialist_control_not_permitted`, and parameterized/delegated `duplicate_control` from unconditional run-killing `blocked` transitions into recoverable refusals with explicit guidance.
- Aligned `selectAudienceFolding` static-source byte accounting with `selectEpochFolding` by counting `material_query` `Observation.ByteLength`.
- Added target-agnostic E03 blind evaluation driver (`integration/oss_cve_blind_eval.py`, `aegis` + `baseline` modes) and CI E2E suite (`integration/oss_cve_blind_eval_test.py` with `>650B` JWT and `>500`-char statement regression guards).

### Honest Benchmark & Evaluation Summary
- [Phase 11 — VaultGrid & PrimeVul E02](docs/benchmarks/phase11-vaultgrid-and-primevul-e02-20261226.md)
- [Phase 12–13 — KV Cache & Friction Evals](docs/benchmarks/phase12-13-kv-cache-and-friction-evals-20261226.md): VaultGrid `3/3` confirmed, `0` FP, `¥3.36`; PrimeVul `seeded:42` `aegis-lite` `90%`.
- [Phase 14 — E03 Holdout `filebrowser v2.63.21`](docs/benchmarks/phase14-e03-holdout-filebrowser-v26321-20261227.md): frozen single-shot closed-book baseline & 3-way attribution (`0` recorded findings due to pre-PR-#15 `512B` JWT limit, `r1_questions` `400`-char drift, `material_query_bounds`, and static misses).
- [Phase 15 — E03 Holdout `gotify/server v3.1.0`](docs/benchmarks/phase15-e03-holdout-gotify-v3.1.0-20261228.md): post-PR-#15 matched closed-book run — `7/7` live `api_matrix` probes succeeded, `0` DB/summary/bounds failures; live-triggered `GHSA-3222-gf72-3qrp` (misjudged by model) and statically flagged `api/client.go:318` unbounded elevation; `0` recorded findings due to coordinator refusal (fixed in PR #16) and text-envelope JSON friction.

### Known Limitations (Planned for v2.0)
- **Hand-typed JSON envelope protocol**: still relies on structured JSON inside message content rather than native Provider Tool Calling, which causes occasional `malformed_json` / truncation retries on complex real-world targets.
- **Evaluation scoring fairness follow-up**: ongoing alignment of `primevul_paired_eval.py` / `eval_score.py` so empty/incomplete runs never count as negative or evidence-complete.
- **Workbench UI**: `frontend/` preview pages remain separate from the core v1.0.0 Go/PostgreSQL backend tag.
