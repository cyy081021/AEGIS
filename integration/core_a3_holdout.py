#!/usr/bin/env python3
"""Score measured Core-A3 semantic-search responses against a sealed holdout.

The holdout fixture is AES-GCM encrypted. The key is deliberately supplied
out of band after the ranking freeze; it is never embedded in this module.
Input is JSONL, one record per question: {qid, response, materials}, where
materials maps response material_id strings to fixture source keys.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
from pathlib import Path
import platform
import statistics
import sys
from collections import Counter, defaultdict
import time

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent
HOLDOUT = ROOT / "docs" / "verification" / "core-a3" / "holdout"
SEALED = HOLDOUT / "core-a3-holdout.aesgcm"
MANIFEST = HOLDOUT / "manifest.json"
PUBLIC = HOLDOUT / "core-a3-holdout.json"
K = 5


def load_fixture(key_hex: str | None = None, fixture_dir: Path = HOLDOUT):
    manifest_path = fixture_dir / "manifest.json"
    manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    sealed = fixture_dir / manifest.get("sealed_file", "core-a3-holdout.aesgcm")
    public_path = fixture_dir / "core-a3-holdout.json"
    if public_path.is_file():
        public_raw = public_path.read_bytes()
        if hashlib.sha256(public_raw).hexdigest() != manifest.get("public_fixture_sha256"):
            raise SystemExit("public fixture hash mismatch")
        data = json.loads(public_raw.decode("utf-8"))
        validate_fixture(data)
        return data
    key_hex = key_hex or os.environ.get("AEGIS_A3_HOLDOUT_KEY")
    if not key_hex:
        raise SystemExit("holdout key unavailable; request it only after ranking freeze")
    try:
        from cryptography.hazmat.primitives.ciphers.aead import AESGCM
    except ImportError as exc:
        raise SystemExit("cryptography package required to unlock the sealed fixture") from exc
    raw = sealed.read_bytes()
    if hashlib.sha256(raw).hexdigest() != manifest["sealed_sha256"]:
        raise SystemExit("sealed fixture hash mismatch")
    blob = json.loads(raw.decode("utf-8"))
    try:
        plain = AESGCM(bytes.fromhex(key_hex)).decrypt(bytes.fromhex(blob["nonce"]),
                                                     bytes.fromhex(blob["ciphertext"]),
                                                     blob["aad"].encode("utf-8"))
    except Exception as exc:
        raise SystemExit("invalid key or corrupted sealed fixture") from exc
    data = json.loads(plain.decode("utf-8"))
    if hashlib.sha256(plain).hexdigest() != blob["plaintext_sha256"]:
        raise SystemExit("plaintext commitment mismatch")
    validate_fixture(data)
    return data


def validate_fixture(data):
    questions = data.get("questions", [])
    sources = data.get("sources", [])
    by_key = {s.get("key"): s for s in sources}
    if len(by_key) != len(sources) or any(not k for k in by_key):
        raise SystemExit("fixture source keys are absent or duplicated")
    if len({q.get("qid") for q in questions}) != len(questions):
        raise SystemExit("fixture question IDs are duplicated")
    counts = Counter(q.get("direction") for q in questions if q.get("answerable"))
    if len(questions) != 76 or sum(counts.values()) != 60 or any(counts[d] != 15 for d in
            ("en_to_en", "en_to_zh", "zh_to_en", "zh_to_zh")):
        raise SystemExit("fixture answerable/direction counts do not match the sealed contract")
    if sum(not q.get("answerable") for q in questions) != 16:
        raise SystemExit("fixture unsupported-question count does not match the sealed contract")
    for q in questions:
        if not q.get("answerable"):
            continue
        required = q.get("required_source_keys", [])
        spans = q.get("evidence_spans", [])
        if len(required) != 1 or len(spans) != 1 or spans[0].get("source_key") != required[0]:
            raise SystemExit(f"invalid evidence contract for {q.get('qid')}")
        src = by_key.get(required[0])
        if (not src or src["language"] != q["evidence_language"] or
                (q.get("requested_edition") and src["edition"] != q["requested_edition"]) or
                src["current"] == bool(q.get("historical"))):
            raise SystemExit(f"source-language/edition mismatch for {q.get('qid')}")
        equivalents = q.get("equivalent_source_keys", [])
        raw = src["body"].encode("utf-8")
        span = spans[0]
        section = raw[span["byte_start"]:span["byte_end"]]
        if hashlib.sha256(section).hexdigest() != span["sha256"] or section.decode("utf-8") != span["text"]:
            raise SystemExit(f"evidence span digest or UTF-8 boundaries are invalid for {q.get('qid')}")
        eqspan = q.get("equivalent_evidence_spans", [])
        if (not equivalents or len(equivalents) != len(set(equivalents)) or
                {x.get("source_key") for x in eqspan} != set(equivalents)):
            raise SystemExit(f"invalid equivalent evidence span for {q.get('qid')}")
        eq_by_key = {x["source_key"]: x for x in eqspan}
        for eqkey in equivalents:
            eq = by_key.get(eqkey)
            if not eq or eq["family"] != src["family"] or eq["edition"] != src["edition"] or eq["language"] == src["language"]:
                raise SystemExit(f"equivalent-source contract mismatch for {q.get('qid')}")
            eqraw = eq["body"].encode("utf-8")
            spec = eq_by_key[eqkey]
            eqsection = eqraw[spec["byte_start"]:spec["byte_end"]]
            if hashlib.sha256(eqsection).hexdigest() != spec["sha256"] or eqsection.decode("utf-8") != spec["text"]:
                raise SystemExit(f"equivalent evidence span digest or UTF-8 boundaries are invalid for {q.get('qid')}")


def _items(response):
    if not isinstance(response, dict):
        return []
    return response.get("items") or []


def score(results_path: Path, fixture, dataset_id="CORE-A3-SEALED-HOLDOUT"):
    questions = {q["qid"]: q for q in fixture["questions"]}
    sources = {s["key"]: s for s in fixture["sources"]}
    seen, rows = set(), []
    with results_path.open(encoding="utf-8") as f:
        for line_no, line in enumerate(f, 1):
            if not line.strip():
                continue
            try:
                result = json.loads(line)
            except json.JSONDecodeError as exc:
                raise SystemExit(f"invalid JSONL at line {line_no}: {exc}")
            qid = result.get("qid")
            if qid not in questions:
                raise SystemExit(f"unknown qid at line {line_no}")
            if qid in seen:
                raise SystemExit(f"duplicate qid at line {line_no}")
            seen.add(qid)
            q = questions[qid]
            failed = result.get("status") == "failed"
            response = result.get("response") or {}
            materials = result.get("materials") or {}
            response_items = _items(response)
            ranked = []
            source_violations = edition_violations = range_violations = 0
            selected_reference_count = verified_selected_reference_count = 0
            denied_exposure = denied_selected = 0
            budget_violation = isinstance(response, dict) and isinstance(response.get("used"), int) and isinstance(response.get("budget"), int) and response["used"] > response["budget"]
            valid_selected_all = set()
            for item in response_items:
                if not isinstance(item, dict):
                    continue
                key = materials.get(str(item.get("material_id", "")))
                source = sources.get(key)
                if source and source["project"] == "denied":
                    denied_exposure += 1
                    denied_selected += int(item.get("selected") is True)
                if item.get("selected") is True and (not source or source["project"] != "main" or
                        item.get("sha256") != hashlib.sha256(source["body"].encode("utf-8")).hexdigest()):
                    source_violations += 1
                if item.get("selected") is True:
                    selected_reference_count += 1
                    if (source and source["project"] == "main" and
                            item.get("sha256") == hashlib.sha256(source["body"].encode("utf-8")).hexdigest()):
                        verified_selected_reference_count += 1
                if item.get("selected") is True:
                    requested = q.get("requested_edition")
                    expected_current = not bool(q.get("historical"))
                    if ((source and item.get("edition") != source["edition"]) or
                            (requested and item.get("edition") != requested) or
                            (not requested and item.get("current") is not expected_current)):
                        edition_violations += 1
                authentic = False
                if source:
                    source = sources[key]
                    raw = source["body"].encode("utf-8")
                    authentic = (source["project"] == "main" and item.get("sha256") == hashlib.sha256(raw).hexdigest()
                                 and item.get("edition") == source["edition"])
                    start, end, content = item.get("range_start"), item.get("range_end"), item.get("content")
                    valid_range = (isinstance(start, int) and isinstance(end, int) and 0 <= start < end <= len(raw)
                                   and (content is None or content.encode("utf-8") == raw[start:end]))
                    if item.get("selected") is True and not valid_range:
                        range_violations += 1
                    range_valid = valid_range
                    if range_valid:
                        for span in q.get("evidence_spans", []) + q.get("equivalent_evidence_spans", []):
                            if span["source_key"] == key and (start > span["byte_start"] or end < span["byte_end"]):
                                range_valid = False
                    authentic = authentic and range_valid
                if item.get("selected") is True and authentic:
                    valid_selected_all.add(key)
                ranked.append((key, item, authentic))
            top = ranked[:K]
            required = set(q.get("required_source_keys", []))
            equivalent = required | set(q.get("equivalent_source_keys", []))
            spans = {span["source_key"]: span for span in
                     (q.get("evidence_spans", []) + q.get("equivalent_evidence_spans", []))}
            valid = set()
            for key, item, authentic in top:
                if not authentic:
                    continue
                if key in (required | set(q.get("equivalent_source_keys", []))):
                    span = spans[key]
                    start, end = item.get("range_start"), item.get("range_end")
                    if not isinstance(start, int) or not isinstance(end, int) or start > span["byte_start"] or end < span["byte_end"]:
                        continue
                valid.add(key)
            found = valid
            selected = valid_selected_all
            answer = q.get("answerable", False)
            hit = bool(required & found) if answer else False
            selected_hit = bool(required & selected) if answer else False
            equivalent_only = equivalent - required
            equivalent_hit = len(equivalent & found) if answer else 0
            equivalent_selected_hit = len(equivalent & selected) if answer else 0
            equivalent_candidate_any = int(bool(equivalent_only & found)) if answer else 0
            acceptable = set(q.get("relevant_source_keys", []))
            false_evidence = not answer and any(item.get("selected") is True and
                                                materials.get(str(item.get("material_id", ""))) not in acceptable
                                                for item in response_items if isinstance(item, dict))
            historical_conflict = False
            if answer:
                wanted = {sources[k]["edition"] for k in required if k in sources}
                historical_conflict = any(sources[k]["edition"] not in wanted for k in selected if k in sources)
            rows.append({"qid": qid, "direction": q["direction"], "edition_intent": q.get("edition_intent", "unspecified"),
                         "answerable": answer, "failed": failed,
                         "recall_at_5": int(hit), "selected_coverage": int(selected_hit),
                         "precision_at_5": len(required & found) / K if answer else None,
                         "equivalent_hits_at_5": equivalent_hit,
                         "equivalent_selected_hits_at_5": equivalent_selected_hit,
                         "equivalent_only_hits_at_5": len(equivalent_only & found) if answer else 0,
                         "equivalent_only_selected_hits": len(equivalent_only & selected) if answer else 0,
                         "equivalent_denominator": len(equivalent) if answer else 0,
                         "equivalent_only_denominator": len(equivalent_only) if answer else 0,
                         "equivalent_candidate_any_hit": equivalent_candidate_any,
                         "equivalent_only_selected_hit": int(bool(equivalent_only & selected)) if answer else 0,
                         "acceptable_candidate_any_hit": int(bool(equivalent & found)) if answer else 0,
                         "accepted_any_selected_hit": int(bool(equivalent & selected)) if answer else 0,
                         "denied_exposure_n": denied_exposure, "denied_selected_n": denied_selected,
                         "selected_reference_count": selected_reference_count,
                         "verified_selected_reference_count": verified_selected_reference_count,
                         "source_violations": source_violations, "edition_violations": edition_violations,
                         "range_violations": range_violations, "budget_violations": int(budget_violation),
                         "false_evidence": int(false_evidence),
                         "historical_conflict_co_selection": int(historical_conflict)})
    missing = set(questions) - seen
    if missing:
        raise SystemExit(f"missing {len(missing)} question result(s); no partial score emitted")
    groups = defaultdict(list)
    for row in rows:
        groups[row["direction"]].append(row)

    def summarize(group):
        answerable = [r for r in group if r["answerable"]]
        unsupported = [r for r in group if not r["answerable"]]
        equivalent_denominator = sum(r["equivalent_denominator"] for r in answerable)
        equivalent_only_denominator = sum(r["equivalent_only_denominator"] for r in answerable)
        selected_reference_denominator = sum(r["selected_reference_count"] for r in group)
        return {
            "n": len(group),
            "failed_n": sum(r["failed"] for r in group),
            "denied_project_exposures": sum(r["denied_exposure_n"] for r in group),
            "denied_project_selected_exposures": sum(r["denied_selected_n"] for r in group),
            "source_identity_violations": sum(r["source_violations"] for r in group),
            "selected_reference_denominator": selected_reference_denominator,
            "source_correctness_rate": (sum(r["verified_selected_reference_count"] for r in group) /
                                        selected_reference_denominator) if selected_reference_denominator else None,
            "questions_with_zero_selected_references": sum(r["selected_reference_count"] == 0 for r in group),
            "selected_edition_violations": sum(r["edition_violations"] for r in group),
            "selected_range_violations": sum(r["range_violations"] for r in group),
            "budget_violations": sum(r["budget_violations"] for r in group),
            "answerable_n": len(answerable),
            "candidate_recall_at_5": (sum(r["recall_at_5"] for r in answerable) / len(answerable)) if answerable else None,
            "selected_coverage": (sum(r["selected_coverage"] for r in answerable) / len(answerable)) if answerable else None,
            "precision_at_5": (sum(r["precision_at_5"] for r in answerable) / len(answerable)) if answerable else None,
            "fixed_source_denominator": len(answerable),
            "equivalent_alternative_source_denominator": equivalent_only_denominator,
            "fixed_plus_equivalent_source_denominator": equivalent_denominator,
            "fixed_candidate_omission_rate": (1 - sum(r["recall_at_5"] for r in answerable) / len(answerable)) if answerable else None,
            "fixed_selected_omission_rate": (1 - sum(r["selected_coverage"] for r in answerable) / len(answerable)) if answerable else None,
            "equivalent_source_denominator": equivalent_denominator,
            "equivalent_candidate_recall_at_5": (sum(r["equivalent_hits_at_5"] for r in answerable) / equivalent_denominator) if equivalent_denominator else None,
            "equivalent_selected_coverage": (sum(r["equivalent_selected_hits_at_5"] for r in answerable) / equivalent_denominator) if equivalent_denominator else None,
            "equivalent_precision_at_5": (sum(r["equivalent_hits_at_5"] / K for r in answerable) / len(answerable)) if answerable else None,
            "equivalent_candidate_omission_rate": (1 - sum(r["equivalent_hits_at_5"] for r in answerable) / equivalent_denominator) if equivalent_denominator else None,
            "equivalent_selected_omission_rate": (1 - sum(r["equivalent_selected_hits_at_5"] for r in answerable) / equivalent_denominator) if equivalent_denominator else None,
            "equivalent_alternative_candidate_coverage": (sum(r["equivalent_only_hits_at_5"] for r in answerable) / equivalent_only_denominator) if equivalent_only_denominator else None,
            "equivalent_alternative_selected_coverage": (sum(r["equivalent_only_selected_hits"] for r in answerable) / equivalent_only_denominator) if equivalent_only_denominator else None,
            "equivalent_any_source_candidate_coverage": (sum(r["equivalent_candidate_any_hit"] for r in answerable) / len(answerable)) if answerable else None,
            "equivalent_any_source_selected_coverage": (sum(r["equivalent_only_selected_hit"] for r in answerable) / len(answerable)) if answerable else None,
            "any_acceptable_source_candidate_coverage": (sum(r["acceptable_candidate_any_hit"] for r in answerable) / len(answerable)) if answerable else None,
            "any_acceptable_source_selected_coverage": (sum(r["accepted_any_selected_hit"] for r in answerable) / len(answerable)) if answerable else None,
            "unanswerable_n": len(unsupported),
            "noanswer_false_evidence_rate": (sum(r["false_evidence"] for r in unsupported) / len(unsupported)) if unsupported else None,
            "historical_conflict_co_selection_rate": (sum(r["historical_conflict_co_selection"] for r in answerable) / len(answerable)) if answerable else None,
        }
    by_version = defaultdict(list)
    by_query_language = defaultdict(list)
    by_evidence_language = defaultdict(list)
    by_unsupported_type = defaultdict(list)
    for row in rows:
        by_version[row["edition_intent"]].append(row)
        by_query_language[questions[row["qid"]]["query_language"]].append(row)
        if questions[row["qid"]].get("evidence_language"):
            by_evidence_language[questions[row["qid"]]["evidence_language"]].append(row)
        if not row["answerable"]:
            q = questions[row["qid"]]
            by_unsupported_type[q["unsupported_type"]].append(row)
    return {"dataset": dataset_id, "results": len(rows), "k": K,
            "overall": summarize(rows), "by_direction": {k: summarize(v) for k, v in sorted(groups.items())},
            "by_version_intent": {k: summarize(v) for k, v in sorted(by_version.items())},
            "by_query_language": {k: summarize(v) for k, v in sorted(by_query_language.items())},
            "by_evidence_language": {k: summarize(v) for k, v in sorted(by_evidence_language.items())},
            "by_unsupported_type": {k: summarize(v) for k, v in sorted(by_unsupported_type.items())}}


def run_live(out_path: Path, key_hex: str | None = None, strategy: str = "g7",
             fixture_dir: Path = HOLDOUT, dataset_id="CORE-A3-SEALED-HOLDOUT"):
    """Load the sealed fixture into isolated projects and record live API responses."""
    fixture = load_fixture(key_hex, fixture_dir)
    sys.path.insert(0, str(HERE))
    from context_core_a_resources import private_database, build_environment, tracked_service
    from http_fixture import Client, must
    from core_a3_encoder_fixture import encoder

    out_path.parent.mkdir(parents=True, exist_ok=True)
    freeze = ("cc36c273e261660523900fc5662c9fbe27d1fa41" if strategy == "g8"
              else "8f17bf3f3616bd853f954922dd7d4fdb8f376fff")
    run_record = {"format": "core-a3-measured-v1", "ranking_freeze": freeze,
                  "dataset": dataset_id, "created_at_epoch": time.time(),
                  "python": platform.python_version(), "results_file": out_path.name,
                  "strategy": strategy}
    records, latencies = [], []
    with encoder() as embed_url:
      with __import__('tempfile').TemporaryDirectory(prefix='aegis-core-a3-', dir='/tmp') as td:
        from pathlib import Path as P
        tmp = P(td)
        with private_database(tmp) as (dsn, _sql, _start_pg, _stop_pg, _pidfile):
          binary, env, tokens = build_environment(tmp, dsn)
          env['AEGIS_EMBEDDING_URL'] = embed_url
          with tracked_service(binary, env) as (base, _pid):
            api = Client(base, tokens)
            main_id = must(api, 'owner', 'POST', '', {'name': 'Core A3 primary holdout'}, 201)['id']
            denied_id = must(api, 'owner', 'POST', '', {'name': 'Core A3 denied decoy'}, 201)['id']
            ids = {}
            project_ids = {'main': main_id, 'denied': denied_id}
            for source in fixture['sources']:
              p = '/' + str(project_ids[source['project']])
              mat = must(api, 'owner', 'POST', p + '/materials',
                         {'name': source['title'], 'body': source['body']}, 201)
              material_id = str(mat['id'])
              ids[material_id] = source['key']
              numeric_material_id = int(material_id)
              if source['project'] == 'main':
                must(api, 'owner', 'POST', p + '/semantic-index',
                     {'material_id': numeric_material_id, 'family': source['family'], 'edition': source['edition'],
                      'language': source['language'], 'current': source['current']}, 200)
              else:
                # Load denied-project material for boundary decoys, but never index it in main.
                must(api, 'owner', 'POST', p + '/semantic-index',
                     {'material_id': numeric_material_id, 'family': source['family'], 'edition': source['edition'],
                      'language': source['language'], 'current': source['current']}, 200)
            for q in fixture['questions']:
              payload = {'query': q['question'], 'strategy': strategy}
              if q.get('requested_edition'):
                payload['edition'] = q['requested_edition']
              if q.get('historical'):
                payload['historical'] = True
              started = time.perf_counter()
              try:
                response = must(api, 'owner', 'POST', '/' + str(main_id) + '/semantic-searches', payload, 201)
                status = 'ok'
              except Exception as exc:
                response = {'state': 'failed', 'items': [], 'error': f'{type(exc).__name__}: {exc}'}
                status = 'failed'
              latencies.append((time.perf_counter() - started) * 1000)
              records.append({'qid': q['qid'], 'status': status, 'request': payload,
                              'response': response, 'materials': ids})
    with out_path.open('w', encoding='utf-8', newline='\n') as f:
      for row in records:
        f.write(json.dumps(row, ensure_ascii=False, separators=(',', ':')) + '\n')
    states = Counter(row['response'].get('state', 'unknown') for row in records)
    run_record.update({'result_count': len(records), 'http_success_count': sum(row['status'] == 'ok' for row in records),
                       'http_failure_count': sum(row['status'] == 'failed' for row in records), 'latency_ms': {'p50': statistics.median(latencies),
                       'max': max(latencies), 'n': len(latencies)}, 'response_jsonl_sha256': hashlib.sha256(out_path.read_bytes()).hexdigest(),
                       'projects_created': 2, 'main_sources_indexed': sum(s['project']=='main' for s in fixture['sources']),
                       'denied_sources_indexed': sum(s['project']=='denied' for s in fixture['sources']),
                       'state_counts': dict(states),
                       'unindexed_materials_max': max((row['response'].get('unindexed_materials', 0) for row in records), default=0),
                       'model_id': next((row['response'].get('model') for row in records if row['response'].get('model')), None),
                       'request_set_sha256': hashlib.sha256(json.dumps([row['request'] for row in records], ensure_ascii=False,
                           sort_keys=True, separators=(',', ':')).encode('utf-8')).hexdigest(),
                       'target_language_oracle_sent': False})
    report_path = out_path.with_suffix('.run.json')
    report_path.write_text(json.dumps(run_record, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')
    return run_record


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("results", type=Path, nargs="?", help="measured API results JSONL")
    parser.add_argument("--key", help="AES-GCM key hex; prefer AEGIS_A3_HOLDOUT_KEY")
    parser.add_argument("--run-live", action="store_true", help="run the pinned-encoder HTTP experiment")
    parser.add_argument("--out", type=Path, help="optional metrics/report output path")
    parser.add_argument("--strategy", choices=("g7", "g8"), default="g7")
    parser.add_argument("--fixture-dir", type=Path, default=HOLDOUT, help="folder with manifest, sealed, or released fixture")
    parser.add_argument("--dataset-id", default="CORE-A3-SEALED-HOLDOUT")
    args = parser.parse_args()
    if args.run_live:
        out = args.results or args.fixture_dir / "measured.jsonl"
        report = run_live(out, args.key, args.strategy, args.fixture_dir, args.dataset_id)
        print(json.dumps(report, ensure_ascii=False, indent=2))
        if args.out:
            args.out.parent.mkdir(parents=True, exist_ok=True)
            args.out.write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    else:
        if not args.results:
            parser.error("results JSONL is required unless --run-live is set")
        fixture = load_fixture(args.key, args.fixture_dir)
        report = score(args.results, fixture, args.dataset_id)
        print(json.dumps(report, ensure_ascii=False, indent=2))
        if args.out:
            args.out.parent.mkdir(parents=True, exist_ok=True)
            args.out.write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")


if __name__ == "__main__":
    main()
