"""B12 baseline repro and two existing lawful reference controls on Go/PG."""
import argparse
import base64
from contextlib import ExitStack
import hashlib
import json
from pathlib import Path
import shutil
from tempfile import TemporaryDirectory
import time

from acceptance import ROOT, database, service
from agent_local_model import local_server
from component_trust_b07 import setup_signer, signed
from core_c1_joint import pin, recording_relay
from core_c1_tokenizer import ALIAS, write_contract
from http_fixture import Client, must
from research_acceptance import environment, prepare
from runtime_v030 import raw

FIXTURES = ROOT / "integration" / "fixtures" / "b12"


def save(out, name, record):
    with (out / (name + ".json")).open("x", encoding="utf-8") as file:
        json.dump(record, file, ensure_ascii=False, indent=2)
        file.write("\n")


def frozen_inputs():
    hashes = json.loads((FIXTURES / "sealed.json").read_text(encoding="utf-8"))
    for name, digest in hashes.items():
        assert hashlib.sha256((FIXTURES / name).read_bytes()).hexdigest() == digest, name
    protocol = json.loads((FIXTURES / "protocol.json").read_text(encoding="utf-8"))
    return protocol, (FIXTURES / protocol["reference_file"]).read_bytes()


def setup_reference(api, tmp, body, *, expires_at=None):
    project, material, _ = prepare(api)
    response = raw(api, "owner", "POST",
                   f"{project}/artifact-streams?material_id={material}&name=quartz-reference&filename=reference.md", body)
    artifact = json.loads(response)["id"]
    key = "quartz-reference"
    private, public = setup_signer(tmp, key)
    key_config = {"key_id":key, "public_key_base64":public}
    if expires_at is not None:
        key_config["expires_at"] = expires_at.isoformat()
    must(api, "owner", "POST", project+"/skill-trust-keys", key_config, 201)
    statement = signed(tmp, private, project, artifact, 1, body, key, logical_id=key)
    release = must(api, "owner", "POST", project+"/skill-releases", statement, 201)
    return project, artifact, release["id"], statement


def old_digest_fixture(typed, sql, path, project, snap, relation):
    """A hypothetical future metadata row in this disposable database only."""
    project_id = int(project[1:])
    snap_id = int(snap["id"])
    generation = int(sql(f"SELECT generation FROM fixed_context_snapshots WHERE id={snap_id}"))
    original = snap["fixed_sources"]
    envelope = dict(Format="fixed-source@2", Project=project_id, Generation=generation,
                    Actor="editor", Search=0, Sources=original)

    def canonical(value):
        return json.dumps(value, ensure_ascii=False, separators=(",", ":"))

    assert hashlib.sha256(canonical(envelope).encode()).hexdigest() == snap["digest"]
    marked = [dict(original[0], signed_reference=relation)]
    digest = hashlib.sha256(canonical(dict(envelope, Sources=marked)).encode()).hexdigest()
    encoded = canonical(marked).replace("'", "''")
    marked_id = int(sql(f"""WITH stamp AS (
      INSERT INTO fixed_context_snapshots(project_id,actor,generation,search_id,digest,sources,contract_version)
      SELECT project_id,actor,generation,search_id,'{digest}','{encoded}'::jsonb,contract_version
      FROM fixed_context_snapshots WHERE id={snap_id} RETURNING id,project_id
    ), bound AS (
      INSERT INTO fixed_context_source_members(project_id,snapshot_id,ordinal,artifact_id,artifact_version)
      SELECT stamp.project_id,stamp.id,m.ordinal,m.artifact_id,m.artifact_version
      FROM stamp JOIN fixed_context_source_members m ON m.project_id=stamp.project_id AND m.snapshot_id={snap_id}
      RETURNING snapshot_id
    ) SELECT snapshot_id FROM bound"""))
    status, rejected = typed.request("editor", "GET", path+f"/{marked_id}")
    assert status == 409 and "fixed_sources" not in rejected
    known = must(typed, "editor", "GET", path+f"/{snap_id}")
    assert known["digest"] == snap["digest"] and known["fixed_sources"] == original
    return dict(fixture_kind="hypothetical_stored_source_metadata", default_origin_digest=snap["digest"],
                marked_source_digest=digest, old_read_status=status, old_error=rejected,
                ordinary_digest_preserved=True)


def baseline_gap(out, api, sql, tmp, body):
    p, aid, rid, signed_statement = setup_reference(api, tmp, body)
    pinned = pin("artifact", aid, "reference", body)
    typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
    release_path = f"{p}/skill-releases/{rid}"
    path = p + "/fixed-context-snapshots"
    trusted = must(api, "viewer", "GET", release_path)
    assert trusted["available_for_use"] and base64.b64decode(trusted["content_base64"]) == body
    before = sql("SELECT count(*) FROM fixed_context_snapshots")
    relation = {
        "contract_version":1, "release_id":str(rid), "version":signed_statement["version"], "revision":1,
    }
    proposed = dict(contract_version=2, sources=[dict(pinned, signed_reference=relation)])
    status, result = typed.request("editor", "POST", path, proposed)
    assert status == 400 and sql("SELECT count(*) FROM fixed_context_snapshots") == before
    unsigned = must(typed, "editor", "POST", path, dict(contract_version=2, sources=[pinned]), 201)
    old_reader = old_digest_fixture(typed, sql, path, p, unsigned, relation)
    must(api, "owner", "POST", release_path+"/withdraw",
         {"revision":1,"reason":"Exercise independent signed and ordinary document paths."}, 204)
    denied = must(api, "viewer", "GET", release_path, expected=409)
    historic = must(api, "viewer", "GET", release_path+"?history=1")
    ordinary = must(typed, "editor", "GET", path+f"/{unsigned['id']}")
    assert ordinary["fixed_sources"][0]["content"].encode() == body
    assert not historic["available_for_use"] and historic["verification"] == "signature_verified"
    assert sql("SELECT count(*) FROM coreb_invocations") == "0"
    save(out, "gap", dict(schema=12, before_withdrawal=trusted, client_proposed=proposed, actual_status=status,
                          actual_error=result, snapshots_added_by_rejected_request=0,
                          withdrawal_error=denied, historic_release=historic, ordinary_snapshot=ordinary,
                          old_reader=old_reader, model_dispatches=0))
    print("PASS baseline rejects release-binding field; historical signed review and ordinary content retain independent access")


def plain_controls(out, api, tmp, protocol, body, calls):
    p, aid, _, _ = setup_reference(api, tmp, body)
    cfg = must(api, "owner", "GET", p+"/agent-configs/document-review")["config"]
    cfg.update(provider="local", model=ALIAS, budget=64000, goal="Answer the ordinary inventory question using current reference data.")
    must(api, "owner", "POST", p+"/agent-configs", dict(profile="b12-reference", config=cfg), 201)
    m = must(api, "owner", "POST", p+"/agent-manifests", dict(request_key="b12-reference-manifest", profile="b12-reference",
             version=1, contract_version=2, result_profile="document-review"), 201)
    assert m["contracts"]["profile_ref"]["version"] == protocol["profile"]["profile_version"]
    for key in ("model.invoke@1", m["effective"]["capability"]):
        must(api, "owner", "PUT", p+"/agent-capability-grants", dict(actor="editor", key=key, enabled=True), 204)
    save(out, "manifest", m)
    typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
    for arm, pins in (("A", []), ("B", [pin("artifact", aid, "reference", body)])):
        snap = must(typed, "editor", "POST", p+"/fixed-context-snapshots",
                    dict(contract_version=2, sources=pins, **({"no_sources":True} if not pins else {})), 201)
        assert len(snap.get("fixed_sources", [])) == len(pins)
        q = dict(request_key="b12-quality-"+arm, manifest={"id":m["id"], "version":1},
                 context_snapshot_id=snap["id"], message=protocol["question"])
        before = len(calls)
        save(out, arm+"-submitted", {"arm":arm, "question":q, "snapshot":snap,"calls_before":before})
        status, receipt = api.request("editor", "POST", p+"/conversations", q)
        result = {"status":status, "submission":receipt}
        if status == 201:
            deadline = time.monotonic() + 110
            while True:
                led = must(api, "editor", "GET", p+"/invocations/"+str(receipt["invocation_id"]))
                if led["state"] not in ("accepted","running") or time.monotonic() > deadline:
                    break
                time.sleep(.1)
            result["invocation"] = led
        result["wire"] = calls[before:]
        assert len(result["wire"]) <= 1
        for wire in result["wire"]:
            sent = json.loads(wire["request_utf8"])["messages"]
            assert sent == result["invocation"]["effective_messages"]
            sources = [json.loads(message["content"])["content"] for message in sent[1:-1]]
            assert sources == ([body.decode()] if pins else [])
        save(out, arm+"-result", result)
        print(f"B12 arm {arm}: HTTP {status}, terminal {result.get('invocation', {}).get('state', 'no_invocation')}, sends {len(result['wire'])}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("phase", choices=("gap","controls"))
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--server", type=Path)
    parser.add_argument("--model", type=Path)
    args = parser.parse_args()
    if args.phase == "controls" and (args.server is None or args.model is None):
        parser.error("controls requires explicit local server and model files")
    protocol, body = frozen_inputs()
    args.out.mkdir(parents=True, exist_ok=False)
    with TemporaryDirectory(prefix="aegis-b12-reference-", dir="/tmp") as folder, ExitStack() as stack:
        tmp = Path(folder)
        dsn, sql, _ = stack.enter_context(database(tmp))
        binary, env, tokens = environment(tmp, dsn)
        assert sql("SELECT version FROM aegis_version") == "12"
        for key in ("AEGIS_MODEL_ID","AEGIS_MODEL_ENDPOINT","AEGIS_MODEL_CAPACITY_FILE","AEGIS_CLOUD_PROVIDER_FILE",
                    "OPENAI_API_KEY","DEEPSEEK_API_KEY"):
            env.pop(key, None)
        env.update(AEGIS_BLOB_DIR=str(tmp/"blobs"), AEGIS_SKILL_TRUST_ADMINS="owner")
        if args.phase == "gap":
            base = stack.enter_context(service(binary, env))
            baseline_gap(args.out, Client(base, tokens), sql, tmp, body)
        else:
            model = tmp / "fixture.gguf"
            shutil.copyfile(args.model, model)
            native = stack.enter_context(local_server(args.server.resolve(), model))
            endpoint, calls, _, _ = stack.enter_context(recording_relay(native))
            contract = write_contract(tmp/"capacity.json", endpoint, args.server.resolve(), model,
                                      reserve=protocol["profile"]["output_reserve"])
            env.update(AEGIS_MODEL_ENDPOINT=endpoint, AEGIS_MODEL_ID=ALIAS, AEGIS_MODEL_CAPACITY_FILE=str(contract))
            base = stack.enter_context(service(binary, env))
            try:
                plain_controls(args.out, Client(base, tokens), tmp, protocol, body, calls)
            finally:
                save(args.out, "raw-receiver", calls)


if __name__ == "__main__":
    main()
