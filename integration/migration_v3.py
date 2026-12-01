"""Regression for v2→v3 rollback, replay, data preservation, and restore compatibility."""
import hashlib
import json
import os
from pathlib import Path
import secrets
import subprocess
import tarfile
import tempfile

from acceptance import EXPECTED_CURRENT_SCHEMA, ROOT, database, run, service
from http_fixture import Client, must

V2 = "f2e4f13"


def check(actual, expected):
    if actual != expected:
        raise AssertionError((actual, expected))


def historical_v2(tmp):
    archive = tmp / "v2.tar"
    run(["git", "archive", "--format=tar", "--output", archive, V2], cwd=ROOT)
    source = tmp / "v2-source"
    source.mkdir()
    with tarfile.open(archive) as files:
        files.extractall(source, filter="data")
    binary = tmp / "aegis-v2"
    run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=source)
    return binary


def snapshot(sql):
    tables = [("projects", "id"), ("members", "project_id,actor"), ("materials", "id"),
              ("evidence", "id"), ("jobs", "id"), ("audit_events", "id")]
    result = {name: json.loads(sql(f"SELECT json_agg(to_jsonb(r) - ARRAY['managed_actor','managed_actor_generation','managed_generation','managed_run_id','managed_step_key'] ORDER BY {order}) FROM {name} r"))
              for name, order in tables}
    return result


def exercise(tmp, dsn, sql):
    old = historical_v2(tmp)
    new = tmp / "aegis-v3"
    run(["go", "build", "-o", new, "./cmd/aegis"], cwd=ROOT)
    pg = Path(os.getenv("PGBIN") or run(["pg_config", "--bindir"]).stdout.strip())
    tokens = {actor: secrets.token_urlsafe(32) for actor in ("owner", "editor", "viewer")}
    identities = tmp / "identities.json"
    identities.write_text(json.dumps({actor: hashlib.sha256(token.encode()).hexdigest()
                                      for actor, token in tokens.items()}))
    env = dict(os.environ, AEGIS_DSN=dsn, AEGIS_ADDR="127.0.0.1:0", AEGIS_WORKERS="0",
               AEGIS_IDENTITIES=str(identities))
    run([old, "init"], env=env)
    with service(old, env) as url:
        api = Client(url, tokens)
        project = "/" + str(must(api, "owner", "POST", "", {"name": "v2 to v3 fixture"}, 201)["id"])
        for actor, role in (("editor", "editor"), ("viewer", "viewer")):
            must(api, "owner", "PUT", project + "/members", {"member": actor, "role": role}, 204)
        material = must(api, "editor", "POST", project + "/materials",
                        {"name": "existing material", "body": "preserve this body"}, 201)["id"]
        evidence = must(api, "editor", "POST", project + "/evidence",
                        {"material_id": material, "note": "existing evidence"}, 201)["id"]
        blocked = must(api, "editor", "POST", project + "/jobs", {"material_id": material}, 201)["id"]
        must(api, "editor", "POST", f"{project}/jobs/{blocked}/block", {"revision": 0}, 204)
        status,keyed = api.request("editor", "POST", project + "/jobs", {"material_id": material}, {"Idempotency-Key":"history-key"})
        check(status,201)
        queued=keyed["id"]

    check(sql("SELECT version FROM aegis_version"), "2")
    before = snapshot(sql)
    check(before["evidence"][0]["id"], evidence)
    jobs_before = before["jobs"]
    check([(row["state"], row["revision"]) for row in jobs_before], [("blocked", 1), ("queued", 0)])
    backup = tmp / "pre-v3.dump"
    run([pg / "pg_dump", "-Fc", "-f", backup, dsn])

    # A conflicting index is deliberately reached late, after artifact and graph DDL.
    run([pg / "psql", "-XAt", "-v", "ON_ERROR_STOP=1", dsn, "-c",
         "CREATE TABLE collision(id int); CREATE INDEX goal_acceptances_page ON collision(id)"])
    rejected = subprocess.run([new, "migrate"], env=env, text=True, capture_output=True, timeout=8)
    if rejected.returncode == 0 or "goal_acceptances_page" not in rejected.stderr:
        raise AssertionError((rejected.returncode, rejected.stderr))
    check(sql("SELECT version FROM aegis_version"), "2")
    check(sql("SELECT count(*) FROM information_schema.tables WHERE table_schema=current_schema() AND table_name IN ('artifacts','artifact_versions','graph_nodes','findings','goal_acceptances')"), "0")
    check(snapshot(sql), before)

    run([pg / "psql", "-XAt", "-v", "ON_ERROR_STOP=1", dsn, "-c", "DROP TABLE collision"])
    run([new, "migrate"], env=env)
    run([new, "init"], env=env)
    check(sql("SELECT version FROM aegis_version"), str(EXPECTED_CURRENT_SCHEMA))
    check(snapshot(sql), before)
    revisions = json.loads(sql("SELECT json_agg(json_build_object('id',id,'revision',revision) ORDER BY id) FROM jobs"))
    check(revisions, [{"id": int(blocked), "revision": 1}, {"id": int(queued), "revision": 0}])
    with service(new, env) as url:
        api = Client(url, tokens)
        old_blocked = must(api, "viewer", "GET", f"{project}/jobs/{blocked}")
        old_queued = must(api, "viewer", "GET", f"{project}/jobs/{queued}")
        check((old_blocked["state"], old_blocked["revision"]), ("blocked", 1))
        check((old_queued["state"], old_queued["revision"]), ("queued", 0))
        status,replay=api.request("editor","POST",project+"/jobs",{"material_id":material},{"Idempotency-Key":"history-key"})
        check((status,replay["id"]),(201,queued))
        check(must(api, "viewer", "GET", project)["materials"][0]["body"], "preserve this body")
        artifact = must(api, "editor", "POST", project + "/artifacts",
                        {"material_id": material, "name": "new archive for old material", "filename": "sample.txt",
                         "content_base64": "djM="}, 201)
        check(must(api, "viewer", "GET", f"{project}/artifacts/{artifact['id']}/versions/1")["content_base64"], "djM=")
    print(f"PASS v2→v{EXPECTED_CURRENT_SCHEMA} migration preserves full legacy rows, rolls back late DDL conflict, and replays cleanly")

    run([pg / "psql", "-XAt", "-v", "ON_ERROR_STOP=1", dsn, "-c", "CREATE DATABASE restored_v2"])
    restored = dsn.replace("dbname=postgres", "dbname=restored_v2")
    run([pg / "pg_restore", "--exit-on-error", "--dbname", restored, backup])
    def restored_sql(statement):
        return run([pg / "psql", "-XAt", "-v", "ON_ERROR_STOP=1", restored, "-c", statement]).stdout.strip()
    check(restored_sql("SELECT version FROM aegis_version"), "2")
    check(snapshot(restored_sql), before)
    with service(old, dict(env, AEGIS_DSN=restored)) as url:
        api = Client(url, tokens)
        check(must(api, "viewer", "GET", f"{project}/jobs/{blocked}")["state"], "blocked")
        check(must(api, "viewer", "GET", f"{project}/jobs/{queued}")["state"], "queued")
    print("PASS pre-v3 dump restored and readable by exact f2e4f13 binary")

    sql("ALTER TABLE finding_reviews DISABLE TRIGGER retain_review")
    refused = subprocess.run([new, "serve"], env=env, text=True, capture_output=True, timeout=8)
    if refused.returncode == 0 or f"schema version {EXPECTED_CURRENT_SCHEMA} is incomplete" not in refused.stderr:
        raise AssertionError(("disabled review history guard", refused.stderr))
    print(f"PASS service refuses v{EXPECTED_CURRENT_SCHEMA} with disabled review history guard")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="aegis-v3-migration-", dir="/tmp") as folder:
        with database(Path(folder)) as (dsn, sql, _):
            exercise(Path(folder), dsn, sql)
