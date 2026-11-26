"""Assemble comparable fixed-source units from HTTP and local inference, without rescoring ranks."""
import collections
import gzip
import hashlib
import json
from pathlib import Path

ROOT=Path(__file__).resolve().parents[1]/"docs/verification/core-a2"
def read(path):
    return json.loads(path.read_bytes())

def series(name,fixture):
    spec=read(fixture/"manifest.json")["blind"]
    questions={q["qid"]:q for q in read(fixture/spec["gold_file"])}
    docs={(d["project"],d["source_id"],d["version"]):d for d in read(fixture/spec["corpus_file"])["documents"]}
    http=read(fixture/"independent-audit.json")["groups"]
    local=read(ROOT/"semantic"/name/"summary.json")["scores"]
    co=collections.Counter()
    with gzip.open(ROOT/"semantic"/name/"samples.jsonl.gz") as f:
        for line in f:
            row=json.loads(line)
            q=questions[row["qid"]]
            required={(g["source_id"],g["version"]) for g in q["gold"]}
            selected=set()
            old=False
            for c in row["candidates"]:
                d=docs[q["project"],c["source_id"],c["version"]]
                raw=d["text"].encode()
                assert hashlib.sha256(raw).hexdigest()==c["sha256"]
                if c["selected"]:
                    a,b=c["bytes"]
                    assert hashlib.sha256(raw[a:b]).hexdigest()==c["excerpt_sha256"]
                    selected.add((c["source_id"],c["version"]))
                    old |= not d["active"] and d["family"]==q["family"]
            assert len(required&selected)==row["metrics"]["selected_hits"]
            co[row["policy"]]+=int(bool(required&selected) and old)
    table={}
    for k,groups in (http|local).items():
        all_=groups["all"]
        def hits(g):
            return g["selected"] if "selected" in g else g["selected_hits"]
        keys=("en_to_en","en_to_zh","zh_to_zh","zh_to_en")
        directions={key:hits(groups["direction:"+key]) for key in keys}
        assert all(groups["direction:"+key]["units"]==15 for key in keys)
        table[k]=dict(directions=directions, zh_missed=30-hits(groups["lang:zh"]), en_missed=30-hits(groups["lang:en"]),
                      missed=60-hits(all_), rank5_hits=all_.get("at5",all_.get("rank5_hits")),
                      candidate_hits=all_.get("candidate",all_.get("candidate_hits")),
                      gold_range_hits=all_.get("span",all_.get("span_hits")), noanswer_false=all_.get("false_hit",all_.get("noanswer_false")),
                      current_with_conflicting_old=all_.get("conflict_coselected",co[k]))
    return table

if __name__=="__main__":
    tables={"mixed":series("blind",ROOT/"blind/b2"),"monolingual":series("language-control",ROOT/"language-control")}
    (ROOT/"quality-comparison.json").write_text(json.dumps(tables,indent=2)+"\n")
    print(json.dumps(tables))
