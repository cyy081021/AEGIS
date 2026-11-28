"""Cloud byte admission, independent generation budgets and receipt regressions."""

import argparse
import json
from pathlib import Path
from tempfile import TemporaryDirectory

from acceptance import database, service
from core_c3_flash import persist
from http_fixture import Client, must
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, check_wire, cloud_fixture, environment, seed, start, wait


def response(_payload, wire, mode):
    valid={"schema_version":1,"judgment":"pending","hypothesis":"A synthetic sample can be checked.",
           "observations":[],"conditions":[],"unresolved":[],
           "recommendation":{"action":"finish","rationale":"This isolated test records the provider result only.",
                             "source_indices":[1]}}
    finish, message = "stop", {"content":json.dumps(valid)}
    if mode=="exhausted":
        finish,message="length",{"content":""}
    if mode=="wrong-shape":
        message={"content":json.dumps(dict(valid,judgment="not_registered"))}
    if mode=="refused":
        finish,message="content_filter",{"refusal":"Synthetic test refusal"}
    budget=wire["max_completion_tokens"]
    usage={"prompt_tokens":34,"completion_tokens":budget if mode=="exhausted" else 12,
           "completion_tokens_details":{"reasoning_tokens":budget if mode=="exhausted" else 3}}
    return {"model":wire["model"],"choices":[{"finish_reason":finish,"message":message}],"usage":usage}


def publish(api, project, name, config, protocol):
    must(api,"owner","POST",project+"/agent-configs",{"profile":name,"config":config},201)
    return must(api,"owner","POST",project+"/agent-manifests",{
        "profile":name,"version":1,"request_key":name,"contract_version":2,
        "result_profile":"counter-comparison","prompt_profile_version":3,"provider_protocol":protocol,
    },201)


def exercise(tmp, dsn, sql):
    binary,env,tokens=environment(tmp,dsn)
    blob=tmp/"blobs"
    blob.mkdir(mode=0o700)
    config_file=tmp/"provider.json"
    first=dict(DEPLOYMENTS["openai"],max_input_bytes=32768,provider_max_generation_tokens=700)
    second=dict(first,provider_max_generation_tokens=2048)
    with cloud_fixture(tmp,response) as (proxy,cert,frames,_):
        env.update(AEGIS_CLOUD_PROVIDER_FILE=str(config_file),OPENAI_API_KEY=FIXTURE_KEY,HTTPS_PROXY=proxy,
                   SSL_CERT_FILE=str(cert),NO_PROXY="127.0.0.1,localhost",AEGIS_BLOB_DIR=str(blob),AEGIS_WORKERS="0")
        env.pop("AEGIS_EXPORT_CHECK",None)
        persist(config_file,{"version":1,"providers":[first]})
        with service(binary,env) as url:
            api=Client(url,tokens)
            project,_,snap=seed(api,"openai","Three synthetic color entries.","counter-comparison")
            base=must(api,"owner","GET",project+"/agent-configs/provider-test")["config"]
            prior=publish(api,project,"budget-700",base,first["protocol"])
            message="Synthetic provider control normal. Preserve the fixed evidence."
            turn,_=start(api,project,prior,snap,"before-change",message)
            old=wait(api,project,turn)
            original=check_wire(old,first)
            assert old["state"]=="succeeded" and len(frames)==1

        persist(config_file,{"version":1,"providers":[second]})
        with service(binary,env) as url:
            api=Client(url,tokens)
            past,_=start(api,project,prior,snap,"stale-manifest",message)
            rejected=wait(api,project,past)
            assert rejected["state"]=="input_rejected" and rejected["capacity_status"]=="deployment_changed"
            assert len(frames)==1 and not rejected.get("provider_dispatch")
            fresh=publish(api,project,"budget-2048",base,second["protocol"])
            assert fresh["capacity_sha256"]!=prior["capacity_sha256"]
            assert fresh["effective"]["system"]==prior["effective"]["system"]
            received={}
            for mode, expected, finish in [
                ("normal","succeeded","stop"),("exhausted","invalid_output","length"),
                ("wrong-shape","invalid_output","stop"),("refused","refused","content_filter"),("unknown","unknown",""),
            ]:
                q=f"Synthetic provider control {mode}. Preserve the fixed evidence."
                turn,_=start(api,project,fresh,snap,"new-"+mode,q)
                row=wait(api,project,turn)
                check_wire(row,second)
                assert row["state"]==expected and row["output_receipt"]["model_finish"]==finish
                assert row["wire_request_sha256"]==frames[-1]["sha256"]
                assert "input_tokens" not in row["capacity"] and "output_reserve" not in row["capacity"]
                receipt=row["provider_dispatch"]["receipt"]
                if mode=="exhausted":
                    assert receipt["usage"]["output_tokens"]==receipt["usage"]["reasoning_tokens"]==2048
                if mode=="unknown":
                    assert receipt["stage"]=="receipt_unknown" and receipt["usage_status"]=="missing"
                received[mode]=row
            updated=received["normal"]["provider_dispatch"]["request_body_utf8"]
            assert original.replace('"max_completion_tokens":700','"max_completion_tokens":2048',1)==updated
            assert received["normal"]["capacity"]["messages_sha256"]==old["capacity"]["messages_sha256"]
            assert sql("SELECT count(*) FROM executions")=="0" and len(frames)==6
    return {"mode":"local TLS fixture, formal service and actual PostgreSQL","external_model_calls":0,
            "old_manifest":prior["contracts"],"new_manifest":fresh["contracts"],
            "old_capacity_sha256":prior["capacity_sha256"],"new_capacity_sha256":fresh["capacity_sha256"],
            "baseline":old,"rejected_old_manifest":rejected,"outcomes":received,"fixture_requests":len(frames)}


if __name__=="__main__":
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out",type=Path,required=True)
    args=parser.parse_args()
    with TemporaryDirectory(prefix="b052-budget-pg-",dir="/tmp") as pg, TemporaryDirectory(
            prefix="b052-budget-app-",dir="/tmp") as app:
        with database(Path(pg)) as (dsn,sql,_):
            persist(args.out,exercise(Path(app),dsn,sql))
    print("PASS independent 700/2048 generation budgets, manifest fences and five Provider outcomes")
