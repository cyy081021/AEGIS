"""Isolated browser exercise for the B-line workbench without model invocation."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import socket
import subprocess
import tempfile
import time
import urllib.request

from acceptance import ROOT, database, service
from browser_preview_host import browser_origin, preview_host
from core_a_fixtures import grant_scheduler
from core_r1_slices import upload
from counter_research_b04 import install
from http_fixture import Client, must
from research_acceptance import node, prepare
from runtime_v030 import grant, raw, terminal


def seed(api, program, out):
    project, material, source = prepare(api)
    grant_scheduler(api, project)
    grant(api, project)
    must(api, "owner", "PUT", project + "/research-tool-grants",
         {"tool": "b-counter", "actor": "editor", "enabled": True}, 204)
    definition = must(api, "owner", "POST", project + "/workflow-definitions",
                      {"contract_version": 2, "key": "workbench-count", "request_key": "workbench-count-definition",
                       "steps": [{"key": "pin", "kind": "source.bind@2", "needs": [], "outputs": ["fixed_sources"]}]}, 201)
    protocol = (ROOT / "internal/execution/protocols/counter.json").read_bytes()
    inputs = [upload(api, project, material, role, name, body) for role, name, body in (
        ("program", "fixed-counter", program), ("protocol", "count-format", protocol),
        ("fixture-input", "counts-input", b"red\nblue\nblue\n"))]
    run = must(api, "editor", "POST", project + "/workflow-runs",
               {"contract_version": 2, "definition_id": definition["id"], "version": definition["version"],
                "request_key": "workbench-count-bind", "input_bindings": inputs}, 202)
    for _ in range(100):
        if must(api, "viewer", "GET", project + "/workflow-runs/" + str(run["id"]))["state"] == "succeeded":
            break
        time.sleep(.10)
    else:
        raise AssertionError("fixed inputs did not bind")
    request = {"run_id": str(run["id"]), "tool": "b-counter", "request_key": "workbench-count",
               "timeout_ms": 10000}
    execution = must(api, "editor", "POST", project + "/research-executions", request, 202)["id"]
    assert terminal(api, project, execution)["state"] == "succeeded"
    receipt = must(api, "editor", "GET", project + "/research-executions/" + str(execution))
    by_role = {item["role"]: item for item in receipt["output_members"]}
    assert by_role["stderr"]["byte_length"] == 0 and by_role["stdout"]["byte_length"] > 0
    captured = {}
    for role in ("stdout", "stderr"):
        member = by_role[role]
        path = f'{project}/artifacts/{member["artifact_id"]}/versions/{member["artifact_version"]}/content'
        body = raw(api, "editor", "GET", path)
        assert len(body) == member["byte_length"] and hashlib.sha256(body).hexdigest() == member["sha256"]
        captured[role] = body.decode()
    assert json.loads(captured["stdout"]) == {"blue": 2, "red": 1} and captured["stderr"] == ""
    goal = node(api, project, source, "goal", "workbench-goal", "Verify data format and count")
    conclusion = node(api, project, source, "conclusion", "workbench-conclusion", "Record the checked input")
    finding = must(api, "editor", "POST", project + "/findings",
                   {"goal_id": goal["id"], "goal_version": 1, "conclusion_id": conclusion["id"],
                    "conclusion_version": 1}, 201)
    observation = node(api, project, by_role["stdout"]["artifact_id"], "observation",
                       "workbench-count-output", "The fixed counter reported the three input rows")
    binding = {"observation_id": observation["id"], "observation_version": 1, "evidence_id": receipt["evidence_id"]}
    link = must(api, "editor", "POST", project + "/evidence-links", binding, 201)["id"]
    evidence_path = f"{project}/research-executions/{execution}/output-evidence"
    must(api, "editor", "POST", evidence_path,
         dict(binding, link_id=link, output_role="stdout", output_ordinal=0,
              byte_start=0, byte_end=by_role["stdout"]["byte_length"]), 201)
    edge = must(api, "editor", "POST", f"{project}/graphs/exploration/nodes/{observation['id']}/edges",
                {"from_version": 1, "to_version": 1, "to_node_id": conclusion["id"], "kind": "supports"}, 201)
    evidence_set = must(api, "editor", "POST", f"{project}/findings/{finding['id']}/evidence-sets",
                        {"revision": 1, "items": [{"link_id": link, "edge_id": edge["id"]}]}, 201)
    (out / "fixed-counter-receipt.json").write_text(
        json.dumps({"request": request, "fixed_inputs": inputs, "receipt": receipt, **captured,
                    "output_evidence": must(api, "viewer", "GET", evidence_path),
                    "finding_id": finding["id"], "evidence_set": evidence_set}, indent=2) + "\n", encoding="utf-8",
    )
    return dict(project=project[1:], execution=execution, stdout=by_role["stdout"]["artifact_id"],
                source=source, finding=finding["id"], observation=observation["id"])


def main(out, windows):
    out = out.resolve()
    out.mkdir(parents=True, exist_ok=True)
    web = ROOT / "frontend"
    host = preview_host()
    browser_node = shutil.which("node.exe" if windows else "node")
    with tempfile.TemporaryDirectory(prefix="aegis-b-workbench-") as directory:
        tmp = Path(directory)
        with database(tmp) as (dsn, sql, _):
            binary, env, tokens, program = install(tmp, dsn, False)
            with service(binary, env) as base:
                fixture = seed(Client(base, tokens), program, out)
                with socket.socket() as reserved:
                    reserved.bind((host, 0))
                    port = reserved.getsockname()[1]
                preview_url = f"http://{host}:{port}"
                with (out / "preview.log").open("w") as log, subprocess.Popen(
                    ["node", "node_modules/vite/bin/vite.js", "preview", "--host", host, "--port", str(port), "--strictPort"],
                    cwd=web, env=dict(os.environ, AEGIS_API_ORIGIN=base.removesuffix("/v1/projects")), stdout=log, stderr=log,
                ) as preview:
                    try:
                        for _ in range(150):
                            if preview.poll() is not None:
                                raise RuntimeError("preview egress exited")
                            try:
                                urllib.request.urlopen(preview_url, timeout=1).close()
                                break
                            except OSError:
                                time.sleep(.1)
                        else:
                            raise RuntimeError("preview did not listen")
                        target = subprocess.check_output(["wslpath", "-w", out], text=True).strip() if windows else str(out)
                        with browser_origin(browser_node, host, port) as origin:
                            data = dict(fixture, origin=origin, editor=tokens["editor"], outside=tokens["outside"], out=target)
                            subprocess.run([browser_node, "e2e/research-workbench.mjs"], cwd=web, check=True,
                                           input=json.dumps(data)+"\n", text=True, timeout=100)
                    finally:
                        preview.terminate()
                        preview.wait(timeout=12)
                assert sql("SELECT count(*) FROM coreb_invocations") == "0"
                print("One actual local fixed counter execution, zero model invocations.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--out", required=True, type=Path)
    parser.add_argument("--windows-browser", action="store_true")
    args = parser.parse_args()
    main(args.out, args.windows_browser)
