
"""Verify upgraded v2 fixed-input Workflow history from the exact v11 baseline."""
import argparse
import hashlib
import json
from pathlib import Path
from tempfile import TemporaryDirectory

from acceptance import ROOT, database, run
from core_a_fixtures import grant_scheduler
from core_r1_faults import Service
from http_fixture import Client, must
from research_acceptance import BODY, environment, prepare
from track_c01 import watch


def exercise(tmp, old, dsn, sql):
    binary = tmp / "schema12"
    run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=ROOT)
    _, env, tokens = environment(tmp, dsn, old)
    env = {key: value for key, value in env.items() if not (key.endswith("_API_KEY") or key.startswith("AEGIS_"))
           or key in ("AEGIS_DSN", "AEGIS_ADDR", "AEGIS_IDENTITIES")}
    blobs = tmp / "history-blobs"
    blobs.mkdir(mode=0o700)
    env.update(AEGIS_WORKERS="2", AEGIS_BLOB_DIR=str(blobs))
    assert sql("SELECT version FROM aegis_version") == "11"
    app = Service(old, env)
    try:
        api = Client(app.start(), tokens)
        p, _, art = prepare(api)
        grant_scheduler(api, p)
        manifest = must(api, "owner", "POST", p + "/agent-manifests",
                        dict(request_key="historical-manifest", profile="document-review", version=1), 201)
        binding = dict(kind="artifact", role="manual", id=str(art), version=1,
                       sha256=hashlib.sha256(BODY).hexdigest())
        d = must(api, "owner", "POST", p + "/workflow-definitions", dict(
            contract_version=2, key="legacy-source-binding", request_key="legacy-v2",
            steps=[dict(key="bind", kind="source.bind@2", needs=[], outputs=["fixed_sources"])]), 201)
        start = must(api, "editor", "POST", p + "/workflow-runs", dict(
            contract_version=2, definition_id=d["id"], version=d["version"],
            request_key="legacy-start", input_bindings=[binding]), 202)
        route = p + "/workflow-runs/" + start["id"]
        finished = watch(api, route, {"succeeded"})
        def_path = f"{p}/workflow-definitions/{d['id']}/versions/{d['version']}"
        baseline = {
            route: finished,
            route+"/steps": must(api, "viewer", "GET", route+"/steps"),
            def_path: must(api, "viewer", "GET", def_path),
            p+f"/agent-manifests/{manifest['id']}": manifest,
        }
    finally:
        app.kill()
    run([binary, "migrate"], env=env)
    assert sql("SELECT version FROM aegis_version") == "12"
    app = Service(binary, env)
    try:
        api = Client(app.start(), tokens)
        after = {uri: must(api, "viewer", "GET", uri) for uri in baseline}
        for uri in baseline:
            if uri == def_path:
                assert after[uri]["contract_version"] == 2
                assert {k: after[uri][k] for k in baseline[uri]} == baseline[uri]
            else:
                assert after[uri] == baseline[uri], uri
        no_repeat = sql("SELECT count(*) FROM coreb_invocations")
        assert no_repeat == "0"
    finally:
        app.kill()
    return {"before_schema":11, "after_schema":12, "before":baseline,"after":after,"additional_invocations":int(no_repeat)}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--baseline", type=Path, required=True)
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    with TemporaryDirectory(prefix="track-c02-legacy-v2-", dir="/tmp") as folder:
        tmp=Path(folder)
        with database(tmp) as (dsn,sql,_):
            evidence=exercise(tmp,args.baseline.resolve(),dsn,sql)
    args.out.write_text(json.dumps(evidence,indent=2)+"\n",encoding="utf-8")
    print("PASS v11-written Workflow v2 into v12, fixed members and historical checkpoint unchanged")


if __name__=="__main__":
    main()
