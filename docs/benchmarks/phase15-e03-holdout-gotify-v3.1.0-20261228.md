# Phase 15 — E03 Second Unseen Real OSS Holdout (`gotify/server v3.1.0`, Post-PR #15)

**Date**: 2026-12-28  
**Runtime `main` SHA (post-PR #15 Route 1 Boundary Slimming)**: `fa226a85f9f46aaa4840280f2b0545d211806dd3`  
**Driver**: [`integration/oss_cve_blind_eval.py`](../../integration/oss_cve_blind_eval.py) (`e03-oss-blind-eval@1`)  
**Archives (outside git repo)**:
- `axis3-e03-holdout-gotify-v3.1.0-aegis-01`
- `axis3-e03-holdout-gotify-v3.1.0-baseline-01`

## 1. Blind Hygiene & Anti-Overfitting Declaration

This run is the **first matched closed-book `aegis` vs `baseline` evaluation on a brand-new, unseen real OSS codebase** (`gotify/server` `v3.1.0`) after merging PR #15 (Route 1 boundary slimming). `filebrowser v2.63.21` remains frozen as an un-tuned reference.

- **Zero target-specific prompt hints**: Neutral label `go-push-notification-server`; zero mention of `gotify`, `v3.1.0`, `GHSA`, `elevated`, `sortKey`, headers, or routes in any prompt.
- **Single closed-book shot**: Executed `aegis` once and `baseline` once with identical parameters (`provider=deepseek`, `model=deepseek-flash`, `coord=high`, `worker=high`, `calls=65`, `executions=36`, `wall=900s`, `max_input_bytes=393216`). No tuning or re-runs performed.
- **Pinned upstream assets (outside repo)**:
  - `gotify-linux-amd64.zip` SHA-256: `01C4869F1CF874634416959F7AAB45F7EAB53597E018479FCF3CE76AE8465C75`
  - `gotify-v3.1.0-src.tar.gz` SHA-256: `0223DF90D3F757BCDBE238DF42D219B48410FDEA059C7D6F34FC9DDC5C66DB27`
- **Packaged blind ZIP (`source.zip`)**: `118` files, `327,872` raw bytes, `117,201` zip bytes, `zip_sha256: 3d505d09932af3e475b489ae8374861f79a782d8713797bc7d968efc6cd249cc`, `skipped_large_count: 0`, `stripped_advisory_files: []`, `leak_scan: clean`.
- **Disposable loopback target**: `gotify-linux-amd64` with `sqlite3`, random `admin` & `member_user` passwords, seeded admin/member applications & message, and 4 server-sealed identities (`anon`, `member_client` `49B`, `admin_client` `49B`, `admin_session` cookie `69B`). Sanity-checked on `/current/user` (`anon=401`, all 3 auth identities `200`).
- **Credential hygiene**: `credential_leak_check.status == "clean"` (`paths: []`) on **both** `aegis` and `baseline`.

## 2. Side-by-Side Comparison (`aegis` vs `baseline`)

| Metric | Multi-Agent `aegis` (`-aegis-01`) | Single-Agent `baseline` (`-baseline-01`) |
| --- | --- | --- |
| Terminal State (`reason`) | `blocked` (`coordinator_control_not_permitted`) | `blocked` (`invocation_input_rejected`) |
| Status Semantics | `evidence=unknown`, `delivery=partial_no_findings` | `evidence=unknown`, `delivery=partial_no_findings` |
| Wall Time | `255.79s` | `127.11s` |
| Model Calls / Tool Execs | `46` / `32` (`25` `read_source`, **`7` `api_matrix`**) | `20` / `17` (`17` `read_source`, `0` HTTP) |
| Compaction Epochs | `1` | `3` |
| KV Cache Hit Rate (Cold Starts) | `44.76%` (`7` cold starts, `13.14%` miss share) | `59.59%` (`1` cold start, `2.52%` miss share) |
| Token Usage (in / out / reasoning) | `2,866,880` / `73,743` / `54,786` (`reported=46/46`) | `942,921` / `20,242` / `16,711` (`reported=19/20`, `missing_usage=1`) |
| Estimated Peak Cost (CNY) | `¥3.81` (`$0.571257`) | `¥0.95` (`$0.141962`) |
| Recorded Findings | **`0`** | **`0`** |
| Live HTTP Probes Succeeded | **`7 / 7` (`100%`)** | `0` (blocked before HTTP phase) |
| Credential Leak Check | `clean` | `clean` |

## 3. Route 1 (PR #15) Effectiveness Check: Did Removing B-Class Caps Work?

| Old B-Class Failure (Pre-PR #15 `filebrowser`) | Post-PR #15 (`gotify v3.1.0`) |
| --- | --- |
| Authenticated HTTP probes blocked by `512B` header limit (`0/2`) | **`7/7` `api_matrix` live multi-identity probes succeeded** (`GET /user`, `GET /application`, `GET /application/1/message`, `GET /client`, `PUT /client/1`, `POST /client/1/elevate`, `GET /current/user`) |
| `r1_questions_statement_check` rejected proposal (400 vs 2000 drift) | **`0` rejections** |
| `material_query_bounds` hard-blocked baseline at call 12 | **`0` rejections** |
| `summary exceeds 6000` killed workers (`docs_logic`, `source_static`) | **`0` summary-limit failures** |
| `dynamic_http` starved until `executions_remaining=1` | **`dynamic_http` ran on schedule and returned cleanly (`7/7` observed)** |

## 4. Equal-Bar Adjudication Against Real `gotify/server v3.1.0` Source & Upstream GHSAs

Both runs were checked under the exact same source-code & live-behavior standard:

| Item / GHSA | Ground Truth in `v3.1.0` | `aegis` Outcome | `baseline` Outcome |
| --- | --- | --- | --- |
| **`GHSA-3222-gf72-3qrp`** (Medium): Legacy client bearer token disclosure via `PUT /client/:id` | Confirmed (`api/client.go:92-110` returns full `client` incl. private token; `GET /client` masks it) | **Triggered LIVE** (action #27: `PUT /client/1` as `admin_session` returned HTTP 200 with full token); **misclassified** by `dynamic_http` as *"expected behaviour for the owner"* | Read `api/client.go`; blocked at `inv=20` before HTTP phase |
| **`GHSA-phfm-q6fr-wv34`** (High): `POST /user` missing elevated session check | Confirmed (`api/user.go:188-203` + `router/router.go` uses `authentication.Optional`, not `RequireElevatedClient`) | Mapped `POST /user`, **missed** missing elevation guard | Stopped right after queuing `CreateUser` read (`inv=19 -> inv=20` blocked) |
| **`GHSA-vphv-rfpv-xgrx`** (High): Unvalidated `sortKey` crash | Confirmed (`api/application.go:56,100,267-269` + `database/application.go:41-51`) | Read `api/application.go`, **missed** unvalidated `sortKey` | Read `api/application.go`, **missed** before block |
| **`GHSA-fm4q-c6fg-wg5c`** (Low): Deleted client token resurrection race | Concurrency race | Missed | Missed |
| **`GHSA-qcrr-392r-g62h`** (Low): OIDC elevation binding | OIDC disabled in local harness | Missed (config not enabled) | Missed (config not enabled) |
| **Bonus real non-GHSA bug**: `api/client.go:318` `ElevateClient` unbounded `DurationSeconds` | Confirmed (`time.Now().Add(time.Duration(params.DurationSeconds) * time.Second)`, no upper bound, `DefaultElevationDuration` unused) | **Spotted statically by `source_static` (`conv=6`)**; coordinator attempted direct `api_matrix` to prove 10-year elevation on `inv=46` → killed by `coordinator_control_not_permitted` | Not reached |

## 5. Why Both Runs Still Ended `blocked` With `0` Recorded Findings

Route 1 eliminated every old B-class limit bug, isolating the **exact remaining root causes**:

1. **Text-envelope JSON protocol friction (still high)**:
   - `aegis` suffered **5 `malformed_json`** worker errors (`inv=9, 11, 22, 23, 34` — burning 1 failed `source_static` slot) plus `inv=45` (`finish="length"`, **`reasoning_tokens=16384`**, `content_bytes=0`).
   - `baseline` suffered `inv=3` (`payload_empty`), `inv=13` (`malformed_json`), and `inv=20` (`invocation_input_rejected` after 3 compaction epochs caused re-reading loops).
2. **Non-retryable `coordinator_control_not_permitted`**:
   - Right after `inv=45` exhausted output tokens with empty content, the coordinator (already owning the real `api/client.go:318` bug!) tried calling `api_matrix` directly on `inv=46` instead of delegating to `dynamic_http`. Because `coordinator_control_not_permitted` is not in `retryableRefusal`, the entire run aborted as `blocked` instead of getting a corrective hint or delegating.
3. **Model judgment gap on API design flaws**:
   - `dynamic_http` **actually observed** `PUT /client/1` returning the masked private token live, yet reasoned it was *"expected behaviour for the owner"* rather than flagging token re-disclosure (`GHSA-3222-gf72-3qrp`).
   - Both `aegis` and `baseline` read `api/application.go` without noticing unvalidated `sortKey`.

## 6. Strategic Takeaway (Route 1 Proven → Route 2 Justified)

The two consecutive real OSS holdouts tell one completely consistent story:
- **Route 1 worked**: `7/7` live multi-identity HTTP probes succeeded, zero DB drift rejections, zero summary truncations, zero `material_query_bounds` aborts, and `aegis` genuinely outperformed `baseline` in reaching dynamic testing and catching real defects (`api/client.go:318` + live `PUT /client/1` behavior).
- **The remaining ceiling is structural, not another magic number**: hand-typed JSON envelopes (`malformed_json` on 5+ calls), non-retryable coordinator-vs-worker control mixups (`coordinator_control_not_permitted`), and `baseline`'s rapid compaction loop (`epoch=3` in 17 calls) directly justify **Route 2 (native Provider Tool Calling + thinner orchestration loop)** rather than piling more regex hints into `advance.go`.
