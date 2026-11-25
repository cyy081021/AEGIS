"""v0.1.1 assertions against the temporary database and authenticated HTTP API."""
from concurrent.futures import ThreadPoolExecutor
import time


def check(a, b):
    if a != b:
        raise AssertionError((a, b))


def prepare(request, sql):
    p = "/" + str(request("owner", "POST", "", {"name": "v011"}, 201)["id"])
    q = "/" + str(request("owner", "POST", "", {"name": "manual-only"}, 201)["id"])
    def grant(person, role, project=p):
        request("owner", "PUT", project+"/members", {"member":person, "role":role}, 204)
    grant("ed", "editor")
    grant("view", "viewer")
    grant("@aegis.scheduler", "editor")
    grant("@aegis.scheduler", "viewer", q)
    def material(project):
        return request("owner", "POST", project+"/materials", {"name":"v011","body":"same"}, 201)["id"]
    m, m2, m3 = material(p), material(p), material(q)
    key = {"Idempotency-Key":"batch-01"}
    def enqueue(project=p, mid=m, actor="ed", headers=None):
        return request(actor, "POST", project+"/jobs", {"material_id":mid}, 201, headers)["id"]
    with ThreadPoolExecutor(max_workers=6) as pool:
        submitted = list(pool.map(lambda _: enqueue(headers=key), range(12)))
    j = submitted[0]
    check(set(submitted), {j})
    request("ed","POST",p+"/jobs",{"material_id":m2},409,key)
    request("view","POST",p+"/jobs",{"material_id":m},403,key)
    other = enqueue(actor="owner",headers=key)
    if j==other: raise AssertionError("actor scope collapsed")
    parked = enqueue(q,m3,"owner",key)
    job=f"{p}/jobs/{j}"
    def action(op, data, status=204, actor="ed"):
        request(actor,"POST",job+"/"+op,data,status)
    action("cancel",{},400)
    action("block",{"revision":0},403,"view")
    action("retry",{"revision":0},409)
    action("block",{"revision":0})
    action("claim",None,409)
    action("resume",{"revision":0},409)
    action("resume",{"revision":1})
    action("block",{"revision":0},409)  # Delayed HTTP replay after resume.
    lease=request("ed","POST",job+"/claim")
    check(lease["attempt"],1)
    sql("ALTER TABLE audit_events ADD CONSTRAINT fixture_fail CHECK (action <> 'workflow.fail') NOT VALID")
    action("fail",{"attempt":1},400)
    check(request("ed","GET",job)["state"],"running")
    sql("ALTER TABLE audit_events DROP CONSTRAINT fixture_fail")
    action("fail",{"attempt":1})
    action("fail",{"attempt":1})  # Same failed attempt is acknowledged once.
    action("complete",{"attempt":1},409)
    action("retry",{"revision":4})
    check(request("ed","POST",job+"/claim")["attempt"],2)
    action("complete",{"attempt":1},409)
    action("block",{"revision":6})
    action("complete",{"attempt":2},409)
    action("resume",{"revision":7})
    check(request("ed","POST",job+"/claim")["attempt"],3)
    action("cancel",{"revision":9})
    for op,data in [("claim",None),("complete",{"attempt":3}),("retry",{"revision":10})]:
        action(op,data,409)
    events=request("ed","GET",p+"/audit")
    j_events=[e["action"] for e in events if e["object_id"]==j and e["action"].startswith("workflow.")]
    check(j_events,["workflow.enqueue","workflow.block","workflow.resume","workflow.claim","workflow.fail",
                    "workflow.retry","workflow.claim","workflow.block","workflow.resume","workflow.claim","workflow.cancel"])
    # Before restart: one expired running, one queued, one blocked and one cancelled.
    expired=enqueue()
    request("ed","POST",f"{p}/jobs/{expired}/claim")
    sql(f"UPDATE jobs SET lease_until=clock_timestamp()-interval '1 second' WHERE id={int(expired)}")
    blocked=enqueue()
    request("ed","POST",f"{p}/jobs/{blocked}/block",{"revision":0},204)
    print("PASS scoped keyed submission, operator revisions, failure audit rollback, cancel fencing")
    return p,q,j,other,expired,blocked,parked


def after_restart(request, fixture):
    p,q,cancelled,queued,expired,blocked,parked=fixture
    def job(project,j):
        return request("owner","GET",f"{project}/jobs/{j}")
    deadline=time.monotonic()+12
    while time.monotonic()<deadline:
        if all(job(p,j)["state"]=="succeeded" for j in (queued,expired)): break
        time.sleep(.025)
    check((job(p,queued)["state"],job(p,queued)["attempt"]),("succeeded",1))
    check((job(p,expired)["state"],job(p,expired)["attempt"]),("succeeded",2))
    check(job(p,blocked)["state"],"blocked")
    check(job(p,cancelled)["state"],"cancelled")
    check(job(q,parked)["state"],"queued")
    events=request("owner","GET",p+"/audit")
    auto=[(e["object_id"],e["action"]) for e in events if e["actor"]=="@aegis.scheduler"]
    check(sorted(auto),sorted((j,op) for j in [queued,expired] for op in ["workflow.claim","workflow.complete"]))
    print("PASS automatic scan after restart, expired reclaim, project membership and parked jobs")
