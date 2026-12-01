# Finding revision UI verification

Date: 2026-12-01

Scope: Offline frontend verification of Finding revision/history rendering. This is not a browser test and does not establish runtime API behavior.

## Exact inputs

Temporary copy: `/tmp/codex-finding-revision-ui/frontend` (WSL). Its `package-lock.json` SHA-256 matched the source lock before `npm ci`: `9ed3b97deeaa94247a49f9736dac2e5b6a2ae7c51367b3fe93c3d9c7383c8826`.

The two modified source files were copied into the temporary tree before the final Vitest run. Source and tested-copy hashes match:

- `frontend/src/ResearchReviewReads.tsx`: `e93cf626ea1d109a22bbde66eaf231cdbecf51e2343a7454e75877962d2266f5`
- `frontend/src/ResearchReviewCards.test.tsx`: `26e3b018b2e87a38afee7e2f67470b6b2a5b92c097d208f6b22e0d2146314b0f`
- `frontend/package-lock.json`: `9ed3b97deeaa94247a49f9736dac2e5b6a2ae7c51367b3fe93c3d9c7383c8826`

Install was offline (`npm ci --offline --ignore-scripts`): 209 packages added; audit reported 0 vulnerabilities. No dependency or lockfile changes were made.

## Results

- `npm run typecheck`: PASS (`tsc --noEmit`)
- `npx vitest run`: PASS, 7 test files / 28 tests
- `node --test gateway.test.mjs`: PASS, 6 tests
- Browser verification: NOT RUN

See `run.log` for captured command/result summary. No real model or network call was used.

## Supplemental generic Finding status slice

The generic Findings list and detail now render the private-to-project authorized `agent_assessment` summary as read-only text. A latest withdrawal is explicitly labeled inactive; revised and legacy assessed statuses show their version and reason where provided. This does not alter review/acceptance controls.

Exact additional source/test hashes, matching the temporary tree used for the targeted run:

- `frontend/src/research/index.tsx`: `ad6feb7daae5d8575935f5012995251f4137d921f08592506eea326b88c9f8e4`
- `frontend/src/research/AgentAssessmentStatus.test.tsx`: `07436e712d9672c95620caee0bd0685a8bae131a6787d0fc7db2dfd1e3d66ed1`
- Lock file remained `9ed3b97deeaa94247a49f9736dac2e5b6a2ae7c51367b3fe93c3d9c7383c8826`.

Additional commands/results (no broad rerun):

- `npm run typecheck`: PASS after the temporary tree received its `docs` symlink to the exact worktree docs directory. The first attempt without that link failed to resolve `docs/core/contracts/document-check.v1.json`.
- `npx vitest run src/research/AgentAssessmentStatus.test.tsx`: PASS, 1 file / 2 tests.
- `/usr/lib/go-1.26/bin/go test ./internal/exportcheck -run TestRenderReviewReport`: PASS.
- Gateway tests were not rerun after this generic page-only delta; the earlier 6/6 result is retained above. No browser run.
