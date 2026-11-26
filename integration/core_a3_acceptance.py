"""Real HTTP, persisted model index, revocation, atomic audit and matched request timings."""
from concurrent.futures import ThreadPoolExecutor
import hashlib
import json
import math
from pathlib import Path
import platform
import tempfile
import time

from acceptance import ROOT,database,run,service
from core_a3_encoder_fixture import encoder
from http_fixture import Client,must
from migration_v4 import blob_backup
import runtime_v030 as local

def exercise(tmp,dsn,sql,url,out):
    binary,env,tokens=local.setup(tmp,dsn)
    env["AEGIS_EMBEDDING_URL"]=url
    with service(binary,env) as origin:
        api=Client(origin,tokens)
        p="/"+str(must(api,"owner","POST","",{"name":"Handbook test"},201)["id"])
        p2="/"+str(must(api,"owner","POST","",{"name":"Separate workspace"},201)["id"])
        must(api,"owner","PUT",p+"/members",dict(member="editor",role="editor"),204)
        def doc(project,name,body):
            return must(api,"owner","POST",project+"/materials",dict(name=name,body=body),201)["id"]
        query="How does the blue calendar export a meeting schedule?"
        ids=[doc(p,"Handbook 1",query),doc(p,"Handbook 2",query+" Save the schedule in a text document.")]
        foreign=doc(p2,"Private handbook",query)
        def metadata(mid,edition):
            return dict(material_id=mid,family="Calendar",edition=edition,language="en",current=True)
        must(api,"editor","POST",p+"/semantic-index",metadata(ids[0],"1"),403)
        for i,mid in enumerate(ids,1):
            ans=must(api,"owner","POST",p+"/semantic-index",metadata(mid,str(i)))
            assert ans["reused_embedding"] is False
            assert must(api,"owner","POST",p+"/semantic-index",metadata(mid,str(i)))["reused_embedding"]
        must(api,"owner","POST",p+"/semantic-index",metadata(foreign,"1"),404)
        def search(who="editor",**kwargs):
            return must(api,who,"POST",p+"/semantic-searches",dict(query=query,**kwargs),201)
        default=search()
        assert [r["material_id"] for r in default["items"] if r["selected"]]==[ids[1]], default
        historic=search(historical=True)
        explicit=search(edition="1")
        for ans in (historic,explicit):
            assert [r["material_id"] for r in ans["items"] if r["selected"]]==ids[:1]
        assert search(edition="unknown")["state"]=="insufficient_sources"
        short=search(budget=len(query)+1)
        assert short["used"]<=short["budget"] and not any(r["selected"] for r in short["items"])
        saved=p+"/semantic-searches/"+str(default["id"])
        must(api,"owner","GET",saved,expected=404)
        must(api,"owner","GET",saved.replace(p+"/",p2+"/",1),expected=404)
        sql("ALTER TABLE audit_events ADD CONSTRAINT deny_semantic CHECK(action<>'semantic.prepare') NOT VALID")
        before=sql("SELECT count(*) FROM semantic_searches")
        assert api.request("editor","POST",p+"/semantic-searches",dict(query=query))[0]>=400
        assert before==sql("SELECT count(*) FROM semantic_searches")
        sql("ALTER TABLE audit_events DROP CONSTRAINT deny_semantic")
        sql("DELETE FROM members WHERE project_id="+p[1:]+" AND actor='editor'")
        must(api,"editor","GET",saved,expected=403)
        must(api,"owner","PUT",p+"/members",dict(member="editor",role="editor"),204)
        must(api,"editor","GET",saved,expected=404)
        kept=search()
        keptpath=p+"/semantic-searches/"+str(kept["id"])
        # A different project has its own source authority even for the same content hash.
        assert all(r["material_id"]!=foreign for r in kept["items"])
        raw=[]
        def sample(index):
            t=time.perf_counter()
            ans=search()
            assert ans["state"]=="prepared" and [r["material_id"] for r in ans["items"] if r["selected"]]==[ids[1]]
            return {"i":index,"ms":1000*(time.perf_counter()-t),"snapshot":ans["id"]}
        for conc in (1,4,8):
            for trial in range(3):
                start=time.perf_counter()
                with ThreadPoolExecutor(conc) as threads:
                    observed=list(threads.map(sample,range(12)))
                wall=time.perf_counter()-start
                raw.append(dict(concurrency=conc,round=trial+1,wall_s=wall,ops_per_s=len(observed)/wall,samples=observed))
    with service(binary,env) as origin:
        assert must(Client(origin,tokens),"editor","GET",keptpath)==kept
    bundle=tmp/"matching"
    blob_backup.backup(dsn,Path(env["AEGIS_BLOB_DIR"]),bundle)
    sql("CREATE DATABASE semantic_copy")
    other=dsn.replace("dbname=postgres","dbname=semantic_copy")
    blob_backup.restore(other,bundle,tmp/"restored")
    with service(binary,dict(env,AEGIS_DSN=other,AEGIS_BLOB_DIR=str(tmp/"restored"))) as origin:
        assert must(Client(origin,tokens),"editor","GET",keptpath)==kept
        assert must(Client(origin,tokens),"editor","POST",p+"/semantic-searches",dict(query=query),201)["items"]==kept["items"]
    stats={}
    for conc in (1,4,8):
        cells=[x for x in raw if x["concurrency"]==conc]
        times=sorted(v["ms"] for x in cells for v in x["samples"])
        stats[conc]={f"p{k}_ms":times[math.ceil(len(times)*k/100)-1] for k in (50,95,99)}
        stats[conc]["ops_per_s"]=len(times)/sum(x["wall_s"] for x in cells)
    evidence=dict(corpus_size=2,rounds=3,postgres=sql("SHOW server_version"),host=platform.platform(),timings=raw,summary=stats,
        checks=["index-update","scope","explicit-edition","current","historical","budget","member-generation","audit-rollback","restart","bundle-restore"])
    out.write_text(json.dumps(evidence,indent=2)+"\n")
    print(json.dumps(stats))

if __name__=="__main__":
    import argparse
    ap=argparse.ArgumentParser()
    ap.add_argument("--out",type=Path,default=ROOT/"docs/verification/core-a3/http-regression.json")
    opts=ap.parse_args()
    with tempfile.TemporaryDirectory(dir="/tmp") as folder,database(Path(folder)) as (dsn,sql,_),encoder() as url:
        exercise(Path(folder),dsn,sql,url,opts.out)
