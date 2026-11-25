"""Black-box tests for v0.4.1 public list and material-detail reads."""
import hashlib
import json
import os
from pathlib import Path
import secrets
import tempfile
import urllib.error
import urllib.request

from acceptance import ROOT, database, run, service


def exercise(tmp, dsn, sql):
    binary = tmp / "aegis"
    run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=ROOT)
    actors = ("owner", "viewer", "outside")
    tokens = {actor: secrets.token_urlsafe(32) for actor in actors}
    identities = tmp / "identities.json"
    identities.write_text(json.dumps({actor: hashlib.sha256(token.encode()).hexdigest()
                                      for actor, token in tokens.items()}))
    env = dict(os.environ, AEGIS_DSN=dsn, AEGIS_ADDR="127.0.0.1:0",
               AEGIS_IDENTITIES=str(identities), AEGIS_WORKERS="0")
    run([binary, "init"], env=env)

    def request(base, actor, method, path, payload=None, expected=200):
        data = json.dumps(payload).encode() if payload is not None else None
        req = urllib.request.Request(base + path, data=data, method=method, headers={
            "Authorization": "Bearer " + tokens[actor], "Content-Type": "application/json"})
        try:
            response = urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req, timeout=15)
        except urllib.error.HTTPError as exc:
            response = exc
        with response:
            raw = response.read()
            if response.status != expected:
                raise AssertionError((method, path, response.status, expected, raw[:300]))
            return json.loads(raw) if raw else None

    with service(binary, env) as base:
        p1 = request(base, "owner", "POST", "", {"name": "list-project-a"}, 201)["id"]
        p2 = request(base, "owner", "POST", "", {"name": "list-project-b"}, 201)["id"]
        path1, path2 = f"/{p1}", f"/{p2}"
        request(base, "owner", "PUT", path1 + "/members", {"member": "viewer", "role": "editor"}, 204)
        request(base, "owner", "PUT", path2 + "/members", {"member": "viewer", "role": "viewer"}, 204)
        material_ids = []
        for n in range(3):
            material_ids.append(request(base, "owner", "POST", path1 + "/materials",
                                        {"name": f"fixture-{n}", "body": f"private body {n}"}, 201)["id"])
        foreign_id = request(base, "owner", "POST", path2 + "/materials",
                             {"name": "foreign", "body": "other project"}, 201)["id"]
        job_ids = []
        for material in material_ids:
            job_ids.append(request(base, "owner", "POST", path1 + "/jobs", {"material_id": material}, 201)["id"])
        request(base, "owner", "POST", f"{path1}/jobs/{job_ids[0]}/block", {"revision": 0}, 204)
        request(base, "owner", "POST", f"{path1}/jobs/{job_ids[1]}/cancel", {"revision": 0}, 204)
        lease = request(base, "owner", "POST", f"{path1}/jobs/{job_ids[2]}/claim", expected=200)
        request(base, "owner", "POST", f"{path1}/jobs/{job_ids[2]}/fail", {"attempt": lease["attempt"]}, 204)

        for job_id in job_ids:
            sql(f"INSERT INTO agent_sessions(project_id,actor,request_key,fingerprint,work_unit_id,timeout_ms,snapshot,provider,capability,model_epoch,tool_epoch) VALUES ({p1},'owner','fixture-{job_id}','{'a' * 64}',{job_id},5000,'{{}}','fixture','fixture.noop@1',1,1)")
        env_id = int(sql("INSERT INTO execution_environments(adapter,tool,tool_version,digest,runtime_os,arch,cpu_count,slots,conditions,health) VALUES ('fixture','fixture','1','fixture','linux','x86_64',1,1,'{}','ready') RETURNING id").splitlines()[0])
        artifact_id = int(sql(f"INSERT INTO artifacts(project_id,material_id,name,latest_version) VALUES ({p1},{material_ids[0]},'fixture',1) RETURNING id").splitlines()[0])
        digest = hashlib.sha256(b"fixture").hexdigest()
        sql(f"INSERT INTO artifact_versions(project_id,artifact_id,version,filename,content,sha256) VALUES ({p1},{artifact_id},1,'fixture.bin',decode('66697874757265','hex'),decode('{digest}','hex'))")
        for index in range(3):
            sql(f"INSERT INTO executions(project_id,actor,request_key,grant_generation,environment_id,artifact_id,artifact_version,material_id,expected_sha256,pace_ms,timeout_ms) VALUES ({p1},'owner','fixture-{index}',1,{env_id},{artifact_id},1,{material_ids[0]},'{digest}',0,1000)")

        projects = request(base, "viewer", "GET", "?limit=1")
        assert len(projects["items"]) == 1 and projects["next_after"] == projects["items"][-1]["id"]
        assert projects["items"][0]["my_role"] == "editor"
        second = request(base, "viewer", "GET", f"?after={projects['next_after']}&limit=1")
        assert [item["id"] for item in second["items"]] == [p2] and second["next_after"] is None
        request(base, "owner", "PUT", path1 + "/members", {"member": "viewer", "role": "viewer"}, 204)
        projects = request(base, "viewer", "GET", "?limit=1")
        assert projects["items"][0]["my_role"] == "viewer"
        assert request(base, "viewer", "GET", "?my_role=viewer")["items"]
        assert request(base, "viewer", "GET", "?sort=-id&after=0")["items"] == []

        first = request(base, "viewer", "GET", path1 + "/materials?limit=2")
        assert len(first["items"]) == 2 and first["next_after"] == first["items"][-1]["id"]
        assert all("body" not in item for item in first["items"])
        named = request(base, "viewer", "GET", path1 + "/materials?name=fixture-1")
        assert [item["id"] for item in named["items"]] == [material_ids[1]]
        rest = request(base, "viewer", "GET", f"{path1}/materials?after={first['next_after']}")
        assert [item["id"] for item in rest["items"]] == material_ids[2:]
        detail = request(base, "viewer", "GET", path1 + f"/materials/{material_ids[0]}")
        assert detail["body"] == "private body 0"
        request(base, "viewer", "GET", path1 + f"/materials/{material_ids[0]}?unexpected=1", expected=400)
        request(base, "viewer", "GET", path1 + f"/materials/{foreign_id}", expected=404)

        jobs = request(base, "viewer", "GET", path1 + "/jobs?limit=2")
        assert len(jobs["items"]) == 2 and jobs["next_after"] == jobs["items"][-1]["id"]
        all_jobs = jobs["items"] + request(base, "viewer", "GET", f"{path1}/jobs?after={jobs['next_after']}")["items"]
        assert len(all_jobs) == 3
        assert all("revision" in item and "result" not in item for item in all_jobs)
        for job_id, state in zip(job_ids, ("blocked", "cancelled", "failed")):
            matching = request(base, "viewer", "GET", path1 + f"/jobs?state={state}")["items"]
            assert [item["id"] for item in matching] == [job_id]
        assert [item["id"] for item in request(base, "viewer", "GET", path1 + f"/jobs?material_id={material_ids[0]}")["items"]] == [all_jobs[0]["id"]]
        sessions = request(base, "viewer", "GET", path1 + "/agent-sessions?limit=2")
        assert len(sessions["items"]) == 2 and sessions["next_after"] == sessions["items"][-1]["id"]
        assert sessions["items"][0]["work_unit_id"] in job_ids
        assert "snapshot" not in sessions["items"][0] and "draft" not in sessions["items"][0]
        assert len(request(base, "viewer", "GET", path1 + "/agent-sessions?state=running")["items"]) == 3
        assert len(request(base, "viewer", "GET", path1 + f"/agent-sessions?work_unit_id={job_ids[0]}")["items"]) == 1
        executions = request(base, "viewer", "GET", path1 + "/executions?limit=1")
        assert len(executions["items"]) == 1 and executions["next_after"] == executions["items"][-1]["id"]
        assert executions["items"][0]["artifact_id"] == artifact_id
        assert executions["items"][0]["artifact_version"] == 1
        assert "stdout" not in executions["items"][0] and "expected_sha256" not in executions["items"][0]
        assert len(request(base, "viewer", "GET", path1 + f"/executions?state=running&artifact_id={artifact_id}")["items"]) == 3

        for query in ("?mystery=1", "?limit=0", "?limit=101", "?sort=body", "?after=1&after=2", "?limit=%ZZ"):
            request(base, "viewer", "GET", path1 + "/materials" + query, expected=400)
        request(base, "viewer", "GET", path1 + "/jobs?state=unknown", expected=400)
        request(base, "viewer", "GET", "?my_role=unknown", expected=400)
        for collection in ("/jobs", "/agent-sessions", "/executions"):
            assert request(base, "viewer", "GET", path2 + collection)["items"] == []
        collections = ("/materials", "/jobs", "/agent-sessions", "/executions")
        for collection in collections:
            request(base, "outside", "GET", path1 + collection, expected=403)
        sql(f"DELETE FROM members WHERE project_id={p1} AND actor='viewer'")
        assert [row["id"] for row in request(base, "viewer", "GET", "")["items"]] == [p2]
        for collection in collections:
            request(base, "viewer", "GET", path1 + collection, expected=403)
        request(base, "viewer", "GET", path1 + f"/materials/{material_ids[0]}", expected=403)
    print("PASS membership-scoped project and project data lists; keyset paging; strict query validation; material detail scope; revocation")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="aegis-public-lists-", dir="/tmp") as folder:
        with database(Path(folder)) as (dsn, sql, _):
            exercise(Path(folder), dsn, sql)
