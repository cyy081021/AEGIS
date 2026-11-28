"""Browser delivery of the public/private Workflow v4 DTOs on real Go/PG."""
import argparse
from pathlib import Path
from tempfile import TemporaryDirectory

from agent_local_model import local_server
from core_c1_joint import recording_relay
from core_c1_tokenizer import ALIAS, write_contract
from track_c02 import SUITE, deploy, fixture_reply
from workbench_browser_v06 import exercise


def seed(api, browser):
    project, definition, manifest, snapshots = deploy(api)
    browser.update(project=project.removeprefix("/"), definition_key=SUITE["definition"]["key"],
                   definition_id=str(definition["id"]), snapshot=str(snapshots["mismatch"]["id"]),
                   manifest=str(manifest["id"]), manifest_version=manifest["version"])


def main():
    parser = argparse.ArgumentParser()
    for name in ("server", "model", "out"):
        parser.add_argument("--" + name, required=True, type=Path)
    parser.add_argument("--windows-browser", action="store_true")
    args = parser.parse_args()
    server, model = args.server.resolve(), args.model.resolve()
    with TemporaryDirectory(prefix="aegis-b10-v4-ui-", dir="/tmp") as tmp, local_server(server, model) as native, \
            recording_relay(native, fixture_reply) as (endpoint, calls, gate, _):
        contract = write_contract(Path(tmp) / "capacity.json", endpoint, server, model)
        gate["mode"] = "fixture"
        exercise(args.out, args.windows_browser, extra_script="e2e/workflow-b10-v4.mjs", after_seed=seed,
                 service_env={"AEGIS_WORKERS": "2", "AEGIS_MODEL_ID": ALIAS, "AEGIS_MODEL_ENDPOINT": endpoint,
                              "AEGIS_MODEL_CAPACITY_FILE": str(contract), "AEGIS_CLOUD_PROVIDER_FILE": "",
                              "OPENAI_API_KEY": "", "DEEPSEEK_API_KEY": ""})
        assert len(calls) == 1 and calls[0]["mode"] == "fixture" and calls[0]["status"] == 200
        print("PASS v4 browser used one local deterministic Provider reply, zero paid calls")


if __name__ == "__main__":
    main()
