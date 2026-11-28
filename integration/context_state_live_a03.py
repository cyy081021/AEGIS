"""One new A03/B03 fixed exporter run through the official Provider and Runtime."""

import argparse
from datetime import datetime
from decimal import Decimal
import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory
import time

from acceptance import database
from agent_local_model import local_server
from core_c1_tokenizer import write_contract
from core_c3_flash import persist
from core_r1_faults import Service
from core_c31 import freeze
from http_fixture import Client, must
from provider_runtime_b01 import DEPLOYMENTS, check_wire, sha


ACTIVE = {"pending_model", "awaiting_model", "pending_work", "awaiting_work", "awaiting_workflow", "awaiting_execution", "cancelling"}


def observe_ledger(row, deployment, run):
    wire = check_wire(row, deployment)
    payload = json.loads(wire)
    messages, n = payload["messages"], len(row["source_refs"])
    state = json.loads(messages[-n-2]["content"])
    assert state["contract"] == "research-working-state@1"
    assert int(state["project_id"]) == run["project_id"]
    assert state["revision"]["id"] == str(run["id"])
    assert state["goal"]["record"]["revision"] == run["plan"]["goal_version"]
    assert state["goal"]["text"] == run["goal_label"]
    current = [json.loads(m["content"]) for m in messages[-n-1:-1]]
    assert [x["citation_index"] for x in current] == list(range(1, n+1))
    for ref, sent in zip(row["source_refs"], current, strict=True):
        assert all(sent.get(key) == val for key, val in ref.items() if key != "content")
        assert sha(sent["content"].encode()) == sent["excerpt_sha256"]
        assert len(sent["content"].encode()) == sent["range"]["end"] - sent["range"]["start"]
    for observation in state["observations"]:
        sent = current[observation["current_citation"]-1]
        assert all(sent[key] == val for key, val in observation["source"].items())
        execution = int(observation["execution"]["id"])
        assert int(sent["output"]["execution_id"]) == execution
        record = next(action for action in run["actions"] if action["execution_id"] == execution)
        assert str(record["observation"]["observation_id"]) == observation["record"]["id"]
        assert record["observation"]["sha256"] == observation["source"]["excerpt_sha256"]
        bound_input = current[observation["input_citation"]-1]
        assert all(bound_input[key] == value for key, value in observation["input"].items())
        binding = next(item for item in record["inputs"] if item["role"] == "test-input")
        assert int(bound_input["id"]) == int(binding["id"]) and bound_input["version"] == binding["version"]
        assert sha(bound_input["content"].encode()) == binding["sha256"]
    receipt = row["provider_dispatch"]["receipt"]
    return {"revision":state["revision"]["revision"], "state_sha256":state["state_sha256"],
            "input_sha256":row["input_sha256"], "wire_sha256":row["wire_request_sha256"],
            "goal_version":state["goal"]["record"]["revision"], "observation_citations":state["observations"],
            "historical_scope_messages":[m["content"].partition("\n")[0] for m in messages if
                                         m["content"].startswith("Historical user message")],
            "current_sources":current, "usage":receipt["usage"] if receipt else None,
            "usage_status":receipt["usage_status"] if receipt else "missing",
            "receipt_status":receipt.get("http_status") if receipt else None}


def total_estimate(records):
    rates = {"uncached_input_tokens":Decimal("2.00"), "cache_hit_input_tokens":Decimal("0.10"),
             "cache_write_input_tokens":Decimal("2.50"), "output_tokens":Decimal("10.00")}
    estimated = Decimal(0)
    unknown = 0
    for row in records:
        usage = row["usage"]
        if not usage or any(usage.get(key) is None for key in rates):
            unknown += 1
        else:
            estimated += sum(usage[key] * value for key, value in rates.items()) / 1_000_000
    return {"standard_short_30m_usd":str(estimated), "unknown_usage_calls":unknown,
            "invoice_usd":None, "price_source":"https://developers.openai.com/api/docs/pricing"}


def exercise(tmp, dsn, sql, args):
    import export_check_b03 as b03
    from export_field_feedback import register

    key = os.environ.get("OPENAI_API_KEY")
    if not key:
        raise SystemExit("A local OpenAI credential is required")
    tool = "a-export-v2"
    binary, env, tokens, exporter = b03.setup(tmp, dsn, tool, None)
    deployment = dict(DEPLOYMENTS["openai"], max_input_bytes=32768)
    config = tmp / "provider.json"
    persist(config, {"version":1, "providers":[deployment]})
    env.update(AEGIS_CLOUD_PROVIDER_FILE=str(config), OPENAI_API_KEY=key)
    env.pop("SSL_CERT_FILE", None)
    with local_server(args.server.resolve(), args.model.resolve(), context_window=8192) as endpoint:
        contract = write_contract(tmp / "native-capacity.json", endpoint, args.server, args.model,
                                  reserve=700, context_window=8192)
        env.update(AEGIS_MODEL_ENDPOINT=endpoint, AEGIS_MODEL_ID="aegis-synthetic", AEGIS_MODEL_CAPACITY_FILE=str(contract))
        app = Service(binary, env)
        try:
            url = app.start()
            api = Client(url, tokens)
            typed = Client(url.replace("/v1/projects", "/v2/projects"), tokens)
            reg = register(api, exporter)
            p = reg["project"]
            base = must(api, "owner", "GET", p+"/agent-configs/export-field-check")["config"]
            updated = dict(base, provider="openai", model=deployment["model"])
            profile = "a03-b03-cloud"
            must(api, "owner", "POST", p+"/agent-configs", {"profile":profile, "config":updated}, 201)
            manifest = must(api, "owner", "POST", p+"/agent-manifests", {
                "profile":profile, "version":1, "request_key":profile, "contract_version":2,
                "result_profile":"export-field-check", "provider_protocol":deployment["protocol"],
            }, 201)
            must(api, "owner", "PUT", p+"/research-tool-grants", {"tool":tool, "actor":"editor", "enabled":True}, 204)
            finding_path = f"{p}/findings/{reg['finding']}"
            finding = must(api, "viewer", "GET", finding_path)
            snap = freeze(typed, p, [reg["objective"]])
            plan = {"request_key":"a03-b03-one-new-run", "purpose":"Check the two fixed synthetic exporter inputs.",
                    "goal_id":int(finding["goal_id"]), "goal_version":int(finding["goal_version"]),
                    "manifest_id":int(manifest["id"]), "manifest_version":int(manifest["version"]),
                    "definition_id":int(reg["definition"]["id"]), "definition_version":int(reg["definition"]["version"]),
                    "initial_snapshot_id":int(snap["id"]), "tool":tool, "program":reg["program"], "protocol":reg["protocol"],
                    "normal_input":reg["inputs"]["normal_input"], "missing_input":reg["inputs"]["missing_public_id_input"],
                    "max_model_calls":3, "max_executions":2, "wall_seconds":120}
            began = time.monotonic()
            status, accepted = api.request("editor", "POST", p+"/export-checks", plan)
            if status != 202:
                persist(args.out / "admission-rejected.json", {"http_status":status, "result":accepted, "plan":plan,
                        "recorded_provider_dispatches":int(sql("SELECT count(*) FROM coreb_provider_dispatches"))})
                raise RuntimeError(f"new synthetic run rejected before scheduling, HTTP {status}")
            route = f"{p}/export-checks/{accepted['id']}"
            current = accepted
            timeline = []
            while True:
                current = must(api, "editor", "GET", route)
                if not timeline or timeline[-1]["revision"] != current["revision"]:
                    timeline.append({"state":current["state"], "revision":current["revision"], "second":time.monotonic()-began})
                if current["state"] not in ACTIVE or time.monotonic()-began >= 130:
                    break
                time.sleep(.1)
            ledgers = [must(api, "editor", "GET", f"{p}/invocations/{r['id']}") for r in current["invocations"]]
            # Preserve the whole observed chain before interpreting the result.
            raw = {"manifest":manifest, "plan":plan, "run":current, "ledgers":ledgers, "timeline":timeline,
                   "finding":must(api, "viewer", "GET", finding_path), "elapsed_seconds":time.monotonic()-began}
            assert key not in json.dumps(raw)
            persist(args.out / "run.json", raw)
            committed = [row for row in ledgers if row.get("provider_dispatch")]
            records = [observe_ledger(row, deployment, current) for row in committed]
            assert len(records) <= 3 and len(current["actions"]) <= 2
            assert raw["finding"]["status"] == "candidate"
            assert sql("SELECT count(*) FROM executions") == str(sum(bool(a.get("execution_id")) for a in current["actions"]))
            assert must(api, "editor", "POST", p+"/export-checks", plan, 202)["id"] == current["id"]
            # A terminal run can be read after restart. Do not restart or retry
            # an uncertain invocation for the purpose of quality scoring.
            restored = None
            if current["state"] not in ACTIVE:
                app.kill()
                restored = must(Client(app.start(), tokens), "editor", "GET", route)
                assert restored == current
            summary = {"project":p, "run_id":current["id"], "state":current["state"], "reason":current.get("reason"),
                       "dispatched":len(records), "records":records, "cost":total_estimate(records),
                       "restart_exact":restored is not None, "new_observation_delivered":any(r["observation_citations"] for r in records),
                       "measured_at":datetime.now().astimezone().isoformat()}
            persist(args.out / "result.json", summary)
            print(summary["state"], summary["dispatched"], summary["new_observation_delivered"])
        finally:
            app.kill()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for option in ("server", "model", "out"):
        parser.add_argument("--"+option, type=Path, required=True)
    args = parser.parse_args()
    if not os.environ.get("OPENAI_API_KEY"):
        raise SystemExit("Configure the authorised local credential first")
    args.out.mkdir(parents=True, exist_ok=False)
    with TemporaryDirectory(prefix="a03-state-", dir="/tmp") as folder:
        tmp = Path(folder)
        with database(tmp) as (dsn, sql, _restart):
            exercise(tmp, dsn, sql, args)
