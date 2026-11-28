"""Re-run the C.2 history controls on the current schema using ordinary documents."""

import argparse
import base64
from pathlib import Path
from tempfile import TemporaryDirectory

from acceptance import database, service
from agent_local_model import local_server
from agent_v040 import permission
from core_c1_joint import completion, recording_relay
from core_c1_tokenizer import write_contract
from core_c2_quality import create, fixture_response, seed, summary_score
from core_c2_reuse import exercise_reuse
from core_c3_flash import persist
from http_fixture import Client, must
from migration_core_c1 import restored_env
from migration_v4 import blob_backup
from research_acceptance import environment, prepare


def exercise(tmp, dsn, sql, restart, args):
    binary, env, tokens = environment(tmp, dsn)
    blobs = tmp / "blob-store"
    blobs.mkdir(mode=0o700)
    with local_server(args.server.resolve(), args.model.resolve()) as native, recording_relay(native, fixture_response) as relay:
        endpoint, calls, gate, _ = relay
        contract = write_contract(tmp / "capacity.json", endpoint, args.server, args.model, reserve=384)
        gate["mode"] = "fixture"
        env.update(AEGIS_MODEL_ENDPOINT=endpoint, AEGIS_MODEL_ID="aegis-synthetic",
                   AEGIS_MODEL_CAPACITY_FILE=str(contract), AEGIS_BLOB_DIR=str(blobs))
        with service(binary, env) as url:
            api = Client(url, tokens)
            project, material, _ = prepare(api)
            for key in ("model.invoke@1", "words@1"):
                permission(api, project, key)
            session = seed(api, project, material)
            route = f"{project}/conversations/{session['id']}"
            original = must(api, "editor", "GET", route)
            summary = must(api, "editor", "POST", route + "/history-summaries",
                           {"request_key":"recover-visible-prefix", "through_seq":original["messages"][-1]["seq"]}, 201)
            score = summary_score(summary, session)
            controls = exercise_reuse(api, project, tokens, session["manifest"], session["snaps"][-1], session["id"],
                                      summary, sql, gate=gate, calls=calls)
            assert must(api, "editor", "GET", route) == original
            paths = {route: original, route + f"/history-summaries/{summary['version']}":summary}
            for entry in session["ledgers"]:
                paths[project + f"/invocations/{entry['id']}"] = entry
            large = create(api, project, session["manifest"], session["snaps"][-1],
                           "sealed-large-receipt", "Capture the long fixture envelope.")
            receipt = completion(api, project, large, {"succeeded"})
            assert receipt["output_receipt"]["storage"] == "file_sha256"
            range_path = f"{project}/invocations/{large['invocation_id']}/output?offset=64000&limit=100"
            part = must(api, "editor", "GET", range_path)
            assert base64.b64decode(part["content_base64"]) == calls[-1]["response_utf8"].encode()[64000:64100]
            paths[range_path] = part
        request_count = len(calls)
        restart()
        backup_dir = tmp / "paired"
        backup = blob_backup.backup(dsn, blobs, backup_dir)
        assert backup["objects"], "fixture did not produce a file-backed receipt"
        restored = restored_env(tmp, "a02_restore", env, backup_dir, sql)
        for target in (env, restored):
            with service(binary, target) as url:
                api = Client(url, tokens)
                for path, value in paths.items():
                    assert must(api, "editor", "GET", path) == value
        assert len(calls) == request_count
        persist(args.out, {"schema": int(sql("SELECT version FROM fixed_context_schema")),
                           "comparison": "fixture replies, native tokenizer, actual PostgreSQL, no experimental execution",
                           "restarted_then_restored": list(paths), "new_recovery_requests":0,
                           "blob_objects":len(backup["objects"]), "source_retention":score,
                           "permission_controls":controls})
        print("PASS current history reconstruction, revocation/epoch/isolation, repeated read after restart and paired restore")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    for flag in ("server", "model", "out"):
        parser.add_argument("--" + flag, type=Path, required=True)
    args = parser.parse_args()
    with TemporaryDirectory(prefix="a02-history-", dir="/tmp") as folder, database(Path(folder)) as (dsn, sql, restart):
        exercise(Path(folder), dsn, sql, restart, args)
