"""Compare frozen strategies on the five published C.3 misses and two insufficient cases."""
import argparse
from pathlib import Path
import tempfile

from acceptance import ROOT, database, service
from core_a3_encoder_fixture import encoder
from core_c31 import POLICIES, project, request
from core_c3_historical import read
from core_c3_retrieval import seed_index
from core_c3_run import save
from core_c3_score import retrieval_rates, search
from http_fixture import Client
from research_acceptance import environment

# Published requests exercise documented facets; the production algorithm never receives IDs or answers.
CASES={
    "q03":(["1.3","2.1"],[["inner margin"]]),
    "q06":(["1.8"],[["handover","移交"],["labels","标签"]]),
    "q07":(["1.8","2.2"],[["handover","移交"],["labels","标签"]]),
    "q14":([], [["隔纸","水渍"]]),
    "q15":(["2.5"], [["export the manifest","导出清单"],["preview page","预览页"]]),
    "q04":([], [["motor wattage"]]),
    "q12":([], [["expiration date","expires","expiry"]]),
}


def exercise(tmp,dsn,url,out):
    fixtures=ROOT/"integration/fixtures/core_c3"
    docs,questions,gold=[read(fixtures/(k+".json")) for k in ("documents","questions","gold")]
    binary,env,tokens=environment(tmp,dsn)
    env["AEGIS_EMBEDDING_URL"]=url
    with service(binary,env) as origin:
        v1=Client(origin,tokens)
        v2=Client(origin.replace("/v1/projects","/v2/projects"),tokens)
        p=project(v1,"Published ordinary manual regression")
        catalog=seed_index(v1,p,docs)
        ids={r["material_id"]:r["key"] for r in catalog.values()}
        metrics={}
        for policy in POLICIES:
            rows=[]
            for old in questions:
                if old["id"] not in CASES:continue
                editions,facets=CASES[old["id"]]
                mode=("compare" if len(editions)>1 else "edition") if editions else "current"
                scope={"version":1,"mode":mode}
                if editions:scope["editions"]=editions
                q=dict(old,scope=scope,support_facets=facets)
                response=request(v2,p,q,policy)
                if "evidence" in policy: assert response["response"]["coverage"]
                save(out/f"{q['id']}-{policy}.json.gz",response)
                r=response["response"]
                data=dict(request=response["request"],response=r,http_status=201,errors=[],
                          candidates=[ids[h["material_id"]] for h in r["items"] if h.get("candidate_rank")],
                          selected=[ids[h["material_id"]] for h in r["items"] if h["selected"]])
                rows.append(search(q,gold[q["id"]],data,catalog))
            metrics[policy]={"metrics":retrieval_rates(rows),"rows":rows}
        save(out/"metrics.json",metrics)
        save(out/"catalog.json",catalog)
        print("PASS 21 historical HTTP comparisons, including two insufficient requests")


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--out",type=Path,required=True)
    a=p.parse_args()
    if a.out.exists():raise SystemExit("Use a new evidence destination.")
    with tempfile.TemporaryDirectory(dir="/tmp",prefix="c31-public-") as folder:
        with database(Path(folder)) as (dsn,_,_),encoder() as url:
            exercise(Path(folder),dsn,url,a.out)
