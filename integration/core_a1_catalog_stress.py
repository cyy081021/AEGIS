"""Independent, synthetic high-repeat contents pages mixed with near-identical revision notes."""
import hashlib
import json
import tempfile
from pathlib import Path
from acceptance import ROOT, database, service
from core_a_fixtures import context_request
from http_fixture import Client, must
from research_acceptance import environment

OUT=ROOT/"docs/verification/core-a1/catalog-stress"


def write(name, data):
    body=(json.dumps(data,ensure_ascii=False,sort_keys=True,indent=2)+"\n").encode("utf-8")
    (OUT/name).write_bytes(body)
    return hashlib.sha256(body).hexdigest()


def corpus():
    toc="Morrow print mode. Morrow print mode. 木简打印模式。目录：输入、打印、附录。"
    docs=[{"key":f"dir-{i:02d}","name":f"Volume {i+1}, contents","body":toc} for i in range(64)]
    docs.extend({"key":f"note-{i:02d}","name":"Revision notes","body":
        f"Layout reference; chapter {i+1} changes the diagram caption. 图例位置见第 {i+1} 章。"}
        for i in range(24))
    docs.extend([{"key":"current","name":"Printer specification","body":
        "Morrow release 4. The print engine's default mode is simplex. 木简第4版的打印输出采用单面模式。"},
        {"key":"prior","name":"Printer specification","body":
        "Morrow release 3. The print engine's default mode was duplex. 木简第3版的打印输出采用双面模式。"}])
    questions=[{"key":"editions-en","query":"Morrow print mode","required":["current","prior"]},
        {"key":"editions-zh","query":"木简 打印 模式","required":["current","prior"]},
        {"key":"no-answer","query":"magnetosphere azimuth","required":[]}]
    return docs,questions


def main():
    docs,questions=corpus()
    OUT.mkdir(parents=True,exist_ok=True)
    fixture_sha=write("fixture.json",{"version":1,"documents":docs,"questions":questions,
        "scope":"synthetic supplemental diagnostic, authored after production ranking freeze; not a blind holdout"})
    with tempfile.TemporaryDirectory(prefix="aegis-catalog-repeat-",dir="/tmp") as folder:
        tmp=Path(folder)
        with database(tmp) as (dsn,_,_):
            exe,env,tokens=environment(tmp,dsn)
            with service(exe,env) as url:
                client=Client(url,tokens)
                project="/"+str(must(client,"owner","POST","",{"name":"Printer documentation"},201)["id"])
                by_id={}
                for doc in docs:
                    mid=must(client,"owner","POST",project+"/materials",{"name":doc["name"],"body":doc["body"]},201)["id"]
                    by_id[str(mid)]=doc
                samples=[]
                for policy in (1,2,3):
                    for q in questions:
                        req=context_request([],f"catalog-{policy}-{q['key']}",q["query"],policy)
                        receipt=must(client,"owner","POST",project+"/context-snapshots",req,201)
                        path=project+"/context-snapshots/"+str(receipt["id"])+"/items"
                        response=must(client,"owner","GET",path+"?limit=100")
                        selected=set()
                        groups=[]
                        for it in response["items"]:
                            group=must(client,"owner","GET",path+f"/{it['ordinal']}/sources?limit=100")
                            assert group["next_after"] is None
                            groups.append(group["items"])
                            for entry in group["items"]:
                                doc=by_id[entry["source_ref"]["id"]]
                                b=doc["body"].encode()
                                assert hashlib.sha256(b).hexdigest()==entry["original_sha256"]==it["original_sha256"]
                                if it["content"] is not None:
                                    assert b[it["range_start"]:it["range_end"]]==it["content"].encode()
                                    selected.add(doc["key"])
                        samples.append({"policy":policy,"question":q,"receipt":receipt,"items":response,
                            "source_groups":groups,"selected":sorted(selected),"missing":sorted(set(q["required"])-selected)})
                write("results.json",{"fixture_sha256":fixture_sha,"samples":samples})
                for p in (1,2,3):
                    group=[s for s in samples if s["policy"]==p]
                    print(f"G{p-1}: {sum(len(s['missing']) for s in group)}/4 required units omitted")


if __name__=="__main__":
    main()
