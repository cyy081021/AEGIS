"""B07 HTTP acceptance on real PostgreSQL, using only synthetic documentation."""
import argparse
import base64
import hashlib
import json
from pathlib import Path
import shutil
import subprocess
from tempfile import TemporaryDirectory
import time

from acceptance import ROOT, database, run, service
from http_fixture import Client, must
from migration_v4 import blob_backup
from research_acceptance import environment, prepare
from runtime_v030 import raw

SKILLS = (
    b"---\nname: ordinary-document-guide\n---\nRead the document title and cite the edition.\n",
    b"---\nname: ordinary-document-guide\n---\nRead the title, edition and applicable date.\n",
)


def sha(body):
    return hashlib.sha256(body).hexdigest()


def ref(kind, key, version=1, **extra):
    return dict(kind=kind, key=key, version=version, **extra)


def setup_signer(tmp, name):
    private = tmp / (name + ".pem")
    run(["openssl", "genpkey", "-algorithm", "ED25519", "-out", private])
    der = subprocess.check_output(["openssl", "pkey", "-in", private, "-pubout", "-outform", "DER"])
    assert der[:12].hex() == "302a300506032b6570032100"
    return private, base64.b64encode(der[12:]).decode()


def signed(tmp, private, p, artifact_id, artifact_version, body, key_id, **overrides):
    statement = dict(project_id=int(p[1:]), logical_id="ordinary-document-guide", version=f"{artifact_version}.0.0",
                     media_type="text/markdown", artifact_id=int(artifact_id), artifact_version=artifact_version,
                     sha256=sha(body), byte_length=len(body), key_id=key_id)
    statement.update(overrides)
    wire = tmp / "statement.bin"
    wire.write_bytes(b"AEGIS-SKILL-RELEASE\x00v1\x00" +
                     json.dumps(statement, separators=(",", ":")).encode())
    sig = subprocess.check_output(["openssl", "pkeyutl", "-sign", "-inkey", private, "-rawin", "-in", wire])
    return dict(statement, signature_base64=base64.b64encode(sig).decode())


def version_path(p, key, version=1):
    return f"{p}/capability-releases/{key}/versions/{version}"


def publish_release(api, p, key, version=1, **rules):
    return must(api, "owner", "POST", p + "/capability-releases",
                dict(key=key, version=version, description=f"{key} ordinary documentation release", **rules), 201)


def change(api, p, key, revision, state, expected=200, version=1):
    return must(api, "owner", "PUT", version_path(p, key, version) + "/state",
                dict(revision=revision, state=state, reason="Synthetic release lifecycle test"), expected)


def component(api, p, kind, key, value, revision=0, **rules):
    return must(api, "owner", "PUT", f"{p}/agent-configs/components/{kind}/{key}",
                dict(value=value, revision=revision, assembly_rules=rules))


def profile(api, p, cfg, name, components=None, assembly=True):
    config = dict(cfg)
    if assembly:
        config.update(assembly_version=1, components=components or {})
    return must(api, "owner", "POST", p + "/agent-configs", dict(profile=name, config=config), 201)


def manifest(api, p, name, key=None, expected=201):
    return must(api, "owner", "POST", p + "/agent-manifests",
                dict(profile=name, version=1, request_key=key or name), expected)


def assembly(api, p, mid, actor="viewer", expected=200):
    return must(api, actor, "GET", f"{p}/agent-manifests/{mid}/assembly", expected=expected)


def grant(api, p, key, expected=204):
    return must(api, "owner", "PUT", p + "/agent-capability-grants",
                dict(actor="owner", key=key, enabled=True), expected)


def wait_invocation(api, p, turn):
    for _ in range(100):
        row = must(api, "owner", "GET", p + f"/invocations/{turn['invocation_id']}")
        if row["state"] not in ("accepted", "running"):
            return row
        time.sleep(0.02)
    raise AssertionError("local deterministic invocation failed to finish")


def start(api, p, mat, manifest_row, key, expected=201):
    return must(api, "owner", "POST", p + "/conversations",
                dict(request_key=key, manifest={"id":manifest_row["id"],"version":1},
                     message="Which edition is cited in this documentation?",
                     refs=[dict(kind="material",id=mat)]), expected)


def core_fixture(api, p, cfg, exercise=True):
    publish_release(api, p, "documentation-guide")
    change(api, p, "documentation-guide", 1, "enabled")
    publish_release(api, p, "words", requires=[ref("capability-release", "documentation-guide")])
    words = change(api, p, "words", 1, "enabled")
    assert {n["key"] for n in words["resolved"]} == {"documentation-guide", "words"}
    if exercise:
        assert must(api, "owner", "GET", version_path(p,"words"))["authorization"] == "not_granted"
    component(api, p, "domain", "manual", "ordinary-documentation")
    result = []
    for name in (("reader","explainer","reviewer") if exercise else ("reader",)):
        role_key = "shared-" + name
        component(api, p, "role", role_key, "document-" + name,
                  requires=[ref("domain","manual"), ref("capability-release","documentation-guide"),
                            ref("goal","future-optional",optional=True)])
        component(api, p, "goal", name, f"Document {name} relies on the fixed edition.")
        profile(api, p, cfg, name, {"role":dict(key=role_key,version=1), "goal":dict(key=name,version=1)})
        result.append(manifest(api, p, name))
    return result


def skills_fixture(api, p, mat, tmp):
    path = p + "/skill-releases"
    trust = p + "/skill-trust-keys"
    first_key = setup_signer(tmp, "publisher-one")
    second_key = setup_signer(tmp, "publisher-two")
    old_id = "publisher-one"
    new_id = "publisher-two"
    must(api, "editor", "POST", trust, dict(key_id=old_id, public_key_base64=first_key[1]), 403)
    must(api, "owner", "POST", trust, dict(key_id=old_id, public_key_base64=first_key[1]), 201)

    artifact = json.loads(raw(api, "owner", "POST",
                         f"{p}/artifact-streams?material_id={mat}&name=document-guide&filename=skill.md",SKILLS[0]))
    art_id = artifact["id"]
    raw(api,"owner","POST",p+f"/artifacts/{art_id}/streams?expected_revision=1&filename=skill.md",SKILLS[1])
    first = signed(tmp, first_key[0],p,art_id,1,SKILLS[0],old_id)
    second = signed(tmp, second_key[0],p,art_id,2,SKILLS[1],new_id)
    must(api,"owner","POST",path,dict(first,sha256="0"*64),400)
    signature_error = must(api,"owner","POST",path,dict(first,logical_id="substituted-guide"),400)
    assert signature_error["reason"]=="skill_signature_invalid"
    must(api,"owner","POST",path,second,404)
    first_release = must(api,"owner","POST",path,first,201)
    current_first = f"{path}/{first_release['id']}"
    assert base64.b64decode(must(api,"viewer","GET",current_first)["content_base64"])==SKILLS[0]
    must(api,"owner","POST",trust,dict(key_id=new_id,public_key_base64=second_key[1]),201)
    must(api,"owner","POST",trust+f"/{old_id}/retire",dict(revision=1,reason="Rotate publisher"),204)
    assert must(api,"viewer","GET",current_first)["key_state"]=="retired"
    old_again = signed(tmp, first_key[0],p,art_id,2,SKILLS[1],old_id,version="3.0.0")
    must(api,"owner","POST",path,old_again,409)
    second_release = must(api,"owner","POST",path,second,201)
    current_second = f"{path}/{second_release['id']}"
    must(api,"owner","POST",trust+f"/{old_id}/revoke",dict(revision=2,reason="Synthetic compromise"),204)
    must(api,"viewer","GET",current_first,expected=409)
    must(api,"owner","POST",current_second+"/withdraw",dict(revision=1,reason="Superseded"),204)
    must(api,"viewer","GET",current_second,expected=409)
    must(api,"outside","GET",current_second+"?history=1",expected=403)
    historical = {}
    for url, content in zip((current_first,current_second),SKILLS):
        data = must(api,"viewer","GET",url+"?history=1")
        assert data["verification"] == "signature_verified" and not data["available_for_use"]
        assert base64.b64decode(data["content_base64"])==content
        assert data["release"]["sha256"]==sha(content)
        historical[url+"?history=1"]=data
    return historical


def acceptance(tmp, dsn, sql, baseline, target_schema):
    _, settings, tokens = environment(tmp, dsn, baseline)
    for name in ("OPENAI_API_KEY","DEEPSEEK_API_KEY","AEGIS_CLOUD_PROVIDER_FILE","AEGIS_MODEL_ENDPOINT","AEGIS_MODEL_ID",
                 "AEGIS_MODEL_CAPACITY_FILE"):
        settings.pop(name, None)
    blobs = tmp / "blobs"
    blobs.mkdir(mode=0o700)
    settings.update(AEGIS_BLOB_DIR=str(blobs), AEGIS_SKILL_TRUST_ADMINS="owner", AEGIS_AGENT_FIXTURES="1")
    binary = tmp / "b07"
    run(["go","build","-o",binary,"./cmd/aegis"],cwd=ROOT)
    assert sql("SELECT version FROM aegis_version")=="9"
    with service(baseline,settings) as base:
        api = Client(base,tokens)
        p,mat,_ = prepare(api)
        cfg = must(api,"owner","GET",p+"/agent-configs/document-review")["config"]
        old = manifest(api,p,"document-review")
        pre_blob = b"Schema nine documentation.\n"
        pre = json.loads(raw(api,"owner","POST",f"{p}/artifact-streams?material_id={mat}&name=old&filename=old.txt",pre_blob))
        refused = subprocess.run([binary,"migrate"],env=settings,capture_output=True,text=True)
        assert refused.returncode!=0 and "offline schema upgrade" in refused.stderr
    v9_bundle = tmp / "pre-upgrade-bundle"
    pre_pair = blob_backup.backup(dsn,blobs,v9_bundle)
    sql("CREATE DATABASE b07_schema9_restore")
    v9_dsn = dsn.replace("dbname=postgres","dbname=b07_schema9_restore")
    v9_store = tmp / "pre-upgrade-restore"
    assert pre_pair["schema"]==9 and blob_backup.restore(v9_dsn,v9_bundle,v9_store)==pre_pair
    with service(baseline,dict(settings,AEGIS_DSN=v9_dsn,AEGIS_BLOB_DIR=str(v9_store))) as base:
        api=Client(base,tokens)
        assert must(api,"viewer","GET",p+f"/agent-manifests/{old['id']}")==old
        assert raw(api,"viewer","GET",p+f"/artifacts/{pre['id']}/versions/1/content")==pre_blob
    sql("CREATE TABLE skill_releases (conflict integer)")
    failed = subprocess.run([binary,"migrate"],env=settings,capture_output=True,text=True)
    assert failed.returncode!=0 and "already exists" in failed.stderr
    assert sql("SELECT version FROM aegis_version")=="9"
    assert sql("SELECT to_regclass('agent_capability_releases') IS NULL")=="t"
    sql("DROP TABLE skill_releases")
    run([binary,"migrate"],env=settings)
    assert sql("SELECT version FROM aegis_version")==str(target_schema)
    old_server = subprocess.run([baseline,"serve"],env=settings,capture_output=True,text=True,timeout=10)
    assert old_server.returncode!=0 and f"unsupported AEGIS schema version {target_schema}" in old_server.stderr
    result = dict(migration={"from":9,"to":target_schema,"live_v9_refused":True,"ddl_failure_rolled_back":True,
                            "old_binary_rejected_new_schema":True,"pre_upgrade_pair_sha256":pre_pair["db_sha256"]})
    with service(binary,settings) as base:
        api=Client(base,tokens)
        assert must(api,"viewer","GET",p+f"/agent-manifests/{old['id']}")==old
        assert assembly(api,p,old["id"])["reconstruction"]=="legacy"
        assert raw(api,"viewer","GET",p+f"/artifacts/{pre['id']}/versions/1/content")==pre_blob
        manifests = core_fixture(api,p,cfg)
        one=manifests[0]
        assert {m["effective"]["role"] for m in manifests} == {"document-reader","document-explainer","document-reviewer"}
        for row in manifests:
            assert assembly(api,p,row["id"])["reconstruction"]=="verified"
        component(api,p,"goal","future-optional","New optional edition notes.")
        component(api,p,"domain","manual","new-domains",revision=1)
        assert assembly(api,p,one["id"])["manifest"]==one
        assembly(api,p,one["id"],actor="outside",expected=403)
        component(api,p,"goal","cycle-a","Cycle A",requires=[ref("goal","cycle-b")])
        component(api,p,"goal","cycle-b","Cycle B",requires=[ref("goal","cycle-a")])
        profile(api,p,cfg,"cycle",{"goal":dict(key="cycle-a",version=1)})
        assert manifest(api,p,"cycle",expected=409)["reason"]=="component_dependency_cycle"
        component(api,p,"goal","requires-v2","Only edition 2",requires=[ref("domain","manual",2)])
        profile(api,p,cfg,"bad-version",{"goal":dict(key="requires-v2",version=1),"domain":dict(key="manual",version=1)})
        assert manifest(api,p,"bad-version",expected=409)["reason"]=="component_version_incompatible"
        profile(api,p,dict(cfg,components={"role":dict(key="shared-reviewer",version=1)}),"bypass",assembly=False)
        assert manifest(api,p,"bypass",expected=409)["reason"]=="component_assembly_required"

        publish_release(api,p,"conflict",requires=[ref("capability-release","documentation-guide")],
                        conflicts=[ref("capability-release","documentation-guide")])
        assert change(api,p,"conflict",1,"enabled",409)["reason"]=="component_dependency_conflict"
        publish_release(api,p,"cycle-a",requires=[ref("capability-release","cycle-b")])
        publish_release(api,p,"cycle-b",requires=[ref("capability-release","cycle-a")])
        assert change(api,p,"cycle-a",1,"enabled",409)["reason"]=="component_dependency_cycle"
        publish_release(api,p,"documentation-guide",version=2)
        assert must(api,"viewer","GET",version_path(p,"documentation-guide",2))["release"]["state"]=="published"
        assert must(api,"viewer","GET",p+"/capability-releases/documentation-guide")["release"]["version"]==2
        grant(api,p,"model.invoke@1")
        start(api,p,mat,one,"grant-missing",403)
        grant(api,p,"words@1")
        turn=wait_invocation(api,p,start(api,p,mat,one,"doc-1"))
        assert turn["state"]=="succeeded"
        for row in manifests[1:]:
            assert wait_invocation(api,p,start(api,p,mat,row,row["profile"]+"-invoke"))["state"]=="succeeded"
        audit_sql = """ALTER TABLE audit_events ADD CONSTRAINT b07_force_rollback
            CHECK(action <> 'agent_capability.release.disabled') NOT VALID"""
        sql(audit_sql)
        assert change(api,p,"documentation-guide",2,"disabled",400)["code"]=="invalid_request"
        assert must(api,"owner","GET",version_path(p,"words"))["authorization"]=="granted"
        sql("ALTER TABLE audit_events DROP CONSTRAINT b07_force_rollback")
        change(api,p,"documentation-guide",2,"disabled")
        assert assembly(api,p,one["id"])["configuration"]=="blocked"
        start(api,p,mat,one,"dependency-disabled",403)
        change(api,p,"documentation-guide",3,"enabled")
        assert must(api,"owner","GET",version_path(p,"words"))["authorization"]=="not_granted"
        start(api,p,mat,one,"grant-inactive-after-enable",403)
        grant(api,p,"words@1")
        assert wait_invocation(api,p,start(api,p,mat,one,"doc-2"))["state"]=="succeeded"
        change(api,p,"documentation-guide",4,"withdrawn")
        change(api,p,"documentation-guide",5,"enabled",409)
        baseline_view = assembly(api,p,one["id"])
        assert baseline_view["reconstruction"]=="verified" and baseline_view["configuration"]=="blocked"
        lifecycle = must(api,"viewer","GET",version_path(p,"documentation-guide"))
        assert [row["state"] for row in lifecycle["events"]]==["published","enabled","disabled","enabled","withdrawn"]
        assert len(must(api,"viewer","GET",p+"/capability-releases?limit=2")["items"])==2
        history=skills_fixture(api,p,mat,tmp)
        result.update(manifest=baseline_view, lifecycle=lifecycle, skills=history, prior_invocation_state=turn["state"])

    bundle = tmp / "bundle"
    backup = blob_backup.backup(dsn,blobs,bundle)
    assert len(backup["objects"])>=3
    sql("CREATE DATABASE b07_independent")
    target = dsn.replace("dbname=postgres","dbname=b07_independent")
    restored = tmp / "restored-blobs"
    assert blob_backup.restore(target,bundle,restored)==backup
    restored_settings=dict(settings,AEGIS_DSN=target,AEGIS_BLOB_DIR=str(restored))
    before=blob_backup.once(target,"SELECT count(*) FROM coreb_invocations")
    with service(binary,restored_settings) as base:
        api=Client(base,tokens)
        assert assembly(api,p,one["id"])==baseline_view
        for url, value in history.items():
            assert must(api,"viewer","GET",url)==value
        bad = next(iter(history))
        digest=history[bad]["release"]["sha256"]
        source=restored/digest[:2]/(digest+".blob")
        original=source.read_bytes()
        source.write_bytes(bytes([original[0]^1])+original[1:])
        try:
            code,_=api.request("viewer","GET",bad)
            assert code>=400
        finally:
            source.write_bytes(original)
        assert must(api,"viewer","GET",bad)==history[bad]
    assert blob_backup.once(target,"SELECT count(*) FROM coreb_invocations")==before

    # The affected restore path refuses a malformed manifest before publication.
    def corrupt_manifest(folder):
        (folder/"manifest.json").write_text(json.dumps(dict(backup,schema=999)),encoding="utf-8")

    result["restore"]={"objects":len(backup["objects"]),"db_sha256":backup["db_sha256"],
                       "invocations_unchanged":True,"corrupt_blob_read_rejected":True}
    broken=tmp/"bad-bundle"
    shutil.copytree(bundle,broken)
    corrupt_manifest(broken)
    sql("CREATE DATABASE b07_rejected")
    rejected_dsn=dsn.replace("dbname=postgres","dbname=b07_rejected")
    rejected_target=tmp/"rejected-blobs"
    try:
        blob_backup.restore(rejected_dsn,broken,rejected_target)
    except (ValueError,RuntimeError) as exc:
        result["restore"]["bad_manifest_error"]=str(exc)
    else:
        raise AssertionError("invalid backup manifest was published")
    assert not rejected_target.exists()
    assert blob_backup.once(rejected_dsn,"SELECT to_regclass('aegis_version') IS NULL")=="t"
    return result


def main():
    parser=argparse.ArgumentParser()
    parser.add_argument("--baseline",type=Path,required=True)
    parser.add_argument("--out",type=Path,required=True)
    parser.add_argument("--target-schema",type=int,default=10)
    args=parser.parse_args()
    with TemporaryDirectory(prefix="aegis-b07-",dir="/tmp") as folder:
        tmp=Path(folder)
        with database(tmp) as (dsn,sql,_):
            result=acceptance(tmp,dsn,sql,args.baseline.resolve(),args.target_schema)
    args.out.write_text(json.dumps(result,ensure_ascii=False,indent=2)+"\n",encoding="utf-8")
    print(f"PASS B07 v9-to-v{args.target_schema} migration, real database, factory, lifecycle, signed skills and independent paired restore")


if __name__=="__main__":
    main()
