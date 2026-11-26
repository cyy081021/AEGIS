# CX-01 v2 run log

The historical v1 SQL and HTTP raw files are retained byte-for-byte. Failed or
interrupted attempts below did not produce a complete per-sample result and
must not be interpreted as benchmark measurements.

| Attempt | Outcome | Evidence and reason |
|---|---|---|
| v2-01 | Failed before measurement | The Windows interpreter cannot import the Linux-only `resource` module. Corpus preparation was separated from the Linux runner. |
| v2-02 | Failed before measurement | The standalone SQL fixture had not loaded the production Chinese tokenizer function. The runner now loads the function definition from migration `006c_context.sql`. |
| v2-03 | Failed before a complete cell | `psql -q` suppressed `\\timing` output. The runner now captures timings from non-quiet psql. |
| v2-04 | Interrupted, no raw output | The SQL benchmark materialized all project-visible rows before filtering, preventing GIN predicate use and making one 100-query batch take about 40 seconds at the observed point. It was stopped after roughly 6 minutes. `visible` now uses `NOT MATERIALIZED` so the indexed predicate can be planned with the relation. |
| v2-05 | SQL complete; HTTP setup failed before any query | SQL produced all 8,100 samples in 81 cells in about 32 seconds including setup. HTTP fixture setup assumed all first 12 questions were paired; only each family's first question is paired. The complete SQL file is retained as v2 output. |
| v2-06 | HTTP interrupted during setup/early queries, no raw output | Review found that the earlier setup still created graph edges for only families 0 and 1 and keyed material mapping by body text. The run was stopped without writing results. Graph setup now iterates all frozen `edges`, and IDs are mapped by unique title plus disambiguating exact-pair body. Setup verifies actual alpha/beta row counts and all 12 graph edges before measurement. |
| v2-07 | Complete | `--http-only` exited 0 in about 1–1.5 minutes with 8,100 HTTP samples in 81 cells. Each hybrid project had 12 actual fixed-version asset edges; every method/size project had the expected alpha and beta material row counts. Across 23,814 ranked citations, source-map, original SHA-256, raw excerpt-range bytes, and derived SHA-256 mismatch counts were all 0. |

The v2-04 and v2-06 attempts did not produce complete data. v2-05 wrote the
complete 8,100-sample SQL artifact before its later HTTP setup error. v2-07
completed the HTTP matrix without rerunning SQL. The manifest generator hash
was refreshed after the run; only SQL-report-description metadata changed in
the source afterward, while the dataset generator and HTTP measurement code
remained the same. The v1 files remain unchanged historical evidence.
