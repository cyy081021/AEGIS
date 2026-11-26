# Core-C.0 migration verification

## Scope

The explicit C.0 migration command upgrades the existing schema-8 database, semantic v1, Core-B v1, and fixed-context bindings inside one PostgreSQL transaction. `fixed_context_schema` is the bindings component's single version marker; C.0 does not add a duplicate coordinator marker. `serve` checks the base, Core-B, and bindings schemas read-only.

When a Core-B marker already exists, migration checks the registered component before running any `CREATE IF NOT EXISTS` statements. A missing Core-B retention trigger is rejected instead of being repaired into a schema that would appear complete.

## Real database matrix

The integration run compiled the historical binaries from A2 `66d1f49c43fb706676fa4c20cdbfa2976b8c4cf1`, A3 `22f576f`, and Core-B `e4c1da0`, then built the C.0 binary from this worktree. It exercised these populated histories:

| History | Semantic v1 before C.0 | Core-B v1 before C.0 | Result |
| --- | --- | --- | --- |
| A2 → C.0 | Installed atomically by C.0 | Installed atomically by C.0 | Passed |
| A3 → C.0 | Existing indexed material and search receipt retained | Installed atomically by C.0 | Passed |
| B → C.0 | Installed atomically by C.0 | Existing manifest, conversation, messages, and invocation retained | Passed |
| A3 → B → C.0 | Existing A3 receipt plus Core-B records | Both existing components retained | Passed |
| B → A3 → C.0 | Existing Core-B records plus A3 receipt | Both existing components retained | Passed |

For the two mixed histories, the first historical binary created and exercised its records before the second historical migration ran. Each component's own historical binary then read its records, including replaying the original Core-B conversation request and checking that it returned the original conversation and invocation IDs. C.0 read the same records afterward. The integrated invocation ledger adds `input_evidence`; the check requires `response_recorded` while comparing every field exposed by the historical ledger.

Each path also exercised:

- A deliberately failing DDL event after bindings objects were being installed. The transaction left no bindings marker or tables; existing semantic/Core-B components and their rows remained intact. On the A2 path the original base schema stayed at version 8, while newly installed semantic and Core-B objects both rolled back.
- Two concurrent migrations, followed by another replay. All completed successfully and left one fixed-context version marker.
- A historical database and blob-store backup restored into an empty database and directory before C.0 migration. The old binary read the restored material and streamed blob, and the component's own old binary read each historical receipt or session.
- A post-migration database/blob backup restored independently. The C.0 service read the restored material, blob, and all historical component records.
- Member epoch preservation (`viewer` generation 3), retained semantic/Core-B trigger checks, exact before/after historical row snapshots, and component record counts.
- On B-derived paths, removing the registered Core-B message-retention trigger caused migration to fail without creating bindings or rewriting historical records. The fixture restored the trigger before continuing.

In the independently restored integrated databases with historical Core-B records, temporarily renaming source_refs preserved data and made both serve and migrate reject the incomplete component. Restoring its original name made every historical record readable again.

The [final machine-readable matrix](migration-final.log) includes the injected DDL error, per-path counts, historical row digests and the restored blob digest. [Previous matrix run](migration-matrix.log).

## Reproduction

From the C0 worktree in the configured Ubuntu/WSL environment:

```sh
bash ../../work/dual-env.sh python3 integration/migration_core_c0.py
```

The A3 index uses the configured local encoder. Core-B admission and response use the repository's deterministic fixture provider (`AEGIS_AGENT_FIXTURES=1`), so this verifies the real HTTP, PostgreSQL, and migration path without claiming a live external-model run.
