"""Replay frozen score channels without importing the encoder or using new labels."""
import gzip
import json
from pathlib import Path

root = Path(__file__).resolve().parents[1] / "docs/verification"
b2 = root / "core-a2/blind/b2"
gold = {q["qid"]: {(g["source_id"], g["version"]) for g in q["gold"]}
        for q in json.loads((b2 / "core-a2-blind-b2-gold.json").read_bytes())}
rows = [json.loads(s) for s in gzip.decompress((root / "core-a2/semantic/blind/samples.jsonl.gz").read_bytes()).splitlines()]
by_key = {(r["qid"], r["policy"]): r for r in rows}
losses = []
for qid, required in gold.items():
    sem, hybrid = (by_key[qid, g] for g in ("G5", "G6"))
    def selected(row):
        return {(c["source_id"], c["version"]) for c in row["candidates"] if c["selected"]}
    for ref in sorted(required & selected(sem) - selected(hybrid)):
        scores = sem["all_scores"]
        r = next(x for x in scores if (x["source_id"], x["version"]) == ref)
        cutoff = max(.52, .8 * max(x["hybrid"] for x in scores))
        assert abs(r["hybrid"] - (.75*r["cosine"] + .25*(0 if r["lexical_rank"] is None else 1/(1+.2*(r["lexical_rank"]-1))))) < 1e-8
        losses.append(dict(qid=qid, source=ref, cosine=r["cosine"], lexical_rank=r["lexical_rank"],
                           hybrid=r["hybrid"], cutoff=cutoff, below_absolute=r["hybrid"] < .52,
                           below_relative=r["hybrid"] < cutoff, direction=sem["direction"]))
out = root / "core-a3/g6-losses.json"
out.parent.mkdir(parents=True, exist_ok=True)
out.write_bytes((json.dumps(losses, indent=2)+"\n").encode())
print("Lost", len(losses), "no lexical match", sum(x["lexical_rank"] is None for x in losses),
      "below absolute", sum(x["below_absolute"] for x in losses), "below final cut", sum(x["below_relative"] for x in losses))
