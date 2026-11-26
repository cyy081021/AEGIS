"""Hold ranking and B2 text fixed; make only one document language visible per project."""
import gzip
import hashlib
import json
import tempfile
from pathlib import Path
from acceptance import ROOT
import core_a1_blind_eval as http
import core_a2_blind_eval as b2
from context_core_a_resources import private_database, build_environment, tracked_service

BASE=ROOT/"docs/verification/core-a2/blind/b2"
OUT=ROOT/"docs/verification/core-a2/language-control"

def dump(path,value):
    raw=(json.dumps(value,ensure_ascii=False,indent=2)+"\n").encode()
    path.write_bytes(raw)
    return hashlib.sha256(raw).hexdigest()

def main():
    parent,data=b2.load_frozen(BASE)
    original=data["blind"]
    docs,edges,questions,_=b2.normalize(data)
    OUT.mkdir(parents=True,exist_ok=True)
    def language(q):
        return q["evidence_language"] if q["answerable"] else q["query_language"]
    members=[dict(d,project=d["project"]+"-"+d["language"]) for d in original["corpus"]["documents"]]
    routed=[dict(q,project=q["project"]+"-"+language(q)) for q in original["questions"]]
    checks={"corpus_file":"corpus.json","gold_file":"gold.json"}
    checks["corpus_file_sha256"]=dump(OUT/"corpus.json",dict(documents=members,edges=original["corpus"]["edges"]))
    checks["gold_file_sha256"]=dump(OUT/"gold.json",routed)
    dump(OUT/"manifest.json",dict(dataset="B2-monolingual-project-control",parent=parent["blind"]["corpus_sha256"],
                                  protocol="project routed by predetermined direction; unanswerables use query language",blind=checks))
    samples=[]
    for lang in ("en","zh"):
        visible=[d for d in docs if d["language"]==lang]
        doc_ids={d["id"] for d in visible}
        links=[e for e in edges if e["from_id"] in doc_ids and e["to_id"] in doc_ids]
        qrows=[q for q in questions if language(q)==lang]
        with tempfile.TemporaryDirectory(dir="/tmp") as folder, private_database(Path(folder)) as (dsn,sql,*_):
            exe,env,tokens=build_environment(Path(folder),dsn)
            with tracked_service(exe,env) as (base,_):
                project,*_=http.load_primary(sql,tokens["owner"],base,visible,links)
                rec=http.Recorder(base,tokens)
                for policy in (3,4,5):
                    for i,q in enumerate(qrows,1):
                        result=http.request_snapshot(rec,project,policy,q,i)
                        assert "error" not in result,result
                        samples.append(dict(qid=q["qid"],policy=policy,query=q["question"],http=result["traces"]))
    (OUT/"http.json.gz").write_bytes(gzip.compress(json.dumps({"samples":samples},ensure_ascii=False).encode(),mtime=0))
    print("monolingual-project snapshots",len(samples))

if __name__=="__main__":
    main()
