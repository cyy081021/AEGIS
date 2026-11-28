"""Matched OpenAI and DeepSeek wire checks against an isolated loopback HTTPS fixture."""
import argparse
import json
from pathlib import Path
from tempfile import TemporaryDirectory
import time

from acceptance import database
from core_c3_run import wait
from core_r1_faults import Service
from http_fixture import Client, must
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, check_wire, cloud_fixture, seed, sha, start
from research_acceptance import environment


def matched(tmp, binary, settings, tokens, provider):
    deployment = dict(DEPLOYMENTS[provider],timeout_seconds=3)
    config = tmp / f"{provider}.json"
    config.write_text(json.dumps({"version":1,"providers":[deployment]}),encoding="utf-8")
    usage = ({"prompt_tokens":100,"completion_tokens":40,
              "prompt_tokens_details":{"cached_tokens":20,"cache_write_tokens":30},
              "completion_tokens_details":{"reasoning_tokens":12}} if provider=="openai" else
             {"prompt_tokens":100,"completion_tokens":40,
              "prompt_cache_hit_tokens":20,"prompt_cache_miss_tokens":80})

    def respond(_payload, wire, mode):
        if mode not in {"ok","missing","usage_invalid"}:
            return None
        response={"model":wire["model"],"choices":[{"finish_reason":"stop","message":{
            "content":'{"status":"complete","summary":"The synthetic record says blue.","citations":[1]}'
        }}]}
        if mode != "missing":
            response["usage"]=dict(usage)
        if mode=="usage_invalid":
            response["usage"]["prompt_tokens"]=-1
        return response

    with cloud_fixture(tmp,respond=respond,provider=provider) as (proxy,cert,transport,_):
        assert proxy.startswith("http://127.0.0.1:")
        env=dict(settings,AEGIS_CLOUD_PROVIDER_FILE=str(config),HTTPS_PROXY=proxy,
                 NO_PROXY="127.0.0.1,localhost",SSL_CERT_FILE=str(cert),
                 OPENAI_API_KEY=FIXTURE_KEY if provider=="openai" else "",
                 DEEPSEEK_API_KEY=FIXTURE_KEY if provider=="deepseek" else "")
        app=Service(binary,env)
        try:
            api=Client(app.start(),tokens)
            p,manifest,snapshot=seed(api,provider,"Synthetic record says blue.")
            statuses=must(api,"viewer","GET",p+"/agent-capabilities/health")["deployment_providers"]
            assert len(statuses)==1 and statuses[0]["status"]=="configured"
            assert statuses[0]["provider"]==provider and not transport
            other=next(k for k in DEPLOYMENTS if k!=provider)
            request={"profile":"provider-test","version":1,"request_key":"wrong-protocol",
                     "provider_protocol":DEPLOYMENTS[other]["protocol"],"contract_version":2,
                     "result_profile":"document-review"}
            persisted=must(api,"owner","POST",p+"/agent-manifests",request,409)
            assert persisted["reason"]=="manifest_protocol_changed"
            cfg=must(api,"owner","GET",p+"/agent-configs/provider-test")["config"]
            must(api,"owner","POST",p+"/agent-configs",{"profile":"provider-other-protocol","config":cfg},201)
            rejected=must(api,"owner","POST",p+"/agent-manifests",dict(request,
                profile="provider-other-protocol",request_key="unsupported-protocol"),400)
            assert rejected["reason"]=="provider_protocol_unavailable" and not transport
            feedback=must(api,"owner","POST",p+"/agent-manifests",dict(request,
                profile="provider-other-protocol", request_key="cloud-feedback",
                result_profile="document-feedback", provider_protocol=deployment["protocol"]),400)
            assert feedback["reason"]=="unsupported_result_contract" and not transport
            result={}
            modes={"ok":"succeeded","missing":"succeeded","usage_invalid":"succeeded",
                   "invalid":"invalid_output","refused":"refused","error":"provider_error","unknown":"unknown"}
            for mode,state in modes.items():
                start_ns=time.perf_counter_ns()
                turn,payload=start(api,p,manifest,snapshot,mode)
                ledger=wait(api,p,turn)
                elapsed_ms=(time.perf_counter_ns()-start_ns)/1e6
                assert ledger["state"]==state,(provider,mode,ledger["state"])
                wire=check_wire(ledger,deployment)
                assert sha(wire.encode()) == transport[-1]["sha256"]
                if provider=="deepseek":
                    assert json.loads(wire)["temperature"]==0
                assert must(api,"editor","POST",p+"/conversations",payload,201)["invocation_id"]==ledger["id"]
                assert sum(row["mode"]==mode for row in transport)==1
                receipt=ledger["provider_dispatch"]["receipt"]
                assert FIXTURE_KEY not in json.dumps(ledger)
                if mode=="unknown":
                    assert receipt["stage"]=="receipt_unknown"
                result[mode]={"state":state,"invocation":ledger["id"],"wire_sha256":sha(wire.encode()),"elapsed_ms":elapsed_ms,
                              "capacity":ledger["capacity"],"receipt":receipt,
                              "wire_settings":{k:v for k,v in json.loads(wire).items() if k!="messages"}}
            reported=result["ok"]["receipt"]
            assert reported["usage_status"]=="reported"
            assert reported["usage"]["uncached_input_tokens"]==(50 if provider=="openai" else 80)
            assert reported["usage"]["cache_hit_input_tokens"]==20
            assert result["missing"]["receipt"]["usage_status"]=="missing"
            assert result["usage_invalid"]["receipt"]["usage_status"]=="invalid"
            assert result["missing"]["receipt"]["usage"] is None
            assert result["usage_invalid"]["receipt"]["usage"] is None
            app.kill()
            config.write_text(json.dumps({"version":1,"providers":[dict(deployment,max_input_bytes=16384)]}),encoding="utf-8")
            app=Service(binary,env)
            api=Client(app.start(),tokens)
            turn,_=start(api,p,manifest,snapshot,"changed")
            ledger=wait(api,p,turn)
            assert ledger["state"]=="input_rejected" and ledger["capacity_status"]=="deployment_changed"
            assert "provider_dispatch" not in ledger and len(transport)==len(modes)
            return {"checks":result,"unsupported_protocol":rejected["reason"],"pinned_protocol":persisted["reason"],
                    "document_feedback":feedback["reason"],
                    "changed_deployment":ledger["capacity_status"],"transport_requests":transport}
        finally:
            app.kill()


def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out",type=Path,required=True)
    parser.add_argument("--target-schema",type=int,default=10)
    args=parser.parse_args()
    if args.out.exists():
        parser.error("choose a new evidence path")
    with TemporaryDirectory(prefix="aegis-b08-providers-",dir="/tmp") as folder:
        tmp=Path(folder)
        with database(tmp) as (dsn,sql,_):
            binary,env,tokens=environment(tmp,dsn)
            assert sql("SELECT version FROM aegis_version")==str(args.target_schema)
            env={k:v for k,v in env.items() if (not k.startswith("AEGIS_") or
                 k in {"AEGIS_DSN","AEGIS_ADDR","AEGIS_IDENTITIES","AEGIS_WORKERS"}) and
                 not k.upper().endswith("_API_KEY")}
            results={provider:matched(tmp,binary,env,tokens,provider) for provider in DEPLOYMENTS}
            assert sql("SELECT count(*) FROM executions")=="0"
    args.out.write_text(json.dumps({"status":"passed","schema":args.target_schema,"real_provider_calls":0,
                        "synthetic_provider_calls":14,"providers":results},ensure_ascii=False,indent=2)+"\n",encoding="utf-8")
    print("PASS B08 two local HTTPS Provider protocols, compatibility rejections and usage validation")


if __name__=="__main__":
    main()
