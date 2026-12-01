# Finding v2 UI verification evidence

This directory records the frontend checks already run for the Finding v2 review-card changes. The commands were not rerun for this archive. No browser test was run.

## Source and test-copy identity

- Worktree HEAD at verification: `82afcb88b4dd0794cdb92d1e90af49d7a27cb84a`; the two frontend files below were dirty worktree files, not part of that commit.
- Independent temporary copy: `/tmp/codex-finding-review-ui-001/frontend`.
- The temporary copy's `docs` symlink pointed to this worktree's `docs` directory so TypeScript could resolve shared contract JSON.
- `frontend/src/ResearchReviewCards.test.tsx` SHA-256: `5f6da91c183663e250d7c12ee4d3909b720ef685fbcc9e1f62d90d12de9d12cd`.
- `frontend/src/ResearchReviewReads.tsx` SHA-256: `e128e1c60144e4f714ae2c30eef0965f3acd03513cdc14abab738497000577bd`.
- `cmp` confirmed both files in the temporary copy were byte-identical to the corresponding current worktree files at verification.

The test covers both Finding v2 relations: a refuted safety proposition (`question_outcome=contradicts`) and a supported suspected issue (`question_outcome=supports`). It also verifies rendering of the original proposition, completed check outcome and basis, an unperformed check, and the pending-check list.

## Dependency selection

The provided B07 frontend dependency cache was not reused because its `package-lock.json` did not match this source tree:

- Source lock SHA-256: `9ed3b97deeaa94247a49f9736dac2e5b6a2ae7c51367b3fe93c3d9c7383c8826`.
- Cache lock SHA-256: `309b7ad3d061aaf4053d4518dbe9838622ffb17573484c42c3f396ad31605173`.

Instead, the exact source frontend was copied to the independent temporary directory and `npm ci --offline --ignore-scripts` installed its locked dependencies there from the local npm cache. It added 209 packages; no network install was used and the B07 cache/worktree were not modified.

## Recorded commands and results

Child-process output is preserved verbatim in [npm-ci-offline.log](npm-ci-offline.log) and [typecheck-vitest-gateway.log](typecheck-vitest-gateway.log). The final verification ran:

1. `npm run typecheck` — passed.
2. `./node_modules/.bin/vitest run` — 7 test files, 27 tests passed.
3. `node --test gateway.test.mjs` — 6 tests passed.

The command wrapper emitted a localized WSL startup warning before child-process output; the preserved logs contain the npm/TypeScript/Vitest/Node test output. Separate numeric process exit codes were not captured in the archived tool transcript. No actual browser validation is claimed.
