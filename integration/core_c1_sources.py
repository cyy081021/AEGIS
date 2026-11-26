"""Fixed-source v2 through HTTP, using a disposable PostgreSQL and external Blob store."""
import argparse
from concurrent.futures import ThreadPoolExecutor
import hashlib
import json
from pathlib import Path
import tempfile

from acceptance import database, service
from core_a3_encoder_fixture import encoder
from core_c0_joint import DOC_A, QUESTION
from core_r1_slices import upload
from http_fixture import Client, must
from research_acceptance import BODY, environment, node, prepare


def sha(data):
    return hashlib.sha256(data).hexdigest()


def excerpt(kind, ident, data, role, start=0, end=None, representation="original_excerpt"):
    end = len(data) if end is None else end
    return dict(kind=kind, id=str(ident), version=1, role=role, origin="explicit",
                representation=representation, original_sha256=sha(data),
                range=dict(start=start, end=end), excerpt_sha256=sha(data[start:end]))


def exercise(tmp, dsn, sql, embed):
    binary, env, tokens = environment(tmp, dsn)
    blobs = tmp / "blobs"
    blobs.mkdir(mode=0o700)
    env.update(AEGIS_BLOB_DIR=str(blobs), AEGIS_EMBEDDING_URL=embed)
    with service(binary, env) as url:
        api = Client(url, tokens)
        typed = Client(url.replace("/v1/projects", "/v2/projects"), tokens)
        p, m, a = prepare(api)
        q, foreign, _ = prepare(api)
        root = p + "/fixed-context-snapshots"
        first = excerpt("material", m, BODY, "manual")
        label = "复核记录 🟢"
        n = node(api, p, a, "observation", "manual-review", label)
        obs = excerpt("observation", n["id"], label.encode(), "observation")
        first_line = b"ordinary data\n"
        mark = "格式是 UTF-8。\n".encode()
        large = first_line * 90000 + mark
        stored = upload(api, p, m, "source", "large-text", large)
        pin = excerpt("artifact", stored["id"], large, "appendix", len(large) - len(mark))
        payload = dict(contract_version=2, sources=[first, pin, obs], optional_source_roles=["appendix"])

        def freeze(body):
            return must(typed, "editor", "POST", root, body, 201)

        with ThreadPoolExecutor(max_workers=4) as pool:
            results = list(pool.map(freeze, [payload] * 4))
        assert all(x == results[0] for x in results)
        snapshot = results[0]
        path = root + "/" + str(snapshot["id"])
        sources = snapshot["fixed_sources"]
        assert snapshot == must(typed, "editor", "GET", path)
        assert snapshot == must(api, "editor", "GET", path)
        assert [x["content"] for x in sources] == [BODY.decode(), mark.decode(), label]
        assert [x.get("optional", False) for x in sources] == [False, True, False]
        assert sources[1]["original_byte_length"] == len(large)
        assert sources[2]["lineage"] == [dict(kind="artifact", id=str(a), version=1, sha256=sha(BODY),
                                               relation="registered_source", role="source", ordinal=0)]
        assert sql("SELECT count(*) FROM fixed_context_source_members") == "3"
        assert sql("SELECT count(*) FROM audit_events WHERE action='context.freeze'") == "1"
        must(api, "editor", "PUT", f"{p}/graphs/exploration/nodes/{n['id']}",
             dict(revision=1, label="新的记录", artifact_id=a, artifact_version=1))
        assert must(typed, "editor", "GET", path) == snapshot
        must(typed, "viewer", "GET", path, expected=404)
        must(typed, "editor", "GET", path.replace(p + "/", q + "/", 1), expected=404)
        must(typed, "outside", "GET", path, expected=403)

        cases = []
        def denied(name, s, expected, **options):
            record = dict(contract_version=2, sources=[s], **options)
            status, result = typed.request("editor", "POST", root, record)
            assert status == expected, (name, status, result)
            cases.append(dict(case=name, status=status, response=result))

        denied("cross-project source", dict(first, id=str(foreign)), 404)
        denied("missing version", dict(pin, version=99), 404)
        denied("mismatched original", dict(pin, original_sha256="0"*64), 409)
        denied("mismatched excerpt", dict(pin, excerpt_sha256="0"*64), 409)
        denied("split UTF-8 codepoint", dict(obs, range={"start":1, "end":2}), 400)
        denied("absent required coordinate", dict(first, range={"end":1}), 400)
        denied("implicit summary", dict(pin, representation="summary"), 400)
        denied("unproven conversion", dict(pin, representation="converted_text"), 400)
        denied("unrecorded execution output", dict(pin, kind="execution_output"), 400)
        denied("non-observation graph kind",
               dict(obs, id=str(node(api,p,a,"goal","objective","Record")["id"])), 404)
        denied("all sources optional", first, 400, optional_source_roles=["manual"])
        binary_bytes = b"readable header\x00\xff"
        oid = upload(api,p,m,"input","binary",binary_bytes)["id"]
        denied("binary despite readable prefix", excerpt("artifact",oid,binary_bytes,"file",0,8),400)
        metadata = dict(kind="artifact", id=str(oid), version=1, role="file", origin="explicit",
                        representation="metadata", original_sha256=sha(binary_bytes))
        meta = freeze(dict(contract_version=2, sources=[metadata]))["fixed_sources"][0]
        assert all(k not in meta for k in ["content","range","excerpt_sha256"])
        denied("metadata cannot smuggle body", dict(metadata, content="forged"),400)

        # Exercise selected v2 against the deployed G8 receipt; no retrieval ranking changes.
        doc = DOC_A.encode()
        manual = must(api,"editor","POST",p+"/materials",{"name":"Northstar manual","body":DOC_A},201)["id"]
        must(api,"owner","POST",p+"/semantic-index",dict(material_id=manual,family="Northstar",edition="1",language="en",current=True))
        receipt = must(api,"editor","POST",p+"/semantic-searches",dict(query=QUESTION,strategy="g8"),201)
        hit = next(x for x in receipt["items"] if x["selected"] and int(x["material_id"])==int(manual))
        selected = dict(excerpt("material", manual, doc, "selection",hit["range_start"], hit["range_end"]),origin="selected")
        chosen = freeze(dict(contract_version=2,search_id=int(receipt["id"]),sources=[selected]))
        assert chosen["fixed_sources"][0]["content"].encode()==doc[hit["range_start"]:hit["range_end"]]
        denied("unselected material",dict(first,origin="selected"),400,search_id=int(receipt["id"]))
        denied("selected origin without receipt",selected,400)

        # The Blob reader verifies all bytes; corruption outside the pinned span must fail.
        obj = blobs / sha(large)[:2] / (sha(large)+".blob")
        with obj.open("r+b") as f:
            f.seek(0); f.write(b"X")
        status, _ = typed.request("editor","GET",path)
        assert status == 500
        cases.append(dict(case="external blob tampering outside selected bytes",status=status))
        with obj.open("r+b") as f:
            f.seek(0); f.write(large[:1])
        assert must(typed,"editor","GET",path)==snapshot

        sql("DELETE FROM members WHERE project_id="+str(int(p[1:]))+" AND actor='editor'")
        must(typed,"editor","GET",path,expected=403)
        must(api,"owner","PUT",p+"/members",{"member":"editor","role":"editor"},204)
        must(typed,"editor","GET",path,expected=404)
        denied("superseded membership cannot reuse receipt",selected,404,search_id=int(receipt["id"]))
        rebound=freeze(payload)
        assert rebound["id"]!=snapshot["id"] and rebound["digest"]!=snapshot["digest"]
        return dict(snapshot=snapshot, concurrent_ids=[x["id"] for x in results], selected_snapshot=chosen,
                    selected_receipt_id=receipt["id"], binary_metadata=meta, rejected=cases,
                    epoch_after_regrant_snapshot_id=rebound["id"], large_byte_length=len(large))


if __name__=="__main__":
    parser=argparse.ArgumentParser()
    parser.add_argument("--out",required=True,type=Path)
    args=parser.parse_args()
    with tempfile.TemporaryDirectory(dir="/tmp") as name,database(Path(name)) as (dsn,sql,_),encoder() as url:
        result=exercise(Path(name),dsn,sql,url)
    args.out.parent.mkdir(parents=True,exist_ok=True)
    args.out.write_text(json.dumps(result,ensure_ascii=False,indent=2)+"\n",encoding="utf-8")
    print(f"PASS typed materials, disk artifacts, registered observation versions, G8 selection and {len(result['rejected'])} refused inputs/faults")
