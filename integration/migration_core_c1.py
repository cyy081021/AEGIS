"""Offline R1 -> C1, populated by the archived R1 program. All data are synthetic."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import secrets
import subprocess
import tempfile

from acceptance import ROOT, database, run, service
from core_a_fixtures import grant_scheduler
from core_r1_faults import prepare_run
from core_r1_slices import upload
from http_fixture import Client, must
from migration_core_c0 import build_revision, create_coreb_history
from migration_v4 import blob_backup
from research_acceptance import node, prepare
from runtime_v030 import grant, raw, terminal

R1 = "09edfa8ba3e6b63acf4cfa8e97d151abca4c42e1"


def sha(data):
    return hashlib.sha256(data).hexdigest()


def save(path, data):
    path.write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")


def setup_old(tmp, dsn):
    binary = build_revision(tmp, R1)
    src = tmp / ("src-" + R1)
    exporter = tmp / "exporter"
    run(["go", "build", "-trimpath", "-ldflags=-s -w -buildid=", "-o", exporter,
         "./internal/r1fixture/testdata/a_export_v2.go"], cwd=src, env=dict(os.environ, CGO_ENABLED="0", GOFLAGS=""))
    program = exporter.read_bytes()
    cfg = tmp / "fixtures.json"
    save(cfg, {"a-export-v2": {"path": str(exporter), "sha256": sha(program)}})
    tokens = {a: secrets.token_urlsafe(32) for a in ("owner", "editor", "viewer", "outside")}
    ids = tmp / "ids.json"
    save(ids, {a: sha(t.encode()) for a, t in tokens.items()})
    blobs = tmp / "blobs"
    blobs.mkdir(mode=0o700)
    env = dict(os.environ, AEGIS_DSN=dsn, AEGIS_IDENTITIES=str(ids), AEGIS_ADDR="127.0.0.1:0",
               AEGIS_WORKERS="1", AEGIS_BLOB_DIR=str(blobs), AEGIS_R1_FIXTURES=str(cfg))
    run([binary, "migrate"], env=env)
    with service(binary, env) as url:
        api = Client(url, tokens)
        p, m, doc = prepare(api)
        grant_scheduler(api, p)
        grant(api, p)
        must(api, "owner", "PUT", p + "/research-tool-grants",
             {"tool": "a-export-v2", "actor": "editor", "enabled": True}, 204)
        definition = must(api, "owner", "POST", p + "/workflow-definitions", {
            "contract_version": 2, "key": "local-export", "request_key": "define", "steps": [
                {"key": "pin", "kind": "source.bind@2", "needs": [], "outputs": ["fixed_sources"]}]}, 201)
        pins = [upload(api, p, m, role, name, data) for role, name, data in [
            ("program", "exporter", program),
            ("protocol", "export-protocol", (src/"internal/execution/protocols/export.json").read_bytes()),
            ("test-input", "sample", b'{"records":[{"public_id":"paper","count":7}]}')]]
        rid = prepare_run(api, p, definition, pins, "bind")
        eid = must(api, "editor", "POST", p + "/research-executions", {
            "run_id": str(rid), "tool": "a-export-v2", "request_key": "run", "timeout_ms": 10000}, 202)["id"]
        assert terminal(api, p, eid)["state"] == "succeeded"
        receipt_path = f"{p}/research-executions/{eid}"
        receipt = must(api, "viewer", "GET", receipt_path)
        stdout = next(m for m in receipt["output_members"] if m["role"] == "stdout")
        observation_text = "The local export contains one paper record."
        obs = node(api, p, stdout["artifact_id"], "observation", "export-record", observation_text)
        evidence = dict(evidence_id=receipt["evidence_id"], observation_id=obs["id"], observation_version=1)
        link = must(api, "editor", "POST", p+"/evidence-links", evidence, 201)
        evidence_path = receipt_path+"/output-evidence"
        must(api, "editor", "POST", evidence_path, dict(evidence, output_role="stdout", output_ordinal=0,
             byte_start=0, byte_end=stdout["byte_length"], link_id=link["id"]), 201)
        goal = node(api, p, doc, "goal", "question", "Review the export")
        conclusion = node(api, p, doc, "conclusion", "draft", "The exported count is seven")
        fid = must(api, "editor", "POST", p+"/findings", {"goal_id":goal["id"], "goal_version":1,
                   "conclusion_id":conclusion["id"], "conclusion_version":1},201)["id"]
        finding_path = f"{p}/findings/{fid}"
        history = create_coreb_history(api, p, m)
        originals = {receipt_path:receipt, evidence_path:must(api,"viewer","GET",evidence_path),
                     history["conversation_path"]:history["conversation"], history["invocation_path"]:history["invocation"],
                     finding_path:must(api,"viewer","GET",finding_path)}
        assert originals[finding_path]["status"] == "candidate"
        content = {}
        for item in receipt["input_members"]+receipt["output_members"]:
            path = f"{p}/artifacts/{item['artifact_id']}/versions/{item['artifact_version']}/content"
            assert sha(raw(api,"viewer","GET",path)) == item["sha256"]
            content[path] = item["sha256"]
    return binary, env, tokens, {"project":p,"material":m,"receipt":receipt,"observation":obs["id"],
            "observation_text":observation_text,"finding_path":finding_path,"originals":originals,"content":content}


def readback(binary, env, tokens, data):
    with service(binary, env) as url:
        api = Client(url,tokens)
        for path, expected in data["originals"].items():
            actor = "editor" if ("/invocations/" in path or "/conversations/" in path) else "viewer"
            if path in data.get("denied_paths", []):
                must(api,actor,"GET",path,expected=data["denied_paths"][path])
                continue
            actual = must(api,actor,"GET",path)
            assert actual == expected, (path,actual,expected)
        for path, digest in data["content"].items():
            assert sha(raw(api,"viewer","GET",path)) == digest


def restored_env(tmp, name, env, bundle, sql):
    sql("CREATE DATABASE " + name)
    other = env["AEGIS_DSN"].replace("dbname=postgres","dbname="+name)
    target = tmp / (name+"-blobs")
    blob_backup.restore(other,bundle,target)
    return dict(env, AEGIS_DSN=other,AEGIS_BLOB_DIR=str(target))


def exercise(tmp, dsn, sql, out, native=None):
    old, env, tokens, data = setup_old(tmp,dsn)
    new = tmp / "aegis-c1"
    run(["go","build","-o",new,"./cmd/aegis"],cwd=ROOT)
    assert sql("SELECT version FROM aegis_version") == "9"
    assert sql("SELECT version FROM fixed_context_schema") == "1"
    pre = tmp/"pre"
    before = blob_backup.backup(dsn,Path(env["AEGIS_BLOB_DIR"]),pre)
    readback(old,restored_env(tmp,"c1_pre",env,pre,sql),tokens,data)
    with service(old, env):
        busy = subprocess.run([new,"migrate"],env=env,capture_output=True,text=True,timeout=30)
        assert busy.returncode and "disconnect" in busy.stderr, busy
    sql("""CREATE FUNCTION c1_interrupt() RETURNS event_trigger LANGUAGE plpgsql AS $$
      BEGIN IF EXISTS(SELECT FROM fixed_context_schema WHERE version=2) THEN
        RAISE EXCEPTION 'injected C1 component marker failure'; END IF; END $$;
      CREATE EVENT TRIGGER c1_interrupt ON ddl_command_end WHEN TAG IN ('ALTER TABLE') EXECUTE FUNCTION c1_interrupt()""")
    failure = subprocess.run([new,"migrate"],env=env,capture_output=True,text=True,timeout=60)
    assert failure.returncode and "injected C1 component marker failure" in failure.stderr, failure
    assert sql("SELECT version FROM fixed_context_schema")=="1"
    assert sql("SELECT to_regclass('fixed_context_source_members') IS NULL")=="t"
    sql("DROP EVENT TRIGGER c1_interrupt; DROP FUNCTION c1_interrupt()")
    readback(old,env,tokens,data)
    for _ in range(2):
        run([new,"migrate"],env=env)
    assert sql("SELECT version FROM fixed_context_schema")=="2"
    assert sql("SELECT version FROM aegis_version")=="9"
    old_rejected = {}
    for command in ("migrate","serve"):
        refusal = subprocess.run([old,command],env=env,capture_output=True,text=True,timeout=30)
        assert refusal.returncode and "fixed context schema" in refusal.stderr, refusal
        old_rejected[command]=refusal.stderr.strip()
    readback(new,env,tokens,data)
    if native:
        native(new,env,tokens,data,sql)
    post = tmp/"post"
    after = blob_backup.backup(dsn,Path(env["AEGIS_BLOB_DIR"]),post)
    post_env=restored_env(tmp,"c1_post",env,post,sql)
    readback(new,post_env,tokens,data)
    restored_tables = {}
    for table,order in (("fixed_context_snapshots","id"),("fixed_context_source_members","project_id,snapshot_id,ordinal"),
                        ("fixed_context_invocations","project_id,invocation_id"),("coreb_messages","project_id,conversation_id,seq"),
                        ("coreb_manifests","id"),("coreb_invocations","id"),("research_output_evidence","id")):
        query=f"SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY {order}), '[]') FROM {table} t"
        expected=sql(query)
        actual=run(["psql","-XAt","-v","ON_ERROR_STOP=1",post_env["AEGIS_DSN"],"-c",query]).stdout.strip()
        assert expected == actual, table
        restored_tables[table]={"rows":len(json.loads(expected)),"sha256":sha(expected.encode())}
    # Reject a restored, version-marked database with its membership constraint disabled.
    def restore_sql(query):
        return run(["psql","-XAt","-v","ON_ERROR_STOP=1",post_env["AEGIS_DSN"],"-c",query])
    restore_sql("ALTER TABLE fixed_context_source_members DISABLE TRIGGER validate_fixed_source_member")
    incomplete = {}
    for command in ("serve","migrate"):
        refused=subprocess.run([new,command],env=post_env,capture_output=True,text=True,timeout=15)
        assert refused.returncode and "incomplete C.1" in refused.stderr,refused
        incomplete[command]=refused.stderr.strip()
    restore_sql("ALTER TABLE fixed_context_source_members ENABLE TRIGGER validate_fixed_source_member")
    readback(new,post_env,tokens,data)
    save(out/"migration.json",{"from":R1,"postgres":sql("SHOW server_version"),"base_versions":[9,9],
        "component_versions":[1,2],"live_writer_blocked":busy.stderr.strip(),"ddl_failure":failure.stderr.strip(),
        "old_binary_rejections":old_rejected,"incomplete_component_rejections":incomplete,"paired_restore_observed":[
            {"program":"R1","objects":len(before["objects"])},{"program":"C1","objects":len(after["objects"])}],
        "api_comparisons":{p:sha(json.dumps(v,sort_keys=True).encode()) for p,v in data["originals"].items()},
        "content_sha256":data["content"],"restored_tables":restored_tables,"independent_c1_branch":False})
    print("PASS populated R1 v9; offline fence, late rollback, replay, old writer rejection, exact HTTP and DB/Blob restores")


if __name__ == "__main__":
    parser=argparse.ArgumentParser()
    parser.add_argument("--out",type=Path,required=True)
    out=parser.parse_args().out
    out.mkdir(parents=True,exist_ok=True)
    with tempfile.TemporaryDirectory(dir="/tmp") as name, database(Path(name)) as (dsn,sql,_):
        exercise(Path(name),dsn,sql,out)
