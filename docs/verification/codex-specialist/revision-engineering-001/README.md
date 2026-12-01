# Opt-in assessment revision: engineering checkpoint, incomplete service proof

The implementation is included in engineering commit
`ba651e48219c71f81d852622e0d52debd5c2836d`. This checkpoint does not claim an
autonomous model has revised a recorded Finding. `research-revision@1` remains
explicitly opt-in; neither paid development trial enables it.

## Implemented behavior

An actual newly delivered Observation can reopen the same question without
rewriting its statement/history. The main Agent can withdraw or revise its
same Finding with fixed previous/current provenance. The original assessment
remains readable. Finding CAS revision and immutable conclusion version are
separate; no independent Review or Acceptance is fabricated. Public and private
views distinguish the current Agent disposition from formal review status.

## Executed checks

- Go `test -race -count=1 ./...` passed on the revision implementation before
  adding the later fixed-input/Prompt-v4 projection. After that additive change,
  Core-B, exportcheck, research and agentruntime race tests passed again.
- `question_ledger_roundtrip.py` passed against PostgreSQL, including reopening,
  new evidence and stale concluded/open snapshots. Its log is preserved here.
- The required `integration/verify_v041.sh` short historical suite passed on
  the revision implementation. The first invocation failed in `git archive`
  because WSL could not resolve this Windows worktree; the corrected Git path
  environment and the complete successful log are both preserved. No long-run
  endurance tests were started. Optional real-model research suites were not
  run by this command.
- Separate frontend evidence is in `finding-revision-ui-001`: component and
  Gateway tests and typecheck passed. This is not a real-browser acceptance.

## Preserved failed attempts

| Directory | Actual result | Provider / tools |
|---|---|---|
| specialist-revision-001 | Fixture setup KeyError | 0 / 0 |
| specialist-revision-002 | Unsupported question-source/delegation configuration | 0 / 0 |
| specialist-revision-003 | Sixth request input 34,395 > 32,768 bytes, rejected before HTTP | 5 deterministic / 2 actual local exports |
| specialist-revision-004 | 65,536-byte Provider deployment rejected at startup | 0 / 0 |
| specialist-revision-005-preflight | Shorter fixture estimate remains about 33,702 bytes; not built or started | 0 / 0 |

The raw attempt files identify their actual binary and source hashes; they do
not become tests of the later commit merely by being archived here. The last
fixture text was shortened after 003/004 and has not run. No original response,
capacity record or grade was rewritten. Estimated byte substitution in 005 is
not a real assembled request or a passed capacity check.

## Not verified

The full service sequence of settled Finding -> new contrary observation ->
reopen -> withdrawal -> audit failure/retry -> restart has not completed.
`TestAgentFindingRevisionStoredReplay` compiled but its environment-dependent
PostgreSQL acceptance was not run, because the intended fixture never produced
the necessary revised Finding. No claim of real-model withdrawal follows from
unit tests or the presence of the new actions.

This capacity issue is recorded without expanding Context, Provider limits or
the actual tool scope. The active priority is the real main-Agent/Worker research
chain on the existing authorized object. No production deployment, migration,
long-run test or human professional sign-off is included.
