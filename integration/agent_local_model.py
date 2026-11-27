"""Send only a synthetic document through AEGIS to an explicitly supplied local llama.cpp model."""
import argparse
from contextlib import contextmanager
import hashlib
import json
import os
from pathlib import Path
import socket
import subprocess
import tempfile
import time
import urllib.request

from acceptance import database, service
from agent_v040 import configuration, create_fixture, permission, request, start, wait
from http_fixture import Client
from research_acceptance import check, environment


@contextmanager
def local_server(server,model,context_window=4096):
    with socket.socket() as sock:
        sock.bind(("127.0.0.1",0))
        port=sock.getsockname()[1]
    url=f"http://127.0.0.1:{port}"
    opener=urllib.request.build_opener(urllib.request.ProxyHandler({}))
    with tempfile.TemporaryFile(mode="w+b") as logfile:
        cmd=[server,"--model",model,"--alias","aegis-synthetic","--host","127.0.0.1","--port",str(port),
             "--ctx-size",str(context_window),"--parallel","1","--threads","4","--no-webui"]
        proc=subprocess.Popen(cmd,stdout=logfile,stderr=logfile,stdin=subprocess.DEVNULL)
        try:
            deadline=time.monotonic()+60
            while time.monotonic()<deadline and proc.poll() is None:
                try:
                    with opener.open(url+"/health",timeout=1) as resp:
                        if resp.status==200:break
                except OSError:
                    time.sleep(.15)
            else:
                logfile.seek(0);raise RuntimeError(logfile.read()[-2048:].decode(errors="replace"))
            yield url+"/v1/chat/completions"
        finally:
            if proc.poll() is None:
                proc.terminate()
                try:proc.wait(timeout=8)
                except subprocess.TimeoutExpired:
                    proc.kill()
                    proc.wait()


def exercise(tmp,dsn,endpoint):
    binary,env,tokens=environment(tmp,dsn)
    with service(binary,dict(env,AEGIS_MODEL_ENDPOINT=endpoint,AEGIS_MODEL_ID="aegis-synthetic")) as url:
        api=Client(url,tokens)
        p,mat,_,job=create_fixture(api)
        permission(api,p,"model.invoke@1");permission(api,p,"words@1")
        configuration(api,p,"local-review","local",
                      system="Read the content of source 1. Which format does the Widget manual say is supported? State the format in one short sentence and cite source 1.",
                      goal="Identify the supported file format in the supplied software manual.")
        q=request(job,[{"kind":"material","id":mat}],"only-synthetic","local-review",60000)
        tick=time.monotonic()
        row=wait(api,p,start(api,p,q),limit=65)
        check((row["state"],row["invocation"]["provider"],row["invocation"]["model_identity"]),
              ("succeeded","local","aegis-synthetic"))
        check(row["draft"]["citations"],[1])
        check("plain text" in row["draft"]["summary"].lower(),True)
        return {"elapsed_s":time.monotonic()-tick,"tool":row["tool_execution"]["state"],
                "invocation":row["invocation"],"draft":row["draft"],"work_unit":row["work_unit_state"]}


if __name__=="__main__":
    parser=argparse.ArgumentParser()
    parser.add_argument("--server",type=Path,required=True)
    parser.add_argument("--model",type=Path,required=True)
    args=parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="aegis-model-",dir="/tmp") as folder:
        tmp=Path(folder)
        with database(tmp) as (dsn,_,_),local_server(args.server.resolve(),args.model.resolve()) as endpoint:
            report=exercise(tmp,dsn,endpoint)
    with args.model.open("rb") as f:report["model_sha256"]=hashlib.file_digest(f,"sha256").hexdigest()
    report["server_sha256"]=hashlib.sha256(args.server.read_bytes()).hexdigest()
    print(json.dumps(report,indent=2))
