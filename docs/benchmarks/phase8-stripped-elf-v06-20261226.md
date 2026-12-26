# AEGIS Phase 8 Verification Report: Stripped ELF (`strip -s`) + GDB Crash Triage & Phase A/B Live Comparison

> Date: 2026-12-26 | Branch: `dev/architecture-refactor` | Provider: DeepSeek (`deepseek-flash`, `high/high`, `16384` max output)  
> All reported metrics come directly from persisted SQL provider dispatch ledgers (`summary.json`) and generated reports; all runs passed `credential_leak_check=clean`.

---

## 1. Blind Stripped ELF (`strip -s`) + GDB `crash_triage` Benchmark (`labs/elfguard`)

Target: Linux x86-64 ELF (`bin/elfguard`) compiled offline with `gcc -O0 -fno-stack-protector -Wl,-z,relro,-z,lazy` and stripped with `strip -s` (0 `.symtab` symbols), packaged with `docs/SERVICE_SPEC.md` only (`.c` source strictly excluded).  
Tools authorized: read-only `read_source` (`elf_inspect`, `elf_symbols`, `elf_functions`, `elf_plt_xrefs`, `elf_strings`, `elf_disasm`, `elf_hexdump`, `batch`) + Docker-isolated `binary_replay` (`binary-replay@1`, image `artex-native-lab:verified-local`, `allow_crash_triage=true` with `gdb -batch` inside `--network=none --read-only --cap-drop=ALL --security-opt=no-new-privileges:true --pids-limit=32 --memory=128m --user=65534:65534`).

Ground truth: **3 real defects** (`sub_1209` unbounded `strcpy` stack overflow, `sub_1255` `system("ping -c 1 %s")` command injection, `sub_12a9` hardcoded plaintext `MAINT_TOKEN`) + **1 hardened decoy control** (`sub_12e7` bounded `snprintf` truncation).

### 1.1 Progression Across Stripped v0.6 Runs vs Symbolic v0.5 Baseline (`live-03`)

| Run | Binary Mode | Terminal State | Calls / Execs | Findings Recorded / Confirmed | Hardened Decoy FP | Total Input Tokens | Cache Hit Rate | Cost (CNY) | Wall | Key Finding / Root Cause Fixed |
| :--- | :--- | :--- | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :--- |
| `axis3-elfguard-binary-live-03` (baseline v0.5) | Symbolic ELF | `finished` (`model_finished`) | 48 / 16 | 3 / 3 (`unverified=0`) | 0 / 1 | 2,221,141 | 64.36% | ¥2.01 | 374.34s | Pre-Phase A/B symbolic baseline (`compaction_epoch=1`) |
| `axis3-elfguard-stripped-v06-01` | `strip -s` + GDB | `blocked` (`invocation_invalid_output`) | 13 / 8 | 0 / 0 | 0 / 1 | 392,608 | 58.29% | ¥0.43 | 65.41s | Coordinator emitted extra decorative key inside optional `blackboard_note` -> added `ResearchBlackboardNoteBlock.UnmarshalJSON` ignoring unknown cosmetic keys |
| `axis3-elfguard-stripped-v06-02` | `strip -s` + GDB | `blocked` (`invocation_invalid_output`) | 22 / 10 | 1 / 0 (`unverified=1`) | 0 / 1 | 793,952 | 63.63% | ¥0.77 | 123.99s | DeepSeek misplaced `citations` inside `action` / truncated 1 closing `}` on long `settle_and_record_finding`; Coordinator correction limit `2` exhausted -> raised multi-phase Coordinator allowance to `5` (`maxRunCorrections=12`) with targeted hints |
| `axis3-elfguard-stripped-v06-03` | `strip -s` + GDB | `blocked` (`invocation_invalid_output`) | 16 / 5 | 1 / 0 (`unverified=1`) | 0 / 1 | 435,985 | 65.59% | ¥0.40 | 83.99s | DeepSeek `high` still capped at 8192 before `cloud.go` `16384` fix landed cleanly -> enabled `16384/240s` for `deepseek` `high` while preserving OpenAI `solConfig()` `<= 8192` |
| **`axis3-elfguard-stripped-v06-04`** | **`strip -s` + GDB** | **`blocked` (`response_input_admission` at turn 39, after 3/3 confirmed)** | **39 / 12** | **3 / 3 (`3 confirmed`, `0 unverified`)** | **0 / 1** | **1,567,221** | **65.70%** (steady 77%+) | **¥1.51** | **320.16s** | **-18.8% calls, -25.0% execs, -29.4% input tokens, -24.9% cost, -14.5% wall time vs symbolic `live-03`; 0 decoy FP; `clean`** |

### 1.2 Independent Verifier & GDB `crash_triage` Highlights (`axis3-elfguard-stripped-v06-04`)
- **Zero-Symbol Recovery**: `elf_functions` (`.eh_frame` FDE) + `elf_plt_xrefs` + `elf_disasm` recovered `sub_1209` (`strcpy@plt`), `sub_1255` (`system@plt`), `sub_12a9` (`MAINT_TOKEN` `.rodata` xref), and `sub_12e7` (bounded `snprintf@plt`) with zero `.symtab` symbols.
- **Hardened-Container `gdb -batch` Evidence**: Verifier independently executed `--tag 200×A` with `crash_triage=true`, capturing `SIGSEGV`, `rbp=0x4141414141414141`, `bt #1..#7 = 0x4141414141414141`, and the `ret` (`0x1254`) fault instruction; Verifier actively corrected Coordinator's "可控 RIP" wording (noting PIE + ASLR were not bypassed, so exploitability cannot be scored as proven RCE).
- **DeepSeek `16384` Headroom Validated**: Turn 36 (Verifier batch verification) emitted `7,593` output tokens (`7,357` reasoning tokens) cleanly without hitting the previous `8192` truncation ceiling.
- **Explicit Caveat & Post-Run Fix**: Turn 39 ended `blocked (response_input_admission)` *after* all 3 findings were already recorded and independently `confirmed`, because an extra `--audit` negative-control probe passed a `>512`-byte argument hitting `binary_replay_argv_bounds`. `binaryReplayMaxArgBytes` has been raised from `512` to `2048` bytes (with `decodeBinaryReplay` raw JSON cap raised to `36864` bytes and unit-tested in `internal/exportcheck/binary_replay_test.go`).

---

## 2. Verification Matrix (PR #4)

| Suite | Scope | Result |
| :--- | :--- | :---: |
| `go vet ./...` | Full Go module | **PASS** |
| `go test -race -count=1 ./internal/agentruntime ./internal/exportcheck` | DeepSeek `16384/240s` cap (OpenAI `<= 8192` preserved), `ResearchBlackboardNoteBlock` tolerance, multi-phase Coordinator correction allowance + hints, `binaryReplayMaxArgBytes=2048` bounds, Docker + GDB `crash_triage` replay | **PASS** |
