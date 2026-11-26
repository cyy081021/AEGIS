"""Replay disclosed B2 questions against deployed G7 with the published catalog editions."""
import collections
import gzip
import hashlib
import json
import argparse
from pathlib import Path
import tempfile
from acceptance import ROOT,database,service
from core_a3_encoder_fixture import encoder
from http_fixture import Client,must
from research_acceptance import environment

def run(tmp,dsn,url,strategy):
    base=ROOT/"docs/verification/core-a2/blind/b2"
    corpus=json.loads((base/"core-a2-blind-b2-corpus.json").read_bytes())["documents"]
    questions=json.loads((base/"core-a2-blind-b2-gold.json").read_bytes())
    binary,env,tokens=environment(tmp,dsn)
    env["AEGIS_EMBEDDING_URL"]=url
    trace=[]
    total=collections.Counter()
    with service(binary,env) as origin:
        api=Client(origin,tokens)
        projects={}
        mapping={}
        for d in corpus:
            project=d["project"]
            if project not in projects:
                projects[project]="/"+str(must(api,"owner","POST","",{"name":project},201)["id"])
            p=projects[project]
            mid=must(api,"owner","POST",p+"/materials",{"name":d["name"],"body":d["text"]},201)["id"]
            mapping[mid]=d
            must(api,"owner","POST",p+"/semantic-index",dict(material_id=mid,family=d["family"],edition=d["edition"],language=d["language"],current=d["active"]))
        for q in questions:
            ans=must(api,"owner","POST",projects[q["project"]]+"/semantic-searches",{"query":q["question"],"strategy":strategy},201)
            selected=[mapping[it["material_id"]] for it in ans["items"] if it["selected"]]
            for it in ans["items"]:
                d=mapping[it["material_id"]]
                assert q["project"]==d["project"] and hashlib.sha256(d["text"].encode()).hexdigest()==it["sha256"]
                if it["selected"]:
                    assert d["active"] and d["text"].encode()[it["range_start"]:it["range_end"]]==it["content"].encode()
            wanted={(g["source_id"],g["version"]) for g in q["gold"]}
            missed=len(wanted-{(d["source_id"],d["version"]) for d in selected})
            total["missing"]+=missed
            total["required"]+=len(wanted)
            total["missing_"+q["direction"]]+=missed
            if not wanted:
                total["no_answer"]+=1
                total["false_positive"]+=bool(selected)
            trace.append({"qid":q["qid"],"query":q["question"],"direction":q["direction"],"omitted":missed,"response":ans})
    out=ROOT/"docs/verification/core-a3"
    prefix="historical-b2" if strategy=="g7" else "historical-b2-"+strategy
    (out/(prefix+".jsonl.gz")).write_bytes(gzip.compress(("\n".join(json.dumps(r,ensure_ascii=False) for r in trace)+"\n").encode(),mtime=0))
    (out/(prefix+"-summary.json")).write_text(json.dumps(total,indent=2)+"\n")
    print(json.dumps(total))

if __name__=="__main__":
    ap=argparse.ArgumentParser()
    ap.add_argument("--strategy", choices=["g7","g8"],default="g7")
    args=ap.parse_args()
    with tempfile.TemporaryDirectory(dir="/tmp") as folder,database(Path(folder)) as (dsn,_,_),encoder() as url:
        run(Path(folder),dsn,url,args.strategy)
