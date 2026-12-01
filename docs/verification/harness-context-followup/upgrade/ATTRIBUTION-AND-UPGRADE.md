# R.1 fixture declaration authorization follow-up

## Repository and schema attribution

The two checkouts inspected are independent Git repositories.

| Checkout | committed HEAD | committed schema registry | current working tree |
| --- | --- | --- | --- |
| Harness | `59ab37e030e9fe86c48d9e55e317380ae8f11622` | `git show HEAD:internal/bootstrap/schema.go` registers through 014, schema 14 | dirty shared tree; among current changes, 015–017 are added in `internal/bootstrap/schema.go`; `integration/acceptance.py` sets expected schema 17; `integration/migration.py` now uses `EXPECTED_CURRENT_SCHEMA` |
| A research evidence | `3192abc6686cfd0a3aee26aeeb4b485c9750deff` | schema 14 | clean at inspection |

Do not describe the Harness committed HEAD as schema 17: 015–017 are working-tree changes at this inspection. In A, `../../work/public-export-conditions-chrome-01/historical-short.log` records `integration/migration.py:93` asserting `"12"` and failing with `AssertionError: ('14', '12')` (log lines 48–59). That is a stale test expectation after the A binary migrates to schema 14, not evidence that migration produced the wrong schema or that fixture authorization caused the failure. The Harness working-tree update makes the expectation dynamic via `EXPECTED_CURRENT_SCHEMA`; it does not change production authorization.

The Harness tree also has explicit v12 test fixtures: `integration/b12_authorization.py` identifies the AUD-008 authorization lab as schema 12 (asserts it at line 89); `integration/b12_deployment_fence.py` tests an exact v12 binary against schema 13 and asserts startup refusal `unsupported AEGIS schema version 13 (want 12)` at line 148; `integration/b12_signed_dispatch.py` has schema-12 compatibility behavior at lines 256 onward. These are dedicated compatibility tests. They are distinct from the general historical migration assertion that expected 12 after upgrading to current schema.

## Four declaration fields and digest

In `internal/r1fixture/fixture.go`, `ToolDeclaration.Digest()` (lines 114–134) SHA-256 hashes canonical JSON containing Protocol, Adapter, Mode, Roles, Format, Args, PeerTool, and Observation. The requested four fields are explicitly included:

- `Format`: input treatment (`none`, `raw`, `json-records`); consumed by the runner at lines 342–357.
- `Args`: fixed child arguments appended to `cmd.Args` at line 376; order is significant.
- `PeerTool`: requires the named registered tool's binary SHA to match at lines 331–335.
- `Observation` (registry JSON key `observation`, config field `Observe`): selects result parsing and validation; `fixture.go:412–430` branches among ELF, counts and JSON output parsing.

The resolver at lines 160–199 first fills empty fields from the legacy declaration. Therefore digest identity follows the *resolved* declaration, not raw registry JSON spelling. Omitted and explicit empty strings for fallback-backed string fields resolve the same; an empty Args slice falls back to legacy Args; and Roles are sorted before hashing, so reordering the same role set has the same digest. Nonempty semantic changes to Format, Args, PeerTool or Observation alter the digest. Args ordering itself is not sorted and must be treated as behaviorally significant.

`internal/r1fixture/declaration_test.go:14–48` checks SHA-256 shape, role-order equivalence and that changes to each of the four fields change the digest. `TestDeployedRegistryKeepsHistoricDeclaration` at lines 51–71 checks that an old registry containing only path and SHA still resolves to the exact built-in legacy declaration.

## Where authorization freezes and rejects

`internal/execution/fixtures.go:171–188` resolves the declaration when granting and stores `declaration_digest` alongside deployment digest, member generation and grant generation in `r1_fixture_grants`. `fixtureEpoch` at lines 206–223 requires an enabled grant matching all those values, including `declaration_digest`; no matching row becomes `platform.ErrForbidden`. A migrated historical grant has NULL declaration digest under migration 015 (`internal/bootstrap/migrations/015_fixture_declaration.sql` lines 1–13), intentionally preserving its record but not authorizing a new execution.

For an existing frozen research run, `FixedResearchFence` at `internal/execution/fixtures.go:81–96` includes `Declaration: decl.Digest()`. Export-check stores fences in the run (`internal/exportcheck/store.go:253–255`) and compares them to current fences in `internal/exportcheck/profile.go:250–260`; a mismatch returns `platform.ErrForbidden`. Thus changing a resolved field invalidates both a stale grant for new execution and a frozen run's declaration fence. Reverting the configuration to the exact prior resolved declaration can make an unchanged old grant match again (shown by the existing adapter-change/restore fixture), while regranting on the new declaration increments grant generation and new runs should freeze the new fence.

The targeted system fixture `integration/fixture_declaration_authz.py:96–145` demonstrates the sequence without executing a tool: matching declaration → 202; historical NULL digest → 403; regrant → 202; same executable with changed declaration → 403; restored declaration → 202; execution rows and cloud dispatches remain zero. This test currently changes Adapter; the per-field digest behavior is covered by the Go unit test above. `internal/execution/fixtures.go:211–223` is the new-execution rejection point; `internal/exportcheck/profile.go:250–260` is the frozen-run fence rejection point.

Invalid declaration values are rejected earlier: `ResolveDeclaration` at `fixture.go:184–205` rejects unknown Format/Observation, malformed Args, invalid role shape and invalid tool keys, and `ConfigureFixtures` calls it before accepting the deployment (`execution/fixtures.go:124–148`). A syntactically valid PeerTool whose registration is absent or has a different binary SHA is rejected by the runner before child start (`fixture.go:328–332`). A valid semantic declaration change instead reaches the grant lookup and fails closed with `platform.ErrForbidden` because the stored declaration digest no longer matches.

## Upgrade steps for declaration changes

1. Record the exact app build and current registry file. Resolve each tool's complete declaration, compute/record its digest, and compare it with stored `r1_fixture_grants.declaration_digest` and any frozen run fence. Do not compare only the four raw registry fields: legacy fallback can make different JSON spellings resolve identically.
2. Stop the service and all database writers. Take and verify a paired database plus Blob backup using the existing procedure; practice restore on a separate database and Blob directory.
3. Stage the exact target build and migrate an isolated copy first. Confirm the schema using the target build. The checked-out Harness HEAD is schema 14; this working tree adds migrations 015–017 (schema 17). A's old migration log failure is an obsolete `12` assertion; the current Harness working-tree driver now reads `EXPECTED_CURRENT_SCHEMA`.
4. Review each proposed resolved declaration field-by-field. For a valid semantic change, issue a fresh owner-approved grant for the intended actor/tool and create a new frozen research run with the new fence. Check that stale grants return 403 and old frozen runs fail their fence. If only raw spelling changes but resolution is identical, the digest stays the same and this declaration change alone does not require a new grant. Fix invalid config before startup; separately verify any configured peer resolves to the same registered binary.
5. Start the target service only after those checks pass. Retain exact backup identities and grant/audit evidence. For rollback, stop the target and restore the application, database and Blob pair to the same verified checkpoint; do not point a pre-upgrade binary at a later schema.

## Verification record and limits

This follow-up performed source inspection only; it did not run Go tests, migrations, fixture tools, services, model calls, or grant operations. Relevant existing tests were inspected, not re-executed. Harness pre-existing source edits in `schema.go`, `acceptance.py`, and `migration.py` belong to the shared working tree and were not changed by this note. The only Harness documentation edits are the targeted RUNBOOK paragraph and this report. Current production grants and any live frozen runs remain unverified.
