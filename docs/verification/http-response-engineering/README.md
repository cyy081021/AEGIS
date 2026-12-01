# HTTP response engineering archive

This is a bounded, read-only evidence archive of existing local runs. It does not represent a model-quality evaluation.

## Engineering outcomes

- `001-bootstrap-failure/attempt.json`: bootstrap stopped during Python module import because `jsonschema` was missing. No service, fixture relay, or target HTTP requests started; source identity was not captured.
- `002/failure.json`: service did not become ready (`invalid input`). No provider frame or target request was recorded.
- `003/failure.json`: an HTTP 409 was captured without its endpoint, response body, or provider/target trace. The generic conflict is preserved; this archive does not infer an independent root cause from unavailable detail.
- `004/`: failed attempt preserved. Its first three calls succeeded at 13,220, 21,450, and 30,568 input bytes. The fourth effective request was 40,023 bytes against a 32,768-byte limit and was rejected before provider dispatch. It had three actual provider frames and five loopback target HTTP requests. The round-level summary stores hashes of the original invocation JSON while omitting its large prompt/body content. Later 005 does not replace or erase this failure.
- `005/result.json`: PASS for deterministic engineering plumbing only: 10 fixture Provider requests, 6 actual local tool executions, 8 loopback target HTTP requests (5 positive, 3 negative), 0 real model calls and 0 external provider/target requests. The positive path had 3 tool executions and 5 target HTTP requests. Permission-negative was HTTP 403 with no target request. Incomplete response, missing pointer, and foreign observation were rejected.
- `005/restart-receipt.json`: run restored equal; after restart, counts stayed Provider 4→4, tools 3→3, target HTTP 5→5.
- The tested source was HEAD `95439724c5fb6e4941d444b5d2d8ab877783c2a0` plus a tracked dirty diff of 47,261 bytes with SHA-256 `1b2c9a04d35249f854dd13bc7c2f05ae253d6a3d171ac8be72ba96ea8134ad40`. This is not a clean-HEAD-only claim. `005/source-identity-final.json` retains the captured file hash inventory.

## Verification evidence

`checks-001/engineering-004.log` and `engineering-005.log` preserve the original run summaries. `go-race.log` (19 package results) and `final-prompt-race.log` are copied original logs; they were not rerun during this archival task.

## Scope and omissions

No real model request was made for this archive. The positive/negative outcomes above are scripted-fixture engineering evidence and do not demonstrate AI discovery, reasoning, security judgment, or broad HTTP research capability. The 003 record lacks endpoint/response details, so no root cause is claimed.

For data minimization, full Invocation records/effective prompt bodies, stdout `.bin` files, databases, and executable binaries were not copied. No credentials were read or archived. Original evidence remains under `work/http-response-engineering-*` and `work/http-response-checks-001`.

`SHA256SUMS` covers every other file in this archive, including this README. Verify from this directory with `Get-FileHash` or `sha256sum`.
