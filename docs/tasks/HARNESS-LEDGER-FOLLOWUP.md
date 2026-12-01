# Harness ledger follow-up verification

Date: 2026-12-01  
Workspace: `AEGIS-Harness-Workspace`  
Base HEAD: `59ab37e030e9fe86c48d9e55e317380ae8f11622`

## Scope and execution

Ran the requested checks only in disposable PostgreSQL databases, using the fixed ordinary JSON exporter and deterministic local HTTPS provider fixture. No external model calls were made. The scripts add an opt-in `AEGIS_LEDGER_SCHEMA_REPORT` output and capture the review-brief response/summary; they do not change production routes or state transitions.

Commands, from the workspace root in WSL:

```sh
export PATH='/usr/lib/go-1.26/bin:/usr/lib/postgresql/18/bin:/usr/bin:/bin'
export PGBIN='/usr/lib/postgresql/18/bin'
export PYTHONPATH=integration
export AEGIS_LEDGER_SCHEMA_REPORT=docs/verification/harness-context-followup/ledger/2026-12-01-followup-04/schema-rollback.json
python3 -m unittest question_ledger_schema.QuestionLedgerSchema.test_v16_labels_survive_failed_and_successful_upgrade -v
python3 integration/question_context_evidence.py --out docs/verification/harness-context-followup/ledger/2026-12-01-followup-03/context-evidence
```

The DDL test ran once on a fresh database and passed. It began at v16 with one preserved legacy question and event. The test deliberately pre-created `r1_question_events.evidence_ref` so migration 017's second `ADD COLUMN` fails. After failure, version remained 16, question/event data matched byte-for-byte at the compared JSON representation, and the first attempted `r1_questions.raised_ref` column had rolled back (count 0). The seeded conflicting `evidence_ref` column remained (count 1), as expected. After removing that test obstacle, migration ran twice and the service restarted: version was v17, both new columns existed once, prior rows were unchanged, and both new references were NULL. Full observed values are in the JSON report.

The end-to-end scenario denominator was one ordinary export, one successful question, one successful check, one normal `model_finished` termination, one invalid-citation control, one restart read, and one post-withdrawal read. The exporter returned the expected JSON bytes; its execution receipt was `succeeded`. The negative control blocked with `question_step_rejected`, creating no second question or execution. The original editor read the same private Invocation before withdrawal (HTTP 200); after the isolated fixture transaction removed its execution grant and membership, that exact URL returned HTTP 403 with only `{error: Forbidden, code: forbidden}` and no private message/source-ref leakage.

## Review brief observation

On the same successful run, before withdrawal, `GET /v1/projects/{project}/research-checks/{check}/review-brief` returned HTTP 200. Its one ledger question was `answered`; its one `reproduce` check had outcome `supports`; and the run ended with `finished / model_finished`. The response labels the judgement `model_judgment: finished`, and exposes the check's EvidenceRef identity, byte range, invocation, and SHA-256 fields.

The review-brief's `draft.sources` value was `null`; it did not include source bytes or a rendered source list. It also had no named human reviewer field. This is a model-generated review draft with immutable evidence locators, not a persisted human review or sign-off. The question and check's supporting EvidenceRefs remain traceable through the separately readable invocation source refs verified by the integration driver.

## Evidence

- DDL report: `docs/verification/harness-context-followup/ledger/2026-12-01-followup-04/schema-rollback.json`
- DDL runner output: captured in the tool result for the command above (`Ran 1 test ... OK`)
- End-to-end report: `docs/verification/harness-context-followup/ledger/2026-12-01-followup-03/context-evidence/result.json`
- Raw review-brief body (authorization header not saved): `docs/verification/harness-context-followup/ledger/2026-12-01-followup-03/context-evidence/review-brief.http.json`
- Raw response metadata and SHA-256: `docs/verification/harness-context-followup/ledger/2026-12-01-followup-03/context-evidence/review-brief.http-meta.json`

## Remaining boundary

This verifies one deterministic synthetic case and routing/auth behavior. It does not establish model quality, human review, or a general authorization audit. Review-brief source bytes and a named reviewer are not provided by the observed API response.
