"""Black-box v0.3.0 multi-evidence review checks on a disposable PostgreSQL cluster."""
import json
import subprocess
import tempfile
from pathlib import Path
from concurrent.futures import ThreadPoolExecutor

from acceptance import database, service
from http_fixture import Client, must
from research_acceptance import environment, prepare


def check(actual, expected):
    if actual != expected:
        raise AssertionError((actual, expected))


def node(api, project, artifact, kind, key, label):
    return must(api, "editor", "POST", project+"/graphs/exploration/nodes",
                {"kind":kind,"key":key,"label":label,"artifact_id":artifact,"artifact_version":1}, 201)


def edge(api, project, source, target, kind, to_version=1):
    path=f"{project}/graphs/exploration/nodes/{source['id']}/edges"
    body={"from_version":1,"to_version":to_version,"to_node_id":target["id"],"kind":kind}
    return must(api,"editor","POST",path,body,201)


def run(tmp, dsn, sql, restart):
    binary, env, tokens = environment(tmp, dsn)
    with service(binary, env) as base:
        api=Client(base,tokens)
        p,material,artifact=prepare(api)
        q,foreign_material,foreign_artifact=prepare(api)
        goal=node(api,p,artifact,"goal","g","Validate documented behavior")
        obs=node(api,p,artifact,"observation","o","Manual contains a statement")
        conclusion=node(api,p,artifact,"conclusion","c","The manual documents behavior")
        foreign_obs=node(api,q,foreign_artifact,"observation","fo","Foreign statement")
        evidence=must(api,"editor","POST",p+"/evidence",{"material_id":material,"note":"source"},201)["id"]
        foreign_evidence=must(api,"editor","POST",q+"/evidence",{"material_id":foreign_material,"note":"foreign"},201)["id"]
        link=must(api,"editor","POST",p+"/evidence-links",{"evidence_id":evidence,"observation_id":obs["id"],"observation_version":1},201)["id"]
        foreign_link=must(api,"editor","POST",q+"/evidence-links",{"evidence_id":foreign_evidence,"observation_id":foreign_obs["id"],"observation_version":1},201)["id"]
        finding=must(api,"editor","POST",p+"/findings",{"goal_id":goal["id"],"goal_version":1,"conclusion_id":conclusion["id"],"conclusion_version":1},201)["id"]
        fp=f"{p}/findings/{finding}"
        supports=edge(api,p,obs,conclusion,"supports")
        contradicts=edge(api,p,obs,conclusion,"contradicts")
        reversed_edge=edge(api,p,conclusion,obs,"supports")
        must(api,"editor","PUT",p+f"/graphs/exploration/nodes/{conclusion['id']}",
             {"revision":1,"artifact_id":artifact,"artifact_version":1,"label":"Conclusion version two"})
        wrong_version=edge(api,p,obs,conclusion,"supports",to_version=2)

        # Failed audit insertion must roll back the immutable set, CAS update,
        # candidate reset and audit event together.
        sql("ALTER TABLE audit_events ADD CONSTRAINT break_multi_set CHECK(action<>'finding.evidence_set.propose') NOT VALID")
        proposal={"revision":1,"items":[{"link_id":link,"edge_id":supports["id"]},{"link_id":link,"edge_id":contradicts["id"]}]}
        must(api,"editor","POST",fp+"/evidence-sets",proposal,400)
        check(must(api,"viewer","GET",fp)["revision"],1)
        check(must(api,"viewer","GET",fp+"/evidence-sets")["items"],[])
        sql("ALTER TABLE audit_events DROP CONSTRAINT break_multi_set")

        must(api,"viewer","POST",fp+"/evidence-sets",{"revision":1,"items":proposal["items"]},403)
        must(api,"editor","POST",fp+"/evidence-sets",{"revision":1,"items":[{"link_id":link,"edge_id":supports["id"]},{"link_id":link,"edge_id":supports["id"]}]},400)
        must(api,"editor","POST",fp+"/evidence-sets",{"revision":1,"items":[{"link_id":foreign_link,"edge_id":supports["id"]}]},400)
        must(api,"editor","POST",fp+"/evidence-sets",{"revision":1,"items":[{"link_id":link,"edge_id":reversed_edge["id"]}]},400)
        must(api,"editor","POST",fp+"/evidence-sets",{"revision":1,"items":[{"link_id":link,"edge_id":wrong_version["id"]}]},400)

        first=must(api,"editor","POST",fp+"/evidence-sets",proposal,201)
        check((first["version"],first["revision"],first["changed"]),(1,2,True))
        must(api,"editor","POST",fp+"/evidence-sets",proposal,409)  # stale finding CAS
        same=must(api,"owner","POST",fp+"/evidence-sets",{"revision":2,"items":list(reversed(proposal["items"]))},201)
        check((same["version"],same["revision"],same["changed"]),(1,2,False))

        # Two actual concurrent replacement requests with one CAS revision may
        # produce one immutable version only; the loser sees the stale revision.
        cas_conclusion=node(api,p,artifact,"conclusion","cas-conclusion","Concurrent CAS fixture")
        cas_finding=must(api,"editor","POST",p+"/findings",{"goal_id":goal["id"],"goal_version":1,"conclusion_id":cas_conclusion["id"],"conclusion_version":1},201)["id"]
        cas_fp=f"{p}/findings/{cas_finding}"
        cas_support=edge(api,p,obs,cas_conclusion,"supports")
        cas_contradict=edge(api,p,obs,cas_conclusion,"contradicts")
        racers=[{"revision":1,"items":[{"link_id":link,"edge_id":cas_support["id"]}]},
                {"revision":1,"items":[{"link_id":link,"edge_id":cas_contradict["id"]}]}]
        with ThreadPoolExecutor(max_workers=2) as pool:
            statuses=list(pool.map(lambda body:api.request("editor","POST",cas_fp+"/evidence-sets",body)[0],racers))
        check(sorted(statuses),[201,409])
        check(must(api,"viewer","GET",cas_fp)["revision"],2)
        check(len(must(api,"viewer","GET",cas_fp+"/evidence-sets")["items"]),1)

        # The v0.2 single-link route cannot bypass the active set version.
        legacy={"revision":2,"status":"confirmed","link_id":link,"rationale":"legacy route bypass"}
        must(api,"owner","POST",fp+"/reviews",legacy,409)
        invalid_version={"revision":2,"status":"confirmed","evidence_set_version":99,"rationale":"wrong set"}
        must(api,"owner","POST",fp+"/reviews",invalid_version,409)

        # The owner explicitly judges the mixed positive/negative set.
        sql("ALTER TABLE audit_events ADD CONSTRAINT break_multi_review CHECK(action<>'finding.review') NOT VALID")
        review={"revision":2,"status":"confirmed","evidence_set_version":1,
                "rationale":"The supporting statement directly addresses the goal; the contrary edge is outside the tested scope."}
        must(api,"owner","POST",fp+"/reviews",review,400)
        check(must(api,"viewer","GET",fp)["revision"],2)
        check(must(api,"viewer","GET",fp+"/reviews")["items"],[])
        sql("ALTER TABLE audit_events DROP CONSTRAINT break_multi_review")
        rid=must(api,"owner","POST",fp+"/reviews",review,201)["id"]
        accepted=must(api,"owner","POST",fp+"/acceptances",{"revision":3,"review_id":rid,"rationale":"Owner accepts the documented criterion."},201)["id"]
        check(must(api,"viewer","GET",fp+"/acceptances")["items"][0]["current"],True)
        noop=must(api,"editor","POST",fp+"/evidence-sets",{"revision":3,"items":proposal["items"]},201)
        check((noop["version"],noop["revision"],noop["changed"]),(1,3,False))
        check(must(api,"viewer","GET",fp+"/acceptances")["items"][0]["current"],True)

        # A replacement advances the CAS, returns to candidate and invalidates
        # the former acceptance without rewriting either historical row.
        second=must(api,"editor","POST",fp+"/evidence-sets",{"revision":3,"items":[{"link_id":link,"edge_id":contradicts["id"]}]},201)
        check((second["version"],second["revision"],second["changed"]),(2,4,True))
        check(must(api,"viewer","GET",fp)["status"],"candidate")
        check(must(api,"viewer","GET",fp+"/acceptances")["items"][0]["current"],False)
        must(api,"owner","POST",fp+"/reviews",{"revision":4,"status":"confirmed","evidence_set_version":2,"rationale":"No support exists in this set."},400)
        refuted=must(api,"owner","POST",fp+"/reviews",{"revision":4,"status":"refuted","evidence_set_version":2,"rationale":"The set contains a direct contradiction."},201)
        check(must(api,"viewer","GET",fp+"/reviews")["items"][-1]["evidence_set_version"],2)
        must(api,"owner","POST",fp+"/acceptances",{"revision":5,"review_id":refuted["id"],"rationale":"Not confirmed."},409)
        empty=must(api,"editor","POST",fp+"/evidence-sets",{"revision":5,"items":[]},201)
        check((empty["version"],empty["revision"]),(3,6))
        insufficient=must(api,"owner","POST",fp+"/reviews",{"revision":6,"status":"insufficient","evidence_set_version":3,"rationale":"The current evidence set contains no linked observations."},201)
        check(must(api,"viewer","GET",fp+"/reviews")["items"][-1]["status"],"insufficient")
        check(must(api,"viewer","GET",fp+"/reviews")["items"][-1]["evidence_set_version"],3)
        historical=must(api,"viewer","GET",fp+"/evidence-sets")
        check([item["version"] for item in historical["items"]],[1,2,3])
        check(historical["items"][0]["items"],[{"link_id":link,"edge_id":supports["id"]},{"link_id":link,"edge_id":contradicts["id"]}])
        check(must(api,"viewer","GET",fp+"/evidence-sets?after=2")["items"][0]["current"],True)
        try:
            sql(f"UPDATE finding_evidence_set_items SET edge_id={supports['id']} WHERE project_id={p[1:]} AND finding_id={finding} AND version=1")
        except subprocess.CalledProcessError as err:
            if "immutable archive record" not in err.stderr: raise
        else:
            raise AssertionError("immutable evidence-set item update succeeded")
        # A Finding that never enabled a set retains the v0.2 review payload,
        # review fields and audit action unchanged.
        legacy_conclusion=node(api,p,artifact,"conclusion","legacy-conclusion","Legacy review fixture")
        legacy_finding=must(api,"editor","POST",p+"/findings",{"goal_id":goal["id"],"goal_version":1,"conclusion_id":legacy_conclusion["id"],"conclusion_version":1},201)["id"]
        legacy_edge=edge(api,p,obs,legacy_conclusion,"supports")
        legacy_fp=f"{p}/findings/{legacy_finding}"
        legacy_review=must(api,"owner","POST",legacy_fp+"/reviews",{"revision":1,"status":"confirmed","link_id":link,"rationale":"Legacy single-link review remains available."},201)
        legacy_row=must(api,"viewer","GET",legacy_fp+"/reviews")["items"][0]
        check("evidence_set_version" in legacy_row,False)
        check(legacy_row["edge_id"],legacy_edge["id"])
        # New collection creation rolled back with its failed audit above.
        events=must(api,"viewer","GET",p+"/audit")
        check(sum(e["action"]=="finding.evidence_set.propose" for e in events),6) # includes no-op and winning CAS
        check(sum(e["action"]=="finding.review" and e["object_id"]==legacy_review["id"] for e in events),1)
        ids=(p,fp,accepted,first["version"])

    restart()
    with service(binary,env) as base:
        api=Client(base,tokens)
        p,fp,accepted,_=ids
        sets=must(api,"viewer","GET",fp+"/evidence-sets")["items"]
        check([item["version"] for item in sets],[1,2,3])
        check(must(api,"viewer","GET",fp+"/acceptances")["items"][0]["id"],accepted)
        check(must(api,"viewer","GET",fp+"/acceptances")["items"][0]["current"],False)
    print("PASS immutable multi-evidence sets, mixed owner judgment, CAS, audit rollback, acceptance invalidation and restart history")


if __name__=="__main__":
    with tempfile.TemporaryDirectory(prefix="aegis-multireview-",dir="/tmp") as folder:
        path=Path(folder)
        with database(path) as services:
            run(path,*services)
