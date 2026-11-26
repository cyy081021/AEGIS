"""Core-0 format regression, budget threshold and immutable graph provenance on real v6."""
import hashlib
import json
from pathlib import Path
import tempfile
from acceptance import ROOT, database, service
from core_a_fixtures import context_request, material_ref, validate
from http_fixture import Client, must
from research_acceptance import environment, prepare, node
from core_a_acceptance import verify_items

def exercise(tmp,dsn,sql):
    binary,env,tokens=environment(tmp,dsn)
    corpus=json.loads((ROOT/"docs/core/experiments/corpus.v1.json").read_text())
    q=next(x for x in corpus["questions"] if x["id"]=="format")
    with service(binary,env) as base:
        api=Client(base,tokens);p,m,artifact=prepare(api)
        refs=[];expected={}
        for project,key,version,current,title,body in corpus["documents"]:
            if project==corpus["project"] and current and key in ("release","erratum"):
                mid=must(api,"editor","POST",p+"/materials",{"name":title,"body":body},201)["id"]
                refs.append(material_ref(mid,body));expected[mid]=body
        assert len(refs)==2
        base_request=context_request(refs,"strict-wire","format")
        for invalid_id in (1,"001","9223372036854775808","-1"):
            must(api,"editor","POST",p+"/context-snapshots",dict(base_request,source_refs=[dict(refs[0],id=invalid_id)]),400)
        must(api,"editor","POST",p+"/context-snapshots",dict(base_request,request_key="not a visible key"),400)
        def save(request):
            result=must(api,"editor","POST",p+"/context-snapshots",request,201)
            validate("snapshotReceipt",result)
            return result
        receipt=save(context_request(refs,"core0-format",q["question"]))
        selected=verify_items(api,p,receipt["id"],expected)
        assert {v["content"] for v in selected.values() if v["source_ref"] in refs}==set(expected.values())
        assert int(receipt["index_watermark"])>=max(expected)
        print(json.dumps({"case":"core0-format","question":q["question"],"required":refs,"selected_cited_text":[selected[str(mid)]["content"] for mid in expected],"budget":receipt["budget"]},ensure_ascii=False))
        # Exactly pinned IDs, different documents. Total minimum cited passages
        # exceed even the empty-window budget. Rejection must leave no prepared snapshot.
        long=[]
        for i in range(60):
            body=f"Format clause {i} "+("x"*200)
            mid=must(api,"editor","POST",p+"/materials",{"name":f"clause {i}","body":body},201)["id"]
            long.append(material_ref(mid,body))
        request=context_request(long,"all-required","format")
        problem=must(api,"editor","POST",p+"/context-snapshots",request,409)
        assert problem["reason"]=="budget_exceeded",problem
        assert sql("SELECT count(*) FROM context_snapshots WHERE request_key='all-required'")=="0"
        # No explicit references or token hints. A Han phrase occurs deep inside
        # a long body without whitespace. The final excerpt must include that answer.
        text="普通说明很长。" * 390 + "离线导出需要启用字体嵌入。文末。"
        mid=must(api,"editor","POST",p+"/materials",{"name":"构建手册第七版","body":text},201)["id"]
        def entries(req):
            receipt=save(req)
            return must(api,"editor","GET",p+f"/context-snapshots/{receipt['id']}/items")["items"]
        rows=entries(context_request([],"han-bigrams","字体嵌入"))
        hit=next(x for x in rows if x["source_ref"]["id"]==str(mid))
        assert hit["hit_reason"]=="full_text" and "字体嵌入" in hit["content"] and hit["range_start"]>0,hit
        assert text.encode()[hit["range_start"]:hit["range_end"]].decode()==hit["content"]
        rows=entries(context_request([],"exact-name","构建手册第七版"))
        assert rows[0]["hit_reason"]=="exact" and rows[0]["source_ref"]["id"]==str(mid)
        print("PASS exact material name, Chinese bigrams inside unsegmented text, late excerpt and original byte range")
        # Same anchor has different descriptive neighbors at versions 1 and 2.
        anchor=node(api,p,artifact,"component","widget","Widget engine")
        first=node(api,p,artifact,"document","manual-version-one","Old manual")
        second=node(api,p,artifact,"document","manual-version-two","Updated manual")
        def edge(version,doc):
            must(api,"editor","POST",p+f"/graphs/asset/nodes/{anchor['id']}/edges",{"from_version":version,"to_node_id":doc["id"],"to_version":1,"kind":"documents"},201)
        edge(1,first)
        must(api,"editor","PUT",p+f"/graphs/asset/nodes/{anchor['id']}",{"revision":1,"label":"Widget engine updated","artifact_id":artifact,"artifact_version":1})
        edge(2,second)
        for version,doc,forbidden in ((1,first,second),(2,second,first)):
            pin={"kind":"asset","version":version,"id":str(anchor["id"])}
            receipt=save(context_request([pin],"graph-"+str(version),"unmatched_token"))
            rows=must(api,"editor","GET",p+f"/context-snapshots/{receipt['id']}/items")["items"]
            edges=[r for r in rows if r["hit_reason"]=="relationship"]
            assert any(r["source_ref"]["id"]==str(doc["id"]) for r in edges),rows
            assert not any(r["source_ref"]["id"]==str(forbidden["id"]) for r in edges),rows
        print("PASS fixed graph v1/v2 edges independently; over-budget mandatory set rejected explicitly")

if __name__=="__main__":
    with tempfile.TemporaryDirectory(prefix="aegis-context-",dir="/tmp") as folder:
        tmp=Path(folder)
        with database(tmp) as (dsn,sql,_):exercise(tmp,dsn,sql)
