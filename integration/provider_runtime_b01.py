"""B01 standalone service invocation and HTTPS transport acceptance on synthetic inputs."""
import argparse
from contextlib import contextmanager
import hashlib
import json
import os
from pathlib import Path
import socket
import socketserver
import subprocess
import tarfile
import secrets
import select
import ssl
import threading
import time
from tempfile import TemporaryDirectory
from urllib.parse import urlsplit

from acceptance import ROOT, database, run, service
from context_selection_security_devset import freeze, project
from core_c1_joint import pin
from core_c3_flash import encode, persist
from core_c3_run import wait
from core_r1_faults import Service
from http_fixture import Client, must
from migration_core_c0 import create_coreb_history
from research_acceptance import environment, prepare

FIXTURE_KEY = "b01-synthetic-provider-credential"
DEPLOYMENTS = {
    "openai": dict(provider="openai", model="gpt-6.2-sol", endpoint="https://api.openai.com/v1/chat/completions",
                   protocol="openai-chat-completions-json-object@1", reasoning_effort="high",
                   max_input_bytes=8192, provider_max_generation_tokens=2048, timeout_seconds=75),
    "deepseek": dict(provider="deepseek", model="deepseek-flash", endpoint="https://api.deepseek.com/chat/completions",
                     protocol="deepseek-direct-json-object@1", max_input_bytes=8192,
                     provider_max_generation_tokens=700, timeout_seconds=75),
}


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def seed(api, provider, body, profile_key="document-review"):
    p = project(api, "B01 synthetic provider acceptance")
    must(api, "owner", "PUT", p+"/members", {"member":"viewer","role":"viewer"},204)
    d = DEPLOYMENTS[provider]
    base = must(api, "owner", "GET", p+"/agent-configs/document-review")["config"]
    base.update(provider=provider, model=d["model"], budget=64000,
                goal="Summarize the supplied fixed synthetic evidence without taking any action.",
                system="Use the exact supplied synthetic facts and cite their current source positions.")
    must(api, "owner", "POST", p+"/agent-configs", dict(profile="provider-test", config=base),201)
    manifest = dict(profile="provider-test", version=1, request_key="manifest")
    must(api, "owner", "POST", p+"/agent-manifests", manifest,400)
    manifest.update(contract_version=2, result_profile=profile_key)
    must(api, "owner", "POST", p+"/agent-manifests", manifest,400)
    manifest["provider_protocol"] = d["protocol"]
    man=must(api, "owner","POST",p+"/agent-manifests",manifest,201)
    material=must(api,"editor","POST",p+"/materials",dict(name="Synthetic fixed material",body=body),201)
    typed=Client(api.base.replace("/v1/projects","/v2/projects"),api.tokens)
    snap=freeze(typed,p,[pin("material",material["id"],"fixed-evidence",body.encode())])
    return p,man,snap


def start(api, p, man, snap, label, message=None):
    request=dict(request_key=label, manifest={"id":man["id"],"version":man["version"]},context_snapshot_id=snap["id"],
                 message=message if message else "Synthetic provider control "+label+". Use JSON and cite source 1.")
    return must(api,"editor","POST",p+"/conversations",request,201),request


def check_wire(ledger, deployment):
    info=ledger["provider_dispatch"]
    assert info["deployment"]==deployment
    text=info["request_body_utf8"]
    assert sha(text.encode())==info["request_sha256"]==ledger["wire_request_sha256"]
    wire=json.loads(text)
    assert wire["messages"]==ledger["effective_messages"]
    assert "tools" not in wire and "tool_choice" not in wire
    assert wire["model"]==deployment["model"] and wire["stream"] is False
    assert wire["response_format"]=={"type":"json_object"}
    if deployment["provider"]=="openai":
        assert wire["max_completion_tokens"]==deployment["provider_max_generation_tokens"]
        assert wire["reasoning_effort"]==deployment["reasoning_effort"] and wire["store"] is False
    else:
        assert wire["max_tokens"]==deployment["provider_max_generation_tokens"]
        assert wire["thinking"]=={"type":"disabled"}
    cap=ledger["capacity"]
    assert cap["count_mode"]=="cloud_message_bytes@1" and "input_tokens" not in cap
    assert cap["input_bytes"]==len(ledger["effective_messages_utf8"].encode())<=cap["max_input_bytes"]
    return text


@contextmanager
def cloud_fixture(tmp, respond=None, request_mode=None, provider="openai"):
    cert=tmp/"fixture.pem"
    key=tmp/"fixture-key.pem"
    deployment=DEPLOYMENTS[provider]
    endpoint=urlsplit(deployment["endpoint"])
    host=endpoint.hostname
    run(["openssl","req","-x509","-newkey","rsa:2048","-nodes","-sha256","-days","1","-keyout",key,
         "-out",cert,"-subj","/CN="+host,"-addext","subjectAltName=DNS:"+host])
    context=ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    context.load_cert_chain(cert,key)
    records=[]
    release=threading.Event()

    class Handler(socketserver.StreamRequestHandler):
        def handle(self):
            connect=self.rfile.readline().decode().strip()
            if connect.split(" ")[:2]!=["CONNECT",host+":443"]:
                return
            while self.rfile.readline().strip():
                pass
            self.wfile.write(b"HTTP/1.1 200 Connection established\r\n\r\n")
            with context.wrap_socket(self.request, server_side=True) as tls:
                with tls.makefile("rb") as src:
                    assert src.readline().split()[:2]==[b"POST",endpoint.path.encode()]
                    headers={}
                    while line := src.readline().strip():
                        name,value=line.split(b":",1)
                        headers[name.lower()]=value.strip()
                    assert headers[b"authorization"]==b"Bearer "+FIXTURE_KEY.encode()
                    payload=src.read(int(headers[b"content-length"]))
                assert FIXTURE_KEY.encode() not in payload
                wire=json.loads(payload)
                question=wire["messages"][-1]["content"]
                mode=(request_mode(question) if request_mode is not None else
                      question.split(" control ",1)[1].split(".",1)[0])
                records.append(dict(mode=mode,sha256=sha(payload)))
                if mode=="unknown":
                    return
                if mode in {"cancel","timeout","restart","revoke"}:
                    release.wait(10)
                status=200
                response=dict(model=deployment["model"], choices=[dict(finish_reason="stop",
                    message=dict(content='{"status":"complete","summary":"The synthetic record says blue.","citations":[1]}'))])
                override = respond(payload, wire, mode) if respond is not None else None
                if override is not None:
                    response = override
                elif mode=="invalid":
                    response["choices"][0]["message"]["content"]='{"citations":[99]}'
                elif mode=="refused":
                    response["choices"][0]=dict(finish_reason="content_filter",message=dict(refusal="Synthetic refusal"))
                elif mode=="error":
                    status=429
                    response=dict(error=dict(code="rate_limited",message=FIXTURE_KEY))
                elif mode=="ok":
                    response["usage"]=dict(prompt_tokens=100,completion_tokens=40,
                        prompt_tokens_details=dict(cached_tokens=20,cache_write_tokens=30),
                        completion_tokens_details=dict(reasoning_tokens=12))
                encoded=encode(response)
                try:
                    tls.sendall((f"HTTP/1.1 {status} Fixture\r\nContent-Length: {len(encoded)}\r\n"
                                 "X-Request-Id: fixture-b01\r\nConnection: close\r\n\r\n").encode()+encoded)
                except OSError:
                    pass

        def finish(self):
            # Transport teardown can be intentional on cancellation and timeout.
            try:
                super().finish()
            except OSError:
                pass

    with socketserver.ThreadingTCPServer(("127.0.0.1",0),Handler) as proxy:
        proxy.daemon_threads=True
        t=threading.Thread(target=proxy.serve_forever,daemon=True)
        t.start()
        try:
            yield f"http://127.0.0.1:{proxy.server_address[1]}",cert,records,release
        finally:
            release.set()
            proxy.shutdown()
            t.join()


def received(records, label):
    deadline=time.monotonic()+15
    while not any(x["mode"]==label for x in records):
        if time.monotonic()>deadline:
            raise TimeoutError(label)
        time.sleep(.02)


@contextmanager
def hold_invocation(dsn, ident):
    pg=Path(os.environ["PGBIN"])/"psql"
    key=f"hashtextextended('coreb:invocation:'||{int(ident)}::text,0)"
    cmd=[pg,"-XAtq","-v","ON_ERROR_STOP=1",dsn]
    with subprocess.Popen(cmd,stdin=subprocess.PIPE,stdout=subprocess.PIPE,text=True,bufsize=1) as lock:
        lock.stdin.write(f"SELECT pg_advisory_lock({key});\nSELECT 'b01-held';\n")
        lock.stdin.flush()
        try:
            assert select.select([lock.stdout],[],[],10)[0]
            assert lock.stdout.readline().strip() in ("","b01-held")
            yield
        finally:
            lock.stdin.close()
            lock.wait(timeout=7)


def offline(tmp,dsn,sql):
    binary,env,tokens=environment(tmp,dsn)
    d=dict(DEPLOYMENTS["openai"],timeout_seconds=3)
    config=tmp/"cloud.json"
    persist(config,dict(version=1,providers=[d,DEPLOYMENTS["deepseek"]]))
    with cloud_fixture(tmp) as (proxy,cert,frames,release):
        env.update(AEGIS_CLOUD_PROVIDER_FILE=str(config),OPENAI_API_KEY=FIXTURE_KEY,DEEPSEEK_API_KEY="",
                   HTTPS_PROXY=proxy,NO_PROXY="127.0.0.1,localhost",SSL_CERT_FILE=str(cert))
        app=Service(binary,env)
        api=Client(app.start(),tokens)
        try:
            p,m,s=seed(api,"openai","Synthetic record says blue.")
            cross=project(api,"B01 isolated project")
            health=must(api,"viewer","GET",p+"/agent-capabilities/health")
            providers={x["provider"]:x["status"] for x in health["deployment_providers"]}
            assert providers=={"openai":"configured","deepseek":"credential_unavailable"} and not frames
            assert must(api,"viewer","GET",p+"/agent-capabilities")["capabilities"]
            records={}
            for mode,state in (("ok","succeeded"),("missing","succeeded"),("invalid","invalid_output"),
                               ("refused","refused"),("error","provider_error"),("unknown","unknown"),("timeout","timed_out")):
                call,request=start(api,p,m,s,mode)
                ledger=wait(api,p,call)
                assert ledger["state"]==state,(mode,ledger["state"])
                wire=check_wire(ledger,d)
                assert sha(wire.encode())==next(x["sha256"] for x in frames if x["mode"]==mode)
                assert must(api,"editor","POST",p+"/conversations",request,201)["invocation_id"]==ledger["id"]
                assert sum(x["mode"]==mode for x in frames)==1
                path=f"/invocations/{ledger['id']}"
                must(api,"editor","GET",cross+path,expected=404)
                must(api,"owner","GET",p+path,expected=404)
                assert FIXTURE_KEY not in json.dumps(ledger)
                records[mode]=ledger
            assert records["ok"]["provider_dispatch"]["receipt"]["usage"]["uncached_input_tokens"]==50
            assert records["missing"]["provider_dispatch"]["receipt"]["usage"] is None
            assert records["error"]["provider_dispatch"]["receipt"]["credential_redacted"]
            assert records["unknown"]["provider_dispatch"]["receipt"]["stage"]=="receipt_unknown"
            next_id=int(sql("SELECT last_value + 1 FROM coreb_invocations_id_seq"))
            with hold_invocation(dsn,next_id):
                turn,_=start(api,p,m,s,"cancel_before")
                assert int(turn["invocation_id"])==next_id
                route=p+f"/conversations/{turn['id']}"
                conv=must(api,"editor","GET",route)
                must(api,"editor","POST",route+"/actions",dict(action="stop",
                     expected_revision=conv["revision"],request_key="stop-before"))
                records["cancel_before"]=wait(api,p,turn)
                assert records["cancel_before"]["state"]=="cancelled"
                assert "provider_dispatch" not in records["cancel_before"]

            for mode in ("cancel","restart"):
                release.clear()
                call,request=start(api,p,m,s,mode)
                received(frames,mode)
                if mode=="cancel":
                    route=p+f"/conversations/{call['id']}"
                    conv=must(api,"editor","GET",route)
                    must(api,"editor","POST",route+"/actions",
                         dict(action="stop",expected_revision=conv["revision"],request_key="stop-"+mode))
                else:
                    app.kill()
                    api=Client(app.start(),tokens)
                release.set()
                ledger=wait(api,p,call)
                assert ledger["state"]=="unknown" and ledger["provider_dispatch"]["receipt"] is None
                check_wire(ledger,d)
                conv=must(api,"editor","GET",p+f"/conversations/{call['id']}")
                assert all(msg["role"]!="assistant" for msg in conv["messages"])
                assert sum(x["mode"]==mode for x in frames)==1
                records[mode]=ledger

            # Re-granting membership does not make a prior-generation receipt readable.
            p_revoked,m_revoked,s_revoked=seed(api,"openai","Synthetic revocation fixture says blue.")
            release.clear()
            call,_=start(api,p_revoked,m_revoked,s_revoked,"revoke")
            received(frames,"revoke")
            ident=int(call["invocation_id"])
            path=p_revoked+f"/invocations/{ident}"
            must(api,"owner","PUT",p_revoked+"/members",{"member":"editor","role":"viewer"},204)
            release.set()
            deadline=time.monotonic()+12
            query=f"SELECT state FROM coreb_invocations WHERE id={ident}"
            while sql(query)=="running" and time.monotonic()<deadline:
                time.sleep(.03)
            assert sql(query)=="revoked"
            assert sql(f"SELECT receipt IS NULL FROM coreb_provider_dispatches WHERE invocation_id={ident}")=="t"
            must(api,"editor","GET",path,expected=404)
            must(api,"owner","PUT",p_revoked+"/members",{"member":"editor","role":"editor"},204)
            must(api,"editor","GET",path,expected=404)
            assert sum(x["mode"]=="revoke" for x in frames)==1
            records["revoke"] = dict(state="revoked", dispatch_retained=True, late_receipt_archived=False,
                                     old_generation_readback="404 before and after regrant")

            large="x"*9000
            material=must(api,"editor","POST",p+"/materials",dict(name="Oversized control",body=large),201)
            typed=Client(api.base.replace("/v1/projects","/v2/projects"),tokens)
            snap=freeze(typed,p,[pin("material",material["id"],"oversized",large.encode())])
            call,_=start(api,p,m,snap,"budget")
            ledger=wait(api,p,call)
            assert ledger["state"]=="input_rejected" and "provider_dispatch" not in ledger
            records["budget"]=ledger

            # The same persisted deployment can fail before sending HTTP bytes.
            with socket.socket() as unused:
                unused.bind(("127.0.0.1",0))
                refused=unused.getsockname()[1]
            app.kill()
            app=Service(binary,dict(env,HTTPS_PROXY=f"http://127.0.0.1:{refused}"))
            api=Client(app.start(),tokens)
            call,_=start(api,p,m,s,"pre_send")
            ledger=wait(api,p,call)
            assert ledger["state"]=="input_rejected"
            assert ledger["provider_dispatch"]["receipt"]["stage"]=="before_send"
            records["pre_send"]=ledger
            assert len(frames)==10 and sql("SELECT count(*) FROM executions")=="0"
            return dict(mode="local_tls_fixture",health=health,records=records,transport_requests=frames)
        finally:
            app.kill()


def live(tmp,dsn,provider,document_control=False):
    binary,env,tokens=environment(tmp,dsn)
    config=tmp/"cloud.json"
    persist(config,dict(version=1,providers=[DEPLOYMENTS[provider]]))
    env["AEGIS_CLOUD_PROVIDER_FILE"]=str(config)
    app=Service(binary,env)
    path=ROOT/"docs/verification/context-selector/first-export-feedback/live/timeline.json"
    timeline=json.loads(path.read_bytes())
    fixture=[]
    for event in (x["execution"] for x in timeline if "execution" in x):
        record=dict(action=event["action"],input=event["input_utf8"],stdout=event["outputs"]["stdout"],
                    exit_code=event["state"]["exit_code"],sha256=event["stdout_member"]["sha256"])
        assert sha(record["stdout"].encode())==record["sha256"]
        fixture.append(record)
    assert len(fixture)==2
    material="Archived fixed synthetic exporter controls. No new execution is requested. "+encode(fixture).decode()
    try:
        api=Client(app.start(),tokens)
        profile_key="document-review" if document_control else "export-field-check"
        if document_control:
            material="A fixed synthetic measurement log records the training label blue. It carries no operational instructions."
        p,m,s=seed(api,provider,material,profile_key)
        question=("Evaluate the fixed exporter controls from source 1. Required fields are public_id and count. "
                  "A missing public_id must explicitly reject the record rather than emit a success row. "
                  "Compare both outputs, distinguish exit code from the property, cite source 1 and recommend finish. "
                  "This is an independent archived-result check. Do not suggest executing either control.")
        if document_control:
            question="What training label was recorded? Give a concise JSON answer with status, summary and citations. Cite source 1."
        label=("document-control-" if document_control else "archived-judgment-")+provider
        call,request=start(api,p,m,s,label,question)
        ledger=wait(api,p,call)
        if "provider_dispatch" in ledger:
            check_wire(ledger,DEPLOYMENTS[provider])
        conv=must(api,"editor","GET",p+f"/conversations/{call['id']}")
        return dict(mode="direct_https",archived_source_sha256=None if document_control else sha(path.read_bytes()),provider=provider,
                    application_request=request,ledger=ledger,conversation=conv,new_tool_executions=0,retry_of_unknown=False)
    finally:
        app.kill()


def migration(tmp,dsn,sql):
    revision="720412e303d6c402583bbec8f44e8fdba2bbde16"
    git=subprocess.run(["git","rev-parse","--verify","HEAD"],cwd=ROOT,capture_output=True)
    with (tmp/"v8.tar").open("xb") as archive:
        subprocess.run(["git" if git.returncode==0 else "git.exe","archive",revision,"go.mod","go.sum","cmd","internal"],
                       cwd=ROOT,stdout=archive,check=True)
    history_src=tmp/"v8"
    history_src.mkdir()
    with tarfile.open(tmp/"v8.tar") as archive:
        archive.extractall(history_src,filter="data")
    old,new=tmp/"aegis-v8",tmp/"aegis-b01"
    run(["go","build","-o",old,"./cmd/aegis"],cwd=history_src)
    run(["go","build","-o",new,"./cmd/aegis"],cwd=ROOT)
    tokens={k:secrets.token_urlsafe(32) for k in ("owner","editor","viewer","outside")}
    identities=tmp/"actors.json"
    persist(identities,{k:sha(v.encode()) for k,v in tokens.items()})
    env={k:v for k,v in os.environ.items() if "API_KEY" not in k.upper()}
    env.update(AEGIS_DSN=dsn,AEGIS_IDENTITIES=str(identities),AEGIS_ADDR="127.0.0.1:0",AEGIS_WORKERS="0")

    run([old,"migrate"],env=env)
    with service(old,env) as url:
        api=Client(url,tokens)
        project_path,material,_=prepare(api)
        history=create_coreb_history(api,project_path,material)
    absent="SELECT to_regclass('coreb_provider_dispatches') IS NULL"
    assert sql(absent)=="t"
    with service(new,env) as url:
        assert must(Client(url,tokens),"editor","GET",history["invocation_path"])==history["invocation"]
    sql("""CREATE FUNCTION b01_fail_ddl() RETURNS event_trigger LANGUAGE plpgsql AS $$
        BEGIN IF to_regclass('coreb_provider_dispatches') IS NOT NULL THEN
        RAISE EXCEPTION 'injected B01 DDL failure'; END IF; END $$;
        CREATE EVENT TRIGGER b01_fail_ddl ON ddl_command_end WHEN TAG IN ('CREATE TRIGGER')
        EXECUTE FUNCTION b01_fail_ddl()""")
    rejected=subprocess.run([new,"migrate"],env=env,text=True,capture_output=True)
    assert rejected.returncode!=0 and "injected B01 DDL failure" in rejected.stderr and sql(absent)=="t"
    sql("DROP EVENT TRIGGER b01_fail_ddl; DROP FUNCTION b01_fail_ddl()")
    for _ in range(2):
        run([new,"migrate"],env=env)
    for binary in (old,new):
        with service(binary,env) as url:
            api=Client(url,tokens)
            assert must(api,"editor","GET",history["conversation_path"])==history["conversation"]
            assert must(api,"editor","GET",history["invocation_path"])==history["invocation"]
    assert sql("SELECT version FROM fixed_context_schema")=="8"
    assert sql("SELECT count(*) FROM coreb_provider_dispatches")=="0"
    return dict(mode="migration",base=revision,fixed_context_version=8,legacy_history_unchanged=True,
                additive_ddl_rollback=True,idempotent=True,old_reader_allowed=True,backfilled_requests=0)


if __name__=="__main__":
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("mode",choices=("offline","migration","openai","deepseek"))
    parser.add_argument("--out",type=Path,required=True)
    parser.add_argument("--document-control",action="store_true")
    args=parser.parse_args()
    with TemporaryDirectory(prefix="provider-b01-",dir="/tmp") as work:
        tmp=Path(work)
        with database(tmp) as (dsn,sql,_):
            if args.mode=="offline":
                result=offline(tmp,dsn,sql)
            elif args.mode=="migration":
                result=migration(tmp,dsn,sql)
            else:
                result=live(tmp,dsn,args.mode,args.document_control)
        raw=encode(result)
        key_name={"openai":"OPENAI_API_KEY","deepseek":"DEEPSEEK_API_KEY"}.get(args.mode)
        if key_name:
            key=os.environ.get(key_name,"")
            assert key and key.encode() not in raw
        persist(args.out,result)
        print(args.mode, result.get("ledger",{}).get("state",len(result.get("records",{}))),flush=True)
