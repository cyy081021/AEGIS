"""Replay two disclosed, synthetic count=7 records, outside the ordinary-document denominator."""
import getpass
import gzip
import json
import os
from core_c3_flash import BASE, BASE_MANIFEST_SHA, OUT, MODEL, call, persist, digest

if __name__=="__main__":
    manifest=(BASE/"SHA256SUMS").read_bytes()
    assert digest(manifest)==BASE_MANIFEST_SHA
    files={p:k for k,p in (s.split("  ",1) for s in manifest.decode().splitlines())}
    name="regressions/c1-replay/current-models/joint-model.json"
    raw=(BASE/name).read_bytes()
    assert digest(raw)==files[name]
    rows=[r for r in json.loads(raw)["ledgers"] if r["fixture"] in ("experiment","single-output")]
    assert len(rows)==2
    dest=OUT/"historical-count"
    dest.mkdir(exist_ok=False)
    key=os.getenv("DEEPSEEK_API_KEY") or getpass.getpass("DeepSeek API key (hidden): ")
    for r in rows:
        original=r["wire"]["request_utf8"].encode()
        assert digest(original)==r["wire"]["request_sha256"]
        req=json.loads(original)
        body=dict(req,model=MODEL,thinking={"type":"disabled"},response_format={"type":"json_object"})
        out=call(key.strip(),"/chat/completions",body)
        persist(dest/(r["fixture"]+".json.gz"),dict(fixture=r["fixture"],request=body,
                original_request_sha256=digest(original),request_sha256=digest(json.dumps(body,ensure_ascii=False,
                separators=(",",":")).encode()),**out))
        print(r["fixture"],out["http"],flush=True)
        if out["http"]!=200:raise SystemExit(1)
