"""A fixture authorization must follow the tool declaration, not only its bytes.

This exercises the real HTTP surface and a real PostgreSQL:
  * a grant issued under the matching declaration authorises a new run,
  * a historic program-only grant (declaration_digest NULL) does not,
  * re-issuing the grant advances its generation and authorises again,
  * changing the declaration while the program bytes stay identical denies,
  * restoring the declaration makes the original grant authoritative again.

No model is configured: every accepted run stays at its first state and no tool
starts, so the assertions only concern authorisation.
"""
import argparse
import json
from pathlib import Path
from tempfile import TemporaryDirectory

from acceptance import database, service
from counter_research_b04 import TOOLS, install, prepare_check
from http_fixture import Client, must

# This matrix only observes authorisation. It must not reach any provider, so it
# registers a local deployment whose endpoint is a closed loopback port and
# whose capacity contract pins a throwaway file. Every dispatch attempt therefore
# fails on this host, and no request can leave the machine.
import hashlib

MODEL_ID = "aegis-synthetic"
DEAD_ENDPOINT = "http://127.0.0.1:9/v1/chat/completions"


def fake_deployment(tmp):
    model = tmp / "model.bin"
    model.write_bytes(b"aegis-fixture-weights" * 64)
    contract = {
        "version": "llama.cpp-text-chat@1",
        "model": MODEL_ID,
        "model_path": str(model),
        "model_sha256": hashlib.sha256(model.read_bytes()).hexdigest(),
        "template_sha256": "0" * 64,
        "build_info": "b0-fixture",
        "context_window": 8192,
        "output_reserve": 512,
        "safety_margin": 0,
    }
    path = tmp / "capacity.json"
    path.write_text(json.dumps(contract), encoding="utf-8")
    return path


def project_id(route):
    return int(route.rsplit("/", 1)[-1])


def grant_all(api, project):
    for tool in TOOLS:
        must(api, "owner", "PUT", project + "/research-tool-grants",
             {"tool": tool, "actor": "editor", "enabled": True}, 204)


def start(api, project, plan, key):
    status, body = api.request("editor", "POST", project + "/research-checks", dict(plan, request_key=key))
    return status, body


def grant_row(sql, pid, tool):
    row = sql(f"SELECT generation||'/'||coalesce(declaration_digest,'null') FROM r1_fixture_grants "
              f"WHERE project_id={pid} AND actor='editor' AND tool='{tool}'")
    generation, digest = row.split("/", 1)
    return {"generation": int(generation), "declaration_digest": digest}


def rewrite_registry(path, extra):
    data = json.loads(path.read_text(encoding="utf-8"))
    for entry in data.values():
        entry.update(extra)
    path.write_text(json.dumps(data), encoding="utf-8")


def exercise(tmp, dsn, sql, args):
    binary, env, tokens, program = install(tmp, dsn, False)
    env = dict(env)
    env.pop("AEGIS_CLOUD_PROVIDER_FILE", None)
    env.update(
        AEGIS_MODEL_ENDPOINT=DEAD_ENDPOINT,
        AEGIS_MODEL_ID=MODEL_ID,
        AEGIS_MODEL_CAPACITY_FILE=str(fake_deployment(tmp)),
        # Belt and braces: even an unexpected outbound attempt must fail here.
        HTTPS_PROXY="http://127.0.0.1:9",
        HTTP_PROXY="http://127.0.0.1:9",
    )
    registry = Path(env["AEGIS_R1_FIXTURES"])
    original = registry.read_text(encoding="utf-8")
    report = {"cases": {}, "tool": TOOLS[0]}

    with service(binary, env) as url:
        api = Client(url, tokens)
        project, plan, _ = prepare_check(api, program)
        pid = project_id(project)
        report["project"] = pid
        report["cases"]["matching_declaration"] = start(api, project, plan, "decl-matching")[0]
        report["grant_after_initial"] = grant_row(sql, pid, TOOLS[0])

        # A grant that predates the declaration binding carries no digest.
        sql(f"UPDATE r1_fixture_grants SET declaration_digest=NULL WHERE project_id={pid} AND actor='editor'")
        report["grant_historic"] = grant_row(sql, pid, TOOLS[0])
        report["cases"]["historic_program_only"] = start(api, project, plan, "decl-historic")[0]

        grant_all(api, project)
        report["grant_after_regrant"] = grant_row(sql, pid, TOOLS[0])
        report["cases"]["after_regrant"] = start(api, project, plan, "decl-regrant")[0]

    # Same executable bytes, different declaration.
    rewrite_registry(registry, {"adapter": "r1@9"})
    with service(binary, env) as url:
        api = Client(url, tokens)
        report["cases"]["changed_adapter"] = start(api, project, plan, "decl-adapter")[0]

    # Restoring the declaration must make the already issued grant valid again.
    registry.write_text(original, encoding="utf-8")
    with service(binary, env) as url:
        api = Client(url, tokens)
        report["cases"]["restored_adapter"] = start(api, project, plan, "decl-restored")[0]
        report["executions"] = int(sql("SELECT count(*) FROM executions"))
        report["cloud_dispatches"] = int(sql("SELECT count(*) FROM coreb_provider_dispatches"))

    expected = {
        "matching_declaration": 202,
        "historic_program_only": 403,
        "after_regrant": 202,
        "changed_adapter": 403,
        "restored_adapter": 202,
    }
    report["expected"] = expected
    assert report["cases"] == expected, report["cases"]
    assert report["grant_after_regrant"]["generation"] == report["grant_after_initial"]["generation"] + 1
    assert report["grant_historic"]["declaration_digest"] == "null"
    assert report["executions"] == 0
    assert report["cloud_dispatches"] == 0
    args.out.write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print("PASS fixture authorization follows the declaration; no tool executed")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=lambda path: Path(path).resolve(), required=True)
    args = parser.parse_args()
    if args.out.exists():
        raise SystemExit("Choose a new output file")
    with TemporaryDirectory(prefix="decl-authz-pg-", dir="/tmp") as pg:
        with TemporaryDirectory(prefix="decl-authz-app-", dir="/tmp") as app:
            with database(Path(pg)) as (dsn, sql, _):
                exercise(Path(app), dsn, sql, args)
