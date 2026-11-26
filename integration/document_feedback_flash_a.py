"""Prepare, send, and verify only the approved Flash A calibration."""
import argparse
from collections import Counter
import hashlib
import importlib.util
import json
from pathlib import Path
import os
import re
import subprocess
import tempfile

from core_c3_flash import MODEL, call, persist
from core_c3_packets import read, write
from document_feedback_holdout import SEALED, ROOT, score_one, verify

TOKENIZER_PINS = {
    "tokenizer.json": "c90dfa01249db1be4245780a052ede752e1361c612ac6d08e2bdada7d599476b",
    "encoding.py": "13231c592e958fb39e2af6001dae69d90e7a36b265702b9b390236fb387599e2",
}
BASE = ROOT / "docs/verification/document-feedback/holdout"
INPUT_LIMIT = 4096
OUTPUT_LIMIT = 384
TEMPLATE_ALLOWANCE = 512
JSON_OUTPUT = {
    "status": "insufficient_sources",
    "summary": "The supplied sources do not establish an answer.",
    "citations": [],
}

GO_VALIDATOR = '''package agentruntime

import (
    "encoding/json"
    "os"
    "testing"
)

func TestVerifyDocumentFeedbackFlashA(t *testing.T) {
    var cases []struct { ID, Raw string; Count int }
    content, err := os.ReadFile(os.Getenv("AEGIS_DOC_FLASH_INPUT"))
    if err != nil {t.Fatal(err)}
    if err = json.Unmarshal(content, &cases); err != nil {t.Fatal(err)}
    results := make(map[string]json.RawMessage)
    pin, _, ok := ResultContract(DocumentReview)
    if !ok {t.Fatal("document review contract unavailable")}
    for _, sample := range cases {
        result, err := validateContractResult(pin, sample.Raw, sample.Count)
        if err == nil {results[sample.ID] = result}
    }
    raw, err := json.Marshal(results)
    if err != nil {t.Fatal(err)}
    if err = os.WriteFile(os.Getenv("AEGIS_DOC_FLASH_RESULT"), raw, 0600); err != nil {t.Fatal(err)}
}
'''


def sha(data):
    return hashlib.sha256(data).hexdigest()


def clean_json(text):
    def unique(pairs):
        fields = {}
        for name, value in pairs:
            if name in fields:
                raise ValueError("duplicate field")
            fields[name] = value
        return fields
    return json.loads(text, object_pairs_hook=unique)


def source_count(messages):
    assert len(messages) >= 2 and messages[0]["role"] == "system" and messages[-1]["role"] == "user"
    return len(messages) - 2


def load_tokenizer(counter_dir):
    from tokenizers import Tokenizer

    for name, expected in TOKENIZER_PINS.items():
        assert sha((counter_dir/name).read_bytes()) == expected, f"unexpected tokenizer asset: {name}"
    spec = importlib.util.spec_from_file_location("approved_deepseek_1017", counter_dir/"encoding.py")
    encoder = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(encoder)
    tokenizer = Tokenizer.from_file(str(counter_dir/"tokenizer.json"))
    return encoder, tokenizer


def prepare_bundle(counter_dir):
    encoder, tokenizer = load_tokenizer(counter_dir)

    def wrap(identifier, messages):
        rendered = encoder.encode_messages(messages, thinking_mode="chat")
        tokens = len(tokenizer.encode(rendered, add_special_tokens=False).ids)
        assert 0 < tokens <= INPUT_LIMIT-TEMPLATE_ALLOWANCE, identifier
        payload = dict(model=MODEL, messages=messages, max_tokens=OUTPUT_LIMIT, temperature=0,
                       stream=False, thinking={"type":"disabled"}, response_format={"type":"json_object"})
        return dict(id=identifier, input_tokens_local=tokens, reserved_input_tokens=tokens+TEMPLATE_ALLOWANCE,
                    template_sha256=sha(rendered.encode()), request=payload)

    seal = verify()
    assert read(BASE/"seal.json")==seal
    tasks = read(SEALED/"public.json")
    assert len(tasks)==8 and len({t["id"] for t in tasks})==8
    rows=[]
    for task in tasks:
        row, = read(BASE/(task["id"]+"-a.json.gz"))["records"]
        ledger, wire = row["ledger"], row["wire"]
        assert sha(wire["request_utf8"].encode()) == wire["request_sha256"] == ledger["wire_request_sha256"]
        request=json.loads(wire["request_utf8"])
        messages=request["messages"]
        assert messages==ledger["effective_messages"]
        assert ledger["result_schema_ref"]["key"]=="document-review"
        assert messages[-1]["content"]==task["goal"]
        assert len(task["documents"])==source_count(messages)
        for i,(msg,(title,body)) in enumerate(zip(messages[1:-1],task["documents"]),1):
            item=json.loads(msg["content"])
            assert msg["role"]=="user"
            assert item=={"source_scope":"current","citation_index":i,"title":title,"content":body}
        result=wrap(task["id"],messages)
        result["baseline_wire_sha256"]=wire["request_sha256"]
        rows.append(result)

    # Each calibration uses the identical non-thinking JSON endpoint and current
    # document prompt. Values are entirely synthetic and outside the scored set.
    system=rows[0]["request"]["messages"][0]
    calibration=[
        wrap("probe-empty",[system,{"role":"user","content":
            "No sources are supplied. Return the allowed JSON result for insufficient evidence."}]),
        wrap("probe-cited",[system,
            {"role":"user","content":json.dumps(dict(source_scope="current",citation_index=1,title="Swatch note",
                                                    content="The swatch color is orange."),separators=(",",":"))},
            {"role":"user","content":"What color is the swatch? Return the required JSON object and cite the source."}]),
    ]
    rows=calibration+rows
    return dict(seal=seal, tokenizer=TOKENIZER_PINS, max_calls=10, max_input=INPUT_LIMIT,
                max_output=OUTPUT_LIMIT, max_cost_usd=0.016896, rows=rows)


def credential(keyfile):
    if keyfile:
        resolved=keyfile.resolve()
        if resolved.is_relative_to(ROOT):
            raise SystemExit("Credential file must be outside the AEGIS worktree.")
        key=resolved.read_text(encoding="utf-8-sig").strip()
    else:
        key=os.environ.get("DEEPSEEK_API_KEY","").strip()
        if not key and os.name=="nt":
            import winreg
            try:
                with winreg.OpenKey(winreg.HKEY_CURRENT_USER,"Environment") as userenv:
                    key=winreg.QueryValueEx(userenv,"DEEPSEEK_API_KEY")[0].strip()
            except FileNotFoundError:
                pass
    if not key.startswith("sk-") or len(key)<20 or re.search(r"\s",key):
        raise SystemExit("No valid-format API key in the configured local location. No API call sent.")
    return key


def classify(reply):
    if reply["http"] != 200:
        return "transport_unknown" if reply["http"] is None else "provider_error", None
    response=reply["response"]
    if not isinstance(response,dict):
        return "invalid_envelope",None
    if response.get("model")!=MODEL:
        return "unexpected_model",None
    choices=response.get("choices")
    if not isinstance(choices,list) or len(choices)!=1:
        return "invalid_envelope",None
    choice=choices[0]
    if not isinstance(choice,dict) or not isinstance(choice.get("message"),dict):
        return "invalid_envelope",None
    message=choice["message"]
    if choice.get("finish_reason")=="content_filter" or message.get("refusal"):
        return "refused",None
    if choice.get("finish_reason")=="length":
        return "length",None
    if choice.get("finish_reason")!="stop" or message.get("tool_calls") or message.get("reasoning_content"):
        return "invalid_envelope",None
    raw=message.get("content")
    return ("model_response",raw) if isinstance(raw,str) else ("invalid_envelope",None)


def probe_passed(name, raw):
    try:
        obj=clean_json(raw)
    except (TypeError, ValueError):
        return False
    if not isinstance(obj,dict) or set(obj)!=set(JSON_OUTPUT):
        return False
    summary=obj["summary"]
    citations=obj["citations"]
    if not isinstance(summary,str) or not 1<=len(summary)<=500:
        return False
    if name=="probe-empty":
        return (obj["status"]=="insufficient_sources" and citations==[]
                and summary in (JSON_OUTPUT["summary"],"现有资料不足以回答。"))
    return (obj["status"]=="complete" and citations==[1] and type(citations[0]) is int
            and (re.search(r"\borange\b",summary,re.IGNORECASE) is not None or "橙色" in summary))


def recover_prefix(bundle,out):
    if read(out/"bundle.json")!=bundle:
        raise SystemExit("Frozen request bundle differs from the recorded batch.")
    completed=[]
    found_pending=False
    for item in bundle["rows"]:
        name=item["id"]
        intent=out/(name+"-intent.json")
        result=out/(name+".json")
        if not intent.exists() and not result.exists():
            found_pending=True
            continue
        if found_pending or not intent.exists() or not result.exists() or read(intent)!=item:
            raise SystemExit("Batch has an incomplete or inconsistent dispatch record. No request sent.")
        recorded=read(result)
        state,raw=classify(recorded["receipt"])
        response=recorded["receipt"]["response"]
        usage=response.get("usage") if isinstance(response,dict) else None
        if (state not in ("model_response","refused","length") or state!=recorded["state"]
                or raw!=recorded["raw"] or not isinstance(usage,dict) or usage!=recorded["usage"]
                or not recorded["metering_matches_bounds"]
                or any(type(usage.get(key)) is not int or not 0<=usage[key]<=limit
                       for key,limit in (("prompt_tokens",item["reserved_input_tokens"]),
                                         ("completion_tokens",OUTPUT_LIMIT)))
                or (name.startswith("probe-") and not probe_passed(name,raw))):
            raise SystemExit("Recorded reply needs review before dispatch can continue.")
        completed.append(usage)
    return completed


def execute(bundle,out,key,resume=False):
    assert len(bundle["rows"])==bundle["max_calls"]==10
    if resume:
        completed=recover_prefix(bundle,out)
    else:
        out.mkdir(parents=True,exist_ok=False)
        write(out/"bundle.json",bundle)
        completed=[]
    sums=Counter()
    for usage in completed:
        sums["input"]+=usage["prompt_tokens"]
        sums["output"]+=usage["completion_tokens"]
    for item in bundle["rows"][len(completed):]:
        name=item["id"]
        # Reserve the intent exclusively even if two operators resume at once.
        # An interrupted write leaves a marker that stops recovery safely.
        with (out/(name+"-intent.json")).open("x",encoding="utf8") as intent:
            json.dump(item,intent,ensure_ascii=False,separators=(",",":"))
            intent.flush()
            os.fsync(intent.fileno())
        answer=call(key,"/chat/completions",item["request"])
        state,raw=classify(answer)
        response=answer["response"]
        usage=response.get("usage") if isinstance(response,dict) else None
        if not isinstance(usage,dict):
            usage={}
        observed=[usage.get("prompt_tokens"),usage.get("completion_tokens")]
        measured=(all(type(x) is int and x>=0 for x in observed) and
                  observed[0]<=item["reserved_input_tokens"]<=INPUT_LIMIT and observed[1]<=OUTPUT_LIMIT)
        if measured:
            sums["input"]+=observed[0]
            sums["output"]+=observed[1]
        elif answer["http"]==200:
            state="metering_mismatch"
        probe_ok=None
        if name.startswith("probe-") and state=="model_response":
            probe_ok=probe_passed(name,raw)
        persist(out/(name+".json"),dict(receipt=answer,state=state,raw=raw,usage=usage,
                                             metering_matches_bounds=measured,probe_ok=probe_ok))
        print(name,state,"metering",measured,flush=True)
        if state in ("provider_error","transport_unknown","unexpected_model","metering_mismatch","invalid_envelope") or (
                name.startswith("probe-") and probe_ok is not True):
            raise SystemExit("Stopped this batch and preserved its observed receipts.")
    write(out/"usage.json",dict(input=sums["input"],output=sums["output"],
          estimated_high_peak_no_cache_usd=(sums["input"]*.3+sums["output"]*1.2)/1_000_000))


def production_validate(samples):
    with tempfile.TemporaryDirectory() as name:
        temp=Path(name)
        cases=temp/"samples.json"
        result=temp/"result.json"
        driver=temp/"verify_test.go"
        overlay=temp/"overlay.json"
        write(cases,samples)
        driver.write_text(GO_VALIDATOR,encoding="utf8")
        virtual=ROOT/"internal/agentruntime/document_feedback_flash_overlay_test.go"
        write(overlay,{"Replace":{str(virtual):str(driver)}})
        subprocess.run(["go","test","-count=1","-overlay",str(overlay),"-run","^TestVerifyDocumentFeedbackFlashA$","./internal/agentruntime"],
                       cwd=ROOT,env=dict(os.environ,AEGIS_DOC_FLASH_INPUT=str(cases),AEGIS_DOC_FLASH_RESULT=str(result)),check=True)
        return read(result)


def validate(out):
    bundle=read(out/"bundle.json")
    gold=read(SEALED/"gold.json")
    public={r["id"]:r for r in read(SEALED/"public.json")}
    assert bundle["seal"]==verify()
    samples=[]
    for item in bundle["rows"]:
        path=out/(item["id"]+".json")
        if not path.exists():
            continue
        r=read(path)
        if r["state"]=="model_response":
            samples.append(dict(ID=item["id"],Raw=r["raw"],Count=source_count(item["request"]["messages"])))
    accepted=production_validate(samples)
    rows=[]
    for item in bundle["rows"]:
        name=item["id"]
        if name not in public:
            continue
        path=out/(name+".json")
        if not path.exists():
            continue
        r=read(path)
        row,=read(BASE/(name+"-a.json.gz"))["records"]
        ledger=row["ledger"]
        assert item["request"]["messages"]==ledger["effective_messages"]
        ledger["provider_outcome"]={"draft":accepted.get(name)}
        ledger["state"]="succeeded" if name in accepted else r["state"] if r["state"]!="model_response" else "invalid_output"
        row["wire"]={"response_utf8":r["receipt"].get("response_utf8","{}")}
        rows.append(score_one(public[name],gold[name],dict(records=[row])))
    write(out/"validated.json",dict(expected_tasks=len(public),observed=len(rows),accepted=accepted,rows=rows))


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("mode",choices=["prepare","run","validate"])
    p.add_argument("--out",type=Path,required=True)
    p.add_argument("--tokenizer-dir",type=Path)
    p.add_argument("--key-file",type=Path)
    p.add_argument("--resume",action="store_true",help="continue only a verified prefix without repeating calls")
    args=p.parse_args()
    if not __debug__:
        p.error("The frozen evaluation checks require Python assertions enabled.")
    if args.resume and args.mode!="run":
        p.error("--resume applies only to run")
    if args.mode=="validate":
        validate(args.out)
    else:
        if not args.tokenizer_dir:p.error("--tokenizer-dir is required")
        bundle=prepare_bundle(args.tokenizer_dir)
        if args.mode=="prepare":
            if args.out.exists():p.error("Use a new destination.")
            write(args.out,bundle)
        else:
            execute(bundle,args.out,credential(args.key_file),resume=args.resume)
