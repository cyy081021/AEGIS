"""AUD-004 browser recovery against the Gateway, actual Go service and PostgreSQL."""
import argparse
from contextlib import ExitStack
import json
import os
from pathlib import Path
import shutil
import socket
import subprocess
import tempfile
import time
import urllib.request

from acceptance import ROOT, database
from agent_local_model import local_server
from browser_preview_host import browser_origin, preview_host
from core_c1_joint import pin, recording_relay
from core_c1_tokenizer import ALIAS, write_contract
from core_r1_faults import Service
from http_fixture import Client, must
from research_acceptance import environment, prepare
from track_c01 import watch
from track_c02 import SUITE, approve, begin, deploy, fixture_reply, grant


def port(host):
    with socket.socket() as listener:
        listener.bind((host, 0))
        return listener.getsockname()[1]


def run_browser(args, tmp, sql, app, api, tokens, calls, gate):
    project, definition, manifest, snapshots = deploy(api)
    other, _, _ = prepare(api)
    scenario = begin(api, project, definition, snapshots["mismatch"], "b11-primary")
    unknown = begin(api, project, definition, snapshots["match"], "b11-unknown")
    approve(api, unknown, "b11-approve-unknown")
    watch(api, scenario, {"waiting_review"})
    p = int(project[1:])
    typed = Client(api.base.replace("/v1/projects", "/v2/projects"), tokens)
    original = must(typed, "editor", "GET", project+f"/fixed-context-snapshots/{snapshots['mismatch']['id']}")
    assert sql("SELECT version FROM aegis_version") == "12"

    def fixture(command):
        if command == "COUNTS":
            return dict(
                sends=len(calls),
                invocation=int(sql(f"SELECT count(*) FROM coreb_invocations WHERE project_id={p}")),
                execution=int(sql(f"SELECT count(*) FROM executions WHERE project_id={p}")),
                audit=int(sql(f"SELECT count(*) FROM audit_events WHERE project_id={p}")),
                revisions=sql(f"SELECT string_agg(revision::text, ',' ORDER BY id) FROM workflow_runs WHERE project_id={p}"),
            )
        if command == "RESTART":
            app.kill()
            assert app.start() == api.base
            return {"pid": app.proc.pid}
        if command == "PAUSE_REPLY":
            gate["entered"].clear()
            gate["release"].clear()
            gate["mode"] = "pause_fixture"
        elif command == "WAIT_REQUEST":
            assert gate["entered"].wait(8)
        elif command == "RELEASE_REPLY":
            gate["release"].set()
            gate["mode"] = "fixture"
        elif command == "REVOKE_GRANT":
            grant(api, project, "model.invoke@1", False)
        elif command == "REGRANT":
            grant(api, project, "model.invoke@1", True)
        elif command in ("DOWNGRADE", "RESTORE_MEMBER"):
            role = "viewer" if command == "DOWNGRADE" else "editor"
            must(api, "owner", "PUT", project+"/members", {"member":"editor","role":role}, 204)
        elif command == "REMOVE_MEMBER":
            sql(f"DELETE FROM members WHERE project_id={p} AND actor='editor'")
        elif command == "NEW_GENERATION_RUN":
            sources = [pin(item["kind"], item["id"], item["role"], SUITE["data"][name].encode())
                       for item, name in zip(original["fixed_sources"], ("reference", "mismatch"), strict=True)]
            snapshot = must(typed, "editor", "POST", project+"/fixed-context-snapshots",
                            {"contract_version": 2, "sources": sources}, 201)
            route = begin(api, project, definition, snapshot, "b11-new-generation")
            watch(api, route, {"waiting_review"})
            return {"id":route.rsplit("/",1)[1]}
        elif command == "MEMBER_EPOCH":
            return {"generation": int(sql(f"SELECT generation FROM project_member_epochs WHERE project_id={p} AND actor='editor'"))}
        else:
            raise ValueError(f"unknown browser fixture command {command}")
        return {"ok": True}

    web = ROOT / "frontend"
    host = preview_host()
    preview_port = port(host)
    node = os.getenv("AEGIS_TEST_NODE") or shutil.which("node")
    browser_node = shutil.which("node.exe") if args.windows_browser else node
    if not node or not browser_node:
        raise RuntimeError("Node.js is required for the Gateway and browser driver")
    output = subprocess.check_output(["wslpath", "-w", str(args.out)], text=True).strip() if args.windows_browser else str(args.out)
    with ExitStack() as stack:
        log = stack.enter_context((tmp / "preview.log").open("w"))
        preview = subprocess.Popen([node, "node_modules/vite/bin/vite.js", "preview", "--host", host, "--port",
                                   str(preview_port), "--strictPort"], cwd=web, stdout=log, stderr=log,
                                   env=dict(os.environ, AEGIS_API_ORIGIN=api.base.removesuffix("/v1/projects")))
        stack.callback(preview.wait, timeout=12)
        stack.callback(preview.terminate)
        opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
        for _ in range(150):
            try:
                with opener.open(f"http://{host}:{preview_port}", timeout=1) as response:
                    assert response.status == 200
                break
            except OSError:
                if preview.poll() is not None:
                    raise RuntimeError((tmp / "preview.log").read_text())
                time.sleep(.1)
        else:
            raise RuntimeError("Vite preview did not become ready")
        origin = stack.enter_context(browser_origin(browser_node, host, preview_port))
        with subprocess.Popen([browser_node, "e2e/workflow-b11-recovery.mjs"], cwd=web, text=True,
                              stdin=subprocess.PIPE, stdout=subprocess.PIPE) as browser:
            def reply(record):
                browser.stdin.write(json.dumps(record)+"\n")
                browser.stdin.flush()

            reply(dict(origin=origin, out=output, keys=tokens, project=str(p), other=other[1:],
                       run=scenario.rsplit("/",1)[1], unknown=unknown.rsplit("/",1)[1],
                       snapshot=original, manifest=manifest, service_pid=app.proc.pid))
            try:
                for line in browser.stdout:
                    if line.startswith("FIXTURE "):
                        reply(fixture(line.removeprefix("FIXTURE ").strip()))
                    else:
                        print(line, end="", flush=True)
                if browser.wait(timeout=15):
                    raise RuntimeError("B11 browser assertions failed")
            finally:
                gate["release"].set()
                if browser.poll() is None:
                    browser.kill()

    assert len(calls) == 2, calls
    assert [call["status"] for call in calls] == [200, 502]
    (args.out/"provider-receipts.json").write_text(json.dumps(calls, indent=2)+"\n", encoding="utf-8")
    print("PASS Schema 12, exactly two explicit deterministic Provider sends (success and unknown), zero paid calls")


def main():
    parser = argparse.ArgumentParser()
    for field in ("server", "model", "out"):
        parser.add_argument("--"+field, type=Path, required=True)
    parser.add_argument("--windows-browser", action="store_true")
    args = parser.parse_args()
    args.out = args.out.resolve()
    args.out.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="aegis-b11-", dir="/tmp") as scratch:
        tmp = Path(scratch)
        model = tmp / "fixture.gguf"
        shutil.copyfile(args.model, model)
        with database(tmp) as (dsn, sql, _), local_server(args.server.resolve(), model) as native, \
                recording_relay(native, fixture_reply) as (endpoint, calls, gate, _):
            binary, env, tokens = environment(tmp, dsn)
            contract = write_contract(tmp/"capacity.json", endpoint, args.server.resolve(), model)
            env.update(AEGIS_ADDR=f"127.0.0.1:{port('127.0.0.1')}", AEGIS_WORKERS="2",
                       AEGIS_BLOB_DIR=str(tmp/"blobs"), AEGIS_MODEL_ID=ALIAS, AEGIS_MODEL_ENDPOINT=endpoint,
                       AEGIS_MODEL_CAPACITY_FILE=str(contract), AEGIS_CLOUD_PROVIDER_FILE="",
                       OPENAI_API_KEY="", DEEPSEEK_API_KEY="")
            app = Service(binary, env)
            gate["mode"] = "fixture"
            try:
                api = Client(app.start(), tokens)
                run_browser(args, tmp, sql, app, api, tokens, calls, gate)
            finally:
                app.kill()


if __name__ == "__main__":
    main()
