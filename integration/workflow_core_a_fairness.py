"""Real API submissions beyond the scheduler's first scan page on an isolated PG."""
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
import tempfile

from acceptance import database, service
from core_a_fixtures import await_run, grant_scheduler, launch, publish
from http_fixture import Client, must
from research_acceptance import environment, prepare

def exercise(tmp, dsn, sql):
    exe, env, tokens = environment(tmp, dsn)
    with service(exe, env) as base:
        api = Client(base, tokens)
        fixture = {"contract_version": 1, "key": "plain-import", "steps": [
            {"key":"import", "kind":"material.import_ref@1", "needs":[], "outputs":["material_ref"]}]}
        def enqueue(project, material, key, count):
            version = publish(api, project, key, dict(fixture, key=key))
            def submit(i):
                return must(api, "editor", "POST", project+"/workflow-runs",
                            launch(version, material, f"{key}-{i}"), 202)["id"]
            with ThreadPoolExecutor(8) as pool:
                return list(pool.map(submit, range(count)))
        excluded, other_material, _ = prepare(api)
        enqueue(excluded, other_material, "no-grant", 101)
        project, material, _ = prepare(api)
        grant_scheduler(api, project)
        blocked = enqueue(project, material, "occupied", 101)
        ids = ",".join(str(int(i)) for i in blocked)
        # Keep the oldest authorized steps legitimately occupied. Their leases
        # will remain live for the duration of the test.
        sql(f"""UPDATE workflow_steps SET state='running',current_attempt=1,lease_until=now()+interval '1 hour' WHERE run_id IN ({ids});
            UPDATE workflow_runs SET state='running' WHERE id IN ({ids});
            INSERT INTO workflow_step_attempts(project_id,run_id,step_key,attempt,state,actor,actor_generation,step_generation)
            SELECT project_id,id,'import',1,'running','@aegis.scheduler',actor_generation,1
            FROM workflow_runs WHERE id IN ({ids})""")
        target = enqueue(project, material, "eligible", 1)[0]
    with service(exe, dict(env, AEGIS_WORKERS="2")) as base:
        await_run(Client(base,tokens),project,target,["succeeded"],30)
    assert sql(f"SELECT count(*) FROM workflow_runs WHERE project_id={int(excluded[1:])} AND state='queued'")=="101"
    assert sql(f"SELECT count(*) FROM workflow_steps WHERE run_id IN ({ids}) AND current_attempt=1 AND state='running'")=="101"
    assert sql(f"SELECT count(*) FROM workflow_checkpoints WHERE run_id={int(target)}")=="1"
    print("PASS 101 ungranted and 101 live-lease runs preserved; eligible run beyond first 100 progressed once")

if __name__=="__main__":
    with tempfile.TemporaryDirectory(prefix="aegis-scan-",dir="/tmp") as folder:
        tmp=Path(folder)
        with database(tmp) as (dsn,sql,_):
            exercise(tmp,dsn,sql)
