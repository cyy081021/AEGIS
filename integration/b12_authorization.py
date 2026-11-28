"""AUD-008 non-tool grant and exact legacy startup on a disposable Schema v12."""
import argparse
import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory

from acceptance import ROOT, database, run, service
from b12_reference_baseline import save
from core_r1_faults import Service
from http_fixture import Client, must
from research_acceptance import environment, prepare

BASE = "d7c7727b7449bb8e860c7133ea5a8710d6bc7340"
KEY = "skill.reference.model-use@1"


def build_old(tmp):
    legacy = tmp/"legacy"
    legacy.mkdir()
    archive = tmp/"source.tar"
    run(["git","archive","--format=tar","--output",archive,BASE,"cmd","internal","go.mod","go.sum"], cwd=ROOT)
    run(["tar","-xf",archive,"-C",legacy])
    binary = tmp/"old-aegis"
    run(["go","build","-o",binary,"./cmd/aegis"], cwd=legacy)
    return binary


def grant_cases(api):
    p, _, _ = prepare(api)
    path = p+"/agent-capability-grants"
    registry = must(api,"owner","GET",p+"/agent-capabilities")["capabilities"]
    policy = next(item for item in registry if item["key"] == KEY)
    assert policy["health_probe"] == {"kind":"authorization_policy"} and policy["dependencies"] == []
    assert policy["schema"]["maxProperties"] == 0 and policy["output_schema"] == {"type":"null"}
    for actor in ("owner","editor"):
        assert all(g["key"] != KEY for g in must(api,actor,"GET",path)["grants"])
    for key in ("words@1","lines@1","model.invoke@1"):
        must(api,"owner","PUT",path,dict(actor="editor",key=key,enabled=True),204)
    assert all(g["key"] != KEY for g in must(api,"editor","GET",path)["grants"])
    request = dict(actor="editor",key=KEY,enabled=True)
    refused = must(api,"editor","PUT",path,request,403)
    outside = must(api,"outside","PUT",path,request,403)
    must(api,"owner","PUT",path,request,204)
    granted = next(g for g in must(api,"editor","GET",path)["grants"] if g["key"] == KEY)
    must(api,"owner","PUT",path,dict(request,enabled=False),204)
    revoked = next(g for g in must(api,"editor","GET",path)["grants"] if g["key"] == KEY)
    must(api,"owner","PUT",path,request,204)
    renewed = next(g for g in must(api,"editor","GET",path)["grants"] if g["key"] == KEY)
    assert granted["enabled"] and not revoked["enabled"] and renewed["enabled"]
    assert (granted["generation"],revoked["generation"],renewed["generation"]) == (1,2,3)
    return p, dict(definition=policy, editor_self_grant_denied=refused, outside_denied=outside,
                   grants=[granted,revoked,renewed], preexisting_grants_do_not_enable=True)


def observe_old_start(old, env, tokens, path, sql):
    before = tuple(sql(query) for query in ("SELECT count(*) FROM audit_events", "SELECT count(*) FROM coreb_invocations"))
    app = Service(old, env)
    data = dict(base_commit=BASE, queued_signature_invocation=False)
    try:
        try:
            base = app.start()
        except RuntimeError as exc:
            data.update(listening=False, start_error=str(exc))
        else:
            data["listening"] = True
            code, reply = Client(base, tokens).request("owner", "GET", path+"/agent-capabilities")
            data.update(registry_http=code, registry_response=reply)
    finally:
        app.kill()
    after = tuple(sql(query) for query in ("SELECT count(*) FROM audit_events", "SELECT count(*) FROM coreb_invocations"))
    assert before == after
    data["business_counts_unchanged"] = True
    return data


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out",type=Path,required=True)
    args = parser.parse_args()
    args.out.mkdir(parents=True,exist_ok=False)
    with TemporaryDirectory(prefix="b12-grant-",dir="/tmp") as folder:
        tmp = Path(folder)
        old = build_old(tmp)
        fixture = tmp/"fixture-aegis"
        run(["go","build","-tags","aegis_b12_fixture","-o",fixture,"./cmd/aegis"],cwd=ROOT)
        with database(tmp) as (dsn, sql, _):
            _, env, tokens = environment(tmp, dsn, fixture)
            assert sql("SELECT version FROM aegis_version") == "12"
            for key in ("OPENAI_API_KEY","DEEPSEEK_API_KEY","AEGIS_CLOUD_PROVIDER_FILE","AEGIS_MODEL_ID",
                        "AEGIS_MODEL_ENDPOINT","AEGIS_MODEL_CAPACITY_FILE"):
                env.pop(key, None)
            env.update(AEGIS_BLOB_DIR=str(tmp/"blob"),AEGIS_WORKERS="0")
            with service(fixture,env) as base:
                project, evidence = grant_cases(Client(base,tokens))
            save(args.out,"authorization",dict(schema=12,**evidence))
            outcome = observe_old_start(old,env,tokens,project,sql)
            save(args.out,"v04-registry-only",outcome)
            print("PASS isolated non-tool grant lifecycle")
            print("V04 registry-only candidate:", "INSUFFICIENT (old service starts)" if outcome["listening"] else "startup blocked")


if __name__ == "__main__":
    main()
