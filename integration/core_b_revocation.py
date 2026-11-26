"""Hold a loopback provider reply while changing and restoring the actor's grant."""
from http.server import BaseHTTPRequestHandler, HTTPServer
import json
from pathlib import Path
import tempfile
import threading

from acceptance import database, service
from agent_v040 import permission
from core_b_acceptance import wait
from http_fixture import Client, must
from research_acceptance import environment, prepare

def exercise(tmp,dsn):
    entered,release=threading.Event(),threading.Event()
    observed=[]
    class Handler(BaseHTTPRequestHandler):
        def do_POST(self):
            payload=json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            observed.append(payload["messages"])
            entered.set()
            if not release.wait(8): return self.send_error(503)
            content=json.dumps({"summary":"Fixture reply","citations":[1]})
            reply=json.dumps({"model":"document-test","choices":[{"finish_reason":"stop","message":{"content":content}}]}).encode()
            self.send_response(200);self.send_header("Content-Length",str(len(reply)));self.end_headers();self.wfile.write(reply)
        def log_message(self,*args): pass
    with HTTPServer(("127.0.0.1",0),Handler) as model:
        worker=threading.Thread(target=model.serve_forever,daemon=True)
        worker.start()
        try:
            binary,env,tokens=environment(tmp,dsn)
            env.update(AEGIS_MODEL_ENDPOINT=f"http://127.0.0.1:{model.server_port}/v1/chat/completions",AEGIS_MODEL_ID="document-test")
            with service(binary,env) as origin:
                api=Client(origin,tokens)
                p,mid,_=prepare(api)
                for key in ("words@1","model.invoke@1"):permission(api,p,key,True)
                config=must(api,"owner","GET",p+"/agent-configs/document-review")["config"]
                must(api,"owner","POST",p+"/agent-configs",{"profile":"slow-local","config":dict(config,provider="local",model="document-test")},201)
                m=must(api,"owner","POST",p+"/agent-manifests",dict(request_key="publish",profile="slow-local",version=1),201)
                req=dict(request_key="one",manifest={"id":m["id"],"version":1},message="Summarize the manual.",refs=[{"kind":"material","id":mid}])
                v=must(api,"editor","POST",p+"/conversations",req,201)
                assert entered.wait(6)
                for enabled in (False,True):permission(api,p,"model.invoke@1",enabled)
                release.set()
                ended=wait(api,p,v["id"],1,{"revoked"})
                assert len(ended["messages"])==len(observed)==1
                assert api.request("editor","POST",p+"/conversations",req)[0] in (403,409)
                ledger=must(api,"editor","GET",p+f"/invocations/{v['invocation_id']}")
                assert observed[0]==ledger["effective_messages"]
                print("PASS exact provider message array; grant revoked and restored during dispatch; late draft rejected, one HTTP call")
        finally:
            release.set();model.shutdown();worker.join()

if __name__=="__main__":
    with tempfile.TemporaryDirectory(dir="/tmp") as folder,database(Path(folder)) as (dsn,_,_):
        exercise(Path(folder),dsn)
