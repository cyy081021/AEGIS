"""Verify the joint A01 projection and B01 Provider through the normal service."""
import argparse
import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory

from acceptance import database
from core_c1_joint import pin
from core_c3_flash import encode, persist
from core_c3_run import wait
from core_r1_faults import Service
from http_fixture import Client, must
from provider_runtime_b01 import (
    DEPLOYMENTS, FIXTURE_KEY, check_wire, cloud_fixture, environment, freeze, received, seed, sha, start,
)

SUPPORTED = ("archive-draft", "document-review", "experiment-draft", "export-field-check")
UNSUPPORTED = ("context-selection-v2", "document-feedback")
PREFIX = "I01 synthetic capacity control "
DETAIL = ("This fixed local exporter example is a training record. Compare the public identifier "
          "and count separately from process exit status. Cite exact current source numbers. "
          "Only evaluate the two supplied synthetic cases. State remaining uncertainty when applicable. "
          "Do not perform or request another experiment.\n")
NORMAL = 'The normal control recorded [{"public_id":"paper","count":7}]. Exit status was zero.\n'
MISSING = 'The missing-id control recorded [{"public_id":"","count":7}]. Exit status was zero.\n'


def publish(api, project, profile, kind, request_key, expected=201):
    return must(api, "owner", "POST", project + "/agent-manifests", {
        "profile": profile, "version": 1, "contract_version": 2, "request_key": request_key,
        "provider_protocol": DEPLOYMENTS["openai"]["protocol"], "result_profile": kind,
    }, expected)


def fixture_reply(payload, wire, mode):
    third = mode.endswith("three")
    outcome = {
        "schema_version": 1,
        "judgment": "observed_nonconformance" if third else "observed_conformance",
        "hypothesis": "Only the documented synthetic exporter observations are tested.",
        "observations": [{"text": "The pinned control supports this draft.", "source_indices": [2 if third else 1]}],
        "conditions": ["The fixed synthetic input and its corresponding output."],
        "unresolved": [],
        "recommendation": {"action": "finish", "rationale": "Fixed output; no new experiment.",
                           "source_indices": [2 if third else 1]},
    }
    return {
        "model": wire["model"],
        "choices": [{"finish_reason": "stop", "message": {"content": encode(outcome).decode()}}],
        "usage": {"prompt_tokens": 777, "completion_tokens": 90, "prompt_tokens_details":
                  {"cached_tokens": 0, "cache_write_tokens": 0}, "completion_tokens_details": {"reasoning_tokens": 10}},
    }


def material_pin(api, project, name, content):
    mat = must(api, "editor", "POST", project + "/materials", {"name": name, "body": content}, 201)
    return pin("material", mat["id"], name, content.encode())


def next_turn(api, project, earlier, snap, name, question):
    route = project + "/conversations/" + str(earlier["conversation_id"])
    conversation = must(api, "editor", "GET", route)
    body = {"context_snapshot_id": snap["id"], "content": question, "revision": conversation["revision"],
            "request_key": name}
    return must(api, "editor", "POST", route + "/messages", body, 202)


def question(mode):
    instruction = ("Does a blank public identifier in a success row conform to the rule requiring the missing "
                   "identifier to reject the record? Answer with the export-field-check result, cite evidence "
                   "and recommend finish." if mode.endswith("three") else "Record this supplied comparison.")
    return PREFIX + mode + ". " + instruction + "\n" + DETAIL * 2


def metrics(row, deployment):
    wire = check_wire(row, deployment)
    source = row["effective_messages_utf8"]
    start_at = wire.index('"messages":') + len('"messages":')
    _, end_at = json.JSONDecoder().raw_decode(wire, start_at)
    assert wire[start_at:end_at] == source
    cap = row["capacity"]
    assert cap["messages_sha256"] == row["input_sha256"] == sha(source.encode())
    assert row["provider_prompt_tokens"] is None
    assert not {"input_tokens", "context_window", "output_reserve"} & cap.keys()
    return {"effective_messages_bytes": len(source.encode()), "http_body_bytes": len(wire.encode()),
            "deployed_byte_limit": cap["max_input_bytes"], "request_sha256": sha(wire.encode())}


def projection(row, previous, snap, q):
    msgs = row["effective_messages"]
    aliases = []
    for msg in msgs:
        header = msg["content"].partition("\n")[0]
        if header.startswith('{"history_to_current_citations":'):
            aliases.append(json.loads(header))
    assert len(aliases) == 1, aliases
    assert aliases[0]["history_to_current_citations"] == {"1": 1}
    assert msgs[-1] == {"role": "user", "content": q}
    assert msgs[-3] == previous["effective_messages"][-2]
    current = [json.loads(m["content"]) for m in msgs[-3:-1]]
    for observed, pinned in zip(current, snap["fixed_sources"], strict=True):
        assert observed["content"] == pinned["content"] and observed["version"] == pinned["version"]
        assert observed["range"] == pinned["range"] and observed["excerpt_sha256"] == pinned["excerpt_sha256"]
    assert sum("normal control recorded" in msg["content"] for msg in msgs) == 1
    return aliases[0]


def new_fixture(api, p, manifest, snaps, label):
    one, _ = start(api, p, manifest, snaps[0], label + "-one", question(label + "-one"))
    first = wait(api, p, one)
    assert first["state"] == "succeeded", first["state"]
    two = next_turn(api, p, first, snaps[1], label + "-two", question(label + "-two"))
    second = wait(api, p, two)
    assert second["state"] == "succeeded", (second["state"], second.get("capacity_status"), second.get("capacity"))
    return [first, second]


def run_case(tmp, dsn, sql, live):
    binary, env, tokens = environment(tmp, dsn)
    config = tmp / "provider.json"
    small = DEPLOYMENTS["openai"]
    large = dict(small, max_input_bytes=16384)
    persist(config, {"version": 1, "providers": [small]})
    env["AEGIS_CLOUD_PROVIDER_FILE"] = str(config)
    live_key = env.pop("OPENAI_API_KEY", "")
    env.pop("DEEPSEEK_API_KEY", None)
    if live and not live_key:
        raise SystemExit("Missing local OpenAI deployment credential")
    with cloud_fixture(tmp, fixture_reply) as (proxy, cert, frames, release):
        test_env = dict(env, OPENAI_API_KEY=FIXTURE_KEY, HTTPS_PROXY=proxy, SSL_CERT_FILE=str(cert),
                        NO_PROXY="localhost,127.0.0.1")
        app = Service(binary, test_env)
        try:
            api = Client(app.start(), tokens)
            p, old_manifest, objective = seed(api, "openai",
                "Synthetic property: a missing public identifier must yield an explicit rejection. "
                "The result applies only to the supplied fixture.", "export-field-check")
            typed = Client(api.base.replace("/v1/projects", "/v2/projects"), tokens)
            normal = material_pin(api, p, "normal", NORMAL + ("示例 α <normal> & fixed.\n" * 51))
            missing = material_pin(api, p, "missing", MISSING + ("示例 β <negative> & fixed.\n" * 95))
            snaps = [objective, freeze(typed, p, [normal]), freeze(typed, p, [normal, missing])]
            supported = {kind: publish(api, p, "provider-test", kind, "matrix-" + kind)["id"]
                         for kind in SUPPORTED}
            unsupported = {kind: publish(api, p, "provider-test", kind, "matrix-" + kind, 400)
                           for kind in UNSUPPORTED}
            assert all(error.get("reason") == "unsupported_result_contract"
                       for error in unsupported.values()), unsupported
            old = new_fixture(api, p, old_manifest, snaps, "original")
            old_summary = [metrics(row, small) for row in old]
            before = len(frames)
            ask = question("original-three")
            turn = next_turn(api, p, old[-1], snaps[2], "old-limit", ask)
            rejected = wait(api, p, turn)
            assert rejected["state"] == "input_rejected" and rejected["capacity_status"] == "budget_exceeded", rejected
            assert rejected["capacity"]["input_bytes"] > small["max_input_bytes"]
            assert "provider_dispatch" not in rejected and len(frames) == before
            mapping = projection(rejected, old[-1], snaps[2], ask)
            app.kill()

            persist(config, {"version": 1, "providers": [large]})
            api = Client(app.start(), tokens)
            drift, _ = start(api, p, old_manifest, snaps[0], "old-manifest-drift", question("drift"))
            stale = wait(api, p, drift)
            assert stale["state"] == "input_rejected" and stale["capacity_status"] == "deployment_changed", stale
            assert "provider_dispatch" not in stale and len(frames) == before
            cfg = must(api, "owner", "GET", p + "/agent-configs/provider-test")["config"]
            must(api, "owner", "POST", p + "/agent-configs",
                 {"profile": "provider-i01-expanded", "config": cfg}, 201)
            manifest = publish(api, p, "provider-i01-expanded", "export-field-check", "explicit-expanded")
            assert manifest["id"] != old_manifest["id"]
            new = new_fixture(api, p, manifest, snaps, "expanded")
            samples = [metrics(row, large) for row in new]
            ask = question("expanded-three")
            if live:
                app.kill()
                cloud_env = dict(env, OPENAI_API_KEY=live_key)
                cloud_env.pop("SSL_CERT_FILE", None)
                app = Service(binary, cloud_env)
                api = Client(app.start(), tokens)
            before_final = len(frames)
            turn = next_turn(api, p, new[-1], snaps[2], "explicit-third", ask)
            final = wait(api, p, turn)
            pair = metrics(final, large)
            assert pair["effective_messages_bytes"] > small["max_input_bytes"], pair
            assert projection(final, new[-1], snaps[2], ask) == mapping
            receipt = final["provider_dispatch"]["receipt"]
            if not live:
                assert receipt and receipt["http_status"] == 200, final["state"]
                assert final["state"] == "succeeded" and len(frames) == before_final + 1
                assert frames[-1]["sha256"] == pair["request_sha256"]
                assert receipt["usage"]["input_tokens"] == 777
            else:
                assert len(frames) == before_final
            route = p + "/invocations/" + str(final["id"])
            must(api, "viewer", "GET", route, expected=404)
            assert sql("SELECT count(*) FROM executions") == "0"
            assert sql("SELECT count(*) FROM coreb_provider_dispatches") == "5"
            return {"mode": "official_https_third_turn" if live else "local_tls",
                    "vendor_calls": int(live), "tool_executions": 0, "fixture_dispatches": frames,
                    "supported_profiles": supported, "unsupported_profiles": unsupported,
                    "original_manifest_id": old_manifest["id"], "explicit_new_manifest_id": manifest["id"],
                    "original_first_two": old_summary, "original_8192_rejection": rejected,
                    "deployment_change_rejection": stale, "expanded_first_two": samples,
                    "projection_mapping": mapping, "expanded_third": final, "expanded_third_metrics": pair}
        finally:
            app.kill()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--live", action="store_true")
    args = parser.parse_args()
    with TemporaryDirectory(prefix="aegis-i01-", dir="/tmp") as work:
        tmp = Path(work)
        with database(tmp) as (dsn, sql, _):
            result = run_case(tmp, dsn, sql, args.live)
    credential = os.environ.get("OPENAI_API_KEY") if args.live else None
    if credential:
        assert credential.encode() not in encode(result)
    assert FIXTURE_KEY.encode() not in encode(result)
    persist(args.out, result)
    print(result["mode"], result["expanded_third"]["state"], result["expanded_third_metrics"], flush=True)


if __name__ == "__main__":
    main()
