# Capacity and Finding revision engineering evidence

This archive preserves the local capacity/configuration repair checks and the deterministic Finding revision fixture attempts. No tests or model calls were run while assembling this archive.

## Engineering identity

- Final parent engineering commit recorded for this handoff: `0b2269015a9a4415fcb4f382931c1eb2daa3153e`.
- The later parent-only fixture helper correction is commit `79bae7482e63ad90ff52612104435bfe359a0a63`; it changes the failed `specialist_revision.py` artifact reader only. It was not rerun and is not retroactively included in run 008.
- Each 006/007/008 directory preserves its own `source-sha256.json` and service-binary SHA. All three saved manifests report 305 Go source entries, identical manifest file SHA-256 `ed3bb634c1de19998ec6e591e9a922ec7b841756375a4194fc227fab16db9c82`, and identical service binary SHA-256 `167ba142deab0ec8eb2d873f74171cd5ae781a3d01978b269d79c051c2f1e162`.
- These per-run manifests are the identity evidence. Their equal hashes do not prove a clean Git checkout or establish that each fixture ran from the final commit.

## Capacity repair

`capacity-repair-001/offline-preflight.json` records PASS for offline message-size/identity checks on two archived messages; it records zero model calls, zero tool executions, and zero services started. `capacity-repair-001/go-race.log` records the completed 19-package race suite. The completed `legacy.log` is now included; it ends with PASS for the v0.4.1 public platform contracts and historical short regressions, and explicitly skips research suites unless `AEGIS_VERIFY_RESEARCH=1` is set. The recorded combined command `go vet ./... && go test -race -count=1 ./...` exited 0 in session 83691; `go-vet.log` remains 0 bytes and contains no output text, so no vet output is claimed or fabricated.

## Revision fixture outcomes

- **006:** the fixture constructed an observation reference as `obs:obs:4`, causing the harness failure. The preserved files include the failed attempt and source manifest. No synthetic shell traceback file was captured for this attempt; this README describes the recorded cause without fabricating a log.
- **007:** the deterministic fixture produced 9 provider-fixture rounds and 2 local tool executions, then created the withdrawal revision. The harness report assertion expected the literal `count=7`, while the actual report states `Sample 1 output contains 7`. The failed assertion is retained as a failed acceptance attempt; no shell traceback file was captured. These fixture requests are not real model calls.
- **008:** after the report assertion was corrected to require the actual counterevidence wording and `state: refuted`, the run produced 9 deterministic fixture requests and 2 local tool executions. The withdrawal, injected audit rollback, restart reuse, public permission projection, question history, database versions/evidence sets, and old/new assessment Artifact checks completed before the final loop. The loop stopped at `initial.read_artifact(...)`: `specialist_initial_source` has no such attribute. The raw runner traceback is preserved as `specialist-revision-008/runner.log`. The stdout member checks and the later `revision-helper-integration-test.log` were not reached. Run 008 therefore did not PASS as a whole.

The parent fixed the reader entry point afterward in `79bae74`, but did not rerun this suite. Do not infer completion from the engineering fix or from the checks reached before the traceback.

The 006/007/008 `source-sha256.json` manifests enumerate application Go sources, not the integration fixture driver. The minimum driver differences described above are based on the current driver and captured run traces. Original driver byte snapshots were not reconstructed or retained, so these manifests do not prove the exact fixture-driver bytes used by each run.

## Files

`question-state-v3-001/` is a later, separately identified engineering check at
`e60e5bd9d0e0c35d285b9cb157af4badbb152eba`: three affected Go packages passed
race tests and `go vet ./...` exited 0. It covers the new opt-in view separating
unperformed closed-question checks from actionable open-question checks,
initial/follow-up message assembly, and byte-preserved older views. It did not
run a model or tool, and does not retrospectively change capacity-001's v2
messages or any revision fixture result. The full historical suite and full
19-package test run above occurred before this later v3 increment.

The original capacity preflight, race log, completed legacy log, and empty vet log are under `capacity-repair-001/`. Each revision attempt is kept in a separate directory with its original JSON, source manifest, provider frames, and other captured files. The only copied runner traceback is the actual 008 traceback. The empty vet log contains no text.
