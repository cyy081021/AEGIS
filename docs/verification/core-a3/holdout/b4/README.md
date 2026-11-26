# A3 B4 independent holdout

B4 is a separate synthetic ordinary-software manual benchmark. It has 20 fictional product families: 15 bilingual families with answerable records and five English-only or Chinese-only families for untranslated-document cases. Current manuals contain related controls in different chapters of the same edition; historical editions contain changed values. A second, denied project holds four tempting answers that must not appear in primary-project searches.

The held-out fixture was sealed in `core-a3-b4-holdout.aesgcm` before the paired run. After G7 and G8 ranking freezes, its plaintext and gold were released in `core-a3-holdout.json` for independent rescoring. `manifest.json` contains the sealed and plaintext SHA-256 commitments. `seal-history.md` records the release point. B4 uses a different set of manual families and question structures from B3.

There are 60 answerable questions, with 15 in each direction (`en_to_en`, `en_to_zh`, `zh_to_en`, `zh_to_zh`), and 16 unsupported questions: four ambiguous conflicts, four absent translations, four undocumented settings, and four denied-project-only facts. The version-intent split is 36 implicit-current, 12 explicit-current, and 12 explicit-historical. Each answerable question has a fixed source and a distinct-language equivalent, both with byte-exact evidence spans.

G7 and G8 were run against the same 76 literal questions, the same indexed source materials, and the same pinned local MiniLM encoder. Requests differ only in `strategy`; neither request includes a target evidence language. Raw request/response JSONL, run metadata, per-strategy metrics, and paired comparison are archived beside this file. The scorer uses the same rules as B3: top-five candidate recall and fixed-slot precision, plus final selected coverage over every selected item, exact source digest, edition and byte-range checks, separate fixed/equivalent denominators, per-language/version/no-answer groups, and source/project/budget/failure violations. Model-generated answer correctness is not measured.

Example paired runs after a ranking freeze:

```sh
wsl -d Ubuntu --exec bash ../../work/dual-env.sh python3 integration/core_a3_holdout.py --run-live docs/verification/core-a3/holdout/b4/g7.jsonl --out docs/verification/core-a3/holdout/b4/g7.run.json --strategy g7 --fixture-dir docs/verification/core-a3/holdout/b4 --dataset-id CORE-A3-B4-HOLDOUT
wsl -d Ubuntu --exec bash ../../work/dual-env.sh python3 integration/core_a3_holdout.py --run-live docs/verification/core-a3/holdout/b4/g8.jsonl --out docs/verification/core-a3/holdout/b4/g8.run.json --strategy g8 --fixture-dir docs/verification/core-a3/holdout/b4 --dataset-id CORE-A3-B4-HOLDOUT
```

After release, the scorer reads the verified public fixture without a key. The encrypted envelope remains committed in case the release copy needs independent integrity checking.
