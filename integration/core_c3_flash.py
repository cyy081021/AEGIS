"""Replay the sealed synthetic C.3 messages against the named official DeepSeek endpoint."""
import argparse
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timezone
import getpass
import gzip
import hashlib
import json
import os
from pathlib import Path
import time
from urllib import error, request

ROOT = Path(__file__).resolve().parents[1]
BASE = ROOT / "docs/verification/core-c3"
OUT = ROOT / "docs/verification/core-c3-flash"
MODEL = "deepseek-flash"
HOST = "https://api.deepseek.com"
ARMS = ("T0", "T1", "T2", "T3", "T4")
BASE_MANIFEST_SHA = "fdee46c6b310d2b671206105674840f1c1a08e746ac080d49bcf6299103943dc"


def digest(data):
    return hashlib.sha256(data).hexdigest()


def encode(value):
    return json.dumps(value, ensure_ascii=False, separators=(",", ":")).encode()


def persist(path, value):
    path.parent.mkdir(parents=True, exist_ok=True)
    raw = encode(value) + b"\n"
    tmp = path.with_suffix(path.suffix + ".tmp")
    with tmp.open("xb") as f:
        f.write(gzip.compress(raw, mtime=0) if path.suffix == ".gz" else raw)
    tmp.replace(path)


class NoRedirect(request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, hdrs, newurl):
        return None


def call(key, path, body=None):
    opener = request.build_opener(NoRedirect())
    req = request.Request(HOST + path, data=encode(body) if body else None,
                          headers={"Authorization": "Bearer "+key, "Content-Type":"application/json"})
    start = time.monotonic()
    try:
        with opener.open(req, timeout=90) as resp:
            code, raw = resp.status, resp.read()
    except error.HTTPError as exc:
        code, raw = exc.code, exc.read()
    except (OSError, TimeoutError) as exc:
        return {"http":None, "response":{"error":{"type":type(exc).__name__}},
                "elapsed_ms":round(1000*(time.monotonic()-start),3)}
    # Never persist a credential even if a server includes it in an error message.
    raw = raw.replace(key.encode(), b"[redacted]")
    try:
        parsed = json.loads(raw)
    except ValueError:
        parsed = {"error":{"type":"non_json_response", "preview":raw[:180].decode(errors="replace")}}
    return {"http":code,"response":parsed,"response_utf8":raw.decode(errors="replace"),
            "elapsed_ms":round(1000*(time.monotonic()-start),3)}


def calibration(key, out):
    inventory = call(key,"/models")
    available = [m.get("id") for m in inventory["response"].get("data",[])]
    persist(out/"inventory.json",inventory)
    print("MODEL_LIST",inventory["http"],"requested model listed:",MODEL in available,flush=True)
    if inventory["http"] != 200:
        raise SystemExit("Model inventory unavailable; see sanitized receipt.")
    sample={"model":MODEL,"messages":[{"role":"user","content":'Return JSON with summary "ok" and citations [1].'}],
            "temperature":0,"max_tokens":384,"stream":False,"thinking":{"type":"disabled"}}
    schema={"type":"object","properties":{"summary":{"type":"string"},"citations":{"type":"array","items":{"type":"integer"}}},
            "required":["summary","citations"],"additionalProperties":False}
    for mode,fmt in (("json_schema",{"type":"json_schema","json_schema":{"name":"archive_draft","strict":True,"schema":schema}}),
                     ("json_object",{"type":"json_object"})):
        body=dict(sample,response_format=fmt)
        reply=call(key,"/chat/completions",body)
        persist(out/("calibration-"+mode+".json"),{"request":body,**reply})
        print("CALIBRATION",mode,reply["http"],flush=True)
        if reply["http"]==200 and reply["response"].get("choices"):
            choice=reply["response"]["choices"][0]
            if choice.get("finish_reason")!="stop" or choice["message"].get("refusal"):
                raise SystemExit("Calibration did not return a normal result.")
            return mode
        reason=str(reply["response"].get("error",{})).lower()
        if mode!="json_schema" or reply["http"] not in (400,422) or not any(x in reason for x in ("json_schema","response_format","response format")):
            raise SystemExit("Requested model/protocol unavailable; see sanitized receipt.")
    raise SystemExit("No compatible JSON response mode.")


def unique(entries):
    obj={}
    for k,v in entries:
        if k in obj: raise ValueError("duplicate field")
        obj[k]=v
    return obj


def classify(reply, limit):
    if reply["http"]!=200: return "provider_error",None
    choice=reply["response"]["choices"][0]
    if choice["message"].get("refusal") or choice["finish_reason"]=="content_filter":return "refused",None
    if choice["finish_reason"]!="stop":return choice["finish_reason"] or "unknown",None
    try:
        txt=choice["message"]["content"]
        obj=json.loads(txt,object_pairs_hook=unique)
        if not isinstance(obj,dict) or set(obj)!={"summary","citations"}: raise ValueError()
        summary,refs=obj["summary"],obj["citations"]
        if not isinstance(summary,str) or not summary.strip() or len(summary)>2000: raise ValueError()
        if not isinstance(refs,list) or not 1<=len(refs)<=limit: raise ValueError()
        if any(type(n)!=int or n<1 or n>limit for n in refs) or len(set(refs))!=len(refs): raise ValueError()
        return "succeeded",obj
    except (ValueError,TypeError,KeyError):
        return "invalid_output",None


def load_inputs():
    manifest=(BASE/"SHA256SUMS").read_bytes()
    if digest(manifest)!=BASE_MANIFEST_SHA: raise RuntimeError("Original evidence manifest has changed")
    hashes={name:sha for sha,name in (line.split("  ",1) for line in manifest.decode().splitlines())}
    rows=[]
    for i in range(16):
        order=ARMS[i%5:]+ARMS[:i%5]
        for arm in order:
            q=f"q{i+1:02d}"
            name=f"primary/arms/{q}-{arm}.json.gz"
            b=(BASE/name).read_bytes()
            if digest(b)!=hashes[name]:raise RuntimeError(name)
            old=json.loads(gzip.decompress(b))
            orig=old["wire"]["request_utf8"].encode()
            if digest(orig)!=old["wire"]["request_sha256"]: raise RuntimeError("Unverified baseline request")
            data=json.loads(orig)
            rows.append((q,arm,data,len(old["snapshot"]["fixed_sources"])))
    return rows


def run(key, out):
    inputs=load_inputs()
    if out.exists() and any(out.iterdir()):raise SystemExit("Choose an empty destination.")
    mode=calibration(key,out)
    def execute(item):
        q,arm,orig,count=item
        body=dict(orig,model=MODEL,thinking={"type":"disabled"})
        if mode=="json_object":body["response_format"]={"type":"json_object"}
        reply=call(key,"/chat/completions",body)
        state,draft=classify(reply,count)
        row=dict(id=q,arm=arm,request=body,request_sha256=digest(encode(body)),messages_sha256=digest(encode(orig["messages"])),
                 observed_utc=datetime.now(timezone.utc).isoformat(),status=state,draft=draft,**reply)
        persist(out/"arms"/f"{q}-{arm}.json.gz",row)
        print(q,arm,reply["http"],state,flush=True)
        return reply["http"]
    # Two calls at most in flight. Stop subsequent batches on transport/auth/rate errors.
    with ThreadPoolExecutor(max_workers=2) as pool:
        for i in range(0,len(inputs),2):
            status=list(pool.map(execute,inputs[i:i+2]))
            if any(code!=200 for code in status):
                raise SystemExit("Provider error. Retaining observed responses and stopping further dispatch.")


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--out",type=Path,default=OUT)
    args=p.parse_args()
    key=os.environ.get("DEEPSEEK_API_KEY") or getpass.getpass("DeepSeek API key (hidden): ")
    if not key.strip():raise SystemExit("Missing credential")
    run(key.strip(),args.out)
