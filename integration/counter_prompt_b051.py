"""Check pinned counter prompt variants over the formal service and a local TLS fixture."""

import argparse
import json
from pathlib import Path
from tempfile import TemporaryDirectory

from acceptance import ROOT, database, service
from core_c1_joint import pin
from core_c3_flash import persist
from http_fixture import Client, must
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, check_wire, cloud_fixture, environment, freeze, seed, start, wait


def archived_records():
    root = ROOT / "docs/verification"
    sources = {
        "first-known": root / "b05-sol-targeted-audit/known-wire.json",
        "first-variant": root / "b05-sol-targeted-audit/variant-wire.json",
        "observed-known": root / "b05-sol-observations/counter-known-observation.json",
        "observed-variant": root / "b05-sol-observations/counter-variant-observation.json",
        "observed-exporter": root / "b05-sol-observations/exporter-observation.json",
    }
    return {case: json.loads(path.read_text(encoding="utf-8")) for case, path in sources.items()}


def fixture_sources(api, project, records):
    typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
    for case, row in records.items():
        messages = json.loads(row["request_body_utf8"])["messages"]
        current = []
        for m in messages[-2:0:-1]:
            try:
                source = json.loads(m["content"])
            except ValueError:
                break
            if "citation_index" not in source:
                break
            current.append(source)
        current.reverse()
        assert [s["citation_index"] for s in current] == list(range(1, 1 + len(current)))
        assert len(current) == (1 if case.startswith("first-") else 4)
        # Reuse the archived bytes and citation order. These are local material
        # fixtures, not claims of new execution or new observation provenance.
        pins = []
        for n, s in enumerate(current):
            material = must(api, "editor", "POST", project + "/materials", {
                "name": f"{case} replay source {n + 1}", "body": s["content"],
            }, 201)
            pins.append(pin("material", material["id"], s["role"], s["content"].encode()))
        yield case, freeze(typed, project, pins)


def exercise(tmp, dsn, sql):
    historical = archived_records()
    responses = {case: json.loads(row["provider_response_utf8"]) for case, row in historical.items()}
    deployment = dict(DEPLOYMENTS["openai"], max_input_bytes=32768, provider_max_generation_tokens=700)
    binary, env, tokens = environment(tmp, dsn)
    config_path = tmp / "cloud.json"
    persist(config_path, {"version":1, "providers":[deployment]})
    with cloud_fixture(tmp, lambda _raw, _wire, mode: responses[mode]) as (proxy, cert, requests, _):
        env.update(AEGIS_CLOUD_PROVIDER_FILE=str(config_path), HTTPS_PROXY=proxy,
                   SSL_CERT_FILE=str(cert), OPENAI_API_KEY=FIXTURE_KEY, NO_PROXY="127.0.0.1,localhost")
        env.pop("DEEPSEEK_API_KEY", None)
        with service(binary, env) as url:
            api = Client(url, tokens)
            project, legacy, _ = seed(api, "openai", "Pinned counter replay goal.", "counter-comparison")
            base = must(api, "owner", "GET", project + "/agent-configs/provider-test")["config"]
            snap_by_case = dict(fixture_sources(api, project, historical))
            manifest_route = project + "/agent-manifests"
            init = dict(profile="provider-test", version=1, request_key="manifest", contract_version=2,
                        result_profile="counter-comparison", provider_protocol=deployment["protocol"])
            assert must(api, "owner", "POST", manifest_route, dict(init,prompt_profile_version=1), 201) == legacy
            must(api, "owner", "POST", manifest_route, dict(init,prompt_profile_version=2), 409)
            conflict = must(api, "owner", "POST", manifest_route,
                            dict(init,prompt_profile_version=2,request_key="changed-prompt"), 409)
            assert conflict["reason"] == "manifest_prompt_profile_changed"
            must(api, "owner", "POST", manifest_route, dict(init,prompt_profile_version=4), 400)
            must(api, "owner", "POST", manifest_route,
                 dict(init,prompt_profile_version=2,result_profile="export-field-check"), 400)
            must(api, "editor", "POST", manifest_route, dict(init,prompt_profile_version=2), 403)

            versions = {1: legacy}
            for version, name in ((2, "counter-enum"), (3, "counter-observation")):
                must(api, "owner", "POST", project + "/agent-configs", {"profile":name,"config":base}, 201)
                q = dict(init, profile=name, request_key=name, prompt_profile_version=version)
                versions[version] = must(api, "owner", "POST", manifest_route, q, 201)
                assert must(api, "owner", "POST", manifest_route, q, 201) == versions[version]
                assert must(api, "owner", "GET", f"{manifest_route}/{versions[version]['id']}") == versions[version]
            must(api, "owner", "POST", project + "/agent-configs", {"profile":"export-control","config":base}, 201)
            exporter = must(api, "owner", "POST", manifest_route,
                            dict(init,profile="export-control",request_key="export-control",result_profile="export-field-check"), 201)
            pins = {version: man["contracts"] for version, man in versions.items()}
            assert [pins[v]["profile_ref"]["version"] for v in (1,2,3)] == [1,2,3]
            for field in ("result_schema_ref","policy_ref","provider_protocol_ref"):
                assert pins[1][field] == pins[2][field] == pins[3][field]
            assert len({pins[v]["profile_ref"]["sha256"] for v in (1,2,3)}) == 3

            summaries = {}
            for case, snapshot in snap_by_case.items():
                runs = {1:exporter} if case == "observed-exporter" else versions
                sent = {}
                for version, man in runs.items():
                    turn, _ = start(api, project, man, snapshot, f"{case}-v{version}",
                                    message=f"Synthetic provider control {case}. Use the current citations.")
                    row = wait(api, project, turn)
                    body = check_wire(row, deployment)
                    assert row["wire_request_sha256"] == requests[-1]["sha256"]
                    assert row["contracts"] == man["contracts"]
                    expected = "succeeded" if case == "observed-exporter" else "invalid_output"
                    assert row["state"] == expected
                    sent[version] = {"state":row["state"], "body_utf8":body, "sha256":requests[-1]["sha256"],
                                     "input_bytes":row["capacity"]["input_bytes"], "contracts":row["contracts"]}
                summaries[case] = sent

            counter = summaries["observed-known"]
            systems = {version:json.loads(row["body_utf8"])["messages"][0]["content"]
                       for version,row in counter.items()}
            enum, obs = [
                text for text in systems[3].splitlines()
                if text.startswith(("The judgment field","The observations field"))
            ]
            assert systems[2].replace("\n" + enum, "", 1) == systems[1]
            assert systems[3].replace("\n" + obs, "", 1) == systems[2]
            for case, sent in summaries.items():
                if case == "observed-exporter":
                    assert enum not in sent[1]["body_utf8"]
                    continue
                payloads = {version:json.loads(row["body_utf8"]) for version,row in sent.items()}
                for version in (2,3):
                    assert payloads[version]["messages"][1:] == payloads[1]["messages"][1:]
                    assert {k:v for k,v in payloads[version].items() if k!="messages"} == {
                        k:v for k,v in payloads[1].items() if k!="messages"}
            assert sql("SELECT count(*) FROM executions") == "0"
            assert len(requests) == 13
    return {"mode":"real service, disposable PostgreSQL and local TLS; immutable archived replies",
            "provider_fixture_requests":len(requests),"external_model_calls":0,"tool_executions":0,
            "prompt_v2_delta":enum,"prompt_v3_delta_from_v2":obs,"cases":summaries}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out",type=Path,required=True)
    args = parser.parse_args()
    with TemporaryDirectory(prefix="b051-pg-",dir="/tmp") as pg, TemporaryDirectory(prefix="b051-app-",dir="/tmp") as app:
        with database(Path(pg)) as (dsn, sql, _):
            persist(args.out, exercise(Path(app),dsn,sql))
    print("PASS 13 formal-service TLS replays, profile pins, immutable history and unchanged validation")
