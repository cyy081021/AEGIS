# Core-C.1 native-model replay during Core-C.3

| Check | Code under test | Result | Raw evidence |
| --- | --- | --- | --- |
| Original platform capacity benchmark | C.3 `0163b69592fb1e05fe71d9f0c21b0cf1034789fe` | Exit 0. Three repeat blocks; 48 HTTP admissions, 48 selection samples, 24 freeze samples, two additional wire probes. | [platform.json](platform.json), [current-platform.log](current-platform.log) |
| Original full joint script | Same C.3 checkout | Exit 1 before model dispatch. After two migrations, the historical fixture requires component 2 at `integration/migration_core_c1.py:142`; current component is 3. | [current-joint.log](current-joint.log) |
| Original full joint script | Frozen C.1 `83c5429eaed4762842ad6cf5e0adea4855166ec3` | Exit 0, including R.1 upgrade, migration failure rollback, old-writer refusal, database/Blob restores and the native model suite. | [log](frozen-joint.log), [migration](frozen-joint/migration.json), [wire and drafts](frozen-joint/joint-model.json) |
| Current-component native assertions | Same C.3 checkout | Exit 0. Seeded with the R.1 binary, migrated component 1→3, read back historical data, then called `integration/core_c1_joint.py::models` unchanged. C.2's relay adds optional fixture support; the scored completions used the native model endpoint. | [log](current-models.log), [driver](replay_current_models.py), [wire and drafts](current-models/joint-model.json) |

## Window and output

| Original benchmark case | Admissions | Valid drafts | Incomplete output | Rejected before dispatch |
| --- | ---: | ---: | ---: | ---: |
| required_fits | 12 | 12 | 0 | 0 |
| optional_overflow | 12 | 12 | 0 | 0 |
| required_overflow | 12 | 0 | 0 | 12 |
| optional_metadata_omitted | 12 | 1 | 11 | 0 |

All 11 incomplete generations had 3,858 input tokens and a provider-reported 128 output tokens with `finish_reason=length`. Their content did not close the expected JSON. The fourth group's 11/12 reproduces the [original archived benchmark](../../../core-c1/platform-benchmark.json). Outside the 48 timed admissions the Unicode shortened-source probe succeeded; the whole-metadata-omitted probe truncated at 128. Multiple suites overlapped on this host; timing and resource samples are retained as run evidence, with no independent speed-regression conclusion.

## Count, limitation and citation

All three evaluations used the same required fact, a `paper` record with `count=7`. The numeric fact was present on the model wire for each version. Comparing the multi-source and single-source fixtures also changes the question wording, so their difference does not isolate an effect of source multiplicity.

| Native joint sample | Multi-source return | Single-source return |
| --- | --- | --- |
| [C.1's original acceptance artifact](../../../core-c1/joint-model.json) | Said there was one paper record; omitted its count. | Quoted `"count":7` and also claimed the information was absent. Internally contradictory. |
| C.1 frozen rerun | Said there was one paper record; omitted its count. | Named `public_id='paper'` and claimed the requested information was absent; omitted 7. This contradicts the source. |
| Current C.3 rerun | Said there was one paper record; omitted its count. The native and ledger counts were both 1,426 input tokens. | Claimed the `paper` public ID was undefined; omitted 7. Native and ledger both recorded 757 input tokens. This contradicts the source. |

All four fresh drafts were structurally accepted. Neither replay answered the requested count in either case (0/2 per checkout). In each native suite, the pre-dispatch cancellation was `cancelled`, interruption after dispatch and restart were `unknown`, unknown replays were 0, and a revoked call was `revoked`. Both compared 14 HTTP records and four restored snapshots against a backup with three Blob objects. This small fixture is evidence of concrete failure modes; it does not estimate general answer accuracy.

## Commands and setup

From the relevant worktree under WSL Ubuntu, with the Go/PostgreSQL paths from `../../work/dual-env.sh`, `server` set to the local `v040-inference/runtime/llama-b12681/llama-server`, `model` set to `v040-inference/qwen2.5-0.5b-instruct-q4_k_m.gguf` and `out` set to this absolute evidence directory:

```sh
# Core-C.3
python3 -u integration/core_c1_platform_bench.py --server "$server" --model "$model" --out "$out/platform.json"
python3 -u integration/core_c1_joint.py --server "$server" --model "$model" --out "$out/current-joint"
python3 -u "$out/replay_current_models.py" --server "$server" --model "$model" --out "$out/current-models"

# Frozen Core-C.1 worktree
python3 -u integration/core_c1_joint.py --server "$server" --model "$model" --out "$out/frozen-joint"
```

Each original script uses an isolated temporary PostgreSQL cluster and service. Start/end times and exits are in the corresponding logs; deployment, sampling method and raw per-trial counters are in `platform.json`. No production code or prior acceptance artifact was edited.
