"""Fork the same successful tool-intent checkpoint into raw and compacted history arms."""
import argparse
from pathlib import Path
import tempfile

from acceptance import database, service
from agent_local_model import local_server
from core_c1_joint import recording_relay
from core_c1_tokenizer import write_contract
from core_c31 import manifest, project
from core_c3_run import save
from document_feedback import advance, begin, fixture, record, result, seed
from http_fixture import Client, must
from migration_core_c1 import restored_env
from migration_v4 import blob_backup
from research_acceptance import environment


def exercise(a,tmp,dsn,sql,relay):
    binary,env,tokens=environment(tmp,dsn)
    cap=write_contract(tmp/"capacity.json",relay[0],a.server,a.model,reserve=384)
    blobs=tmp/"blob-checkpoint"
    blobs.mkdir(mode=0o700)
    env.update(AEGIS_MODEL_ENDPOINT=relay[0],AEGIS_MODEL_ID="aegis-synthetic",
               AEGIS_MODEL_CAPACITY_FILE=str(cap),AEGIS_BLOB_DIR=str(blobs))
    calls,gate=relay[1:3]
    gate["mode"]="fixture"
    with service(binary,env) as origin:
        api=Client(origin,tokens)
        typed=Client(origin.replace("/v1/projects","/v2/projects"),tokens)
        p=project(api,"Checkpoint for a packing manual")
        m=manifest(api,p,"checkpoint","document-feedback")
        catalogue,initial=seed(api,typed,p,"jade")
        first=begin(api,p,m,initial,catalogue,"checkpoint","feedback")
        original=record(api,p,first,calls,0)
        assert result(original)["handles"]==["h2"]
        cid=first["id"]
        route=f"{p}/conversations/{cid}"
        frozen=must(api,"editor","GET",route)
    bundle=tmp/"checkpoint-bundle"
    backup=blob_backup.backup(dsn,blobs,bundle)
    evidence={}
    for mode in ("original","packed"):
        copy=restored_env(tmp,"checkpoint_"+mode,env,bundle,sql)
        with service(binary,copy) as origin:
            api=Client(origin,tokens)
            assert must(api,"editor","GET",route)==frozen
            records=[]
            for i in (1,2):
                v=None
                if mode=="packed":
                    s=must(api,"editor","POST",route+"/history-summaries",
                           dict(request_key=f"summary-{i}",through_seq=i*2),201)
                    v=s["version"]
                offset=len(calls)
                step=advance(api,p,cid,f"step-{i}",v)
                records.append(record(api,p,step,calls,offset))
            assert result(records[0])=={"action":"read","handles":["h4"]}
            assert "blue wrapper for jade" in result(records[1])["result"]["summary"]
            evidence[mode]=records
    assert result(evidence["original"][1])==result(evidence["packed"][1])
    source_key=lambda row:[(d["id"],d["version"],d["excerpt_sha256"]) for d in row["ledger"]["source_refs"]]
    assert all(source_key(l)==source_key(r) for l,r in zip(evidence["original"],evidence["packed"]))
    return dict(checkpoint=frozen,original_request_sha256=original["wire"]["request_sha256"],input=original,
                backup_objects=len(backup["objects"]),continued=evidence,provider_mode="deterministic fixture")


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    for key in ("server","model","out"):p.add_argument("--"+key,type=Path,required=True)
    a=p.parse_args()
    if a.out.exists():raise SystemExit("Use a new evidence path.")
    with tempfile.TemporaryDirectory(dir="/tmp",prefix="feedback-checkpoint-") as d:
        with database(Path(d)) as (dsn,sql,_),local_server(a.server.resolve(),a.model.resolve()) as native,recording_relay(native,fixture) as relay:
            save(a.out,exercise(a,Path(d),dsn,sql,relay))
    print("PASS original and packed history resume the same persisted checkpoint and produce the same validated read and final result")
