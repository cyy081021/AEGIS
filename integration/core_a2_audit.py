"""Re-score held-out snapshots from original HTTP bytes and the frozen source corpus."""
import argparse
import collections
import gzip
import hashlib
import json
from pathlib import Path

def sha(data):
    return hashlib.sha256(data).hexdigest()

def load_set(folder):
    spec=json.loads((folder/"manifest.json").read_bytes())["blind"]
    def load(field):
        body=(folder/spec[field+"_file"]).read_bytes()
        assert sha(body)==spec[field+"_file_sha256"]
        return json.loads(body)
    return load("corpus"),load("gold")

def audit(folder,rawfile):
    corpus,questions=load_set(folder)
    docs=corpus["documents"]
    def canonical_ref(d):
        return (d["source_id"],d["version"])
    # The isolated loaders insert this project first; graph nodes follow edge endpoint order.
    wire_refs={}
    for project in {q["project"] for q in questions}:
        visible=[d for d in docs if d["project"]==project]
        names={d["source_id"]+"@"+str(d["version"]):canonical_ref(d) for d in visible}
        for i,d in enumerate(visible,1):
            wire_refs[project,"material",str(i)]=canonical_ref(d)
        endpoints=[e[k] for e in corpus["edges"] if e["from"] in names and e["to"] in names for k in ("from","to")]
        for i,name in enumerate(endpoints,1):
            wire_refs[project,"asset",str(i)]=names[name]
    qmap={q["qid"]:q for q in questions}
    source={(d["project"],sha(d["text"].encode())):d for d in docs}
    assert len(source)==len(docs), "expected unique within-project body digests in B2"
    wire=json.loads(gzip.decompress(rawfile.read_bytes()))
    seen=set()
    results=[]
    for row in wire["samples"]:
        key=(row["policy"],row["qid"])
        assert key not in seen
        seen.add(key)
        q=qmap[row["qid"]]
        required={(g["source_id"],g["version"]):g for g in q["gold"]}
        traces=row["http"]
        post=traces[0]
        assert post["method"]=="POST" and post["status"]==201
        assert post["request"]["query"]==q["question"] and post["request"]["source_refs"]==[]
        assert post["request"]["retrieval_policy_version"]==key[0]
        receipt=post["response"]
        ident=str(receipt["id"])
        items=[]
        for t in traces:
            assert sha(t["response_body_utf8"].encode())==t["response_sha256"]
            assert json.loads(t["response_body_utf8"])==t["response"]
            if t["method"]=="GET" and "/items?" in t["path"] and "/sources" not in t["path"]:
                assert t["status"]==200 and f"/context-snapshots/{ident}/items?" in t["path"]
                items.extend(t["response"]["items"])
        ranked,selected,span=set(),set(),set()
        top=set()
        old=False
        family_old=False
        for index,item in enumerate(items,1):
            assert item["rank"]==index
            d=source[q["project"],item["original_sha256"]]
            ref=(d["source_id"],d["version"])
            pin=item["source_ref"]
            assert wire_refs[q["project"],pin["kind"],str(pin["id"])]==ref
            assert (pin["sha256"]==item["original_sha256"] if pin["kind"]=="material" else pin["version"]==1)
            ranked.add(ref)
            if index<=5:
                top.add(ref)
            if item.get("content") is not None:
                a,b=item["range_start"],item["range_end"]
                raw=d["text"].encode()[a:b]
                assert raw==item["content"].encode() and sha(raw)==item["derived_sha256"]
                selected.add(ref)
                family_old |= (not d["active"] and d["family"]==q["family"])
                old |= (not d["active"] and ref not in required)
                if ref in required and any(a<=left<right<=b for left,right in required[ref]["byte_ranges"]):
                    span.add(ref)
        budget=receipt["budget"]
        assert budget["input_tokens"]+budget["output_reserve"]+budget["safety_margin"]<=budget["window"]
        results.append(dict(qid=key[1],policy=key[0],lang=q["language"],direction=q["direction"],
                            units=len(required),at5=len(required.keys()&top),candidate=len(required.keys()&ranked),
                            selected=len(required.keys()&selected),span=len(span),noanswer=int(not required),
                            false_hit=int(not required and bool(selected)),stale=int(bool(required) and old),
                            conflict_coselected=int(bool(required.keys()&selected) and family_old)))
    assert seen=={(p,q) for p in (3,4,5) for q in qmap}
    report={}
    for p in (3,4,5):
        counters=collections.defaultdict(collections.Counter)
        for r in results:
            if p!=r["policy"]:
                continue
            for key in {"all","lang:"+r["lang"],"direction:"+r["direction"]}:
                counters[key].update({v:r[v] for v in ("units","at5","candidate","selected","span","noanswer","false_hit","stale","conflict_coselected")})
                counters[key]["requests"]+=1
        report["G"+str(p-1)]=dict(counters)
    return {"raw_sha256":sha(rawfile.read_bytes()),"http_snapshots":len(results),"groups":report}

if __name__=="__main__":
    parser=argparse.ArgumentParser()
    parser.add_argument("--fixture",type=Path,required=True)
    parser.add_argument("--raw",type=Path,required=True)
    parser.add_argument("--out",type=Path,required=True)
    args=parser.parse_args()
    result=audit(args.fixture,args.raw)
    args.out.write_text(json.dumps(result,indent=2)+"\n")
    print({k:v["all"] for k,v in result["groups"].items()})
