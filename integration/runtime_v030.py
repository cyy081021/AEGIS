"""Real checksum execution against an isolated database, filesystem and local process."""
import base64
from contextlib import contextmanager
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import time
import urllib.request

from acceptance import ROOT, database, run, service
from http_fixture import Client, must
from research_acceptance import BODY, check, environment, node, prepare

PAYLOAD = b"Widget normal software manual\n" * 140000


def setup(tmp, dsn):
    binary, env, tokens = environment(tmp, dsn)
    helper = tmp / "aegis-checksum"
    run(["go", "build", "-o", helper, "./cmd/aegis-checksum"], cwd=ROOT,
        env=dict(os.environ, CGO_ENABLED="0", GOFLAGS="-buildvcs=false"))
    stage = tmp / "stage"
    stage.mkdir(mode=0o700)
    blobs = tmp / "blobs"
    blobs.mkdir(mode=0o700)
    env.update(AEGIS_CHECKSUM_PATH=str(helper), AEGIS_CHECKSUM_SHA256=hashlib.sha256(helper.read_bytes()).hexdigest(),
               AEGIS_STAGE_DIR=str(stage), AEGIS_BLOB_DIR=str(blobs))
    return binary, env, tokens


def raw(api, actor, method, path, data=None):
    req = urllib.request.Request(api.base + path, method=method, data=data,
                                 headers={"Authorization": "Bearer " + api.tokens[actor]})
    with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req, timeout=45) as reply:
        return reply.read()


def grant(api, p, enabled=True):
    must(api, "owner", "PUT", p + "/execution-grants", {"actor": "editor", "enabled": enabled}, 204)


def request(artifact, key, **options):
    return dict({"artifact_id": artifact, "artifact_version": 1, "request_key": key, "timeout_ms": 10000}, **options)


def start(api, p, payload):
    return must(api, "editor", "POST", p + "/executions", payload, 202)["id"]


def read_run(api, p, eid):
    return must(api, "viewer", "GET", f"{p}/executions/{eid}")


def terminal(api, p, eid):
    deadline = time.monotonic() + 35
    while time.monotonic() < deadline:
        rec = read_run(api, p, eid)
        if rec["finished_at"]:
            return rec
        time.sleep(0.01)
    raise AssertionError(("execution did not terminate", eid, rec))


def children(tool):
    result = []
    for exe in Path("/proc").glob("[0-9]*/exe"):
        try:
            if exe.samefile(tool):
                result.append(int(exe.parent.name))
        except (FileNotFoundError, PermissionError, ProcessLookupError):
            pass
    return result


def wait_children(tool, count):
    deadline = time.monotonic() + 4
    while time.monotonic() < deadline:
        found = children(tool)
        if len(found) == count:
            return found
        time.sleep(0.01)
    raise AssertionError(("live helper count", count, found))


@contextmanager
def running_service(binary, env, prefix=()):
    proc = subprocess.Popen([*prefix, binary, "serve"], env=env, stdout=subprocess.DEVNULL,
                            stderr=subprocess.PIPE, text=True)
    try:
        line = proc.stderr.readline()
        match = re.search(r"listening on (127\.0\.0\.1:\d+)", line)
        if not match:
            raise RuntimeError(line)
        yield "http://" + match[1] + "/v1/projects", proc
    finally:
        proc.kill()
        proc.wait(timeout=10)
        proc.stderr.close()


def exercise(tmp, dsn, sql):
    binary, env, tokens = setup(tmp, dsn)
    tool = Path(env["AEGIS_CHECKSUM_PATH"])
    with running_service(binary, env) as (url, proc):
        api = Client(url, tokens)
        p, mat, art = prepare(api)
        q, _, foreign = prepare(api)
        env_row = must(api, "viewer", "GET", p + "/execution-environment")
        check((env_row["current_health"], env_row["digest"]), ("ready", env["AEGIS_CHECKSUM_SHA256"]))
        goal = node(api, p, art, "goal", "format-check", "check manual wording")
        conclusion = node(api, p, art, "conclusion", "format", "manual states plain text")
        finding = must(api, "editor", "POST", p + "/findings",
                       {"goal_id": goal["id"], "goal_version": 1, "conclusion_id": conclusion["id"],
                        "conclusion_version": 1}, 201)["id"]
        normal = request(art, "normal", expected_sha256=hashlib.sha256(BODY).hexdigest())
        must(api, "editor", "POST", p + "/executions", normal, 403)
        must(api, "editor", "PUT", p + "/execution-grants", {"actor":"editor","enabled":True}, 403)
        grant(api, p)
        must(api, "editor", "POST", p + "/executions", request(foreign, "cross-project"), 400)
        must(api, "editor", "POST", p + "/executions", dict(normal, command="other"), 400)
        eid = start(api, p, normal)
        rec = terminal(api, p, eid)
        check((rec["state"], rec["exit_code"], rec["stdout"]), ("succeeded", 0, normal["expected_sha256"] + "\n"))
        check(start(api, p, normal), eid)
        must(api, "editor", "POST", p + "/executions", dict(normal, pace_ms=1), 409)
        must(api, "outside", "GET", f"{p}/executions/{eid}", expected=403)
        must(api, "viewer", "GET", f"{q}/executions/{eid}", expected=404)
        check(raw(api, "viewer", "GET", f"{p}/artifacts/{rec['output_artifact_id']}/versions/1/content"), rec["stdout"].encode())
        check(must(api, "viewer", "GET", f"{p}/findings/{finding}")["status"], "candidate")
        snap = must(api, "viewer", "GET", p)
        assert any(e["id"] == rec["evidence_id"] for m in snap["materials"] for e in m["evidence"])
        bad = terminal(api, p, start(api, p, request(art, "mismatch", expected_sha256="0"*64)))
        check((bad["state"], bad["exit_code"], bad["stdout"]), ("failed", 1, rec["stdout"]))
        large = json.loads(raw(api, "editor", "POST", p + f"/artifact-streams?material_id={mat}&name=bulk&filename=manual.txt", PAYLOAD))["id"]
        for mode, expected_state in (("timeout","timed_out"), ("cancel","cancelled"), ("revoke","revoked")):
            eid = start(api, p, request(large, mode, pace_ms=25, timeout_ms=950 if mode=="timeout" else 10000))
            wait_children(tool, 1)
            if mode == "cancel":
                must(api, "owner", "POST", f"{p}/executions/{eid}/cancel", expected=204)
            if mode == "revoke":
                must(api, "owner", "PUT", p + "/members", {"member":"editor","role":"viewer"}, 204)
                must(api, "owner", "PUT", p + "/members", {"member":"editor","role":"editor"}, 204)
            stopped = terminal(api,p,eid)
            if stopped["state"] != expected_state:
                raise AssertionError((mode, stopped["state"], stopped["reason"], stopped["exit_code"], stopped["stderr"][:1200]))
            check((stopped["state"], stopped["output_artifact_id"]), (expected_state, None))
            wait_children(tool, 0)
        must(api, "editor", "POST", p + "/executions", request(art, "after-demotion"), 403)
        grant(api, p)
        renamed = tool.with_suffix(".offline")
        tool.rename(renamed)
        try:
            check(must(api, "viewer", "GET", p + "/execution-environment")["current_health"], "unavailable")
            must(api, "editor", "POST", p + "/executions", request(art,"unavailable"), 503)
        finally:
            renamed.rename(tool)
        sql("ALTER TABLE audit_events ADD CONSTRAINT deny_product CHECK(action<>'execution.succeeded') NOT VALID")
        before = sql("SELECT count(*) FROM artifact_versions")
        broken = terminal(api,p,start(api,p,request(art,"audit-fault")))
        check((broken["state"],broken["evidence_id"]),("interrupted",None))
        check(sql("SELECT count(*) FROM artifact_versions"),before)
        sql("ALTER TABLE audit_events DROP CONSTRAINT deny_product")
        lost = request(large,"kill-service",pace_ms=25)
        lost_id = start(api,p,lost)
        wait_children(tool,1)
        with service(binary,env) as second:
            check(read_run(Client(second,tokens),p,lost_id)["state"],"running")
        proc.kill()
        proc.wait(timeout=10)
        wait_children(tool,0)
    with service(binary, env) as url:
        api = Client(url, tokens)
        check(read_run(api,p,lost_id)["state"],"interrupted")
        check(start(api,p,lost),lost_id)
        check(read_run(api,p,lost_id)["output_artifact_id"],None)
        check(must(api, "viewer", "GET", f"{p}/findings/{finding}")["status"], "candidate")
    stage = Path(env["AEGIS_STAGE_DIR"])
    check(list(stage.iterdir()), [])
    # Private unprivileged mount namespace; only the service sees the 64 KiB filesystem.
    prefix = ["unshare","--user","--map-root-user","--mount","--propagation","private",
              "sh","-ec",'mount -t tmpfs -o size=64k,mode=0700 tmpfs "$1"; shift; exec "$@"',"sh",str(stage)]
    with running_service(binary,env,prefix) as (url,_):
        api = Client(url,tokens)
        full = terminal(api,p,start(api,p,request(large,"full-stage")))
        check((full["state"], full["reason"], full["output_artifact_id"]),("failed","staging capacity exhausted",None))
    check(list(stage.iterdir()), [])
    print("PASS real checksums, mismatch/evidence, candidate isolation, grant, cross-project, typed input, and idempotency")
    print("PASS timeout, cancellation, role downgrade/regrant fence, unavailable environment and terminal audit rollback")
    print("PASS service SIGKILL, live-owner fence, child reaping, no retry, anonymous staging and real private tmpfs ENOSPC")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="aegis-runtime-", dir="/tmp") as folder:
        tmp = Path(folder)
        with database(tmp) as (dsn, sql, _):
            exercise(tmp, dsn, sql)
