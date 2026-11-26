"""R.1 execution fault controls on a disposable PostgreSQL cluster and HTTP service."""
import hashlib
import json
import os
from pathlib import Path
import re
import secrets
import select
import subprocess
import tempfile
import time

from acceptance import ROOT, database, run
from core_a_fixtures import grant_scheduler
from core_r1_slices import upload
from http_fixture import Client, must
from research_acceptance import prepare
from runtime_v030 import grant


def sha(data):
    return hashlib.sha256(data).hexdigest()


def build_fixtures(tmp):
    names = {"a-export-v1": "a_export_v1", "a-export-v2": "a_export_v2", "b-counter": "b_counter"}
    programs, registry = {}, {}
    for tool, source in names.items():
        path = tmp / source
        run(["go", "build", "-trimpath", "-ldflags=-s -w -buildid=", "-o", path,
             ROOT / "internal/r1fixture/testdata" / (source + ".go")], cwd=ROOT,
            env=dict(os.environ, CGO_ENABLED="0", GOFLAGS=""))
        programs[tool] = path.read_bytes()
        registry[tool] = {"path": str(path), "sha256": sha(programs[tool])}
    return programs, registry


class Service:
    def __init__(self, binary, env):
        self.binary, self.env, self.proc, self.url = binary, env, None, None

    def start(self):
        self.proc = subprocess.Popen([self.binary, "serve"], env=self.env, stdout=subprocess.DEVNULL,
                                     stderr=subprocess.PIPE, text=True, bufsize=1)
        line = self.proc.stderr.readline()
        match = re.search(r"listening on (127\.0\.0\.1:\d+)", line)
        if not match:
            raise RuntimeError(f"service did not become ready: {line}")
        self.url = "http://" + match[1] + "/v1/projects"
        return self.url

    def kill(self):
        if self.proc is not None and self.proc.poll() is None:
            self.proc.kill()
            self.proc.wait(timeout=10)
            self.proc.stderr.close()


class BlobReadGate:
    """Hold ACCESS EXCLUSIVE after admission; only artifact_versions is needed to admit."""
    def __init__(self, dsn):
        pg = Path(os.getenv("PGBIN") or run(["pg_config", "--bindir"]).stdout.strip())
        self.proc = subprocess.Popen([pg / "psql", "-XAtq", "-v", "ON_ERROR_STOP=1", dsn],
                                     stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                     stderr=subprocess.PIPE, text=True, bufsize=1)
        self.proc.stdin.write("BEGIN;\nLOCK TABLE artifact_blob_versions IN ACCESS EXCLUSIVE MODE;\nSELECT 'LOCK_READY';\n")
        self.proc.stdin.flush()
        deadline = time.monotonic() + 10
        while time.monotonic() < deadline:
            ready, _, _ = select.select([self.proc.stdout], [], [], .1)
            if ready and self.proc.stdout.readline().strip() == "LOCK_READY":
                return
            if self.proc.poll() is not None:
                raise RuntimeError("blob lock transaction ended: " + self.proc.stderr.read())
        raise TimeoutError("could not acquire artifact_blob_versions gate")

    def close(self):
        if self.proc.poll() is None:
            self.proc.stdin.write("ROLLBACK;\n\\q\n")
            self.proc.stdin.flush()
            self.proc.wait(timeout=5)
        self.proc.stdin.close()
        self.proc.stdout.close()
        self.proc.stderr.close()


def wait_state(api, project, execution_id, states, timeout=10):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        rec = must(api, "viewer", "GET", f"{project}/research-executions/{execution_id}")
        if rec["state"] in states:
            return rec
        time.sleep(.02)
    raise AssertionError(("execution state timeout", execution_id, rec))


def wait_blob_wait(sql, timeout=5):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        count = int(sql("SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND query ILIKE '%artifact_blob_versions%'"))
        if count:
            return count
        time.sleep(.02)
    raise AssertionError("worker did not block on artifact_blob_versions")


def execute(api, project, tool, run_id, key, timeout_ms=10000):
    return must(api, "editor", "POST", project + "/research-executions",
                {"run_id": str(run_id), "tool": tool, "request_key": key, "timeout_ms": timeout_ms}, 202)["id"]


def prepare_run(api, project, definition, bindings, key):
    req = {"contract_version": 2, "definition_id": definition["id"], "version": definition["version"],
           "request_key": key, "input_bindings": bindings}
    accepted = must(api, "editor", "POST", project + "/workflow-runs", req, 202)
    actual = None
    for _ in range(100):
        actual = must(api, "viewer", "GET", f"{project}/workflow-runs/{accepted['id']}")
        if actual["state"] == "succeeded":
            break
        time.sleep(.05)
    assert actual and actual["state"] == "succeeded", actual
    return accepted["id"]


def ensure_blocked(sql):
    count = wait_blob_wait(sql)
    print(f"CHECKPOINT blocked_stream_to={count}")


def exercise(tmp, dsn, sql):
    from runtime_v030 import environment
    binary, env, tokens = environment(tmp, dsn)
    programs, registry = build_fixtures(tmp)
    cfg = tmp / "fixtures.json"
    cfg.write_text(json.dumps(registry), encoding="utf-8")
    blobs = tmp / "blobs"
    blobs.mkdir(mode=0o700)
    env.update(AEGIS_R1_FIXTURES=str(cfg), AEGIS_BLOB_DIR=str(blobs), AEGIS_WORKERS="1")
    svc = Service(binary, env)
    base = svc.start()
    try:
        api = Client(base, tokens)
        project, material, _ = prepare(api)
        grant_scheduler(api, project)
        grant(api, project, True)
        definition = must(api, "owner", "POST", project + "/workflow-definitions", {
            "contract_version": 2, "key": "fault-fixture", "request_key": "fault-definition",
            "steps": [{"key": "pin", "kind": "source.bind@2", "needs": [], "outputs": ["fixed_sources"]}],
        }, 201)
        protocol_data = (ROOT / "internal/execution/protocols/export.json").read_bytes()
        protocol = upload(api, project, material, "protocol", "fault-protocol", protocol_data)
        program = upload(api, project, material, "program", "a-export-v2", programs["a-export-v2"])
        must(api, "owner", "PUT", project + "/research-tool-grants",
             {"tool": "a-export-v2", "actor": "editor", "enabled": True}, 204)
        test_data = json.dumps({"records": [{"public_id": "fault", "count": 2}]}, separators=(",", ":")).encode()
        test_input = upload(api, project, material, "test-input", "fault-input", test_data)
        bindings = [program, protocol, test_input]
        artifacts = int(sql("SELECT count(*) FROM artifacts"))
        print(f"FIXTURES project={project} approved_program_sha256={program['sha256']} artifacts_before={artifacts}")

        # Cancellation after admission while StreamTo is blocked on the blob member.
        run_id = prepare_run(api, project, definition, bindings, "fault-cancel-run")
        gate = BlobReadGate(dsn)
        cancel_id = execute(api, project, "a-export-v2", run_id, "fault-cancel")
        ensure_blocked(sql)
        must(api, "editor", "POST", f"{project}/executions/{cancel_id}/cancel", None, 204)
        gate.close()
        cancel = wait_state(api, project, cancel_id, {"cancelled"})
        assert cancel["output_members"] == []
        print(f"CANCEL state={cancel['state']} outputs={len(cancel['output_members'])}")

        # A revoke followed by regrant advances the generation; the admitted run stays fenced.
        run_id = prepare_run(api, project, definition, bindings, "fault-revoke-run")
        gate = BlobReadGate(dsn)
        revoke_id = execute(api, project, "a-export-v2", run_id, "fault-revoke")
        ensure_blocked(sql)
        must(api, "owner", "PUT", project + "/research-tool-grants", {"tool": "a-export-v2", "actor": "editor", "enabled": False}, 204)
        must(api, "owner", "PUT", project + "/research-tool-grants", {"tool": "a-export-v2", "actor": "editor", "enabled": True}, 204)
        gate.close()
        revoked = wait_state(api, project, revoke_id, {"revoked"})
        assert revoked["output_members"] == []
        print(f"REVOKE_REGRANT state={revoked['state']} outputs={len(revoked['output_members'])}")

        # Server deadline while waiting on the same typed immutable input read.
        run_id = prepare_run(api, project, definition, bindings, "fault-timeout-run")
        gate = BlobReadGate(dsn)
        timeout_id = execute(api, project, "a-export-v2", run_id, "fault-timeout", timeout_ms=1000)
        ensure_blocked(sql)
        timed = wait_state(api, project, timeout_id, {"timed_out"}, timeout=5)
        gate.close()
        assert timed["output_members"] == []
        print(f"TIMEOUT state={timed['state']} outputs={len(timed['output_members'])}")

        # Force the terminal audit insert to fail; fallback records interrupted with no products.
        run_id = prepare_run(api, project, definition, bindings, "fault-audit-run")
        gate = BlobReadGate(dsn)
        audit_id = execute(api, project, "a-export-v2", run_id, "fault-audit")
        ensure_blocked(sql)
        sql("ALTER TABLE audit_events ADD CONSTRAINT fault_r1_terminal_audit CHECK(action<>'execution.cancelled') NOT VALID")
        must(api, "editor", "POST", f"{project}/executions/{audit_id}/cancel", None, 204)
        gate.close()
        audit = wait_state(api, project, audit_id, {"interrupted"})
        sql("ALTER TABLE audit_events DROP CONSTRAINT fault_r1_terminal_audit")
        assert audit["output_members"] == []
        print(f"AUDIT_FAILURE state={audit['state']} reason={audit['reason']} outputs={len(audit['output_members'])}")

        # Let a real successful tool proceed all the way to the terminal audit.
        # This specifically exercises rollback *after* outputs and evidence were registered.
        def product_counts():
            tables = ("artifacts", "artifact_versions", "execution_output_members", "evidence",
                      "execution_fixture_attestations", "r1_output_derivations")
            return [int(sql(f"SELECT count(*) FROM {table}")) for table in tables]

        run_id = prepare_run(api, project, definition, bindings, "fault-products-run")
        before = product_counts()
        sql("ALTER TABLE audit_events ADD CONSTRAINT fault_r1_product_audit CHECK(action<>'execution.succeeded') NOT VALID")
        try:
            product_id = execute(api, project, "a-export-v2", run_id, "fault-products")
            rejected = wait_state(api, project, product_id, {"interrupted"})
            assert rejected["reason"] == "terminal transaction unavailable"
            assert rejected["output_members"] == [] and rejected["engineering_receipt"] is None
            assert rejected["derivations"] == [] and rejected["evidence_id"] is None
            assert product_counts() == before
        finally:
            sql("ALTER TABLE audit_events DROP CONSTRAINT fault_r1_product_audit")
        print("SUCCESS_AUDIT_FAILURE rolled_back=artifacts,versions,output_members,evidence,attestation,derivations")

        # Kill the serving process with an admitted, blocked execution and recover as unknown.
        run_id = prepare_run(api, project, definition, bindings, "fault-kill-run")
        gate = BlobReadGate(dsn)
        request = {"run_id": str(run_id), "tool": "a-export-v2", "request_key": "fault-hard-kill", "timeout_ms": 10000}
        kill_id = must(api, "editor", "POST", project + "/research-executions", request, 202)["id"]
        ensure_blocked(sql)
        assert must(api, "viewer", "GET", f"{project}/research-executions/{kill_id}")["state"] == "running"
        svc.kill()
        gate.close()
        print(f"HARD_KILL service_exit={svc.proc.returncode} execution={kill_id}")
        base = svc.start()
        api = Client(base, tokens)
        interrupted = wait_state(api, project, kill_id, {"interrupted"}, timeout=10)
        before_artifacts = int(sql("SELECT count(*) FROM artifacts"))
        before_outputs = int(sql(f"SELECT count(*) FROM execution_output_members WHERE execution_id={int(kill_id)}"))
        assert before_outputs == 0
        replay_id = must(api, "editor", "POST", project + "/research-executions", request, 202)["id"]
        after_artifacts = int(sql("SELECT count(*) FROM artifacts"))
        after_outputs = int(sql(f"SELECT count(*) FROM execution_output_members WHERE execution_id={int(kill_id)}"))
        reread = must(api, "viewer", "GET", f"{project}/research-executions/{kill_id}")
        assert replay_id == kill_id and after_outputs == before_outputs == 0 and after_artifacts == before_artifacts and reread["state"] == "interrupted"
        print(f"RECOVERY state={interrupted['state']} replay_id_same={replay_id == kill_id} outputs={after_outputs} artifacts_delta={after_artifacts-before_artifacts}")
        print("PASS R.1 HTTP fault controls on isolated database; interrupted replay did not create duplicate output products")
    finally:
        svc.kill()


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="aegis-r1-faults-", dir="/tmp") as folder:
        with database(Path(folder)) as (dsn, sql, _):
            exercise(Path(folder), dsn, sql)
