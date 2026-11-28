"""Run the production SPA in a browser against disposable Go/PostgreSQL fixtures."""
import argparse
import base64
from contextlib import ExitStack
import hashlib
import json
import os
from pathlib import Path
import shutil
import socket
import subprocess
import tempfile
import time
import urllib.error
import urllib.request

from acceptance import ROOT, database, service
from agent_v040 import start, wait, request
from http_fixture import Client, must
from multireview_v030 import edge
from research_acceptance import node, prepare
from research_benchmark import populate
import runtime_v030 as local


def seeds(api, sql):
    p = "/" + str(must(api,"owner","POST","",{"name":"Atlas 软件文档一致性研究"},201)["id"])
    for a in ("editor","viewer"):
        must(api,"owner","PUT",p+"/members",{"member":a,"role":a},204)
    material=must(api,"editor","POST",p+"/materials",{"name":"Atlas · 版本说明","body":"Atlas 1.2 stores release notes as plain text."},201)["id"]
    body=b"Atlas 1.2 release notes. Format: plain text."
    artifact=must(api,"editor","POST",p+"/artifacts",{"material_id":material,"name":"Atlas release notes","filename":"atlas.txt","content_base64":base64.b64encode(body).decode()},201)["id"]
    for name in ("构建依赖清单","API 变更记录","兼容性测试笔记"):
        must(api,"editor","POST",p+"/materials",{"name":name,"body":"Self-authored documentation fixture."},201)
    asset=node(api,p,artifact,"component","atlas","Atlas Core")
    doc=node(api,p,artifact,"document","readme","Release notes")
    asset_edge_v1=must(api,"editor","POST",p+f"/graphs/asset/nodes/{asset['id']}/edges",{"from_version":1,"to_node_id":doc["id"],"to_version":1,"kind":"contains"},201)
    # Mirror the version/CAS contract exercised in integration/graph_cases.py:
    # PUT uses the currently read graph node version as revision.
    asset_v2=must(api,"editor","PUT",p+f"/graphs/asset/nodes/{asset['id']}",
                  {"revision":1,"artifact_id":artifact,"artifact_version":1,"label":"Atlas Core revised"},200)
    asset_edge_v2=must(api,"editor","POST",p+f"/graphs/asset/nodes/{asset['id']}/edges",
                       {"from_version":2,"to_node_id":doc["id"],"to_version":1,"kind":"documents"},201)
    goal=node(api,p,artifact,"goal","format","核对发布说明的文件格式")
    obs=node(api,p,artifact,"observation","observed","原文声明为纯文本")
    conclusion=node(api,p,artifact,"conclusion","result","说明文档记录了文本格式")
    evidence=must(api,"editor","POST",p+"/evidence",{"material_id":material,"note":"Format: plain text."},201)["id"]
    link=must(api,"editor","POST",p+"/evidence-links",{"evidence_id":evidence,"observation_id":obs["id"],"observation_version":1},201)["id"]
    eid=edge(api,p,obs,conclusion,"supports")["id"]
    finding=must(api,"editor","POST",p+"/findings",{"goal_id":goal["id"],"goal_version":1,"conclusion_id":conclusion["id"],"conclusion_version":1},201)["id"]
    must(api,"editor","POST",p+f"/findings/{finding}/evidence-sets",{"revision":1,"items":[{"link_id":link,"edge_id":eid}]},201)
    for actor in ("owner","editor"):
        for key in ("words@1","model.invoke@1"):
            must(api,"owner","PUT",p+"/agent-capability-grants",{"actor":actor,"key":key,"enabled":True},204)
    job=must(api,"editor","POST",p+"/jobs",{"material_id":material},201)["id"]
    sid=start(api,p,request(job,[{"kind":"material","id":material}],"dashboard-example"))
    assert wait(api,p,sid)["state"]=="succeeded"
    local.grant(api,p)
    run=local.start(api,p,local.request(artifact,"read-only-check",expected_sha256=hashlib.sha256(body).hexdigest()))
    assert local.terminal(api,p,run)["state"]=="succeeded"
    large,m,a=prepare(api)
    large_nodes=populate(sql,int(large[1:]),m,a,10000)
    return dict(project=p[1:],material=material,artifact=artifact,asset=asset["id"],assetV2=asset_v2["version"],assetDoc=doc["id"],
                assetEdgeV1=asset_edge_v1["id"],assetEdgeV2=asset_edge_v2["id"],observation=obs["id"],conclusion=conclusion["id"],goal=goal["id"],finding=finding,
                job=job,session=sid,link=link,edge=eid,execution=run,large=large[1:],largeFirst=large_nodes[0])


def exercise(out,windows,core_a=False,extra_script=None,after_seed=None,service_env=None):
    from browser_preview_host import browser_origin, preview_host

    out=out.resolve()
    out.mkdir(parents=True,exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="aegis-ui-",dir="/tmp") as d:
        tmp=Path(d)
        with database(tmp) as (dsn,sql,_):
            binary,env,tokens=local.setup(tmp,dsn)
            if core_a:
                env["AEGIS_WORKERS"] = "2"
            if service_env:
                env.update(service_env)
            with service(binary,env) as base:
                api=Client(base,tokens)
                seed=seeds(api,sql)
                if after_seed:
                    after_seed(api,seed)
                if core_a:
                    from core_a_fixtures import grant_scheduler
                    project="/"+seed["project"]
                    original=must(api,"owner","GET",project+"/materials/"+str(seed["material"]))
                    seed["alias"]=must(api,"owner","POST",project+"/materials",{"name":"Archive mirror","body":original["body"]},201)["id"]
                    grant_scheduler(api,project)
                    seed["review"]=must(api,"owner","POST",project+f"/findings/{seed['finding']}/reviews",{
                        "revision":2,"status":"confirmed","evidence_set_version":1,"rationale":"Checked the pinned text and observation"},201)["id"]
                host=preview_host()
                with socket.socket() as s:
                    s.bind((host,0));port=s.getsockname()[1]
                preview_origin=f"http://{host}:{port}"
                node=os.environ.get("AEGIS_TEST_NODE") or shutil.which("node")
                node_browser=shutil.which("node.exe") if windows else node
                if not node or not node_browser:
                    raise RuntimeError("Node.js must be on PATH; --windows-browser also requires node.exe on the WSL PATH")
                web=ROOT/"frontend"
                with ExitStack() as resources, (tmp/"preview.log").open("w") as log, subprocess.Popen([node,"node_modules/vite/bin/vite.js","preview","--host",host,"--port",str(port),"--strictPort"],
                        cwd=web,env=dict(os.environ,AEGIS_API_ORIGIN=base.removesuffix("/v1/projects")),stdout=log,stderr=log) as preview:
                    try:
                        for _ in range(200):
                            if preview.poll() is not None: raise RuntimeError((tmp/"preview.log").read_text())
                            try:
                                with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(preview_origin,timeout=1) as r:
                                    if r.status==200: break
                            except OSError: time.sleep(.1)
                        else:raise RuntimeError("preview unavailable")
                        origin=resources.enter_context(browser_origin(node_browser,host,port))
                        if windows:
                            # Windows needs its own reachability check for the WSL preview.
                            probe = "fetch(process.argv[1],{signal:AbortSignal.timeout(1000)}).then(r=>process.exit(r.ok?0:1)).catch(()=>process.exit(1))"
                            for _ in range(30):
                                if subprocess.run([node_browser,"-e",probe,origin],cwd=web).returncode==0:
                                    break
                                time.sleep(0.25)
                            else:
                                raise RuntimeError("Windows could not reach the WSL preview")
                        target=subprocess.check_output(["wslpath","-w",str(out)],text=True).strip() if windows else str(out)
                        script = extra_script or ("e2e/core-a.mjs" if core_a else "e2e/browser.mjs")
                        with subprocess.Popen([node_browser,script],cwd=web,stdin=subprocess.PIPE,stdout=subprocess.PIPE,text=True) as browser:
                            def reply(msg):
                                browser.stdin.write(json.dumps(msg)+"\n");browser.stdin.flush()
                            reply(dict(seed,origin=origin,out=target,keys={a:tokens[a] for a in ("owner","editor","viewer")}))
                            try:
                                for line in browser.stdout:
                                    command=line.rstrip()
                                    if command=="FIXTURE REVOKE":
                                        sql(f"DELETE FROM members WHERE actor='viewer' AND project_id={int(seed['project'])}")
                                        reply({"ok":True})
                                    elif command=="FIXTURE EVENT":
                                        must(api,"editor","POST","/"+seed["project"]+"/materials",{"name":"reconnected-event","body":"fixture"},201)
                                        reply({"ok":True})
                                    elif command=="FIXTURE STATUS_OFFLINE":
                                        sql("ALTER TABLE aegis_version RENAME TO offline_browser_fixture")
                                        reply({"ok":True})
                                    elif command=="FIXTURE STATUS_RESTORE":
                                        sql("ALTER TABLE offline_browser_fixture RENAME TO aegis_version")
                                        reply({"ok":True})
                                    elif command.startswith("FIXTURE "):
                                        raise RuntimeError("Unknown browser fixture request: "+command)
                                    else: print(command,flush=True)
                                if browser.wait(timeout=20)!=0: raise RuntimeError("browser assertions failed")
                            finally:
                                if browser.poll() is None:browser.kill()
                    finally:
                        preview.terminate()
                        preview.wait(timeout=12)
if __name__=="__main__":
    p=argparse.ArgumentParser()
    p.add_argument("--out",required=True,type=Path)
    p.add_argument("--windows-browser",action="store_true")
    p.add_argument("--core-a",action="store_true")
    args=p.parse_args()
    exercise(args.out,args.windows_browser,args.core_a)
