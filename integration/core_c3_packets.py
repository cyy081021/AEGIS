"""Recreate shuffled, arm-masked reader packets from captured model inputs and outputs."""
import argparse
import gzip
import hashlib
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
RAW = ROOT / "docs/verification/core-c3/primary"
QA = ROOT / "integration/fixtures/core_c3"
OUT = RAW.parent / "blind"


def read(path):
    return json.loads(gzip.decompress(path.read_bytes()) if path.suffix == ".gz" else path.read_bytes())


def opaque(q, arm):
    return hashlib.sha256(("C3-reader:v1::" + arm + q).encode()).hexdigest()[:16]


def write(path, value):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(value, ensure_ascii=False, indent=2) + "\n", encoding="utf8", newline="\n")


def sources(row):
    messages = json.loads(row["wire"]["request_utf8"])["messages"]
    n = len(row["snapshot"]["fixed_sources"])
    return [json.loads(m["content"]) for m in messages[-1-n:-1]]


def main(raw, out):
    packets = {}
    ids = {str(v["material_id"]): k for k, v in read(raw / "catalog.json").items()}
    for q in read(QA / "questions.json"):
        group = []
        for p in sorted((raw / "arms").glob(q["id"] + "-*.json.gz")):
            r = read(p)
            draft = (r["ledger"] or {}).get("provider_outcome", {}).get("draft", {}) or {}
            evidence = [{"index": s["citation_index"], "key": ids.get(s["id"]), "text": s["content"]}
                        for s in sources(r)] if r["wire"] else []
            group.append(dict(id=opaque(q["id"],r["arm"]), answer=draft.get("summary",""),
                              citations=draft.get("citations",[]), evidence=evidence, valid=r["status"]=="succeeded"))
        assert len(group)==5
        packets[q["id"]] = dict(question=q["task"], responses=sorted(group,key=lambda r:r["id"]))
    write(out, packets)


if __name__ == "__main__":
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--raw", type=Path, default=RAW)
    parser.add_argument("--out", type=Path, default=OUT / "packets.json")
    args=parser.parse_args()
    main(args.raw,args.out)
