"""Print compact arm-masked source/answer packets from completed expanded case ledgers."""
import gzip
import hashlib
import json
from pathlib import Path
import sys

artifact = Path("docs/verification/document-feedback/expanded/holdout")
fixtures = Path("integration/fixtures/document_feedback_expanded")
tasks = json.loads((fixtures/"holdout.public.json").read_bytes())
gold = json.loads((fixtures/"holdout.gold.json").read_bytes())
arms = ("a", "b1-original", "b1-revised")

def alias(case, arm):
    return hashlib.sha256(("document-eval-20261127:" + case + ":" + arm).encode()).hexdigest()[:7]

if sys.argv[1] == "map":
    print(json.dumps({f"{t['id']}/{alias(t['id'], arm)}":f"{t['id']}/{arm}" for t in tasks for arm in arms}))
    raise SystemExit()

start, end = map(int, sys.argv[1:3])
for i, task in enumerate(tasks[start-1:end], start):
    case = task["id"]
    files = [artifact/f"{case}-{arm}.json.gz" for arm in arms]
    if not all(file.exists() for file in files):
        print(f"{i} {case} pending")
        continue
    try:
        trials = [json.loads(gzip.decompress(file.read_bytes()))["records"][-1] for file in files]
    except (EOFError, json.JSONDecodeError, gzip.BadGzipFile):
        print(f"{i} {case} still being saved")
        continue
    doc_by_content = {body:n for n,(_,body) in enumerate(task["documents"],1)}
    answers=[]
    for arm,trial in zip(arms,trials):
        led = trial["ledger"]
        raw = {}
        if trial["wire"]:
            try:
                response = json.loads(trial["wire"]["response_utf8"])
                raw = json.loads(response["choices"][0]["message"]["content"])
            except (KeyError, ValueError, TypeError, IndexError):
                pass
        if not isinstance(raw,dict):
            raw={}
        if "action" in raw:
            raw = raw.get("result", {}) if raw["action"] == "finish" else {}
        count=len(led.get("source_refs") or [])
        current = led["effective_messages"][-1-count:-1] if count else []
        citations = {json.loads(m["content"])["citation_index"]:doc_by_content[json.loads(m["content"])["content"]]
                     for m in current}
        answers.append(dict(key=f"{case}/{alias(case,arm)}",state=led["state"],answer=raw,
                            current_citations_to_document_ordinal=citations))
    print(json.dumps(dict(no=i,id=case,question=task["goal"],context=task["documents"],gold=gold[case],
                          alternatives=sorted(answers,key=lambda v:v["key"])),ensure_ascii=False))
