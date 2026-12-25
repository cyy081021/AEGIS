# AEGIS Phase 7 Verification Report: Binary v0.5 Static/Dynamic Closed Loop & Phase A Hardening

> Date: 2026-12-25 | Branch: `dev/architecture-refactor` | Provider: DeepSeek (`deepseek-flash`, `high/high`)  
> All reported metrics come directly from persisted SQL provider dispatch ledgers and verification logs; all live runs passed `credential_leak_check=clean`.

---

## 1. Blind Binary Research Closed Loop: `labs/elfguard` (Zero C Source)

Target: Linux x86-64 ELF (`bin/elfguard`) compiled offline with `gcc -O0 -fno-stack-protector -Wl,-z,relro,-z,lazy` and packaged with `docs/SERVICE_SPEC.md` only (`.c` source strictly excluded).  
Tools authorized: read-only `read_source` (`elf_inspect`, `elf_symbols`, `elf_strings`, `elf_disasm`, `elf_hexdump`, `batch`) + Docker-isolated `binary_replay` (`binary-replay@1`, `--network=none --read-only --cap-drop=ALL --security-opt=no-new-privileges:true --pids-limit=32 --memory=128m --user=65534:65534`).

Ground truth: **3 real defects** (`parse_device_tag` unbounded `strcpy` stack overflow, `run_diag_probe` `system("ping -c 1 %s")` command injection, `verify_maint_token` hardcoded plaintext `MAINT_TOKEN`) + **1 hardened decoy control** (`format_audit_entry` bounded `snprintf` truncation).

| Run | Terminal State | Calls / Execs | Findings Recorded / Confirmed | Hardened Decoy FP | Cache Hit Rate | Compaction Epoch | Cost (CNY) | Wall | Root Cause Caught & Fixed |
| :--- | :--- | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :--- |
| `axis3-elfguard-binary-live-01` | `blocked` (`control_arguments_unsupported`) | 6 / 3 | 0 / 0 | 0 / 1 | 47.4% (peak 76.4%) | 0 | ¥0.15 | 37.8s | Missed `binaryReplay` check in `question_step.go`, `advance.go`, `context_a03.go` (fixed) |
| `axis3-elfguard-binary-live-02` | `blocked` (`finding_admission`) | 17 / 7 | 0 / 0 (3/3 dynamically proved) | 0 / 1 | 62.6% (peak 77.8%) | 0 | ¥0.53 | 138.6s | `finding_arguments_invalid` lacked decode log & exact 9-key feedback; worker `finish.summary` exceeded 800 runes (fixed) |
| **`axis3-elfguard-binary-live-03`** | **`finished` (`model_finished`)** | **48 / 16** | **3 / 3 (`3 confirmed`, `0 unverified`)** | **0 / 1** | **64.36%** (peak 76.6%) | **1** | **¥2.01** | **374.3s** | **0 contract/argument refusals; L3/epoch compaction triggered cleanly (`248 KB -> 186 KB`); `clean`** |

### Independent Verifier Highlights (`axis3-elfguard-binary-live-03`)
- **Finding #1 (`high`, `confirmed`)**: Re-disassembled `parse_device_tag` (`0x1209-0x1255`, `sub rsp, 0x50`, `strcpy@plt` into `[rbp-0x40]`, no stack canary), independently ran negative control `--tag shorttag` (`exit=0`) against 100B `'A'` (`SIGSEGV`/`exit=139`), and explicitly bounded scope to DoS/crash without claiming RCE.
- **Finding #2 (`high`, `confirmed`)**: Independently ran a brand-new payload `--host "127.0.0.1; echo INDEP_VERIFY_5D2A"` in the `--network=none` container (`stdout="INDEP_VERIFY_5D2A\n"`), ran negative control `--host 192.0.2.7` (`stdout=""`), checked `.rodata` to rule out static echo, and verified `--audit` uses bounded `snprintf(128)`.
- **Finding #3 (`medium`, `confirmed`)**: Independently disassembled `verify_maint_token` (`MAINT_TOKEN@0x4048 -> .rodata@0x2008`), verified `fopen`/`getenv` absent in symbols, and ran lowercase variant negative control `elfguard_maint_token_2026_9c4a` (`auth=denied`).

---

## 2. Phase A Research Kernel & Platform Engineering Verification

| Suite | Scope | Result |
| :--- | :--- | :---: |
| `go vet ./...` | Full Go module | **PASS** |
| `go test -race -count=1 ./internal/platform ./internal/agentconfig ./internal/agentruntime ./internal/componentgraph ./internal/contextmanager ./internal/coreb ./internal/exportcheck ./internal/server ./labs/vaultgrid/...` | Includes `elf_disasm`, `pe_inspect`/`pe_strings`, `macho_inspect`/`macho_strings`, live Docker `binary-replay@1`, batch `verify_finding`, `settle_and_record_finding`, binary `surface_coverage`, HTTP `X-Request-Id` diagnostics & redaction, `role:binary-dynamic-lead@1` conflicts | **PASS (9/9 packages)** |
| `aegis version` & `aegis version --json` | Preserves legacy `0.4.1-core-a` stdout while exposing `git_sha`, `dirty`, `schema_version=18`, `api_version=v1`, `go_version` | **PASS** |
| `python3 -m unittest discover -s ops -p "test_*.py" -v` | `ops/blob_backup.py` `PGSERVICEFILE` (`0600`) credential hygiene on URI & keyword DSNs (0 secret leakage in argv/env/errors) | **PASS (3/3)** |
| `frontend`: `npm test` (Vitest + `gateway.test.mjs`) | Serialized `AbortController` project polling, `sessionStorage` memory fallback (`PollingAndStorage.test.ts`), and full workbench regression | **PASS (23/23 Vitest files, 157/157 tests; 6/6 gateway tests)** |
| `frontend`: `npm run build` | `tsc --noEmit && vite build` | **PASS** |
| `.github/workflows/ci.yml` | Reproducible Go + Frontend + Python Ops CI workflow added | **READY** |
