"""Collect the frozen final holdout through loopback HTTP from public inputs only."""
import argparse
import gzip
import hashlib
import ipaddress
import json
from pathlib import Path
import os
import platform
import tempfile
import time
from urllib.parse import urlparse

from core_c3_packets import read, write

POLICIES = ("g8", "g8-no-query-gate", "evidence-v1")
BUDGET = 2048
PUBLIC = ("documents.json", "questions.json")


def public_input(folder):
    if {p.name for p in folder.iterdir()} != set(PUBLIC) | {"PUBLIC_SEAL.json"}:
        raise ValueError("input directory must contain only the three public artifacts")
    seal = read(folder / "PUBLIC_SEAL.json")
    if seal["files"] != {name: hashlib.sha256((folder/name).read_bytes()).hexdigest() for name in PUBLIC}:
        raise ValueError("public artifact hash mismatch")
    if seal["policy_order"] != list(POLICIES) or seal["request_budget"] != BUDGET:
        raise ValueError("public seal specifies a different execution protocol")
    return seal, read(folder/"documents.json"), read(folder/"questions.json")


def numeric_loopback(endpoint):
    return ipaddress.ip_address(urlparse(endpoint).hostname).is_loopback


def measure(client, route, q, policy):
    from core_c31 import from_hits

    body = dict(query=q["query"], scope=q["scope"], strategy=policy, budget=BUDGET)
    if policy == "evidence-v1":
        body["support_facets"] = q["support_facets"]
    record = dict(id=q["id"], project=q["project"], policy=policy, request=body, response=None,
                  snapshot=None, http_status=None, snapshot_http_status=None)
    started = time.perf_counter()
    try:
        record["http_status"], record["response"] = client.request("editor", "POST", route+"/semantic-searches", body)
    except (OSError, ValueError) as exc:
        record["error"] = {"stage":"search", "kind":type(exc).__name__}
    record["elapsed_ms"] = (time.perf_counter()-started)*1000
    if record["http_status"] != 201:
        record.setdefault("error", {"stage":"search", "kind":"http_status"})
        return record

    started = time.perf_counter()
    try:
        response = record["response"]
        pins = from_hits(response["items"])
        snapshot_request = {"contract_version":2, "sources":pins, "search_id":int(response["id"])}
        if not pins:
            snapshot_request["no_sources"] = True
        record["snapshot_request"] = snapshot_request
        record["snapshot_http_status"], record["snapshot"] = client.request(
            "editor", "POST", route+"/fixed-context-snapshots", snapshot_request)
    except (OSError, ValueError, TypeError, KeyError) as exc:
        record["error"] = {"stage":"snapshot", "kind":type(exc).__name__}
    record["snapshot_ms"] = (time.perf_counter()-started)*1000
    if record["snapshot_http_status"] != 201:
        record.setdefault("error", {"stage":"snapshot", "kind":"http_status"})
    return record


def collect(public, out):
    from acceptance import database, service, run
    from core_a3_encoder_fixture import encoder
    from core_c3_retrieval import seed_index
    from http_fixture import Client, must
    from research_acceptance import environment

    seal, documents, questions = public_input(public)
    assert len(questions) == seal["questions"] == 120
    assert sorted({q["project"] for q in questions}) == seal["projects"]
    if os.environ.get("AEGIS_EMBEDDING_URL"):
        raise ValueError("use the pinned local encoder lifecycle")
    out.mkdir(parents=True, exist_ok=False)
    with tempfile.TemporaryDirectory(prefix="aegis-c-final-", dir="/tmp") as path:
        tmproot = Path(path)
        with database(tmproot) as (dsn, sql, _), encoder() as endpoint:
            if not numeric_loopback(endpoint):
                raise ValueError("the embedding endpoint must be on loopback")
            binary, env, tokens = environment(tmproot, dsn)
            for name in tuple(env):
                if "API_KEY" in name.upper() or name.startswith("AEGIS_MODEL_"):
                    env.pop(name)
            env["AEGIS_EMBEDDING_URL"] = endpoint
            write(out/"environment.json", dict(fixture=seal, os=platform.platform(),
                  go=run(["go", "version"]).stdout.strip(), postgres=sql("SHOW server_version"),
                  engine="Production v2 HTTP, temporary local PostgreSQL and pinned MiniLM encoder"))
            with service(binary, env) as origin:
                assert numeric_loopback(origin)
                v1 = Client(origin, tokens)
                v2 = Client(origin.replace("/v1/projects", "/v2/projects"), tokens)
                catalog = {}
                for group in seal["projects"]:
                    route = "/" + str(must(v1, "owner", "POST", "", {"name":f"Final holdout {group}"}, 201)["id"])
                    must(v1, "owner", "PUT", route+"/members", {"member":"editor", "role":"editor"}, 204)
                    catalog.update(seed_index(v1, route, [d for d in documents if d["project"] == group]))
                    write(out/"catalog.json", catalog)
                    rows = []
                    for i, question in enumerate(q for q in questions if q["project"] == group):
                        for policy in POLICIES[i%3:] + POLICIES[:i%3]:
                            rows.append(measure(v2, route, question, policy))
                    data = "".join(json.dumps(row, ensure_ascii=False, separators=(",",":"))+"\n"
                                   for row in rows).encode()
                    (out/f"{group}.jsonl.gz").write_bytes(gzip.compress(data, mtime=0))
                    print(group, len(rows), "pairs,", sum("error" in r for r in rows), "errors", flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--public", type=Path, required=True)
    parser.add_argument("--out", type=Path, required=True)
    arguments = parser.parse_args()
    if not __debug__:
        parser.error("assertions must be enabled for the collector")
    collect(arguments.public, arguments.out)
