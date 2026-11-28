"""Exercise raw-history parent integrity after restart in a disposable project."""

import argparse
import json
from pathlib import Path
from tempfile import TemporaryDirectory

from acceptance import database
from core_c1_joint import pin
from core_c3_flash import persist
from core_r1_faults import Service
from core_r1_slices import upload
from http_fixture import Client, must
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, cloud_fixture, environment, freeze, seed, start, wait


def draft(_payload, wire, _mode):
    return {"model": wire["model"], "choices": [{"finish_reason": "stop", "message": {"content": json.dumps(
        {"schema_version": 1, "judgment": "pending", "hypothesis": "Only evaluate the pinned sample.",
         "observations": [], "conditions": ["This is a fixture."], "unresolved": [],
         "recommendation": {"action": "finish", "rationale": "No experiment in this permission test.", "source_indices": [1]}}
    )}}]}


def exercise(tmp, dsn, sql, restart):
    binary, env, tokens = environment(tmp, dsn)
    blobs = tmp / "blobs"
    blobs.mkdir(mode=0o700)
    config = tmp / "provider.json"
    persist(config, {"version": 1, "providers": [dict(DEPLOYMENTS["openai"], max_input_bytes=16384)]})
    with cloud_fixture(tmp, draft) as (proxy, cert, frames, _):
        env.update(AEGIS_CLOUD_PROVIDER_FILE=str(config), AEGIS_BLOB_DIR=str(blobs), OPENAI_API_KEY=FIXTURE_KEY,
                   HTTPS_PROXY=proxy, SSL_CERT_FILE=str(cert), NO_PROXY="localhost,127.0.0.1")
        env.pop("DEEPSEEK_API_KEY", None)
        app = Service(binary, env)
        try:
            url = app.start()
            api = Client(url, tokens)
            typed = Client(url.replace("/v1/projects", "/v2/projects"), tokens)
            project, manifest, current = seed(api, "openai", "Current target uses only the designated revised fixture.", "export-field-check")
            material = must(api, "editor", "GET", project)["materials"][0]["id"]
            body = "Earlier fixture for another version and environment.\n".encode()
            artifact = upload(api, project, material, "history", "history-specimen", body)
            older = freeze(typed, project, [pin("artifact", artifact["id"], "history", body, version=artifact["version"])])
            first, _ = start(api, project, manifest, older, "history-start")
            first_ledger = wait(api, project, first)
            assert first_ledger["state"] == "succeeded" and len(frames) == 1
            history_route = f"{project}/conversations/{first['id']}"
            before = must(api, "editor", "GET", history_route)
            append = {"request_key": "after-restart", "revision": before["revision"], "context_snapshot_id": current["id"],
                      "content": "Synthetic provider control resume. Apply the revised target, not the earlier environment."}

            app.kill()
            restart()
            url = app.start()
            api = Client(url, tokens)
            typed = Client(url.replace("/v1/projects", "/v2/projects"), tokens)
            assert must(api, "editor", "GET", history_route) == before
            key = artifact["sha256"]
            historical_blob = blobs / key[:2] / (key + ".blob")
            assert historical_blob.read_bytes() == body
            holding = tmp / "held-fixture"
            historical_blob.rename(holding)
            try:
                blocked = must(api, "editor", "POST", history_route + "/messages", append, 409)
                assert blocked["reason"] == "history_source_unavailable" and len(frames) == 1
                assert must(api, "editor", "GET", history_route) == before
            finally:
                holding.rename(historical_blob)
            follow = must(api, "editor", "POST", history_route + "/messages", append, 202)
            row = wait(api, project, follow)
            assert row["state"] == "succeeded" and len(frames) == 2
            assert sum(body.decode() in m["content"].replace("\\n", "\n") for m in row["effective_messages"]) == 1
            assert row["effective_messages"][-1]["content"] == append["content"]
            assert row["provider_dispatch"]["request_sha256"] == frames[-1]["sha256"]
            extra = must(api, "editor", "POST", project+"/materials",
                         {"name":"control note", "body":"Keep the revised version scope explicit."}, 201)
            reordered = freeze(typed, project, [
                pin("material", material, "fixed-evidence", b"Current target uses only the designated revised fixture."),
                pin("material", extra["id"], "note", b"Keep the revised version scope explicit."),
                pin("artifact", artifact["id"], "history", body, version=artifact["version"]),
            ])
            head = must(api, "editor", "GET", history_route)
            turn = must(api, "editor", "POST", history_route+"/messages",
                        {"request_key":"reordered", "revision":head["revision"], "context_snapshot_id":reordered["id"],
                         "content":"Synthetic provider control reordered. Read the current version and historical comparison."}, 202)
            reindexed = wait(api, project, turn)
            assert reindexed["state"] == "succeeded" and len(frames) == 3
            current_third = json.loads(reindexed["effective_messages"][-2]["content"])
            assert json.loads(first_ledger["effective_messages"][-2]["content"]) == dict(
                current_third, citation_index=1, snapshot_ordinal=1)
            assert any(m["content"].startswith('{"history_to_current_citations":{"1":3}}\n')
                       for m in reindexed["effective_messages"])
            assert reindexed["provider_dispatch"]["request_sha256"] == frames[-1]["sha256"]
            must(api, "owner", "PUT", project + "/members", {"member": "editor", "role": "viewer"}, 204)
            downgrade = api.request("editor", "GET", history_route)[0]
            must(api, "owner", "PUT", project + "/members", {"member": "editor", "role": "editor"}, 204)
            after_regrant = api.request("editor", "GET", history_route)[0]
            snapshot_regrant = typed.request("editor", "GET", f"{project}/fixed-context-snapshots/{older['id']}")[0]
            assert (downgrade, after_regrant, snapshot_regrant) == (403, 403, 404)
            assert sql("SELECT count(*) FROM executions") == "0"
            return {"scope": "disposable PostgreSQL, local TLS, controlled fixture reply", "initial_invocation": first_ledger,
                    "restart_snapshot_unchanged": True, "missing_historical_blob": blocked, "dispatches_while_missing": 0,
                    "resumed_invocation": row, "downgraded_read_status": downgrade, "regranted_read_status": after_regrant,
                    "regranted_snapshot_status": snapshot_regrant,
                    "reindexed_invocation": reindexed, "reindexed_historical_source": {"1":3},
                    "new_experiments": 0, "vendor_calls": 0}
        finally:
            app.kill()


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    with TemporaryDirectory(prefix="a03-history-", dir="/tmp") as folder:
        tmp = Path(folder)
        with database(tmp) as (dsn, sql, restart):
            result = exercise(tmp, dsn, sql, restart)
    persist(args.out, result)
    print("PASS historical source loss blocks reuse, restored fixed bytes resume, revoked epoch never reopens")
