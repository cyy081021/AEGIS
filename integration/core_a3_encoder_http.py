"""Exercise the shipped native loopback HTTP handler with production weights."""
import argparse
import hashlib
import json
import math
from pathlib import Path
import subprocess
import sys
import urllib.error
import urllib.request

MODEL = "minilm-e8f8c211-mean128s32-u8-v1"

def exercise(directory):
    script=Path(__file__).resolve().parents[1]/"ops/semantic_encoder.py"
    with subprocess.Popen([sys.executable,"-I",str(script),"--model-dir",str(directory),"--port","0"],
                          stdout=subprocess.PIPE,text=True) as proc:
        try:
            port=int(proc.stdout.readline())
            url=f"http://127.0.0.1:{port}/encode"
            opener=urllib.request.build_opener(urllib.request.ProxyHandler({}))
            def post(body):
                req=urllib.request.Request(url,data=json.dumps(body).encode(),headers={"Content-Type":"application/json"})
                try:
                    with opener.open(req,timeout=10) as res:
                        return res.status,json.load(res)
                except urllib.error.HTTPError as exc:
                    with exc:
                        return exc.code,None
            text="Calendars save events in a plain text file. 日历导出的文件包含日期。"
            status,doc=post({"text":text,"model":MODEL})
            assert status==200 and doc["model"]==MODEL
            assert post({"text":text,"model":MODEL})==(200,doc)
            windows=doc["windows"]
            assert windows
            for w in windows:
                assert 0<=w["start"]<w["end"]<=len(text.encode())
                assert text.encode()[w["start"]:w["end"]].decode()
                assert len(w["v"])==384 and abs(sum(x*x for x in w["v"])-1)<0.002
            assert post({"text":text,"model":"unregistered"})[0]==400
            print(json.dumps({"native_http":True,"model":MODEL,"windows":len(windows),"vector_dim":384,
                              "digest":hashlib.sha256(json.dumps(doc,sort_keys=True).encode()).hexdigest(),"invalid_model_http":400}))
        finally:
            proc.terminate()
            proc.wait(timeout=10)


if __name__=="__main__":
    ap=argparse.ArgumentParser()
    ap.add_argument("--model-dir",required=True,type=Path)
    exercise(ap.parse_args().model_dir)
