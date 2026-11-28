"""Selective browser coverage for Workflow v3 run display and launch."""

import argparse
import json
from pathlib import Path
from tempfile import TemporaryDirectory

from core_a_fixtures import grant_scheduler
from core_c1_joint import pin
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, cloud_fixture
from track_c01 import definition as c01_definition, user_options as c01_user_options
from http_fixture import Client, must
from workbench_browser_v06 import exercise


def seed_workflow(api, seed):
    project = "/" + str(seed["project"])
    material = must(api, "owner", "GET", project + "/materials/" + str(seed["material"]))
    body = material["body"].encode("utf-8")
    typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
    snapshot = must(typed, "owner", "POST", project + "/fixed-context-snapshots", {
        "contract_version": 2,
        "sources": [pin("material", seed["material"], "browser-b09-input", body)],
    }, 201)
    c01_definition(api, project)
    grant_scheduler(api, project)
    deployment = DEPLOYMENTS["openai"]
    config = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]
    config.update(provider="openai", model=deployment["model"], budget=16000, assembly_version=1)
    must(api, "owner", "POST", project + "/agent-configs", {"profile": "ordinary-track", "config": config}, 201)
    manifest = must(api, "owner", "POST", project + "/agent-manifests", {
        "profile": "ordinary-track", "version": 1, "request_key": "workflow-b09-browser-manifest",
        "contract_version": 2, "result_profile": "archive-draft", "provider_protocol": deployment["protocol"],
    }, 201)
    draft = c01_user_options(manifest, snapshot, 1, "workflow-b09-browser")
    seed.update(b09_key="ordinary-mixed-sources", b09_snapshot=str(snapshot["id"]), b09_digest=snapshot["digest"],
                b09_draft=draft)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--out", required=True, type=Path)
    parser.add_argument("--windows-browser", action="store_true")
    args = parser.parse_args()
    with TemporaryDirectory(prefix="workflow-b09-provider-", dir="/tmp") as folder:
        temp = Path(folder)
        config = temp / "providers.json"
        config.write_text(json.dumps({"version": 1, "providers": [DEPLOYMENTS["openai"]]}), encoding="utf-8")
        with cloud_fixture(temp, respond=fixture_reply) as (proxy, cert, frames, release):
            service_env = {"AEGIS_CLOUD_PROVIDER_FILE": str(config), "OPENAI_API_KEY": FIXTURE_KEY,
                           "HTTPS_PROXY": proxy, "NO_PROXY": "127.0.0.1,localhost", "SSL_CERT_FILE": str(cert), "AEGIS_WORKERS": "2"}
            exercise(args.out, args.windows_browser, extra_script="e2e/workflow-b09.mjs",
                     after_seed=seed_workflow, service_env=service_env)
            assert len(frames) == 1 and frames[0]["mode"] == "workflow-b09-browser"
            print("PASS one synthetic provider request through the loopback fixture; no cloud request")


def fixture_reply(_body, wire, _mode):
    content = json.dumps({"summary": "Synthetic local browser fixture.", "citations": [1]})
    return {"model": wire["model"], "choices": [{"finish_reason": "stop", "message": {"content": content}}]}


if __name__ == "__main__":
    main()
