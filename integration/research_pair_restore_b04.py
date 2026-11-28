"""Independent restore of actual B03/A03 product state using synthetic Provider receipts."""

import argparse
import base64
import hashlib
import json
from pathlib import Path
import shutil
import subprocess
from tempfile import TemporaryDirectory

from acceptance import database, service
from core_c3_flash import persist
from export_check_faults_b03 import test
from http_fixture import Client, must
from migration_v4 import blob_backup, raw


def sha(data):
    return hashlib.sha256(data).hexdigest()


def restored_reads(api, project, cases):
    typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
    result = {}
    content = {}
    roles = ("stdout", "stderr", "parsed")
    for name in ("restart", "unknown", "execution_unknown"):
        expected = cases[name]["view"]
        route = f"{project}/export-checks/{expected['id']}"
        result[route] = must(api, "editor", "GET", route)
        assert result[route] == expected
        for ref in expected["invocations"]:
            path = f"{project}/invocations/{ref['id']}"
            row = must(api, "editor", "GET", path)
            result[path] = row
            assert row["state"] == ref["state"]
            if row["wire_request_sha256"] and ref.get("request_sha256"):
                assert row["wire_request_sha256"] == ref["request_sha256"]
            if (receipt := row.get("output_receipt")) and receipt["storage"] == "file_sha256":
                chunks = []
                for offset in range(0, receipt["byte_length"], 65536):
                    view = must(api, "editor", "GET", f"{path}/output?offset={offset}&limit=65536")
                    chunk = base64.b64decode(view["content_base64"], validate=True)
                    assert sha(chunk) == view["excerpt_sha256"]
                    chunks.append(chunk)
                body = b"".join(chunks)
                assert len(body) == receipt["byte_length"] and sha(body) == receipt["sha256"]
                content[path + "/output"] = body
            snap_path = f"{project}/fixed-context-snapshots/{ref['snapshot_id']}"
            result[snap_path] = must(typed, "editor", "GET", snap_path)
        for action in expected["actions"]:
            path = f"{project}/research-executions/{action['execution_id']}"
            execution = must(api, "editor", "GET", path)
            result[path] = execution
            for item in execution["input_members"] + execution["output_members"]:
                artifact_path = f"{project}/artifacts/{item['artifact_id']}/versions/{item['artifact_version']}/content"
                data = raw(api, "editor", "GET", artifact_path)
                assert sha(data) == item["sha256"]
                content[artifact_path] = data
            if (obs := action.get("observation")) is not None:
                assert {item["role"] for item in execution["output_members"]} == set(roles)
                assert str(execution["evidence_id"]) == str(obs["evidence_id"])
                for path in (f"{project}/graphs/exploration/nodes/{obs['observation_id']}?version=1",
                             f"{project}/research-executions/{action['execution_id']}/output-evidence"):
                    result[path] = must(api, "editor", "GET", path)
    return result, content


def negative_restore(tmp, dsn, sql, bundle, name, mutate, expected_exception, message):
    altered = tmp / (name + "-bundle")
    shutil.copytree(bundle, altered)
    mutate(altered)
    sql("CREATE DATABASE b04_" + name)
    target_dsn = dsn.replace("dbname=postgres", "dbname=b04_" + name)
    target = tmp / (name + "-blobs")
    before = set(tmp.iterdir())
    try:
        blob_backup.restore(target_dsn, altered, target)
    except expected_exception as exc:
        assert message in str(exc), str(exc)
    else:
        raise AssertionError(name + " unexpectedly restored")
    assert set(tmp.iterdir()) == before and not target.exists()
    assert blob_backup.once(target_dsn, """SELECT count(*) FROM pg_class WHERE
        relnamespace=current_schema()::regnamespace AND relkind IN ('r','p','S','v','m','f')""") == "0"
    return {"relations": 0, "target_published": False, "staging_clean": True}


def pair(tmp, dsn, sql, binary, env, tokens, api, project, cases, frames, upgrade=None):
    original, original_bytes = restored_reads(api, project, cases)
    provider_archive = {path: value for path, value in original_bytes.items() if "/invocations/" in path}
    served = {sha(frame["response_utf8"].encode()) for frame in frames if frame.get("response_utf8")}
    assert len(provider_archive) >= 3 and all(sha(body) in served for body in provider_archive.values())
    bundle = tmp / "backup"
    manifest = blob_backup.backup(dsn, Path(env["AEGIS_BLOB_DIR"]), bundle)
    assert len(manifest["objects"]) >= 2
    target = tmp / "restored-blobs"
    sql("CREATE DATABASE b04_pair")
    independent_dsn = dsn.replace("dbname=postgres", "dbname=b04_pair")
    assert blob_backup.restore(independent_dsn, bundle, target) == manifest
    env = dict(env, AEGIS_DSN=independent_dsn, AEGIS_BLOB_DIR=str(target))
    if upgrade is not None:
        assert blob_backup.once(independent_dsn, "SELECT to_regclass('fixed_research_action_schema') IS NULL") == "t"
        subprocess.run([upgrade, "migrate"], env=env, check=True)
        assert blob_backup.once(independent_dsn, "SELECT version FROM fixed_research_action_schema") == "1"
        binary = upgrade
    counts_sql = """SELECT concat_ws('/',(SELECT count(*) FROM coreb_invocations),
        (SELECT count(*) FROM jobs),(SELECT count(*) FROM executions),(SELECT count(*) FROM export_check_runs),
        (SELECT count(*) FROM execution_fixture_attestations))"""
    counts = blob_backup.once(dsn, counts_sql)
    evidence_sql = "SELECT md5(jsonb_agg(to_jsonb(e) ORDER BY id)::text) FROM evidence e"
    evidence_digest = blob_backup.once(dsn, evidence_sql)
    wire_before = len(frames)
    with service(binary, env) as url:
        restored = Client(url, tokens)
        actual, actual_bytes = restored_reads(restored, project, cases)
        assert actual == original and actual_bytes == original_bytes
        path = f"{project}/export-checks/{cases['restart']['view']['id']}"
        assert restored.request("viewer", "GET", path)[0] in (403, 404)
    assert len(frames) == wire_before and blob_backup.once(independent_dsn, counts_sql) == counts
    assert blob_backup.once(independent_dsn, evidence_sql) == evidence_digest
    key = manifest["objects"][0]["key"]

    def corrupt_manifest(path):
        file = path / "manifest.json"
        changed = dict(manifest, db_sha256="0" * 64)
        file.write_text(json.dumps(changed))

    def conflicting_inventory(path):
        (path / "manifest.json").write_text(json.dumps(dict(manifest, objects=manifest["objects"][1:])))

    negatives = {
        "missing_blob": negative_restore(tmp, dsn, sql, bundle, "missing",
            lambda p: blob_backup.object_path(p / "blobs", key).unlink(), FileNotFoundError, ".blob"),
        "corrupt_manifest": negative_restore(tmp, dsn, sql, bundle, "manifest",
            corrupt_manifest, ValueError, "database archive checksum mismatch"),
        "late_inventory_rollback": negative_restore(tmp, dsn, sql, bundle, "inventory",
            conflicting_inventory, subprocess.CalledProcessError, "returned non-zero"),
    }
    return {"mode": "actual A03/B03 product service and R.1 tools, local deterministic Provider fixture",
            "base_schema": manifest["schema"], "context_schema": int(sql("SELECT version FROM fixed_context_schema")),
            "database_archive_sha256": manifest["db_sha256"], "blob_count": len(manifest["objects"]),
            "evidence_rows_match": True, "restored_legacy_a03_then_migrated": upgrade is not None,
            "runs": {name: cases[name]["view"] for name in ("restart", "unknown", "execution_unknown")},
            "restored_reads": original,
            "restored_byte_sources": {path: {"bytes":len(body), "sha256":sha(body)} for path, body in original_bytes.items()},
            "unchanged_counts": dict(zip(("invocations", "jobs", "executions", "research_runs", "fixture_receipts"),
                                 map(int, counts.split("/")), strict=True)),
            "new_model_requests": 0, "new_execution_records": 0, "negatives": negatives}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for option in ("server", "model", "out"):
        parser.add_argument("--" + option, type=Path, required=True)
    parser.add_argument("--baseline-binary", type=lambda path:Path(path).resolve())
    parser.add_argument("--upgrade-binary", type=lambda path:Path(path).resolve())
    args = parser.parse_args()
    if (args.baseline_binary is None) != (args.upgrade_binary is None):
        parser.error("provide --baseline-binary and --upgrade-binary together")
    from functools import partial
    with TemporaryDirectory(prefix="b04-pair-pg-", dir="/tmp") as pg, TemporaryDirectory(
            prefix="b04-pair-app-", dir="/tmp") as app:
        with database(Path(pg)) as (dsn, sql, _):
            result = test(Path(app), dsn, sql, args, paired_restore=partial(pair, upgrade=args.upgrade_binary),
                          baseline_binary=args.baseline_binary)
    assert not Path(pg).exists() and not Path(app).exists()
    result["temporary_clusters_and_blobs_cleaned"] = True
    persist(args.out, result)
    print("PASS independent successful and unknown research restore, exact reads and three publication failures")
