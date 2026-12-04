"""Black-box v0.1 acceptance. Run with normal Python 3 on Linux/WSL as a non-root user."""
from concurrent.futures import ThreadPoolExecutor
from contextlib import contextmanager
import hashlib
import json
import os
from pathlib import Path
import re
import secrets
import subprocess
import tempfile
import urllib.request
import urllib.error
import kernel_cases

ROOT = Path(__file__).resolve().parents[1]
# Explicit test target. Keep historical input versions and binary pins independent.
EXPECTED_CURRENT_SCHEMA = 18
FIXTURE = "AEGIS immutable material"
EXPECTED = "sha256:93723cf03e3116bdf2b8b16a649de30683050f5afd72eb0a8bd22e84a7c8be97"


def run(args, **opts):
    try:
        return subprocess.run(args, check=True, text=True, capture_output=True, **opts)
    except subprocess.CalledProcessError as error:
        if error.stderr:
            import sys
            print(error.stderr.rstrip(), file=sys.stderr)
        raise


@contextmanager
def database(tmp):
    pg = Path(os.getenv("PGBIN") or run(["pg_config", "--bindir"]).stdout.strip())
    data = tmp / "data"
    run([pg / "initdb", "-D", data, "-A", "trust", "-U", "fixture", "--no-locale", "-E", "UTF8"])
    env = dict(os.environ, PGHOST=str(tmp), PGUSER="fixture", PGDATABASE="postgres", PGPORT="5432")
    # Bound exclusively to a socket inside TemporaryDirectory (0700).
    def start():
        run([pg / "pg_ctl", "-w", "-D", data, "-l", tmp / "pg.log", "-o",
             f"-k {tmp} -c listen_addresses='' -p 5432", "start"])
    def stop(mode):
        run([pg / "pg_ctl", "-w", "-D", data, "-m", mode, "stop"])
    def restart():
        stop("immediate")
        start()
    def sql(statement):
        return run([pg / "psql", "-XAt", "-v", "ON_ERROR_STOP=1", "-c", statement], env=env).stdout.strip()
    start()
    try:
        yield f"host={tmp} port=5432 dbname=postgres user=fixture sslmode=disable", sql, restart
    except Exception:
        import sys
        errors = [line for line in (tmp / "pg.log").read_text(errors="replace").splitlines() if "ERROR:" in line]
        if errors:
            print("Last PostgreSQL error:", errors[-1], file=sys.stderr)
        raise
    finally:
        stop("fast")


@contextmanager
def service(binary, env):
    from collections import deque
    from threading import Thread
    import sys
    proc = subprocess.Popen([binary, "serve"], env=env, stderr=subprocess.PIPE, text=True)
    recent = deque(maxlen=30)
    reader = None
    try:
        line = proc.stderr.readline()
        match = re.search(r"listening on (127\.0\.0\.1:\d+)", line)
        if not match:
            raise RuntimeError(line)
        def drain():
            for message in proc.stderr:
                recent.append(message.rstrip())
        reader = Thread(target=drain, daemon=True)
        reader.start()
        yield "http://" + match[1] + "/v1/projects"
    except Exception:
        for diagnostic in dict.fromkeys(recent):
            print(diagnostic, file=sys.stderr)
        raise
    finally:
        proc.kill()
        proc.wait(timeout=10)
        if reader:
            reader.join(timeout=2)
        proc.stderr.close()


def exercise(tmp, dsn, sql, restart):
    binary = tmp / "aegis"
    run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=ROOT)
    tokens = {actor: secrets.token_urlsafe(32) for actor in ("owner", "ed", "view", "other")}
    identities = tmp / "identities.json"
    identities.write_text(json.dumps({k: hashlib.sha256(v.encode()).hexdigest() for k, v in tokens.items()}))
    env = dict(os.environ, AEGIS_DSN=dsn, AEGIS_ADDR="127.0.0.1:0", AEGIS_IDENTITIES=str(identities), AEGIS_WORKERS="0")
    run([binary, "init"], env=env)
    run([binary, "init"], env=env)
    print("PASS schema initialization and replay")
    checked = run(["go", "test", "-tags", "integration", "-count=1", "./integration"],
                  cwd=ROOT, env=dict(env, AEGIS_FIXTURE_DSN=dsn))
    print(checked.stdout.strip())

    def request(actor, method, path, data=None, expected=200, headers=None):
        payload = json.dumps(data).encode() if data is not None else None
        req = urllib.request.Request(base + path, data=payload, method=method,
                                     headers={"Content-Type": "application/json", "Authorization": "Bearer " + tokens.get(actor, "invalid"), **(headers or {})})
        try:
            # Explicit loopback-only transport, independent of machine proxy settings.
            response = urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req, timeout=12)
        except urllib.error.HTTPError as exc:
            response = exc
        with response:
            raw = response.read()
            if expected is None:
                return response.status
            if response.status != expected:
                raise AssertionError((method, path, response.status, expected, raw[:200]))
            return json.loads(raw) if raw else None

    def equal(actual, expected):
        if actual != expected:
            raise AssertionError((actual, expected))

    with service(binary, env) as base:
        request("unknown", "POST", "", {"name": "case"}, 401)
        request("ed", "POST", "", {"name": "case", "actor": "owner"}, 400)
        p = "/" + str(request("owner", "POST", "", {"name": "case"}, 201)["id"])
        q = "/" + str(request("other", "POST", "", {"name": "separate"}, 201)["id"])
        request("other", "GET", p, expected=403)
        for person, role in [("view", "viewer"), ("ed", "editor")]:
            request("owner", "PUT", p+"/members", {"member": person, "role": role}, 204)
        request("owner", "PUT", p+"/members", {"member": "owner", "role":"viewer"}, 409)
        request("ed", "PUT", p+"/members", {"member": "ed", "role":"editor"}, 403)
        request("view", "POST", p+"/materials", {"name":"X","body":"x"}, 403)
        mat = request("ed", "POST", p+"/materials", {"name":"sample", "body":FIXTURE}, 201)["id"]
        request("other", "POST", q+"/evidence", {"material_id":mat,"note":"mixed project"}, 400)
        request("other", "POST", q+"/jobs", {"material_id":mat}, 400)
        ev = request("ed", "POST", p+"/evidence", {"material_id":mat,"note":"observed"}, 201)["id"]
        snap = request("view", "GET", p)
        equal(snap["materials"][0]["body"], FIXTURE)
        equal(snap["materials"][0]["evidence"][0]["id"], ev)
        print("PASS authentication, project roles, evidence provenance and project isolation")
        # Make the final audit insertion fail inside a normal operation.
        sql("ALTER TABLE audit_events ADD CONSTRAINT inject_failure CHECK(action <> 'material.add') NOT VALID")
        request("ed", "POST", p+"/materials", {"name":"rollback","body":"x"}, 400)
        sql("ALTER TABLE audit_events DROP CONSTRAINT inject_failure")
        equal(len(request("ed", "GET", p)["materials"]), 1)
        print("PASS audit failure rolls back the business write")
        jid = request("ed", "POST", p+"/jobs", {"material_id":mat}, 201)["id"]
        job = f"{p}/jobs/{jid}"
        request("ed","GET",p+"/jobs/900000",expected=404)
        request("ed","POST",p+"/jobs/900000/complete",{"attempt":1},404)
        equal(request("ed","GET",job)["state"], "queued")
        request("view","POST",job+"/claim",expected=403)
        with ThreadPoolExecutor(max_workers=2) as pool:
            statuses = list(pool.map(lambda _:request("ed","POST",job+"/claim",expected=None), range(2)))
        equal(sorted(statuses), [200,409])
        equal(request("ed","GET",job)["attempt"],1)
        print("PASS concurrent claims admit one active attempt")
    restart()
    with service(binary, env) as base:
        saved = request("view","GET",job)
        equal((saved["state"],saved["attempt"]), ("running",1))
        sql(f"UPDATE jobs SET lease_until=clock_timestamp()-interval '1 second' WHERE id={int(jid)}")
        request("ed","POST",job+"/complete",{"attempt":1},409)
        lease = request("ed","POST",job+"/claim")
        equal(lease["attempt"],2)
        request("ed","POST",job+"/complete",{"attempt":1},409)
        request("ed","POST",job+"/complete",{"attempt":2},204)
        request("ed","POST",job+"/complete",{"attempt":2},204)
        request("ed","POST",job+"/claim",expected=409)
        events = request("view","GET",p+"/audit")
        actions = [e["action"] for e in events]
        equal(actions,["project.create","project.grant:viewer:view","project.grant:editor:ed","material.add",
                       "evidence.add","workflow.enqueue","workflow.claim","workflow.claim","workflow.complete"])
        equal(events[-1]["actor"], "ed")
        equal(request("view","GET",p+"/audit?after="+str(events[-2]["id"])), events[-1:])
        final = request("view","GET",job)
        equal((final["state"],final["attempt"],final["result"]),("succeeded",2,EXPECTED))
        print("PASS service kill, PostgreSQL immediate restart, expired lease and stale-worker fencing")
        print("PASS replay, ordered audit and deterministic result")
        fixture = kernel_cases.prepare(request,sql)
    with service(binary,dict(env,AEGIS_WORKERS="2")) as base:
        kernel_cases.after_restart(request,fixture)
    print(json.dumps({"state":final["state"], "attempt":final["attempt"], "result":final["result"],
                      "events":len(events)},sort_keys=True))


if __name__ == "__main__":
    try:
        with tempfile.TemporaryDirectory(prefix="aegis-",dir="/tmp") as folder:
            tmp = Path(folder)
            with database(tmp) as services:
                exercise(tmp, *services)
    except subprocess.CalledProcessError as err:
        raise SystemExit(err.stderr or err.stdout or str(err)) from err
