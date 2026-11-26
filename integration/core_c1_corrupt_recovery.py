"""Lose the process before its send checkpoint, damage the prepared ledger, then restart."""
import hashlib
import json
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import tempfile
import threading

from acceptance import database, service
from agent_v040 import permission
from core_c1_joint import completion
from http_fixture import Client, must
from research_acceptance import environment, prepare


def sha(value):
    return hashlib.sha256(value.encode()).hexdigest()


def verify(tmp, dsn, sql):
    binary, env, tokens = environment(tmp, dsn)
    model = tmp / "fixture.gguf"
    model.write_text("synthetic native endpoint", encoding="utf8")
    cap = dict(version="llama.cpp-text-chat@1", model="corruption-fixture", model_sha256=sha(model.read_text()),
               model_path=str(model), template_sha256=sha("fixture"), build_info="fixture", context_window=4096,
               output_reserve=32, safety_margin=4)
    cfg = tmp / "contract.json"
    cfg.write_text(json.dumps(cap), encoding="utf8")
    calls = []

    class Native(BaseHTTPRequestHandler):
        def do_GET(self):
            assert self.path=="/props"
            self.send(dict(model_alias=cap["model"],model_path=str(model),build_info="fixture",chat_template="fixture",
                           default_generation_settings={"n_ctx":4096}))

        def do_POST(self):
            data=json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            if self.path=="/apply-template": self.send({"prompt":json.dumps(data["messages"])})
            elif self.path=="/tokenize": self.send({"tokens":[1,2,3]})
            elif self.path=="/v1/chat/completions":calls.append(data);self.send_error(500)
            else: self.send_error(404)

        def send(self,obj):
            data=json.dumps(obj).encode()
            self.send_response(200);self.send_header("Content-Length",str(len(data)));self.end_headers();self.wfile.write(data)

        def log_message(self,*args):
            pass

    with ThreadingHTTPServer(("127.0.0.1",0),Native) as server:
        worker=threading.Thread(target=server.serve_forever,daemon=True)
        worker.start()
        try:
            env.update(AEGIS_MODEL_CAPACITY_FILE=str(cfg),AEGIS_MODEL_ID=cap["model"],
                       AEGIS_MODEL_ENDPOINT=f"http://127.0.0.1:{server.server_port}/v1/chat/completions")
            cases=[]
            for round_no, kinds in enumerate((("hash_mismatch","missing_system"),("invalid_json",))):
                with service(binary,env) as url:
                    api=Client(url,tokens)
                    project,mid,_=prepare(api)
                    for grant in ("words@1","model.invoke@1"):permission(api,project,grant,True)
                    base=must(api,"owner","GET",project+"/agent-configs/document-review")["config"]
                    must(api,"owner","POST",project+"/agent-configs",dict(profile="repair-fixture",
                         config=dict(base,provider="local",model=cap["model"])),201)
                    man=must(api,"owner","POST",project+"/agent-manifests",dict(profile="repair-fixture",version=1,request_key="publish"),201)
                    # A failure at the transactional send checkpoint leaves real accepted rows and zero provider calls.
                    sql("""CREATE OR REPLACE FUNCTION c1_fixture_block() RETURNS trigger LANGUAGE plpgsql AS
                        $$ BEGIN RAISE EXCEPTION 'test-only blocked send checkpoint'; END $$;
                        CREATE TRIGGER c1_fixture_block BEFORE UPDATE OF state ON coreb_invocations
                        FOR EACH ROW WHEN (NEW.state='running') EXECUTE FUNCTION c1_fixture_block()""")
                    rows=[]
                    for kind in kinds:
                        turn=must(api,"editor","POST",project+"/conversations",dict(request_key=kind,manifest={"id":man["id"],"version":1},
                                  message="Read the document",refs=[{"kind":"material","id":mid}]),201)
                        led=completion(api,project,turn,{"accepted"})
                        assert led["capacity_status"]=="prepared" and led["input_evidence"]=="prepared"
                        rows.append((turn,kind))
                sql("DROP TRIGGER c1_fixture_block ON coreb_invocations")
                for turn,kind in rows:
                    if kind=="hash_mismatch": damage="input_sha256=repeat('0',64)"
                    else:
                        source="broken{" if kind=="invalid_json" else '[{"role":"user","content":"a"},{"role":"user","content":"b"}]'
                        damage=f"effective_messages='{source}',input_sha256='{sha(source)}'"
                    sql(f"UPDATE coreb_invocations SET {damage} WHERE id={int(turn['invocation_id'])} AND state='accepted'")
                with service(binary,env) as url:
                    api=Client(url,tokens)
                    for turn,kind in rows:
                        ledger=completion(api,project,turn,{"input_rejected"})
                        assert ledger["capacity_status"]=="input_changed" and ledger["input_evidence"]=="prepared"
                        if kind=="invalid_json":assert ledger["effective_messages"] is None
                        audits=sql(f"SELECT action FROM audit_events WHERE object_id={int(turn['invocation_id'])} AND action LIKE 'coreb.invocation.%' ORDER BY id").splitlines()
                        assert audits==["coreb.invocation.input_changed"] and not calls
                        cases.append({"fixture":kind,"state":ledger["state"],"capacity_status":ledger["capacity_status"],"audit":audits,"generation_requests":len(calls)})
            return cases
        finally:
            server.shutdown();worker.join()


if __name__=="__main__":
    with tempfile.TemporaryDirectory(dir="/tmp") as folder:
        tmp=Path(folder)
        with database(tmp) as (dsn,sql,_):
            result=verify(tmp,dsn,sql)
            print(json.dumps({"isolated_postgres":True,"native_endpoint":"deterministic corruption fixture","cases":result},indent=2))
