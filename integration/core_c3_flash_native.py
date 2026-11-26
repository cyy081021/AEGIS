"""Supplementary semantic review of raw model text, including protocol-rejected drafts."""
import argparse
from collections import Counter
from pathlib import Path
import json
from core_c3_packets import RAW, QA, read, write
from core_c3_flash_score import FLASH, capture, fingerprint
from core_c3_score import ARMS


def packets():
    trials, _ = capture(FLASH, RAW)
    bundle, lookup = {}, {}
    for q in read(QA / "questions.json"):
        qid = q["id"]
        rows = []
        for arm in ARMS:
            resp, valid_packet = trials[qid,arm]
            choice = resp["response"]["choices"][0]
            packet = {"text":choice["message"]["content"],"evidence":valid_packet["evidence"]}
            key = fingerprint(qid,arm+"-raw",packet)
            rows.append(dict(packet,id=key))
            lookup[key]=(qid,arm,resp["status"])
            # Also assess the only native output that was not delivered by the Qwen baseline.
            old = read(RAW/"arms"/f"{qid}-{arm}.json.gz")
            if old["status"] != "succeeded":
                old_raw = json.loads(old["wire"]["response_utf8"])["choices"][0]["message"]["content"]
                old_packet = dict(packet,text=old_raw)
                key = fingerprint(qid,arm+"-reference",old_packet)
                rows.append(dict(old_packet,id=key))
                lookup[key]=(qid,"reference-"+arm,old["status"])
        bundle[qid]={"question":q["task"],"responses":sorted(rows,key=lambda x:x["id"])}
    return bundle,lookup


def score(review, lookup):
    gold=read(QA/"gold.json")
    assert set(lookup)==set(review)
    records=[]
    for key,(qid,arm,state) in lookup.items():
        r=review[key]
        needed={f["id"] for f in gold[qid]["facts"]}
        correct=set(r["correct_facts"])
        assert correct<=needed and len(correct)==len(r["correct_facts"])
        assert type(r["abstains"])==type(r["unsupported"])==bool and r["rationale"].strip()
        records.append(dict(id=qid,arm=arm,status=state,review_id=key,facts=len(needed),
                            whole=bool(needed and correct==needed and not r["unsupported"]),**r))
    metrics={}
    for a in ARMS:
        rows=[r for r in records if r["arm"]==a]
        metrics[a]=dict(questions=len(rows),whole=sum(r["whole"] for r in rows),
                        facts=sum(len(r["correct_facts"]) for r in rows),
                        no_answer_abstains=sum(not r["facts"] and r["abstains"] and not r["unsupported"] for r in rows),
                        unsupported=sum(r["unsupported"] for r in rows),delivered=dict(Counter(r["status"] for r in rows)))
    return dict(arms=metrics,trials=records)


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("command",choices=["packets","score"])
    args=p.parse_args()
    packet,lookup=packets()
    dest=FLASH/"raw-blind"
    if args.command=="packets":write(dest/"packets.json",packet)
    else:write(dest/"metrics.json",score(read(dest/"review.json"),lookup))
