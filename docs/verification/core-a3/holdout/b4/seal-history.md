# B4 seal and disclosure record

B4 was authored and sealed once before its HTTP runs. The plaintext fixture SHA-256 was fixed in `manifest.json` before indexing. No question, source body, answer, evidence span, or expected source set was modified after the G7/G8 runs began.

| Artifact | SHA-256 | State |
| --- | --- | --- |
| `core-a3-b4-holdout.aesgcm` | `e2f85c2ebfff908570d3e3156ad711460c565af32c72b7aed50ffcab24e79558` | Sealed fixture used for both paired runs |
| Canonical plaintext and released `core-a3-holdout.json` | `18531146f33633b87dd8a5f6fd150191ea80979bd5837b1712e3f706587f7485` | Committed before the runs; released after both ranking freezes |

The 76-question request sets were compared record by record after removing `strategy`; they are identical. G7 used ranking freeze `8f17bf3f3616bd853f954922dd7d4fdb8f376fff`; G8 used `cc36c273e261660523900fc5662c9fbe27d1fa41`. Raw outputs, metrics, and their hashes are listed in `measurement-index.json` and `paired-comparison.json`.

B4 is synthetic and independently authored. It tests ordinary software retrieval, chapter-level source distinction, translation availability, current/history applicability, abstention-related false evidence, and cross-project isolation. It does not test generated answers or real product documentation.
