"""Run one-variable Qwen comparisons on disclosed historical ordinary-document prompts."""
import argparse
from collections import Counter, defaultdict
from copy import deepcopy
import json
from pathlib import Path
import time
from urllib import error

from agent_local_model import local_server
from core_c1_tokenizer import CHAT, native
from core_c3_packets import RAW, read
from core_c3_run import save, sha


def check_archive(content, n):
    try:
        d=json.loads(content)
        return (set(d)=={"summary","citations"} and isinstance(d["summary"],str) and 0<len(d["summary"].strip())<=2000
                and isinstance(d["citations"],list) and 1<=len(d["citations"])<=n
                and all(type(i)==int and 1<=i<=n for i in d["citations"])
                and len(set(d["citations"]))==len(d["citations"]))
    except (ValueError,TypeError):
        return False


def original(q, arm):
    r=read(RAW/"arms"/f"{q}-{arm}.json.gz")
    wire=r["wire"]
    assert sha(wire["request_utf8"].encode())==wire["request_sha256"]
    return json.loads(wire["request_utf8"]),len(r["snapshot"]["fixed_sources"])


def design():
    for q,a,variables in [
        ("q02","T0",("fields","citation_example","persistent_id","response_format")),
        ("q04","T2",("history_scope",)),
        ("q12","T2",("history_scope",)),
        ("q05","T0",("repeated_text",)),
    ]:
        base,n=original(q,a)
        variants={"baseline":base}
        for variable in variables:
            b=deepcopy(base)
            m=b["messages"]
            if variable=="fields":
                m[0]["content"]+=" Return exactly the JSON fields summary and citations, with no additional fields."
            elif variable=="citation_example":
                m[0]["content"]+=" For example, cite the first source with [1], even if its stored material ID is different."
            elif variable=="persistent_id":
                for msg in m[-n-1:-1]:
                    doc=json.loads(msg["content"])
                    del doc["id"]
                    msg["content"]=json.dumps(doc,ensure_ascii=False,separators=(",",":"))
            elif variable=="response_format":
                b["response_format"]={"type":"json_object"}
            elif variable=="history_scope":
                assert json.loads(m[1]["content"])["representation"]=="extractive_history_v1"
                m[0]["content"]+=" The history dictionary is background only. Its citations are local to its original turns. Only the current numbered source records support this answer."
            else:
                doc=json.loads(m[-2]["content"])
                doc["content"]+="\n"+doc["content"]
                m[-2]["content"]=json.dumps(doc,ensure_ascii=False,separators=(",",":"))
            variants[variable]=b
        yield q,n,variants


def main(args):
    if args.out.exists():raise SystemExit("Use a new output directory.")
    args.out.mkdir(parents=True)
    with local_server(args.server.resolve(),args.model.resolve()) as endpoint:
        groups=defaultdict(list)
        for q,n,variants in design():
            names=list(variants)
            for repeat in range(3):
                order=names[repeat:]+names[:repeat]
                for variant in order:
                    body=variants[variant]
                    t=time.monotonic()
                    http=200
                    try:
                        wire=native(endpoint,CHAT,body)
                    except error.HTTPError as exc:
                        http=exc.code
                        wire=dict(error=exc.read().decode(errors="replace"))
                    elapsed=(time.monotonic()-t)*1000
                    choice=(wire.get("choices") or [{}])[0]
                    content=choice.get("message",{}).get("content","")
                    row=dict(id=q,variant=variant,repeat=repeat+1,request=body,response=wire,http=http,elapsed_ms=elapsed,
                             valid=choice.get("finish_reason")=="stop" and check_archive(content,n),content=content)
                    save(args.out/f"{q}-{variant}-{repeat+1}.json.gz",row)
                    groups[(q,variant)].append(row)
        stats=[]
        for (q,v),rows in groups.items():
            stats.append(dict(id=q,variant=v,n=len(rows),valid=sum(x["valid"] for x in rows),
                              http=dict(Counter(x["http"] for x in rows)),
                              distinct_answers=len({x["content"] for x in rows}),
                              responses=[x["content"] for x in rows]))
        save(args.out/"summary.json",stats)
        print("PASS single-variable comparisons",sum(x["n"] for x in stats),flush=True)


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    for key in ("server","model","out"):p.add_argument("--"+key,type=Path,required=True)
    main(p.parse_args())
