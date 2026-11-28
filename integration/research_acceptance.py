"""Black-box research archive and human review flow in a disposable private PostgreSQL cluster."""
import base64
from concurrent.futures import ThreadPoolExecutor
import hashlib
import json
import os
import subprocess
from pathlib import Path
import secrets
import tempfile

from acceptance import ROOT, database, run, service
from http_fixture import Client, must
import artifact_cases
import graph_cases

BODY = b"Widget manual v1\nSupported format: plain text.\n"


def check(actual, expected):
    if actual != expected:
        raise AssertionError((actual, expected))


def environment(tmp, dsn, binary=None):
    if binary is None:
        binary = tmp / "aegis"
        run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=ROOT)
    tokens = {a: secrets.token_urlsafe(32) for a in ("owner","editor","viewer","outside")}
    identities = tmp / "actors.json"
    identities.write_text(json.dumps({k:hashlib.sha256(v.encode()).hexdigest() for k,v in tokens.items()}))
    env = dict(os.environ, AEGIS_DSN=dsn, AEGIS_IDENTITIES=str(identities),
               AEGIS_ADDR="127.0.0.1:0", AEGIS_WORKERS="0")
    run([binary,"migrate"],env=env)
    return binary,env,tokens


def prepare(api):
    p="/"+str(must(api,"owner","POST","",{"name":"Widget documentation"},201)["id"])
    for actor in ("editor","viewer"):
        must(api,"owner","PUT",p+"/members",{"member":actor,"role":actor},204)
    m=must(api,"editor","POST",p+"/materials",{"name":"Widget manual","body":BODY.decode()},201)["id"]
    a=must(api,"editor","POST",p+"/artifacts",{"material_id":m,"name":"manual","filename":"widget.txt",
           "content_base64":base64.b64encode(BODY).decode()},201)
    check(a["sha256"],hashlib.sha256(BODY).hexdigest())
    return p,m,a["id"]


def node(api,p,artifact,kind,key,label):
    graph="asset" if kind in ("component","document") else "exploration"
    return must(api,"editor","POST",p+f"/graphs/{graph}/nodes",{"kind":kind,"key":key,"label":label,
          "artifact_id":artifact,"artifact_version":1},201)


def exercise(tmp,dsn,sql,restart):
    binary,env,tokens=environment(tmp,dsn)
    with service(binary,env) as base:
        api=Client(base,tokens)
        p,m,a=prepare(api)
        q,m2,a2=prepare(api)
        def request(actor,method,path,data=None,expected=200):
            if expected is None:return api.request(actor,method,path,data)[0]
            return must(api,actor,method,path,data,expected)
        artifact_cases.run(request,p,m)
        graph_cases.run(request,p,m)
        check(must(api,"viewer","GET",p)["materials"][0]["sha256"],hashlib.sha256(BODY).hexdigest())
        component=node(api,p,a,"component","widget","Widget reader")
        document=node(api,p,a,"document","manual","Widget manual")
        asset=p+"/graphs/asset/nodes/"
        edge_path=asset+str(component["id"])+"/edges"
        edge={"from_version":1,"to_version":1,"to_node_id":document["id"],"kind":"contains"}
        edge_row=must(api,"editor","POST",edge_path,edge,201)
        must(api,"editor","POST",edge_path,edge,409)
        g=node(api,p,a,"goal","format-goal","Check the documented input format")
        obs=node(api,p,a,"observation","format-line","Manual says plain text")
        conclusion=node(api,p,a,"conclusion","format-conclusion","The manual documents plain text")
        must(api,"editor","POST",edge_path,dict(edge,to_node_id=obs["id"]),400)
        must(api,"editor","POST",p+"/graphs/asset/nodes",{"kind":"component","key":"wrong","label":"wrong",
             "artifact_id":a2,"artifact_version":1},400)
        ev=must(api,"editor","POST",p+"/evidence",{"material_id":m,"note":"manual line 2"},201)["id"]
        foreign=must(api,"editor","POST",q+"/evidence",{"material_id":m2,"note":"other"},201)["id"]
        body={"evidence_id":ev,"observation_id":obs["id"],"observation_version":1}
        must(api,"editor","POST",p+"/evidence-links",dict(body,evidence_id=foreign),400)
        must(api,"editor","POST",p+"/evidence-links",dict(body,observation_id=g["id"]),400)
        link=must(api,"editor","POST",p+"/evidence-links",body,201)["id"]
        must(api,"editor","POST",p+"/evidence-links",body,409)
        bind={"goal_id":g["id"],"goal_version":1,"conclusion_id":conclusion["id"],"conclusion_version":1}
        f=must(api,"editor","POST",p+"/findings",bind,201)["id"]
        must(api,"editor","POST",p+"/findings",bind,409)
        fp=f"{p}/findings/{f}"
        must(api,"outside","GET",fp,expected=403)
        must(api,"outside","GET",p+f"/artifacts/{a}/versions/1",expected=403)
        must(api,"viewer","POST",p+"/findings",bind,403)
        job=must(api,"editor","POST",p+"/jobs",{"material_id":m},201)["id"]
        jp=f"{p}/jobs/{job}"
        attempt=must(api,"editor","POST",jp+"/claim")["attempt"]
        must(api,"editor","POST",jp+"/complete",{"attempt":attempt},204)
        check(must(api,"viewer","GET",jp)["result"],"sha256:"+hashlib.sha256(BODY).hexdigest())
        check(must(api,"viewer","GET",fp)["status"],"candidate")
        review={"revision":1,"status":"confirmed","rationale":"Compare the quoted line with the preserved manual"}
        must(api,"owner","POST",fp+"/reviews",review,400)
        review["link_id"]=link
        proof_path=p+f"/graphs/exploration/nodes/{obs['id']}/edges"
        proof={"from_version":1,"to_version":1,"to_node_id":conclusion["id"],"kind":"supports"}
        must(api,"editor","POST",proof_path,dict(proof,to_node_id=g["id"]),201)
        must(api,"editor","PUT",p+f"/graphs/exploration/nodes/{conclusion['id']}",
             {"revision":1,"artifact_id":a,"artifact_version":1,"label":"Second edition has a different scope"})
        must(api,"editor","POST",proof_path,dict(proof,to_version=2),201)
        must(api,"owner","POST",fp+"/reviews",review,400)
        supporting=must(api,"editor","POST",proof_path,proof,201)
        must(api,"editor","POST",fp+"/reviews",review,403)
        sql("ALTER TABLE audit_events ADD CONSTRAINT break_review CHECK(action<>'finding.review') NOT VALID")
        must(api,"owner","POST",fp+"/reviews",review,400)
        check(must(api,"viewer","GET",fp)["revision"],1)
        check(must(api,"viewer","GET",fp+"/reviews")["items"],[])
        sql("ALTER TABLE audit_events DROP CONSTRAINT break_review")
        with ThreadPoolExecutor(max_workers=2) as pool:
            replies=list(pool.map(lambda _:api.request("owner","POST",fp+"/reviews",review),range(2)))
        check(sorted(code for code,_ in replies),[201,409])
        rid=next(b["id"] for code,b in replies if code==201)
        decision={"revision":2,"review_id":rid,"rationale":"Documentation criterion checked by owner"}
        must(api,"owner","POST",fp+"/acceptances",decision,201)
        must(api,"owner","POST",fp+"/acceptances",decision,409)
        read_paths=[fp,fp+"/reviews",fp+"/acceptances",p+f"/evidence-links/{link}",
                    edge_path,p+f"/artifacts/{a}/versions/1",asset+str(document["id"])+"?version=1",p+"/audit"]
        before=[must(api,"viewer","GET",path) for path in read_paths]
        check(before[2]["items"][0]["current"],True)
        check(before[1]["items"][0]["edge_id"],supporting["id"])
        check(before[4]["items"][0]["id"],edge_row["id"])
    pg=Path(os.getenv("PGBIN") or run(["pg_config","--bindir"]).stdout.strip())
    guard=subprocess.run([pg/"psql",dsn,"-v","ON_ERROR_STOP=1","-c",
                          "UPDATE artifact_versions SET filename='rewrite'"],capture_output=True,text=True)
    if guard.returncode==0 or "immutable archive record" not in guard.stderr:
        raise AssertionError(("immutable update guard",guard.returncode))
    backup=tmp/"archive.dump"
    run([pg/"pg_dump","-Fc","-f",backup,dsn])
    sql("CREATE DATABASE archive_restore")
    restored=dsn.replace("dbname=postgres","dbname=archive_restore")
    run([pg/"pg_restore","--exit-on-error","--dbname",restored,backup])
    with service(binary,dict(env,AEGIS_DSN=restored)) as base:
        restored_api=Client(base,tokens)
        check([must(restored_api,"viewer","GET",path) for path in read_paths],before)
    print("PASS v3 backup restores binary content, pinned graph, review history and goal decision")
    restart()
    with service(binary,env) as base:
        api=Client(base,tokens)
        check([must(api,"viewer","GET",path) for path in read_paths],before)
        must(api,"owner","POST",fp+"/reviews",{"revision":2,"status":"insufficient","rationale":"Need a second edition"},201)
        check(must(api,"viewer","GET",fp+"/acceptances")["items"][0]["current"],False)
        must(api,"owner","POST",fp+"/acceptances",dict(decision,revision=3),409)
        refutation=dict(review,revision=3,status="refuted")
        must(api,"owner","POST",fp+"/reviews",refutation,400)
        opposing=must(api,"editor","POST",proof_path,dict(proof,kind="contradicts"),201)
        must(api,"owner","POST",fp+"/reviews",refutation,201)
        check(must(api,"viewer","GET",fp+"/reviews")["items"][-1]["edge_id"],opposing["id"])
        history=must(api,"viewer","GET",fp+"/reviews?limit=1")
        check(history["items"][0]["status"],"confirmed")
        check([r["status"] for r in must(api,"viewer","GET",fp+"/reviews?after="+str(history["next_after"]))["items"]],
              ["insufficient","refuted"])
        must(api,"owner","DELETE",fp,{"revision":4},204)
        check(must(api,"viewer","GET",p+"/findings")["items"],[])
        check(must(api,"viewer","GET",fp)["archived"],True)
        check(len(must(api,"viewer","GET",fp+"/reviews")["items"]),3)
        events = must(api, "viewer", "GET", p + "/audit")
        recorded = [(e["actor"], e["action"], e["object_id"]) for e in events]
        check(recorded.count(("editor", "evidence.link", link)), 1)
        check(recorded.count(("editor", "finding.create", f)), 1)
        check(recorded.count(("owner", "finding.review", rid)), 1)
        check(recorded.count(("owner", "goal.accept", before[2]["items"][0]["id"])), 1)
        check(recorded.count(("owner", "finding.archive", f)), 1)
    print("PASS artifact → assets/observation → evidence → finding → owner review → goal acceptance → restart")
    print("PASS job separation, cross-project and graph rejection, duplicate records, owner role, review CAS, audit rollback and history")


if __name__=="__main__":
    with tempfile.TemporaryDirectory(prefix="aegis-state-",dir="/tmp") as folder:
        tmp=Path(folder)
        with database(tmp) as services:
            exercise(tmp,*services)
