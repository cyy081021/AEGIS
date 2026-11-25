# v0.3.0 multi-evidence Finding review

## Contract

`POST /v1/projects/{project}/findings/{finding}/evidence-sets` accepts an editor or owner and a body such as:

```json
{
  "revision": 7,
  "items": [
    {"link_id": 31, "edge_id": 46},
    {"link_id": 32, "edge_id": 51}
  ]
}
```

`link_id` identifies a row in `observation_evidence`; `edge_id` identifies an exploration edge. Every pair must be in the request project and connect that link's exact observation node/version to the Finding's exact conclusion node/version, with edge kind `supports` or `contradicts`. Direction is observation → conclusion. Duplicate `(link_id, edge_id)` pairs, stale CAS revisions, wrong-project records, wrong directions, wrong edge kinds and conclusion-version mismatches are rejected. A set is limited to 100 items; an empty set is allowed for an explicit insufficient review.

Successful requests return `{version, revision, changed}`. A new or changed set receives the next immutable version, updates the Finding's current set pointer, increments its revision and changes status to `candidate` in one transaction. An identical set, regardless of item order, is an audited no-op: it returns the existing version and revision and does not invalidate a current acceptance. A stale revision is rejected even if its proposed items would be identical. Concurrent replacements using the same revision serialize on the Finding row; one change can win and the other request receives a conflict.

`GET /v1/projects/{project}/findings/{finding}/evidence-sets` returns version history in pages with `after` and `limit` (1–100). Each item contains `{version, created_by, created_at, current, items:[{link_id, edge_id}]}`. `current` marks the set selected by the Finding; old versions and their ordered entries remain queryable.

To review an active set, an owner posts `/reviews` with the current Finding `revision`, the explicit `evidence_set_version`, a status, and rationale. For example:

```json
{
  "revision": 8,
  "status": "confirmed",
  "evidence_set_version": 2,
  "rationale": "The supporting observation directly addresses the criterion; the contrary evidence concerns a different scope."
}
```

The service allows mixed supporting and contradicting items. It does not count them or decide a winner. `confirmed` requires at least one `supports` edge in the selected set; `refuted` requires at least one `contradicts` edge; `insufficient` is allowed with either or no direction. The owner records the judgment in `rationale`. A review stores the evidence-set version, and its existing review ID can be used for goal acceptance. Any later changed set advances the Finding revision, returns it to `candidate`, and makes prior goal acceptance `current=false` without changing historical review or acceptance rows.

Once a Finding has an active evidence-set version, the legacy single-link review request is rejected. The same `/reviews` route accepts a set-based review only with the exact active `evidence_set_version` and without `link_id`; this prevents the v0.2 single-evidence payload from bypassing the set. Findings without a set retain the v0.2 single-link request, response fields and `finding.review` event behavior. The new nullable database column is omitted from Finding and Review JSON when it is null, and old review rows remain readable.

Set rows and set items are append-only and protected by database triggers. The proposal, Finding revision/status update, items, and audit event share one PostgreSQL transaction; an audit-write failure leaves none of those changes committed.

## Verification

Run the focused black-box regression from the repository root on Linux/WSL with local Go and PostgreSQL binaries:

```sh
python3 integration/multireview_v030.py
```

The test covers editor/owner versus viewer access, mixed positive/negative evidence, explicit owner reasoning, wrong project/direction/conclusion version, duplicate items, simultaneous CAS replacements, rejection of the legacy bypass, legacy payload compatibility, confirmed/refuted/insufficient thresholds, no-op versus real replacement, audit rollback, acceptance invalidation, immutable-history protection and persistence across a PostgreSQL restart.
