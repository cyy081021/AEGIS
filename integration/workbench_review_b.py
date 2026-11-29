"""Browser verification of the private run list and the read-only review brief."""
import argparse
import json
import os
from pathlib import Path
import shutil
import socket
import subprocess
from tempfile import TemporaryDirectory
import time
import urllib.request

from acceptance import ROOT, database, run, service
from browser_preview_host import browser_origin, preview_host
from core_c1_tokenizer import write_contract
from core_c3_flash import encode
from counter_research_b04 import TOOLS, fixture_reply, prepare_check
from export_check_b03 import loopback_model, sha
from export_check_faults_b03 import ACTIVE
from http_fixture import Client, must
from research_acceptance import environment


def start_counter(api, project, plan, key):
    route = project + "/research-checks"
    accepted = must(api, "editor", "POST", route, dict(plan, request_key=key), 202)
    path = f"{route}/{accepted['id']}"
    deadline = time.monotonic() + 100
    while time.monotonic() < deadline:
        result = must(api, "editor", "GET", path)
        if result["state"] not in ACTIVE:
            return result
        time.sleep(.1)
    raise AssertionError("synthetic counter workflow did not stop")


def browse(base, tokens, out, fixture, bump_revision, windows):
    web = ROOT / "frontend"
    host = preview_host()
    browser_node = shutil.which("node.exe" if windows else "node")
    assert browser_node and (web / "dist/index.html").is_file()
    with socket.socket() as reserved:
        reserved.bind((host, 0))
        port = reserved.getsockname()[1]
    with (out / "preview.log").open("w") as log, subprocess.Popen(
        ["node", "node_modules/vite/bin/vite.js", "preview", "--host", host, "--port", str(port), "--strictPort"],
        cwd=web, env=dict(os.environ, AEGIS_API_ORIGIN=base.removesuffix("/v1/projects")), stdout=log, stderr=log,
    ) as preview:
        try:
            for _ in range(100):
                try:
                    urllib.request.urlopen(f"http://{host}:{port}", timeout=1).close()
                    break
                except OSError:
                    assert preview.poll() is None
                    time.sleep(.1)
            else:
                raise RuntimeError("workbench preview was unavailable")
            same_host_out = run(["wslpath", "-w", out]).stdout.strip() if windows else str(out)
            with browser_origin(browser_node, host, port) as origin, subprocess.Popen(
                [browser_node, "e2e/research-review-reads.mjs"], cwd=web, text=True,
                stdin=subprocess.PIPE, stdout=subprocess.PIPE,
            ) as browser:
                def send(data):
                    browser.stdin.write(json.dumps(data) + "\n")
                    browser.stdin.flush()

                send(dict(fixture, origin=origin, editor=tokens["editor"], viewer=tokens["viewer"],
                          other=tokens["outside"], out=same_host_out))
                observed = False
                try:
                    for line in browser.stdout:
                        if line.strip() == "FIXTURE STALE":
                            assert not observed
                            observed = True
                            bump_revision()
                            send({"ok": True})
                        else:
                            print(line.rstrip(), flush=True)
                    assert browser.wait(timeout=15) == 0 and observed
                finally:
                    if browser.poll() is None:
                        browser.kill()
        finally:
            preview.terminate()
            preview.wait(timeout=12)


def exercise(tmp, dsn, sql, args):
    binary, env, tokens = environment(tmp, dsn, args.backend)
    fixture = tmp / "fixed-counter"
    run(["go", "build", "-trimpath", "-ldflags=-s -w -buildid=", "-o", fixture,
         ROOT / "internal/r1fixture/testdata/b_counter.go"], env=dict(os.environ, CGO_ENABLED="0", GOFLAGS=""))
    program = fixture.read_bytes()
    registry = tmp / "registry.json"
    registry.write_text(json.dumps({tool: {"path": str(fixture), "sha256": sha(program)} for tool in TOOLS}))
    blobs = tmp / "blobs"
    blobs.mkdir(mode=0o700)
    env = {key: value for key, value in env.items() if "API_KEY" not in key.upper()}
    env.pop("AEGIS_CLOUD_PROVIDER_FILE", None)
    situation = {"insufficient": False}

    def reply(payload):
        if not situation["insufficient"]:
            return fixture_reply(payload)
        result = dict(schema_version=1, judgment="insufficient", hypothesis="More data is needed.",
                      observations=[], conditions=[], unresolved=["No suitable observation."],
                      recommendation=dict(action="request_evidence", rationale="Review manually.", source_indices=[]))
        return encode({"model": payload["model"], "choices": [{"finish_reason": "stop",
                       "message": {"content": encode(result).decode()}}]})

    with loopback_model(args.server, args.model, reply, False, 12288) as (provider, frames, _):
        contract = write_contract(tmp / "capacity.json", provider, args.server, args.model, reserve=700,
                                  context_window=12288)
        env.update(AEGIS_EXPORT_CHECK="1", AEGIS_R1_FIXTURES=str(registry), AEGIS_BLOB_DIR=str(blobs),
                   AEGIS_WORKERS="1", AEGIS_MODEL_ENDPOINT=provider, AEGIS_MODEL_ID="aegis-synthetic",
                   AEGIS_MODEL_CAPACITY_FILE=str(contract))
        with service(binary, env) as base:
            api = Client(base, tokens)
            project, plan, finding = prepare_check(api, program)
            plan.update(context_evidence="experiment-evidence@1", context_stderr=True)
            complete = start_counter(api, project, plan, "b-ui-read-finished")
            assert complete["state"] == "finished"
            situation["insufficient"] = True
            incomplete = start_counter(api, project, plan, "b-ui-read-incomplete")
            assert incomplete["state"] == "needs_evidence"
            must(api, "owner", "PUT", project + "/members", {"member": "outside", "role": "editor"}, 204)
            path = f"{project}/research-checks/{complete['id']}/review-brief"
            brief = must(api, "editor", "GET", path)
            assert brief["draft"]["model_statements"] and brief["draft"]["sources"]
            requests = len(frames)
            invocations = sql("SELECT count(*) FROM coreb_invocations")
            executions = sql("SELECT count(*) FROM executions")
            assert requests == 4 and executions == "2" and all(frame["mode"] == "fixture" for frame in frames)
            count_sql = "UPDATE coreb_conversations SET revision=revision+1 WHERE id=" + str(int(complete["conversation_id"]))
            draft = brief["draft"]
            identities = dict(project=project[1:], finished=complete["id"], incomplete=incomplete["id"],
                              statement=draft["model_statements"][0]["text"], invocation=draft["invocation_id"])
            browse(base, tokens, args.out, identities, lambda: sql(count_sql), args.windows_browser)
            must(api, "editor", "GET", path, expected=409)
            assert len(frames) == requests and sql("SELECT count(*) FROM coreb_invocations") == invocations
            assert sql("SELECT count(*) FROM executions") == executions
            assert must(api, "editor", "GET", f"{project}/findings/{finding}")["status"] == "candidate"
            (args.out / "browser-read-evidence.json").write_text(json.dumps(
                dict(brief=brief, incomplete=incomplete["id"], provider="deterministic_local_stub",
                     deterministic_seed_responses=requests, real_model_generations=0,
                     fixed_seed_executions=int(executions), additional_dispatches_from_browser=0,
                     finding_status="candidate", binary_sha256=sha(binary.read_bytes())),
                indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
            print("PASS browser reads added zero calls and executions; Finding remains candidate.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    for name in ("backend", "server", "model", "out"):
        parser.add_argument("--" + name, type=lambda value: Path(value).resolve(), required=True)
    parser.add_argument("--windows-browser", action="store_true")
    options = parser.parse_args()
    options.out.mkdir(parents=True, exist_ok=False)
    with TemporaryDirectory(prefix="aegis-b-ui-read-pg-", dir="/tmp") as pg, \
         TemporaryDirectory(prefix="aegis-b-ui-read-app-", dir="/tmp") as app:
        with database(Path(pg)) as (dsn, sql, _):
            exercise(Path(app), dsn, sql, options)
