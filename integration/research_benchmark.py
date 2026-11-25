"""Measure localhost HTTP archive operations on three populated PostgreSQL datasets."""
import argparse
from concurrent.futures import ThreadPoolExecutor
import json
import os
from pathlib import Path
import platform
import tempfile
import time

from acceptance import database, run, service
from http_fixture import Client, must
from platform_benchmark import summary_ms
from research_acceptance import environment, prepare, check


def populate(sql,p,m,a,n):
    # Deterministic bulk setup is outside timed HTTP windows. All FK and CHECK
    # constraints are active. Both graph namespaces have a chain of pinned edges.
    sql(f"""
    BEGIN;
    INSERT INTO graph_nodes(project_id,graph,kind,node_key)
      SELECT {p},CASE WHEN i%2=0 THEN 'asset' ELSE 'exploration' END,
      CASE WHEN i%2=0 THEN 'component' ELSE 'observation' END,'seed-'||i FROM generate_series(1,{n}) i;
    INSERT INTO graph_node_versions(project_id,node_id,version,graph,label,artifact_id,artifact_version)
      SELECT project_id,id,1,graph,node_key,{a},1 FROM graph_nodes WHERE project_id={p};
    INSERT INTO graph_edges(project_id,graph,from_node_id,from_version,to_node_id,to_version,kind)
      SELECT {p},graph,id,1,dest,1,CASE WHEN graph='asset' THEN 'depends_on' ELSE 'references' END FROM
        (SELECT graph,id,lead(id) OVER (PARTITION BY graph ORDER BY id) AS dest FROM graph_nodes WHERE project_id={p}) pairs
        WHERE dest IS NOT NULL;
    INSERT INTO evidence(project_id,material_id,note)
      SELECT {p},{m},'line-'||id FROM graph_nodes WHERE project_id={p} AND kind='observation';
    INSERT INTO observation_evidence(project_id,evidence_id,observation_id,observation_version)
      SELECT {p},id,substr(note,6)::bigint,1 FROM evidence WHERE project_id={p};
    COMMIT;
    ANALYZE graph_nodes; ANALYZE graph_node_versions; ANALYZE graph_edges; ANALYZE observation_evidence;
    """)
    counts = sql(f"""SELECT (SELECT count(*) FROM graph_nodes WHERE project_id={p}),
    (SELECT count(*) FROM graph_edges WHERE project_id={p}), (SELECT count(*) FROM observation_evidence WHERE project_id={p})""")
    check(counts,f"{n}|{n-2}|{n//2}")
    return [int(x) for x in sql(f"SELECT id FROM graph_nodes WHERE project_id={p} AND graph='asset' ORDER BY id").splitlines()]


def measured(concurrency,samples,fn):
    def timed(i):
        t=time.perf_counter();data=fn(i)
        return data,time.perf_counter()-t
    with ThreadPoolExecutor(max_workers=concurrency) as pool:
        begin=time.perf_counter()
        batch=list(pool.map(timed,range(samples)))
        duration=time.perf_counter()-begin
    values,times=zip(*batch)
    return list(values),dict(**summary_ms(times),ops_per_second=round(samples/duration,3))


def cell(api,sql,proj,art,seed,concurrency,samples):
    p=int(proj[1:])
    path=proj+"/graphs/asset/nodes"
    src={"artifact_id":art,"artifact_version":1}
    metrics={}
    def phase(name,fn):
        values,metrics[name]=measured(concurrency,samples,fn)
        return values
    keys=[f"sample-{concurrency}-{i}" for i in range(samples)]
    created=phase("create",lambda i:must(api,"editor","POST",path,dict(src,kind="document",key=keys[i],label="first"),201))
    ids=[r["id"] for r in created]
    check(len(set(ids)),samples)
    def obj(i):return path+"/"+str(ids[i])
    rows=phase("read",lambda i:must(api,"viewer","GET",obj(i)))
    check([(r["key"],r["version"]) for r in rows],[(k,1) for k in keys])
    rows=phase("update",lambda i:must(api,"editor","PUT",obj(i),dict(src,revision=1,label="second")))
    check([(r["label"],r["version"]) for r in rows],[("second",2)]*samples)
    starts=[seed[(i*31)%(len(seed)-1)] for i in range(samples)]
    rows=phase("adjacency",lambda i:must(api,"viewer","GET",path+f"/{starts[i]}/edges?direction=out&limit=4"))
    check([r["items"][0]["from_node_id"] for r in rows],starts)
    totals=len(seed)
    linkids=[int(v) for v in sql(f"SELECT id FROM observation_evidence WHERE project_id={p} ORDER BY id").splitlines()]
    offsets=[(i*13)%(totals-12) for i in range(samples)]
    def links(i):
        after=linkids[offsets[i]]
        return must(api,"viewer","GET",proj+f"/evidence-links?limit=10&after={after}")
    pages=phase("evidence_page",links)
    for page,k in zip(pages,offsets):
        check([x["id"] for x in page["items"]],linkids[k+1:k+11])
    phase("archive",lambda i:must(api,"editor","DELETE",obj(i),{"revision":2},204))
    rows=[must(api,"viewer","GET",obj(i)+"?version=1") for i in range(min(4,samples))]
    check([r["label"] for r in rows],["first"]*len(rows))
    check(int(sql(f"SELECT count(*) FROM graph_nodes WHERE project_id={p} AND archived_at IS NULL")),totals*2)
    return metrics


def benchmark(samples):
    if samples<1:raise ValueError("samples must be positive")
    result={"samples_per_operation":samples,"fixture":"Half asset, half exploration; N-2 pinned edges and N/2 observation/evidence links. New project for each cell.",
            "latency_unit":"ms, client monotonic HTTP request/response including JSON; nearest rank",
            "python":platform.python_version(),"kernel":platform.release(),"cpu_count":os.cpu_count(),"cells":[]}
    with tempfile.TemporaryDirectory(prefix="aegis-graph-bench-",dir="/tmp") as folder:
        tmp=Path(folder)
        with database(tmp) as (dsn,sql,_):
            binary,env,tokens=environment(tmp,dsn)
            result.update(postgres=sql("SELECT version()"),go=run(["go","version"]).stdout.strip())
            with service(binary,env) as base:
                api=Client(base,tokens)
                for n in (100,1000,10000):
                    for concurrency in (1,4,8,16):
                        proj,m,a=prepare(api)
                        seed=populate(sql,int(proj[1:]),m,a,n)
                        metrics=cell(api,sql,proj,a,seed,concurrency,samples)
                        result["cells"].append({"nodes":n,"edges":n-2,"evidence_links":n//2,"concurrency":concurrency,
                                               "correctness":"passed","metrics":metrics})
    return result


if __name__=="__main__":
    parser=argparse.ArgumentParser()
    parser.add_argument("--samples",type=int,default=100)
    args=parser.parse_args()
    print(json.dumps(benchmark(args.samples),indent=2))
