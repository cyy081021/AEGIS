"""Upgrade a populated Core-C.0 schema v8 to R1/v9 with paired recovery checks."""
import hashlib
import json
import os
from pathlib import Path
import secrets
import subprocess
import sys
import tarfile
import tempfile

from acceptance import ROOT, database, run, service
from agent_v040 import permission
from core_a3_encoder_fixture import encoder
from core_b_acceptance import wait as wait_conversation
from core_c0_joint import controllable_model
from http_fixture import Client, must
from runtime_v030 import raw

sys.path.insert(0, str(ROOT / "ops"))
import blob_backup

C0 = "39e492dfdaba4f2132880aa32613166e118f85b2"
BODY = ("Northstar controller manual. Supported export format is plain text. "
        "The operator must keep the local recovery checklist with the device. " * 8)
DISTRACTOR = ("Orchid garden ledger. The seed catalog tracks watering cycles and "
              "soil rotation for the greenhouse. " * 8)
QUESTION = "Which export format does the Northstar controller manual support?"
PAYLOAD = b"R1 paired backup blob fixture\n" * 18000


def build_c0(tmp):
    archive=tmp/"c0.tar"
    # Honor explicit Git setup; only bridge a Windows .git pointer when WSL
    # cannot discover it natively. A regular .git directory needs no override.
    git_env=dict(os.environ)
    native=subprocess.run(["git","rev-parse","--git-dir"],cwd=ROOT,env=git_env,capture_output=True,text=True)
    if "GIT_DIR" not in git_env and native.returncode!=0 and (ROOT/".git").is_file():
        marker=(ROOT/".git").read_text(encoding="utf-8").strip().split(": ",1)[1]
        drive,tail=marker[:2],marker[3:]
        gitdir=Path("/mnt")/drive[0].lower()/tail
        git_env["GIT_DIR"]=str(gitdir.parents[1])
        git_env["GIT_WORK_TREE"]=str(ROOT)
    run(["git","archive","-o",archive,C0,"go.mod","go.sum","cmd","internal"],cwd=ROOT,env=git_env)
    src=tmp/"c0-src";src.mkdir()
    with tarfile.open(archive) as bundle: bundle.extractall(src,filter="data")
    binary=tmp/"aegis-c0"
    run(["go","build","-o",binary,"./cmd/aegis"],cwd=src)
    return binary


def check(condition, detail):
    if not condition: raise AssertionError(detail)


def main():
    evidence={"baseline_revision":C0,"starting_base_version":8,"target_base_version":9,
              "c1_baseline":"unavailable","checks":[]}
    with tempfile.TemporaryDirectory(prefix="aegis-migration-r1-") as name, encoder() as embed_url, controllable_model() as (model_url, model_calls, _control, _pause):
        tmp=Path(name); old=build_c0(tmp); new=tmp/"aegis-r1"
        run(["go","build","-o",new,"./cmd/aegis"],cwd=ROOT)
        with database(tmp) as (root_dsn,root_sql,_restart):
            root_sql("CREATE DATABASE r1upgrade")
            dsn=root_dsn.replace("dbname=postgres","dbname=r1upgrade")
            tokens={a:secrets.token_urlsafe(32) for a in ("owner","editor","viewer","outside")}
            identities=tmp/"identities.json"
            identities.write_text(json.dumps({k:hashlib.sha256(v.encode()).hexdigest() for k,v in tokens.items()}))
            blobs=tmp/"blobs";blobs.mkdir(mode=0o700)
            env=dict(os.environ,AEGIS_DSN=dsn,AEGIS_IDENTITIES=str(identities),AEGIS_ADDR="127.0.0.1:0",
                     AEGIS_WORKERS="0",AEGIS_BLOB_DIR=str(blobs),AEGIS_EMBEDDING_URL=embed_url,
                     AEGIS_MODEL_ENDPOINT=model_url,AEGIS_MODEL_ID="r1-c0-fixture",AEGIS_AGENT_FIXTURES="1")
            run([old,"migrate"],env=env)
            with service(old,env) as url:
                api=Client(url,tokens)
                project="/"+str(must(api,"owner","POST","",{"name":"C0 to R1 historical fixture"},201)["id"])
                must(api,"owner","PUT",project+"/members",{"member":"editor","role":"editor"},204)
                must(api,"owner","PUT",project+"/members",{"member":"viewer","role":"viewer"},204)
                body=must(api,"editor","POST",project+"/materials",{"name":"Northstar manual","body":BODY},201)
                mid=body["id"]
                distractor=must(api,"editor","POST",project+"/materials",{"name":"Orchid ledger","body":DISTRACTOR},201)
                for item,family in ((body,"Northstar"),(distractor,"Orchid")):
                    must(api,"owner","POST",project+"/semantic-index",{"material_id":item["id"],"family":family,"edition":"1","language":"en","current":True},200)
                search=must(api,"editor","POST",project+"/semantic-searches",{"query":QUESTION,"strategy":"g8"},201)
                chosen=next(x for x in search["items"] if x["selected"] and int(x["material_id"])==mid)
                raw_body=BODY.encode();start=raw_body.index(b"Supported export format");end=start+len(b"Supported export format is plain text.")
                check(int(chosen["range_start"])<=start<end<=int(chosen["range_end"]),"C0 selected passage does not contain pinned excerpt")
                pin={"material_id":mid,"sha256":chosen["sha256"],"range_start":start,"range_end":end}
                try:
                    snapshot=must(api,"editor","POST",project+"/fixed-context-snapshots",{"search_id":int(search["id"]),"sources":[pin]},201)
                except Exception:
                    print("C0 selected passage:",json.dumps(chosen,sort_keys=True))
                    print("C0 search response:",json.dumps(search,sort_keys=True))
                    print("C0 pin:",json.dumps(pin,sort_keys=True),"body_bytes",len(raw_body))
                    print("content_range_matches",chosen.get("content")==raw_body[int(chosen["range_start"]):int(chosen["range_end"])].decode(),"body_sha",hashlib.sha256(raw_body).hexdigest())
                    print("stored receipt:",subprocess.run(["psql","-XAt","-v","ON_ERROR_STOP=1",dsn,"-c",f"SELECT receipt FROM semantic_searches WHERE project_id={int(project[1:])} AND id={search['id']}"],env=env,text=True,capture_output=True).stdout)
                    raise
                check(must(api,"editor","GET",project+f"/fixed-context-snapshots/{snapshot['id']}")==snapshot,"v8 fixed snapshot readback")
                for capability in ("model.invoke@1","words@1"): permission(api,project,capability,True)
                base=must(api,"owner","GET",project+"/agent-configs/document-review")["config"]
                config=dict(base,provider="local",model="r1-c0-fixture",goal="Identify the supported export format.",system="Use source 1. State the supported format and cite source 1.")
                must(api,"owner","POST",project+"/agent-configs",{"profile":"r1-migration-review","config":config},201)
                manifest=must(api,"owner","POST",project+"/agent-manifests",{"request_key":"r1-publish","profile":"r1-migration-review","version":1},201)
                turn=must(api,"editor","POST",project+"/conversations",{"request_key":"r1-fixed-call","manifest":{"id":manifest["id"],"version":1},"message":"Which export format does source 1 support?","context_snapshot_id":snapshot["id"]},201)
                result=wait_conversation(api,project,turn["id"],1,{"succeeded","invalid_output","refused","unknown","provider_error"})
                invocation_path=project+f"/invocations/{turn['invocation_id']}"
                invocation=must(api,"editor","GET",invocation_path)
                check(len(model_calls)==1,"expected exactly one C0 model request")
                check(hashlib.sha256(invocation["effective_messages_utf8"].encode()).hexdigest()==invocation["input_sha256"],"C0 model input digest mismatch")
                check(invocation["context_snapshot_digest"]==snapshot["digest"],"invocation did not bind fixed snapshot")
                streamed=json.loads(raw(api,"editor","POST",project+f"/artifact-streams?material_id={mid}&name=backup-blob&filename=payload.bin",PAYLOAD))
                blob_path=project+f"/artifacts/{streamed['id']}/versions/1/content"
                legacy_material=must(api,"viewer","GET",project+f"/materials/{mid}")
                legacy_invocation=invocation
                legacy_conversation=result
            q=lambda statement: run(["psql","-XAt","-v","ON_ERROR_STOP=1",dsn,"-c",statement],env=env).stdout.strip()
            check(q("SELECT version FROM aegis_version")=="8","C0 baseline is not schema 8")
            check(q(f"SELECT count(*) FROM fixed_context_snapshots WHERE id={snapshot['id']}")=="1","v8 service did not persist fixed context snapshot")
            check(q("SELECT count(*) FROM artifact_blob_versions WHERE backend='file_sha256'")!="0","C0 blob fixture absent")
            evidence["c0_objects"]={"project_id":int(project[1:]),"material_id":mid,"search_id":search["id"],"snapshot_id":snapshot["id"],"invocation_id":turn["invocation_id"],"conversation_id":turn["id"],"model_input_sha256":invocation["input_sha256"],"fixed_snapshot_digest":snapshot["digest"],"model_calls":len(model_calls)}
            evidence["checks"].append("accepted C0 commit populated a fixed snapshot, completed one synthetic model invocation, and streamed a blob")

            # A live v8 server is not fenced by execution generations; R1 must refuse the upgrade.
            with service(old,env) as url:
                must(Client(url,tokens),"viewer","GET",project+f"/materials/{mid}")
                blocked=subprocess.run([new,"migrate"],env=env,capture_output=True,text=True,timeout=60)
                check(blocked.returncode!=0 and "R1 offline upgrade requires all other database clients to disconnect" in blocked.stderr,
                      ("live v8 writer was not refused",blocked.returncode,blocked.stderr))
            evidence["checks"].append("live v8 client blocked offline v8-to-v9 upgrade")

            # Independently restore the populated pre-upgrade DB/blob pair and read through the old binary.
            pre_bundle=tmp/"pre-upgrade-pair";pre_manifest=blob_backup.backup(dsn,blobs,pre_bundle)
            root_sql("CREATE DATABASE r1pre_restore")
            pre_dsn=root_dsn.replace("dbname=postgres","dbname=r1pre_restore")
            pre_blobs=tmp/"pre-blobs-restored"
            blob_backup.restore(pre_dsn,pre_bundle,pre_blobs)
            pre_env=dict(env,AEGIS_DSN=pre_dsn,AEGIS_BLOB_DIR=str(pre_blobs))
            with service(old,pre_env) as url:
                api=Client(url,tokens)
                check(must(api,"viewer","GET",project+f"/materials/{mid}")==legacy_material,"pre-upgrade material restore")
                check(raw(api,"editor","GET",blob_path)==PAYLOAD,"pre-upgrade blob restore")
                check(must(api,"editor","GET",project+f"/fixed-context-snapshots/{snapshot['id']}")==snapshot,"pre-upgrade snapshot restore")
                check(must(api,"editor","GET",project+f"/invocations/{turn['invocation_id']}")==legacy_invocation,"pre-upgrade invocation restore")
                check(must(api,"editor","GET",project+f"/conversations/{turn['id']}")==legacy_conversation,"pre-upgrade conversation restore")
            evidence["pre_upgrade_blob_objects"]=len(pre_manifest.get("objects",[]))
            evidence["checks"].append("pre-upgrade paired DB/blob restore readable by C0 binary")

            # Late DDL fault proves the R1 schema and base version roll back together.
            q("CREATE FUNCTION r1_interrupt() RETURNS event_trigger LANGUAGE plpgsql AS $$ BEGIN IF to_regclass('research_output_evidence') IS NOT NULL THEN RAISE EXCEPTION 'late R1 migration fixture failure'; END IF; END $$; CREATE EVENT TRIGGER r1_interrupt_ddl ON ddl_command_end EXECUTE FUNCTION r1_interrupt()")
            failed=subprocess.run([new,"migrate"],env=env,capture_output=True,text=True,timeout=60)
            check(failed.returncode!=0 and "late R1 migration fixture failure" in failed.stderr,("late failure did not trigger",failed.returncode,failed.stderr))
            check(q("SELECT version FROM aegis_version")=="8","failed migration advanced base version")
            check(q("SELECT to_regclass('execution_input_members') IS NULL AND to_regclass('research_output_evidence') IS NULL AND to_regclass('research_execution_retests') IS NULL")=="t","late failure left R1 tables behind")
            q("DROP EVENT TRIGGER r1_interrupt_ddl; DROP FUNCTION r1_interrupt()")
            evidence["checks"].append("late R1 DDL failure rolled back all new tables and base version")

            run([new,"migrate"],env=env)
            check(q("SELECT version FROM aegis_version")=="9","successful migration did not set schema 9")
            check(q("SELECT count(*) FROM execution_input_members") == "0" and q("SELECT count(*) FROM execution_output_members")=="0" and q("SELECT count(*) FROM research_output_evidence")=="0" and q("SELECT count(*) FROM research_execution_retests")=="0","migration synthesized historical R1 lineage")
            old_migrate=subprocess.run([old,"migrate"],env=env,capture_output=True,text=True,timeout=30)
            check(old_migrate.returncode!=0,"C0 migrator accepted schema v9")
            old_serve=subprocess.run([old,"serve"],env=env,capture_output=True,text=True,timeout=10)
            check(old_serve.returncode!=0,"C0 service accepted schema v9")
            with service(new,env) as url:
                api=Client(url,tokens)
                check(must(api,"viewer","GET",project+f"/materials/{mid}")==legacy_material,"legacy material HTTP projection changed")
                check(raw(api,"editor","GET",blob_path)==PAYLOAD,"post-upgrade original blob bytes differ")
                check(must(api,"editor","GET",project+f"/fixed-context-snapshots/{snapshot['id']}")==snapshot,"legacy snapshot projection changed")
                check(must(api,"editor","GET",project+f"/invocations/{turn['invocation_id']}")==legacy_invocation,"legacy invocation projection changed")
                check(must(api,"editor","GET",project+f"/conversations/{turn['id']}")==legacy_conversation,"legacy conversation projection changed")
            evidence["checks"].append("schema 9 refuses C0 migrate/serve; no R1 history backfilled; current legacy HTTP reads preserved")

            post_bundle=tmp/"post-upgrade-pair";post_manifest=blob_backup.backup(dsn,blobs,post_bundle)
            root_sql("CREATE DATABASE r1post_restore")
            post_dsn=root_dsn.replace("dbname=postgres","dbname=r1post_restore")
            post_blobs=tmp/"post-blobs-restored"
            blob_backup.restore(post_dsn,post_bundle,post_blobs)
            post_env=dict(env,AEGIS_DSN=post_dsn,AEGIS_BLOB_DIR=str(post_blobs))
            with service(new,post_env) as url:
                api=Client(url,tokens)
                check(must(api,"viewer","GET",project+f"/materials/{mid}")==legacy_material,"post-upgrade material restore")
                check(raw(api,"editor","GET",blob_path)==PAYLOAD,"post-upgrade blob restore")
                check(must(api,"editor","GET",project+f"/fixed-context-snapshots/{snapshot['id']}")==snapshot,"post-upgrade snapshot restore")
                check(must(api,"editor","GET",project+f"/invocations/{turn['invocation_id']}")==legacy_invocation,"post-upgrade invocation restore")
                check(must(api,"editor","GET",project+f"/conversations/{turn['id']}")==legacy_conversation,"post-upgrade conversation restore")
            evidence["post_upgrade_blob_objects"]=len(post_manifest.get("objects",[]))
            evidence["checks"].append("post-upgrade paired DB/blob restore readable by R1 binary")
            evidence["status"]="PASS"
    out=ROOT/"docs/verification/core-r1/migration.json";out.parent.mkdir(parents=True,exist_ok=True)
    out.write_text(json.dumps(evidence,indent=2)+"\n",encoding="utf-8")
    (out.parent/"migration.log").write_text("PASS C0 v8 to R1 v9 upgrade\n"+"\n".join("PASS "+item for item in evidence["checks"])+"\nC1 baseline unavailable\n"+json.dumps(evidence.get("c0_objects",{}),sort_keys=True)+"\n",encoding="utf-8")
    print(json.dumps(evidence,indent=2))


if __name__=="__main__":
    main()
