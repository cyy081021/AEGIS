"""Black-box helpers for the frozen G8 ordinary-document evaluation.

Callers own the database, encoder lifecycle and files. This module has no
dependency on a gold set. It preserves the HTTP receipt, the issued filters and
the actual source ranges so evaluation can be repeated offline.
"""
import hashlib
import time

from http_fixture import must


def sha(data):
    return hashlib.sha256(data).hexdigest()


def seed_index(api, p, documents):
    catalog = {}
    for doc in documents:
        key = doc["key"]
        if key in catalog:
            raise ValueError(f"duplicate registry key: {key}")
        material = {"name": doc["title"], "body": doc["body"]}
        mid = int(must(api, "owner", "POST", p+"/materials", material, 201)["id"])
        meta = {field: doc[field] for field in ("family", "edition", "language", "current")}
        payload = dict(meta, material_id=mid)
        start = time.perf_counter()
        index = must(api, "owner", "POST", p+"/semantic-index", payload, 200)
        duration = (time.perf_counter()-start)*1000
        digest = sha(material["body"].encode())
        if int(index["material_id"]) != mid or index["sha256"] != digest:
            raise ValueError("index receipt does not identify the registered document")
        catalog[key] = dict(doc, material_id=mid, sha256=digest, index_request=payload,
                            index_receipt=index, index_ms=duration, project_path=p)
    return catalog


def retrieve(api, p, question, catalog, budget=2048, actor="editor"):
    """Retrieve once using only the public question and its optional edition controls.

    candidates are ranked edition-eligible material keys, selected are all
    selected keys (never a top-k approximation). All returned rows including
    diagnostic edition exclusions remain in response. Any integrity error makes
    pins unusable. No selection is a valid no-evidence result.
    """
    payload = {"query": question["query"], "strategy": "g8", "budget": budget}
    if question.get("edition"):
        payload["edition"] = question["edition"]
    if question.get("historical"):
        payload["historical"] = True
    started = time.perf_counter()
    try:
        status, response = api.request(actor, "POST", p+"/semantic-searches", payload)
    except (OSError, ValueError) as exc:
        status, response = None, {"transport_error":type(exc).__name__, "detail":str(exc)}
    trace = {"request":payload, "http_status":status, "response":response,
             "latency_ms":1000*(time.perf_counter()-started),
             "candidates":[], "selected":[], "pins":[], "errors":[]}
    errors = trace["errors"]
    if status != 201:
        errors.append("retrieval_request_failed")
        return trace
    by_id = {d["material_id"]: d for d in catalog.values()}
    if response["policy"] != "g8-parallel-passages-v1":
        errors.append("unexpected_rank_policy")
    if response["budget"] != budget or response["used"] > budget:
        errors.append("retrieval_budget_violation")
    used = len(payload["query"])
    seen = set()
    for hit in response["items"]:
        doc = by_id.get(hit["material_id"])
        if not doc or doc["project_path"] != p:
            errors.append(f"unauthorized_or_unknown_material:{hit['material_id']}")
            continue
        key = doc["key"]
        if key in seen:
            errors.append(f"duplicate_material_id:{key}")
        seen.add(key)
        if hit["reason"] not in ("edition_scope", "edition_mismatch"):
            trace["candidates"].append(key)
        data = doc["body"].encode()
        start, end = hit["range_start"], hit["range_end"]
        if hit["sha256"] != doc["sha256"] or any(hit[k] != doc[k] for k in ("edition","current","family","language")):
            errors.append(f"wrong_source_identity:{key}")
        if not 0 <= start < end <= len(data):
            errors.append(f"bad_span:{key}")
        if hit["selected"]:
            trace["selected"].append(key)
            if payload.get("edition"):
                applicable = hit["edition"].casefold() == payload["edition"].casefold()
            else:
                applicable = hit["current"] != payload.get("historical", False)
            if not applicable:
                errors.append(f"inapplicable_edition:{key}")
            selected_bytes = hit["content"].encode()
            if not selected_bytes or selected_bytes != data[start:end]:
                errors.append(f"changed_excerpt:{key}")
            used += len(hit["content"]) + 1
            trace["pins"].append({"kind":"material", "id":str(hit["material_id"]), "version":1,
                "origin":"selected", "role":"source-"+str(len(trace["pins"])+1),
                "representation":"original_excerpt","range":{"start":start,"end":end},
                "original_sha256":doc["sha256"], "excerpt_sha256":sha(selected_bytes)})
    if used != response["used"]:
        errors.append("retrieval_budget_accounting")
    if errors:
        trace["pins"] = []
    return trace
