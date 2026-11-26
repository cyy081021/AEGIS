"""Project-local exact-byte groups, versioned graph pins and immutable alias pagination."""
import base64
import tempfile
from pathlib import Path
from acceptance import database, service
from core_a_fixtures import context_request, material_ref
from http_fixture import Client, must
from research_acceptance import check, environment, node, prepare


def exercise(tmp, dsn, sql):
    exe, env, identities = environment(tmp, dsn)
    with service(exe, env) as url:
        api = Client(url, identities)
        p, _, _ = prepare(api)
        other, _, _ = prepare(api)
        text = "Copper fixture interchange. The approved separator is LF."
        def create(project, name, body):
            return must(api, "editor", "POST", project+"/materials", {"name":name, "body":body}, 201)["id"]
        ids = [create(p, "Manual "+str(i), text) for i in range(28)]
        outside = create(other, "Private alias", text)
        opposite = create(p, "Revision", "Copper fixture interchange. The approved separator is CRLF.")
        artifact = must(api, "editor", "POST", p+"/artifacts", {"material_id":ids[-1], "name":"annex",
            "filename":"annex.txt", "content_base64":base64.b64encode(b"Old source.").decode()}, 201)["id"]
        a = node(api, p, artifact, "component", "anchor", "Anchor")
        b = node(api,p,artifact,"document","fixed-annex","First annex")
        must(api,"editor","POST",p+f"/graphs/asset/nodes/{a['id']}/edges",
             {"from_version":1,"to_version":1,"to_node_id":b["id"],"kind":"documents"},201)
        must(api,"editor","PUT",p+f"/graphs/asset/nodes/{b['id']}",
             {"revision":1,"label":"Second annex","artifact_id":artifact,"artifact_version":1})
        def request(key,policy,refs=None,query="Copper fixture interchange"):
            return dict(context_request(refs or [],key,query),retrieval_policy_version=policy)
        for policy in (1,2,3):
            req=request("group-"+str(policy),policy)
            receipt=must(api,"editor","POST",p+"/context-snapshots",req,201)
            path=p+f"/context-snapshots/{receipt['id']}"
            items=must(api,"editor","GET",path+"/items?limit=100")["items"]
            check(receipt,must(api,"editor","POST",p+"/context-snapshots",req,201))
            check(receipt,must(api,"editor","GET",path))
            if policy==1:
                assert "retrieval_policy_version" not in receipt and not any("group_size" in x for x in items)
                continue
            check(receipt["retrieval_policy_version"],policy)
            group=next(x for x in items if x["group_size"]==28)
            check(group["content"],text)
            assert any(x["source_ref"]=={"id":str(b["id"]),"kind":"asset","version":1} for x in items)
            assert any(x["source_ref"]["id"]==str(opposite) and x["source_ref"]["kind"]=="material" for x in items)
            endpoint=path+f"/items/{group['ordinal']}/sources"
            cursor=0
            members=[]
            while cursor is not None:
                page=must(api,"editor","GET",endpoint+f"?after={cursor}&limit=7")
                for entry in page["items"]:
                    check(entry["source_ref"]["sha256"],group["original_sha256"])
                    members.append(int(entry["source_ref"]["id"]))
                cursor=page["next_after"]
            check(members,ids)
            assert outside not in members
            assert api.request("editor","GET",endpoint.replace(p+"/context",other+"/context"))[0]==404
            assert api.request("viewer","GET",endpoint)[0] in (403,404)
        create(p,"Post-snapshot alias",text)
        check(len(must(api,"editor","GET",endpoint+"?limit=50")["items"]),28)
        req=request("both-fixed",3,[material_ref(ids[0],text),material_ref(ids[-1],text)],"nomatchingterm")
        saved=must(api,"editor","POST",p+"/context-snapshots",req,201)
        fixed=must(api,"editor","GET",p+f"/context-snapshots/{saved['id']}/items")["items"][0]
        check(fixed["group_size"],2)
        check(fixed["content"],text)
        sql(f"DELETE FROM members WHERE project_id={int(p[1:])} AND actor='editor'")
        must(api,"editor","GET",endpoint,expected=403)
        must(api,"owner","PUT",p+"/members",{"member":"editor","role":"editor"},204)
        must(api,"editor","GET",endpoint,expected=403)
        print("PASS legacy shape, G1/G2 alias pagination, digest, conflicting revision, non-representative graph provenance, fixed neighbor version, immutable membership, explicit pins, cross-project access, actor generation and replay")


if __name__=="__main__":
    with tempfile.TemporaryDirectory(prefix="aegis-a1-cases-",dir="/tmp") as folder:
        tmp=Path(folder)
        with database(tmp) as (dsn,sql,_):
            exercise(tmp,dsn,sql)
