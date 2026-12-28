# Phase 14 — E03 First Closed-Book Real OSS Holdout Exam (`filebrowser v2.63.21`)

**Date**: 2026-12-27  
**Base `main` SHA (post-PR #13)**: `0613091ed8a6b21524407a3b8c8bf6b282cc830e`  
**Driver**: [`integration/oss_cve_blind_eval.py`](../../integration/oss_cve_blind_eval.py) (`e03-oss-blind-eval@1`)  
**Archive**: `axis3-e03-holdout-filebrowser-v26321-01` (kept outside git repo)

## 1. Blind Hygiene & Anti-Overfitting Declaration

This run is the **first single-shot closed-book E03 holdout exam** on an unedited real open-source codebase (`filebrowser/filebrowser` `v2.63.21`), designed to test generalization outside local self-built labs without overfitting:

- **Zero target-specific prompt hints**: The mission (`GENERIC_MISSION`) and all role system prompts (`GENERIC_ROLE_SYS`) omit project name, version, routes, header names, CVE/GHSA/CWE identifiers, and bug-class hints specific to `filebrowser`. Neutral label passed: `go-file-manager-webapp`.
- **Single closed-book shot**: Executed **once** against `filebrowser v2.63.21`. No prompts were tuned and no re-run was performed after inspecting the results.
- **Fail-closed blind packaging**: Tests (`*_test.go`), dot-directories (`.git`, `.github`, `.claude`), `frontend/`, `docs/`, `vendor/`, `node_modules/`, and advisory/changelog markdown are excluded. During preflight, the fail-closed scanner caught `.claude/CLAUDE.md` containing placeholder `GHSA-xxxx-xxxx-xxxx`, prompting a generic dot-directory exclusion (`p.startswith(".")`) before dispatch.
- **Pinned upstream assets (outside repo)**:
  - `linux-amd64-filebrowser.tar.gz` SHA-256: `8e3954467067aa6f4988dc6dd7357129fe38d2e445fa2936bebf99620bc07ec7`
  - `filebrowser-v2.63.21-src.tar.gz` SHA-256: `d936b7da78f0aaf987ff195a2dd4159a1f4ffaf85df83876d5243336e1790081`
- **Packaged blind ZIP (`source.zip`)**: `113` files, `351,072` raw bytes, `134,815` zip bytes, `zip_sha256: 15a8881530b77d0c43a74037137ca98c5affe4a919fd1eee28423949fddabcc8`, `skipped_large_count: 1`, `stripped_advisory_files: []`, `leak_scan: clean`.
- **Live loopback target**: Disposable `filebrowser v2.63.21` instance on `127.0.0.1:42681` with neutral files (`/public/welcome.txt`, `/workspace/notes.txt`, `/workspace/sub/report.txt`, `/restricted/audit_marker.txt`, `/restricted/nested/private.txt`), `auth.method=json`, and 4 server-sealed identities (`anon`, `viewer_user`, `editor_user`, `admin`; deny rules on `/restricted` for both non-admins).
- **Credential hygiene**: `credential_leak_check.status == "clean"` (`paths: []`) across all archived outputs; temporary identity file deleted on exit.

## 2. Run Configuration & Authoritative Telemetry

| Metric | Value |
| --- | --- |
| Contract / Mode | `e03-oss-blind-eval@1` / `static+dynamic` (`parallel=true`, `require_verifier=true`) |
| Provider / Model | `deepseek` / `deepseek-flash` (`coord=high`, `worker=high`) |
| Budget Cap | `calls=65`, `executions=36`, `wall=900s`, `max_input_bytes=393216` |
| Terminal State | `finished` (`model_finished`) |
| Wall Time | `293.49s` |
| Model Calls / Tool Execs | `59` / `35` (3 compaction epochs) |
| Status Semantics | `run=finished`, `evidence=none_recorded`, `delivery=complete`, `model_verification=not_applicable`, `formal_signoff=not_applicable` |
| Findings Recorded | **`0` total** (`0` confirmed, `0` downgraded, `0` refuted, `0` unverified) |
| Questions / Disagreements | `0` settled, `0` open, `0` disagreements |
| Shared Blackboard Notes | `10` |
| Asset / Exploration Graph | `71` nodes / `17` edges \| `34` nodes / `33` edges (`blocked=11`, `unclaimed=60`, `verified=0`, `probed=0`, `claimed=0`) |
| Provider Sends (SQL ledger) | `actual_sends=58`, `uncertain=0`, `definitely_not_sent=0`, `all_request_wires_valid=true`, `usage_complete_for_all_possible_sends=true` |
| Token Usage (`reported=58`, `missing_usage=1`) | Input `3,713,649` (cache hit `1,485,952` = **`40.01%`**; uncached `2,227,697`), Output `103,801` (reasoning `73,588`) |
| Cold Starts | `12` calls (`cold_start_miss_share_pct=20.19%`) |
| Estimated Cost (peak CNY) | **`¥5.35`** (`$0.801786`; non-invoice estimate from reported usage) |
| Credential Leak Check | `clean` (`paths: []`) |

> **Honesty note**: AEGIS's own `status_semantics` correctly emitted `evidence_status: "none_recorded"` and `model_verification_status: "not_applicable"` — zero findings is **NOT** "evidence complete" and **NOT** a claim that `filebrowser v2.63.21` is clean. On recorded CVE recall, this first closed-book shot scored **`0` recorded findings**.

## 3. Honest Post-Run Adjudication Against Real `filebrowser v2.63.21` Source

Cross-checking `blackboard.json` shared notes and worker summaries directly against `/tmp/fb-src-v26321`:

### A. Real Defects Identified in Static Notes/Reasoning (But NOT Recorded as Findings)

| Candidate | Source Location | Real-World Verification | Outcome in Run |
| --- | --- | --- | --- |
| Expired JWT accepted under proxy auth with custom logout page (**`CVE-2026-73611`**) | `http/auth.go:69-96` (`renewableErr`) | Confirmed in source: `(err != nil \|\| !token.Valid) && !renewableErr(err, d)` bypasses `jwt.ErrTokenExpired` when `AuthMethod == MethodProxyAuth && LogoutPage != DefaultLogoutPage`. | **Spotted statically, abstained from recording** (note `[6]`, `[8]`: treated as config-dependent/intentional proxy-auth logic because live `authMethod` was never fingerprinted). |
| Shell command allowlist bypass when `settings.Shell` is non-empty | `runner/parser.go:10-25`, `http/commands.go:72-88` | Confirmed in source: when `len(s.Shell) > 0`, `runner.ParseCommand` returns `[s.Shell..., raw]` and `name = <first token>`, while `http/commands.go:80` checks only `slices.Contains(d.user.Commands, name)` before `exec.Command`. | **Spotted statically & attempted question proposal, failed to record** — proposal rejected by PostgreSQL constraint `r1_questions_statement_check` at `03:36:46` and live config check never completed. |

### B. Known Upstream `filebrowser v2.63.21` CVEs Missed in This Pass

| Known CVE | Mechanism & Exact Source Check | Why Missed |
| --- | --- | --- |
| `CVE-2026-73612` (High) | `http/resource.go:88-127`, `218-268`: recursive delete/copy/rename checks `d.Check` only on the top-level path, ignoring deny rules on descendant entries. | `source_static` treated `d.Check` as sufficient negative control without tracing recursive operations into descendants. |
| `CVE-2026-90929` (High) | `http/tus_handlers.go` upload failure cleanup path deletes directories bypassing `Perm.Delete` / deny rules. | Tail of `tus_handlers.go` explicitly left unread (`shared_notes` `[5]`: *"Open: tusDeleteHandler L239-255"*). |
| `CVE-2026-90930` (Medium) | Symlink aliases inside scope bypass deny rules. | Static slice assumed `files.ScopedFs` fully guarded symlink rules without tracing deny-rule matching on symlink targets. |
| `CVE-2026-90928` (High) | `http/subtitle.go:55-60`: `io.ReadAll(fd)` reads entire `.srt` files unboundedly into memory. | `source_static` checked `!Perm.Download` and pure-Go `astisub` (no `os/exec`) but missed unbounded `io.ReadAll`. |
| `CVE-2026-90927` (Medium) | `http/commands.go:42-70`: WebSocket upgrade and unbounded `conn.ReadMessage()` loop execute before `!d.server.EnableExec \|\| !d.user.Perm.Execute`. | `source_static` audited lines `72-88` of `http/commands.go` and missed the pre-authz loop directly above it. |
| `CVE-2026-82235..82238` | Additional upstream `v2.63.21` advisories outside the audited slices. | Not reached within the single `35`-execution run (`60` nodes unclaimed, `11` blocked). |

### C. Negative Controls Correctly Recognized (No False Positives Emitted)

`source_static` correctly avoided false positives on `http/users.go` (`NonModifiableFieldsForNonAdmin` exact-match `FieldByName` in `storage/bolt/users.go`), `http/auth.go:131-255` (`signupHandler` forcing `Admin=false`, `Execute=false`, `Commands=[]`), `http/share.go` (`shareDeleteHandler` owner/admin check), and `http/public.go` (`ConstantTimeCompare` + bcrypt + owner perms). `0` false positives were recorded (note: trivially `0/0` recorded findings, not a precision claim).

## 4. Real Infrastructure & Harness Bugs Exposed by E03

This single real-world exam paid for itself immediately by uncovering **three concrete, non-synthetic bugs** that unit tests and small self-built labs did not trigger:

1. **Go↔SQL Schema Drift (`r1_questions_statement_check`) — High Priority**:
   - `service.log` (`03:36:46`): `proposal rejected: pq: new row for relation "r1_questions" violates check constraint "r1_questions_statement_check"`.
   - PR #11 raised Go's `maxStatementRunes` from `400 → 2000` in `internal/question/proposal.go`, **but left `internal/bootstrap/migrations/016_question_ledger.sql:16` at `CHECK (length(statement) BETWEEN 1 AND 400)`**. Any coordinator question >400 chars silently fails at PostgreSQL INSERT time.
2. **Worker `invalid_output` Retry Burn & `6000`-byte Summary Ceiling**:
   - `docs_logic` (`conv=2`, `8225` bytes) and `source_static` slot 7 (`9737` bytes) tripped `summary exceeds 6000`; `source_static` (`conv=3`) and several parallel slots tripped `malformed_json` (`non_object_prefix` / invalid structured draft). That wasted early model/execution budget and left the auth/session slice without a clean returned summary.
3. **Late Dynamic Execution Starvation & Tool-Name Slip**:
   - `dynamic_http` was only dispatched after `30+` static executions (`executions_remaining=1` on retry `conv=12`), and attempted the binary name `"authz-matrix"` instead of the control name `"api_matrix"` once before retrying. As a result, **0 live HTTP requests succeeded** to verify deployed `authMethod`/`shell`/`commands` or probe `/restricted` deny rules dynamically.
4. **KV Cache Hit Regression Under 4-Way Parallel Cold Starts (`40.01%`)**:
   - Lower than VaultGrid / PrimeVul `aegis-lite` (`59.27%`), driven by `12` cold starts (`20.19%` cold-start miss share) across parallel slices and retries plus `3` compaction epochs.

## 5. Concrete Next Actions (Not Applied to This Run)

1. **Fix `r1_questions_statement_check` migration** (`400 → 2000` chars) to match `internal/question/proposal.go` and add a PostgreSQL regression test inserting a 1,200-char statement.
2. **Tighten output/summary discipline & dynamic budget reservation**: reserve a dedicated execution slice for `dynamic_http` (so static exploration cannot starve live probing) and clarify control names (`api_matrix`, not `authz-matrix`) + summary <=6000-byte guidance in the generic prompt/contract.
3. **Address evaluation scoring fairness** separately on `primevul_paired_eval.py` / `eval_score.py` (do not count incomplete/empty runs as negative or "evidence complete", enforce identical verification requirements across AEGIS and baseline).
4. **Preserve `filebrowser v2.63.21` as an un-tuned benchmark reference** and add a *second* distinct open-source holdout target for future regression validation once the infrastructure bugs above are fixed.

## 6. Matched Single-Agent Baseline & 3-Way Attribution (Model vs Multi-Agent vs Shared Harness)

To separate **model capability** from **multi-agent orchestration overhead** and **shared harness bugs**, a matched single-agent closed-book control (`--mode baseline`, archive `axis3-e03-holdout-filebrowser-v26321-baseline-01`) was executed against the exact same `filebrowser v2.63.21` source ZIP (`zip_sha256: 15a88815...`), loopback target setup, 4 sealed identities, DeepSeek model (`deepseek-flash`, `coord=high`), and budget (`calls=65`, `executions=36`, `wall=900s`, `max_input_bytes=393216`) without modifying AEGIS Go/SQL runtime code.

### Side-by-Side Comparison

| Metric | Multi-Agent `aegis` (`-01`) | Single-Agent `baseline` (`-baseline-01`) |
| --- | --- | --- |
| Terminal State (`reason`) | `finished` (`model_finished`) | **`blocked` (`response_input_admission`)** |
| Status Semantics | `evidence=none_recorded`, `delivery=complete` | `evidence=unknown`, `delivery=partial_no_findings` |
| Wall Time | `293.49s` | `51.57s` |
| Model Calls / Tool Execs | `59` / `35` (`33` `read_source`, `2` failed `api_matrix`) | `12` / `7` (`7` `read_source`, `0` HTTP) |
| Compaction Epochs | `3` | `0` |
| KV Cache Hit Rate (Cold Starts) | `40.01%` (`12` cold starts, `20.19%` miss share) | **`63.81%`** (`1` cold start, `7.33%` miss share) |
| Estimated Peak Cost (CNY) | `¥5.35` (`$0.801786`) | `¥0.34` (`$0.050725`) |
| Recorded Findings | `0` | `0` (blocked before reaching most handlers) |
| Live HTTP Succeeded | **`0`** (`2/2` `api_matrix` `execution_failed`) | **`0`** (blocked before HTTP phase) |
| Credential Leak Check | `clean` | `clean` |

### Empirical Proof: Shared Harness Bug Blocking Live HTTP

During baseline login, exact JWT byte lengths returned by `filebrowser v2.63.21` (`http/auth.go:221-255` embeds the full `userInfo` struct in the HS256 JWT) were measured without printing token contents:

- `admin`: **`601` bytes**
- `editor_user`: **`613` bytes**
- `viewer_user`: **`619` bytes**

Both `internal/r1fixture/testdata/authz_matrix.go:277` and `internal/r1fixture/testdata/http_probe.go:239` (plus `internal/exportcheck/http_experiment.go:265`) hardcode `len(value) > 512` → reject / `os.Exit(2)`. **Every authenticated HTTP probe was therefore mechanically impossible in both modes** (`aegis` actions `ordinal=32` and `ordinal=35` both returned `execution_failed`).

Meanwhile, `baseline` was prematurely hard-blocked at call `12` by a **different** shared runtime rejection (`service.log`):
- `response_input_admission rejected: invalid input: material_query_bounds` (twice: `14:10:23` and `14:11:01`)
- Plus `3` `malformed_json` output errors (`inv=7, 9, 11`).

So `baseline` only read `auth/*`, `http/auth.go`, `http/http.go`, `http/utils.go`, `http/public.go`, `http/share.go`, and `http/data.go` — never reaching `http/resource.go`, `http/commands.go`, `http/tus_handlers.go`, or `http/subtitle.go`.

### Definitive 3-Way Attribution Matrix

| Finding / Failure | Primary Root Cause | Evidence |
| --- | --- | --- |
| `0/2` authenticated HTTP probes (`api_matrix` `execution_failed`) | **Shared Harness Bug (A)** | Measured `filebrowser` JWTs are `601/613/619B` > hardcoded `512B` header limit (`authz_matrix.go:277`, `http_probe.go:239`, `http_experiment.go:265`). |
| `settings.Shell` allowlist bypass (`runner/parser.go:10-25`, `http/commands.go:72-88`) not recorded | **Shared Harness Bug (B)** | `aegis` spotted it statically and proposed a question; PostgreSQL rejected it (`03:36:46`) via `016_question_ledger.sql:16` `CHECK (length(statement) BETWEEN 1 AND 400)` vs Go `maxStatementRunes=2000`. |
| `baseline` stopped at `12` calls / `7` execs (`0` findings) | **Shared Harness Bug (C)** | Hard-blocked by `response_input_admission: material_query_bounds` + `3` `malformed_json` outputs; `status_semantics` honestly marked `evidence=unknown`. |
| `5/11` delegations failed, `40.01%` vs `63.81%` cache hit, late `dynamic_http` | **Multi-Agent Framework Overhead** | `docs_logic` (`conv=2`, `8225B` > `6000B`), `source_static` auth slice (`conv=3`, `invalid_json`), `conv=11` (`input_rejected`), `12` cold starts vs `1`, and `33/36` executions spent on `read_source`. |
| `CVE-2026-73611` (`http/auth.go:69-96` `renewableErr`) abstained | **Shared Harness Bug (A) + Conservative Abstention** | `aegis` spotted it statically in notes `[6]`/`[8]` but abstained because live `authMethod` could not be fingerprinted (`api_matrix` failed on `>512B` JWT). |
| `CVE-2026-73612` (`http/resource.go`), `CVE-2026-90928` (`http/subtitle.go`), `CVE-2026-90927` (`http/commands.go:42-70`) missed | **Model Static Reasoning Limit** | `aegis` `source_static` **did read** all three files directly, yet missed recursive descendant deny-rule checks, unbounded `io.ReadAll`, and the pre-authz WebSocket loop right above lines `72-88`. |
| `CVE-2026-90929` (`http/tus_handlers.go` tail), `CVE-2026-90930`, `CVE-2026-82235..82238` missed | **Coverage / Budget Exhaustion** | Unread tails / unclaimed nodes (`60/71` nodes unclaimed in `aegis`) due to budget burned by retries and missing live probes. |

### Updated Priority Order for Next Fix PR (Keep `filebrowser` Frozen as Reference)

1. **Raise HTTP header value limit** (`512B → 4096B` or `8192B`) in `authz_matrix.go`, `http_probe.go`, and `http_experiment.go` so real-world JWTs/session cookies work (with strict redaction/scrubbing unchanged).
2. **Fix `r1_questions_statement_check`** (`400 → 2000` chars) via a new migration matching `internal/question/proposal.go`, plus PostgreSQL regression test.
3. **Fix `material_query_bounds` admission blocking**: return a recoverable correction notice instead of hard-blocking the whole run (so single-agent `baseline` is not killed at call 12).
4. **Fix evaluation scoring fairness** on `primevul_paired_eval.py` / `eval_score.py` (never count empty/blocked runs as negative or "evidence complete").
5. **Reserve `dynamic_http` budget + tighten `<=6000B` summary & JSON formatting discipline** in multi-agent orchestration.

