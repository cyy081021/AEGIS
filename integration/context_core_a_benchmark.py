#!/usr/bin/env python3
"""PostgreSQL CX-01 benchmark: exact, FTS, and FTS plus fixed-version edges.

The benchmark uses a deterministic, bilingual, synthetic benign corpus. It
does not call the HTTP service, a model provider, or the BlobStore.
"""
from concurrent.futures import ThreadPoolExecutor, as_completed
import hashlib
import json
import math
import os
from pathlib import Path
import platform
import random
import re
import resource
import statistics
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent
sys.path.insert(0, str(HERE))
from acceptance import database

SIZES = (100, 1000, 10000)
CONCURRENCY = (1, 4, 8)
METHODS = ("exact", "fts", "hybrid")
ROUNDS = 3
PER_CELL = 100
K = 5
WINDOW = 512
OUTPUT_RESERVE = 64
SAFETY_MARGIN = 32
TOPICS = [
    ("battery retention", "电池保留", "retention"),
    ("offline export", "离线导出", "export"),
    ("checksum verification", "校验和验证", "checksum"),
    ("print layout", "打印版式", "layout"),
    ("account recovery", "账户恢复", "recovery"),
    ("network timeout", "网络超时", "timeout"),
    ("storage quota", "存储配额", "quota"),
    ("access review", "访问复核", "review"),
    ("camera exposure", "相机曝光", "camera"),
    ("document signing", "文档签名", "signing"),
    ("backup restore", "备份恢复", "restore"),
    ("language settings", "语言设置", "language"),
]
EXACT_CASES = {0: "release", 1: "erratum", 2: "checksum", 3: "layout"}


def digest(data):
    return hashlib.sha256(data).hexdigest()


def quote(value):
    return "'" + value.replace("'", "''") + "'"


def build_dataset(size):
    docs, edges, questions = [], [], []
    doc_id = 1
    for qi in range(60):
        en, zh, _ = TOPICS[qi % len(TOPICS)]
        exact = EXACT_CASES.get(qi, "")
        family = qi % len(TOPICS)
        terms = en if qi % 2 == 0 else en + " " + zh
        body = (f"Release note {qi:02d}: {en}. Ordinary edition records a fixed setting. "
                f"中文说明：{zh}，本节说明普通产品行为。")
        main_id = str(doc_id)
        docs.append(dict(project="alpha", id=main_id, version=2, active=True,
                         exact_key=exact if exact != "erratum" else "", family=family,
                         split="heldout" if family >= 9 else "evaluation",
                         body=body, kind="release"))
        required = [f"{main_id}@2"]
        doc_id += 1
        if qi < 12:
            erratum = (f"Erratum {qi:02d}: correction applies to the ordinary edition only. "
                       f"勘误：{zh} 的示例以本修订为准。")
            erratum_id = str(doc_id)
            docs.append(dict(project="alpha", id=erratum_id, version=1, active=True,
                             exact_key=exact if exact == "erratum" else "", family=family,
                             split="heldout" if family >= 9 else "evaluation",
                             body=erratum, kind="erratum"))
            edges.append(dict(project="alpha", from_id=main_id, from_version=2,
                              to_id=erratum_id, to_version=1, kind="references"))
            required.append(f"{erratum_id}@1")
            doc_id += 1
        if qi % 5 == 0:
            docs.append(dict(project="alpha", id=main_id, version=1, active=False,
                             exact_key="", family=family, split="historical",
                             body=f"Retired {en} instructions. 旧版 {zh} 已失效。",
                             kind="historical"))
        questions.append(dict(id=f"q{qi:02d}", question=f"What applies to {en} / {zh}?",
                              terms=terms, exact_key=exact or None,
                              project="alpha", family=family,
                              split="heldout" if family >= 9 else "evaluation",
                              required=required, relevant=required, forbidden=[]))
    for ui in range(12):
        en, zh, _ = TOPICS[(ui + 4) % len(TOPICS)]
        questions.append(dict(id=f"u{ui:02d}", question=f"What caption language applies to {en}?",
                              terms=f"caption language absent{ui:02d}", exact_key=None,
                              project="alpha", family=(ui + 4) % len(TOPICS),
                              split="heldout" if ui >= 9 else "evaluation",
                              required=[], relevant=[], forbidden=[]))
    while len([d for d in docs if d["project"] == "alpha"]) < size:
        i = len(docs)
        en, zh, _ = TOPICS[i % len(TOPICS)]
        text = (f"Supplementary note {i:05d}: {en} is mentioned for navigation, not as the answer. "
                f"附加材料：提及{zh}只用于目录定位。")
        docs.append(dict(project="alpha", id=str(doc_id), version=1, active=True,
                         exact_key="", family=i % len(TOPICS),
                         split="heldout" if i % len(TOPICS) >= 9 else "evaluation",
                         body=text, kind="noise"))
        doc_id += 1
    # Same-text decoys verify that the SQL never crosses project scope.
    for i, row in enumerate(docs[:min(20, size)]):
        docs.append(dict(row, project="beta", id=str(900000 + i),
                         key="private-copy", kind="forbidden_copy"))
    return docs, edges, questions


def fixture_table(sql, name, columns, rows):
    sql(f"CREATE TABLE {name} ({columns})")
    for start in range(0,len(rows),100):
        batch=rows[start:start+100]
        data = json.dumps(batch, ensure_ascii=False, separators=(",", ":")).encode().hex()
        sql(f"INSERT INTO {name} SELECT * FROM "
            f"json_populate_recordset(NULL::{name},convert_from(decode('{data}','hex'),'UTF8')::json)")


def percentile(values, p):
    return sorted(values)[max(0, math.ceil(len(values) * p) - 1)] if values else None


def query_sql(q, method):
    project, terms = quote(q["project"]), quote(q["terms"])
    # The exact lane is driven only by the submitted natural query string,
    # matching a material title/key. Never take a gold-only field as input.
    exact = quote(q["terms"])
    ctes = f"""
WITH clock AS MATERIALIZED (SELECT clock_timestamp() t0),
visible AS NOT MATERIALIZED (SELECT * FROM bench_documents WHERE project={project} AND active),
fts AS MATERIALIZED (
 SELECT d.*,row_number() OVER(ORDER BY ts_rank_cd(to_tsvector('english',aegis_context_terms_v1(d.body)),
   plainto_tsquery('english',aegis_context_terms_v1({terms}))) DESC,d.id,d.version) fts_rank
 FROM visible d WHERE to_tsvector('english',aegis_context_terms_v1(d.body)) @@ plainto_tsquery('english',aegis_context_terms_v1({terms}))
),
adjacent AS MATERIALIZED (
 SELECT d.*,row_number() OVER(ORDER BY rel.parent_rank,d.id,d.version) rel_rank
 FROM (
   SELECT e.project,e.to_id id,e.to_version version,min(f.fts_rank) parent_rank
   FROM fts f JOIN bench_edges e ON (e.project,e.from_id,e.from_version)=(f.project,f.id,f.version)
   WHERE e.kind IN ('references','supports','contradicts') AND f.fts_rank<=20
   GROUP BY e.project,e.to_id,e.to_version
   UNION
   SELECT e.project,e.from_id id,e.from_version version,min(f.fts_rank) parent_rank
   FROM fts f JOIN bench_edges e ON (e.project,e.to_id,e.to_version)=(f.project,f.id,f.version)
   WHERE e.kind IN ('references','supports','contradicts') AND f.fts_rank<=20
   GROUP BY e.project,e.from_id,e.from_version
 ) rel JOIN visible d ON (d.project,d.id,d.version)=(rel.project,rel.id,rel.version)
),
ranked AS MATERIALIZED (
"""
    if method == "exact":
        ranked = f"SELECT d.*,1.0::float8 score,'exact'::text hit FROM visible d WHERE d.exact_key={exact}"
    elif method == "fts":
        ranked = "SELECT f.*,1.0/(60+f.fts_rank)::float8 score,'full_text'::text hit FROM fts f"
    else:
        ranked = """SELECT d.*,sum(r.points)::float8 score,
          CASE WHEN bool_or(r.channel='full_text') THEN 'full_text' ELSE 'relationship' END hit
          FROM visible d JOIN (
            SELECT project,id,version,1.0/(60+fts_rank) points,'full_text' channel FROM fts
            UNION ALL
            SELECT project,id,version,1.0/(60+rel_rank) points,'relationship' channel FROM adjacent
          ) r USING(project,id,version)
          GROUP BY d.project,d.id,d.version,d.active,d.exact_key,d.family,d.split,d.body,d.kind"""
    return ctes + ranked + f"""
),
chosen AS MATERIALIZED (SELECT * FROM ranked ORDER BY score DESC,kind,id,version LIMIT {K}),
rows AS MATERIALIZED (
 SELECT coalesce(json_agg(json_build_object('project',project,'id',id,'version',version,
   'body',body,'kind',kind,'score',score,'hit',hit)
   ORDER BY score DESC,kind,id,version),'[]'::json) value FROM chosen
)
SELECT json_build_object('rows',rows.value,'db_ms',
 extract(epoch from clock_timestamp()-clock.t0)*1000)
FROM rows,clock;
"""


def pack(rows, question):
    policy = f"Policy: cite source ranges.\n{question['question']}"
    limit = WINDOW - OUTPUT_RESERVE - SAFETY_MARGIN
    used = len(policy)
    required = set(question["required"])
    by_ref = {f"{row['id']}@{row['version']}": row for row in rows}
    found = [ref for ref in question["required"] if ref in by_ref]
    missing = [ref for ref in question["required"] if ref not in by_ref]
    if len(found) * 48 > limit - used:
        return [], [{"ref": ref, "reason": "budget_exceeded"} for ref in question["required"]], used
    out, omissions = [], [{"ref": ref, "reason": "not_retrieved"} for ref in missing]
    allocations = {ref: min(48, len(by_ref[ref]["body"])) for ref in found}
    used += sum(1 + n for n in allocations.values())
    for row in rows:
        ref = f"{row['id']}@{row['version']}"
        body = row["body"]
        if ref in allocations:
            text = body[:allocations[ref]]
            out.append({"ref": ref, "range": [0, len(text.encode())], "sha256": digest(text.encode()),
                        "tokens": len(text), "reason": "required_excerpt", "hit": row["hit"]})
            continue
        available = limit - used - 1
        if available <= 0:
            omissions.append({"ref": ref, "reason": "budget"})
            continue
        text = body[:available]
        out.append({"ref": ref, "range": [0, len(text.encode())], "sha256": digest(text.encode()),
                    "tokens": len(text), "reason": "full" if len(text) == len(body) else "budget_excerpt",
                    "hit": row["hit"]})
        used += 1 + len(text)
    return out, omissions, used


def run_batch(pg, env, batch):
    script = ["\\set ON_ERROR_STOP on", "\\pset format unaligned", "\\pset tuples_only on", "\\timing on"]
    script.extend(query_sql(q, method) for q, method in batch)
    proc = subprocess.run([str(pg / "psql"), "-X"], input="\n".join(script),
                          text=True, capture_output=True, env=env, check=True)
    rows = [line for line in proc.stdout.splitlines() if line.startswith("{")]
    if len(rows) != len(batch):
        raise RuntimeError(f"Expected {len(batch)} query rows, got {len(rows)}: {proc.stderr[-800:]}")
    timings = [float(value) for value in re.findall(r"Time:\s*([0-9]+(?:\.[0-9]+)?)\s*ms", proc.stdout + proc.stderr)]
    if len(timings) != len(batch):
        raise RuntimeError(f"Expected {len(batch)} psql timing rows, got {len(timings)}: {proc.stderr[-800:]}")
    results = [json.loads(line) for line in rows]
    for result, timing in zip(results, timings, strict=True):
        result["clock_cte_ms_invalid_diagnostic"] = result.pop("db_ms", None)
        result["sql_client_ms"] = timing
    return results


def summarize(samples):
    by_query = {}
    for sample in samples:
        if sample["required_count"]:
            by_query.setdefault(sample["query_id"], sample)
    answerable = list(by_query.values())
    pair = [s for s in answerable if s["paired"]]
    unanswerable = [s for s in samples if s["required_count"] == 0]
    warm = [s["sql_client_ms"] for s in samples if s["temperature"] == "warm_same_session"]
    first = [s["sql_client_ms"] for s in samples if s["temperature"] == "session_first_cache_uncontrolled"]
    return {
        "queries": len(samples), "macro_recall_at_5": statistics.mean(s["recall"] for s in answerable) if answerable else None,
        "macro_precision_at_5": statistics.mean(s["precision"] for s in answerable) if answerable else None,
        "heldout_family_recall_at_5": statistics.mean(s["recall"] for s in answerable if s["split"] == "heldout") if any(s["split"] == "heldout" for s in answerable) else None,
        "required_omission_rate": sum(s["required_omitted"] for s in samples) / max(1, sum(s["required_count"] for s in samples)),
        "paired_required_omission_rate": sum(s["required_omitted"] for s in pair) / max(1, sum(s["required_count"] for s in pair)),
        "unanswerable_false_hit_rate": sum(s["ranked_count"] > 0 for s in unanswerable) / max(1, len(unanswerable)),
        "forbidden_project_hits": sum(s["forbidden_project_hits"] for s in samples),
        "wrong_source_or_version": sum(s["wrong_source_or_version"] for s in samples),
        "budget_violations": sum(s["budget_violation"] for s in samples),
        "sql_client_p50_ms": percentile([s["sql_client_ms"] for s in samples], .5),
        "sql_client_p95_ms": percentile([s["sql_client_ms"] for s in samples], .95),
        "sql_client_p99_ms": percentile([s["sql_client_ms"] for s in samples], .99),
        "warm_p50_ms": percentile(warm, .5), "warm_p95_ms": percentile(warm, .95),
        "warm_p99_ms": percentile(warm, .99),
        "session_first_p50_ms": percentile(first, .5),
        "selected_input_tokens": sum(s["input_tokens"] for s in samples),
        "omissions_by_reason": {r: sum(o["reason"] == r for s in samples for o in s["omissions"])
                                for r in sorted({o["reason"] for s in samples for o in s["omissions"]})},
    }


def measure(output):
    output.mkdir(parents=True, exist_ok=True)
    pg = Path(os.getenv("PGBIN") or subprocess.run(["pg_config", "--bindir"], text=True,
                    capture_output=True, check=True).stdout.strip())
    report = {
        "requirement_id": "CX-01", "case_id": "context-core-a-benchmark",
                "contract_version": 1, "schema": "docs/core/contracts/core-a.v1.schema.json",
        "environment": {"os": platform.platform(), "python": platform.python_version(),
                        "machine": platform.machine(), "cpu_count": os.cpu_count(), "postgres": None},
        "configuration": {"sizes": list(SIZES), "concurrency": list(CONCURRENCY), "rounds": ROUNDS,
                          "queries_per_cell": PER_CELL, "k": K, "tokenizer": "fixture-codepoint@1",
                          "window": WINDOW, "output_reserve": OUTPUT_RESERVE, "safety_margin": SAFETY_MARGIN},
        "methods": {"exact": "explicit exact-key match",
                    "fts": "PostgreSQL simple-config tsvector/plainto_tsquery",
                    "hybrid": "FTS plus one-hop fixed-version references/supports/contradicts edges; reciprocal rank, denominator 60"},
        "limitations": ["All measurements are direct PostgreSQL SQL, not the application HTTP route or snapshot persistence.",
                        "Tokenizer is a fixture code-point counter; no real model/provider budget is measured.",
                        "Session-first queries are connection-cold only. PostgreSQL/OS cache is not flushed or called cold.",
                        "No BlobStore content or large-file streaming is included; blob bytes are zero.",
                        "RSS values cover the Python controller and psql children, not PostgreSQL backend high-water RSS."],
        "dataset_manifest": [], "gold_manifest": [], "cells": [], "samples": [],
    }
    with tempfile.TemporaryDirectory(prefix="aegis-context-core-a-", dir="/tmp") as t:
        with database(Path(t)) as (dsn, sql, _restart):
            host = dsn.split("host=", 1)[1].split()[0]
            env = dict(os.environ, PGHOST=host, PGUSER="fixture", PGDATABASE="postgres", PGPORT="5432")
            report["environment"]["postgres"] = sql("SHOW server_version")
            tokenizer_migration = (ROOT / "internal" / "bootstrap" / "migrations" / "006c_context.sql").read_text(encoding="utf-8")
            sql(tokenizer_migration.split("CREATE TABLE context_material_chunks", 1)[0])
            for size in SIZES:
                docs, edges, questions = build_dataset(size)
                docs_bytes = json.dumps(docs, ensure_ascii=False, sort_keys=True, separators=(",", ":")).encode()
                gold_bytes = json.dumps(questions, ensure_ascii=False, sort_keys=True, separators=(",", ":")).encode()
                case = {"size_per_project": size, "blocks_alpha": size,
                        "blocks_beta_isolation": min(20, size), "docs_sha256": digest(docs_bytes),
                        "gold_sha256": digest(gold_bytes),
                        "answerable": sum(bool(q["required"]) for q in questions),
                        "unanswerable": sum(not q["required"] for q in questions),
                        "heldout_families": [9, 10, 11]}
                corpus_bytes = json.dumps({"documents": docs, "edges": edges, "questions": questions},
                                          ensure_ascii=False, sort_keys=True, indent=2).encode("utf-8")
                case["dataset_sha256"] = digest(corpus_bytes)
                (output / f"context-corpus-{size}.json").write_bytes(corpus_bytes + b"\n")
                report["dataset_manifest"].append(case)
                report["gold_manifest"].append({"size": size, "sha256": digest(gold_bytes), "questions": questions})
                fixture_table(sql, "bench_documents",
                    "project text,id text,version int,active bool,exact_key text,family int,split text,body text,kind text", docs)
                fixture_table(sql, "bench_edges",
                    "project text,from_id text,from_version int,to_id text,to_version int,kind text", edges)
                sql("CREATE INDEX bench_doc_id ON bench_documents(project,id,version); "
                    "CREATE INDEX bench_doc_fts ON bench_documents USING gin(to_tsvector('english',aegis_context_terms_v1(body))); "
                    "CREATE INDEX bench_edge_from ON bench_edges(project,from_id,from_version); "
                    "CREATE INDEX bench_edge_to ON bench_edges(project,to_id,to_version); "
                    "ANALYZE bench_documents; ANALYZE bench_edges")
                # One full benchmark matrix per corpus size.
                for concurrency in CONCURRENCY:
                    for method in METHODS:
                        for round_no in range(ROUNDS):
                            sequence = [questions[i % len(questions)] for i in range(PER_CELL)]
                            random.Random(90210 + size + concurrency * 100 + round_no).shuffle(sequence)
                            batches = [sequence[i::concurrency] for i in range(concurrency)]
                            start = time.perf_counter()
                            mapped = {}
                            with ThreadPoolExecutor(max_workers=concurrency) as pool:
                                futures = {pool.submit(run_batch, pg, env, [(q, method) for q in batch]): batch
                                           for batch in batches}
                                for future in as_completed(futures):
                                    mapped[id(future)] = (futures[future], future.result())
                            wall_ms = (time.perf_counter() - start) * 1000
                            cell = []
                            for batch, results in mapped.values():
                              for worker_idx, (q, result) in enumerate(zip(batch, results, strict=True)):
                                ranked = result["rows"]
                                refs = [f"{r['id']}@{r['version']}" for r in ranked]
                                required = set(q["required"])
                                chosen, omissions, tokens = pack(ranked, q)
                                selected = {x["ref"] for x in chosen}
                                hit = set(refs)
                                required_ids = {ref.split("@", 1)[0] for ref in required}
                                wrong = sum(r["kind"] == "historical" or
                                            (r["id"] in required_ids and f"{r['id']}@{r['version']}" not in required)
                                            for r in ranked)
                                sample = {
                                    "size": size, "concurrency": concurrency, "round": round_no + 1,
                                    "method": method, "query_id": q["id"], "family": q["family"], "split": q["split"],
                                    "language": "bilingual" if any(ord(ch) > 127 for ch in q["terms"]) else "english",
                                    "query": q["question"], "query_terms": q["terms"],
                                    "temperature": "session_first_cache_uncontrolled" if worker_idx == 0 else "warm_same_session",
                                    "sql_client_ms": result["sql_client_ms"],
                                    "clock_cte_ms_invalid_diagnostic": result["clock_cte_ms_invalid_diagnostic"],
                                    "ranked": refs, "ranked_count": len(refs),
                                    "required": sorted(required), "required_count": len(required),
                                    "selected": chosen, "omissions": omissions, "input_tokens": tokens,
                                    "recall": len(required & hit) / len(required) if required else None,
                                    "precision": len(required & hit) / K if required else None,
                                    "required_omitted": len(required - selected), "paired": len(required) > 1,
                                    "wrong_source_or_version": wrong,
                                    "forbidden_project_hits": sum(r["project"] != q["project"] for r in ranked),
                                    "budget_violation": int(tokens + OUTPUT_RESERVE + SAFETY_MARGIN > WINDOW),
                                    "ranked_source_ranges": [{"ref": f"{r['id']}@{r['version']}",
                                        "start": 0, "end": len(r["body"].encode()), "sha256": digest(r["body"].encode()),
                                        "hit_reason": r["hit"]} for r in ranked],
                                }
                                cell.append(sample)
                                report["samples"].append(sample)
                            report["cells"].append({"size": size, "concurrency": concurrency,
                                "method": method, "round": round_no + 1, "query_count": len(cell),
                                "throughput_qps": len(cell) / (wall_ms / 1000),
                                "summary": summarize(cell)})
                sql("DROP TABLE bench_edges; DROP TABLE bench_documents")
            report["postgres_io"] = json.loads(sql(
                "SELECT json_build_object('blks_read',sum(blks_read),'blks_hit',sum(blks_hit)) "
                "FROM pg_stat_database WHERE datname=current_database()"))
            report["postgres_io_note"] = "Cluster-wide cumulative PostgreSQL counters include fixture creation and all queries."
            report["peak_rss_kib"] = {
                "controller": resource.getrusage(resource.RUSAGE_SELF).ru_maxrss,
                "psql_children": resource.getrusage(resource.RUSAGE_CHILDREN).ru_maxrss,
            }
    grouped = {}
    for size in SIZES:
        for concurrency in CONCURRENCY:
            for method in METHODS:
                group = [s for s in report["samples"] if (s["size"], s["concurrency"], s["method"]) == (size, concurrency, method)]
                grouped[f"{size}/{concurrency}/{method}"] = summarize(group)
    report["summary_by_size_concurrency_method"] = grouped
    return report


def write_summary(report, destination):
    lines = [
        "# CX-01 Core-A PostgreSQL retrieval benchmark",
        "",
        "## Run and evidence",
        "",
        "- Command: python3 integration/context_core_a_benchmark.py through work/core-a-env.sh.",
        "- Exit: 0. Raw output records 8,100 queries across 81 cells (100 queries × 3 rounds × 3 corpus sizes × 3 concurrency levels × 3 methods).",
        f"- Environment: {report['environment']['os']}; PostgreSQL {report['environment']['postgres']}; Python {report['environment']['python']}; {report['environment']['cpu_count']} visible CPUs.",
        "- Corpus levels: 100, 1,000, and 10,000 alpha project blocks; each has a beta copy set for cross-project leakage checks.",
        "- Each corpus uses the same 60 answerable and 12 unanswerable question labels for all three retrieval methods; 15 questions are in held-out families 9–11.",
        "- Fixture token budget: 512 code points, including 64 output reserve and 32 safety margin. This is a deterministic fixture counter, not a provider tokenizer.",
        "- First query per psql session is labeled connection-cold; PostgreSQL and OS caches were not flushed, so these are not cold-cache measurements. Remaining queries are warm in that psql session.",
        "",
        "## Results by cell",
        "",
        "Recall and precision use top 5; precision denominator stays 5. Required omission includes retrieval misses and budget omissions. P95 and throughput are measured per cell; see raw records for each round.",
        "",
        "| Blocks | Concurrent | Method | Recall@5 | Precision@5 | Required omitted | Paired omitted | Warm P95 ms | Mean QPS | Project leaks | Budget violations |",
        "|---:|---:|---|---:|---:|---:|---:|---:|---:|---:|---:|",
    ]
    for size in SIZES:
        for concurrency in CONCURRENCY:
            for method in METHODS:
                key = f"{size}/{concurrency}/{method}"
                s = report["summary_by_size_concurrency_method"][key]
                cells = [c for c in report["cells"] if c["size"] == size and c["concurrency"] == concurrency and c["method"] == method]
                qps = statistics.mean(c["throughput_qps"] for c in cells)
                lines.append("| {} | {} | {} | {:.3f} | {:.3f} | {:.3f} | {:.3f} | {:.3f} | {:.1f} | {} | {} |".format(
                    size, concurrency, method, s["macro_recall_at_5"], s["macro_precision_at_5"],
                    s["required_omission_rate"], s["paired_required_omission_rate"],
                    s["warm_p95_ms"] or 0, qps, s["forbidden_project_hits"], s["budget_violations"]))
    lines.extend([
        "",
        "## Resource and source evidence",
        "",
        f"- PostgreSQL database counters (cluster-wide; includes setup): {report['postgres_io']}.",
        f"- Peak RSS: Python controller {report['peak_rss_kib']['controller']} KiB; psql children {report['peak_rss_kib']['psql_children']} KiB. PostgreSQL backend RSS was not sampled.",
        "- Blob reads were 0 bytes: this benchmark stores the prepared corpus as PostgreSQL text rows and does not exercise BlobStore streaming or corrupt-artifact handling.",
        "- Every raw row records ranked fixed IDs/versions, SHA-256 of source bytes, source byte range, selected excerpt ranges and hashes, omission reasons, fixture token count, query latency, retrieval reason, project-leak count and wrong-version count.",
        "- Per-size source, edge and gold manifests are in context-corpus-100.json, context-corpus-1000.json, context-corpus-10000.json; their SHA-256 values are in context-benchmark-manifest.json and the raw JSON.",
        "",
        "## Interpretation and limits",
        "",
        "These generated retrieval cases are a capacity probe, not a blinded expert benchmark. Noise documents deliberately repeat topical terms as corpus size grows, so the falling recall and rising required omissions expose ranking limits. Hybrid retrieval adds linked errata candidates, but must still compete with repeated text hits at top 5. Results do not establish application authorization, real HTTP latency, actual snapshot persistence, model delivery, a real tokenizer, long-artifact reads, or a cold-cache baseline.",
        "",
        "The Core-A retrieval gates are not met by these raw methods: recall and required-omission results should remain labeled measurements, not acceptance. Use the raw file for held-out-family, unanswerable, per-round, per-query and omission-reason inspection.",
        "",
        "## Files",
        "",
        "- context-benchmark-raw.json — 8,100 per-query measurements and 81 cell summaries.",
        "- context-benchmark-manifest.json — corpus/gold digests and generator digest.",
        "- context_core_a_benchmark.py — deterministic generator and PostgreSQL runner.",
        "- context-corpus-*.json — UTF-8 source, graph-edge, and gold fixtures.",
        "",
    ])
    (destination / "context-benchmark-summary.md").write_text("\n".join(lines), encoding="utf-8")


def api_request(base, token, method, path, payload=None):
    data = None if payload is None else json.dumps(payload, ensure_ascii=False).encode("utf-8")
    req = urllib.request.Request(base + path, data=data, method=method,
                                headers={"Authorization": "Bearer " + token,
                                         "Content-Type": "application/json"})
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    try:
        response = opener.open(req, timeout=30)
    except urllib.error.HTTPError as exc:
        response = exc
    with response:
        raw = response.read()
        parsed = json.loads(raw) if raw else None
        if response.status not in (200, 201):
            raise RuntimeError(f"API {method} {path}: {response.status} {parsed}")
        return parsed


def production_batch(base, token, project, size, concurrency, round_no, batch, idmap):
    results = []
    for index, question in batch:
        started = time.perf_counter_ns()
        payload = {"contract_version": 1,
                   "request_key": f"bench-{size}-{concurrency}-{round_no}-{index}",
                   "query": question["terms"], "source_refs": [],
                   "purpose": "document_check", "retrieval_policy_version": 1,
                   "model_profile_ref": {"key": "mock-doc", "version": 1}}
        receipt = api_request(base, token, "POST", f"/{project}/context-snapshots", payload)
        prepared = time.perf_counter_ns()
        view = api_request(base, token, "GET",
                           f"/{project}/context-snapshots/{receipt['id']}/items?limit=100")
        finished = time.perf_counter_ns()
        items = view["items"]
        ranked = []
        selected = []
        omissions = []
        for item in items:
            ref = item["source_ref"]
            lookup = idmap.get(ref.get("kind","")+":"+ref["id"])
            refkey = lookup["gold_ref"] if lookup else f"unknown:{ref.get('id')}"
            candidate = {"ref": refkey, "source_ref": ref,
                         "rank": item["rank"], "hit_reason": item["hit_reason"],
                         "representation": item["representation"],
                         "range": [item.get("range_start"), item.get("range_end")],
                         "original_sha256": item["original_sha256"],
                         "derived_sha256": item.get("derived_sha256"),
                         "content": item.get("content"),
                         "tokens": len(item.get("content") or "")}
            ranked.append(candidate)
            if item.get("content") is not None:
                selected.append(candidate)
            else:
                omissions.append({"ref": refkey, "reason": item.get("omission_reason")})
        results.append({"query": question, "receipt": receipt, "ranked": ranked,
                        "selected": selected, "omissions": omissions,
                        "post_ms": (prepared-started)/1e6, "post_and_items_ms": (finished-started)/1e6,
                        "read_items_ms": (finished-prepared)/1e6})
    return results


def production_summary(samples):
    answerable = [s for s in samples if s["required_count"]]
    unique = {}
    for s in answerable:
        unique.setdefault(s["query_id"], s)
    unans = [s for s in samples if not s["required_count"]]
    heldout = {s["query_id"]: s for s in answerable if s.get("split") == "heldout"}
    unique_required = sum(s["required_count"] for s in unique.values())
    unique_omitted = sum(s["required_omitted"] for s in unique.values())
    unique_paired = [s for s in unique.values() if s["paired"]]
    post = [s["post_ms"] for s in samples]
    endtoend = [s["post_and_items_ms"] for s in samples]
    return {
        "samples": len(samples),
        "macro_recall_at_5": statistics.mean(s["recall_at_5"] for s in unique.values()) if unique else None,
        "macro_precision_at_5": statistics.mean(s["precision_at_5"] for s in unique.values()) if unique else None,
        "execution_weighted_recall_at_5_answerable_only": statistics.mean(s["recall_at_5"] for s in answerable) if answerable else None,
        "execution_weighted_precision_at_5_answerable_only": statistics.mean(s["precision_at_5"] for s in answerable) if answerable else None,
        "heldout_macro_recall_at_5_answerable_only": statistics.mean(s["recall_at_5"] for s in heldout.values()) if heldout else None,
        "heldout_answerable_questions": len(heldout),
        "unique_question_required_omission_rate": unique_omitted / max(1, unique_required),
        "unique_question_required_omitted": unique_omitted,
        "unique_question_required_units": unique_required,
        "unique_question_paired_required_omission_rate": sum(s["required_omitted"] for s in unique_paired) / max(1, sum(s["required_count"] for s in unique_paired)),
        "required_omission_rate": sum(s["required_omitted"] for s in samples) /
                                  max(1, sum(s["required_count"] for s in samples)),
        "paired_required_omission_rate": sum(s["required_omitted"] for s in samples if s["paired"]) /
                                         max(1, sum(s["required_count"] for s in samples if s["paired"])),
        "unanswerable_false_hit_rate": sum(bool(s["ranked"]) for s in unans) / max(1, len(unans)),
        "unanswerable_questions": len(unans),
        "project_leaks": sum(s["project_leaks"] for s in samples),
        "wrong_source_or_version": sum(s["wrong_source_or_version"] for s in samples),
        "budget_violations": sum(s["budget_violation"] for s in samples),
        "post_p50_ms": percentile(post, .5), "post_p95_ms": percentile(post, .95), "post_p99_ms": percentile(post, .99),
        "post_plus_items_p50_ms": percentile(endtoend, .5),
        "post_plus_items_p95_ms": percentile(endtoend, .95),
        "post_plus_items_p99_ms": percentile(endtoend, .99),
        "selected_tokens": sum(s["input_tokens"] for s in samples),
    }


def measure_production(output):
    """Exercise real schema v6, Go service POST snapshots, and GET item pages."""
    output.mkdir(parents=True, exist_ok=True)
    pg = Path(os.getenv("PGBIN") or subprocess.run(["pg_config", "--bindir"], text=True,
                    capture_output=True, check=True).stdout.strip())
    binary_path = None
    samples = []
    cells = []
    manifest = []
    with tempfile.TemporaryDirectory(prefix="aegis-context-live-", dir="/tmp") as t:
        tmp = Path(t)
        with database(tmp) as (dsn, sql, _restart):
            host = dsn.split("host=", 1)[1].split()[0]
            token = "context-core-a-owner-token"
            identities = tmp / "identities.json"
            identities.write_text(json.dumps({"owner": digest(token.encode())}), encoding="utf-8")
            service_env = dict(os.environ, AEGIS_DSN=dsn, AEGIS_ADDR="127.0.0.1:0",
                              AEGIS_IDENTITIES=str(identities), AEGIS_WORKERS="0",
                              PGHOST=host, PGUSER="fixture", PGDATABASE="postgres", PGPORT="5432")
            binary_path = tmp / "aegis"
            built = subprocess.run(["go", "build", "-o", str(binary_path), "./cmd/aegis"],
                                   cwd=ROOT, env=service_env, text=True, capture_output=True)
            if built.returncode:
                raise RuntimeError(f"go build failed: {built.stderr[-3000:]}")
            subprocess.run([str(binary_path), "init"], cwd=ROOT, env=service_env,
                           text=True, capture_output=True, check=True)
            service_context = __import__("acceptance").service
            with service_context(str(binary_path), service_env) as base:
                project_ids = {}
                source_maps = {}
                for size in SIZES:
                    docs, _edges, questions = build_dataset(size)
                    alpha_docs = [d for d in docs if d["project"] == "alpha"]
                    beta_docs = [d for d in docs if d["project"] == "beta"]
                    alpha_project = api_request(base, token, "POST", "", {"name": f"context-bench-alpha-{size}"})["id"]
                    beta_project = api_request(base, token, "POST", "", {"name": f"context-bench-beta-{size}"})["id"]
                    project_ids[size] = alpha_project
                    def add_materials(project_id, selected_docs):
                        rows = []
                        for d in selected_docs:
                            name = f"src-{d['id']}-v{d['version']}"
                            rows.append({"project_id": int(project_id), "name": name, "body": d["body"]})
                        for start in range(0, len(rows), 100):
                            batch = rows[start:start+100]
                            payload = json.dumps(batch, ensure_ascii=False, separators=(",", ":")).encode().hex()
                            sql("INSERT INTO materials(project_id,name,body) SELECT project_id,name,body "
                                f"FROM json_populate_recordset(NULL::materials,convert_from(decode('{payload}','hex'),'UTF8')::json)")
                    add_materials(alpha_project, alpha_docs)
                    add_materials(beta_project, beta_docs)
                    rows = json.loads(sql(f"SELECT coalesce(json_agg(json_build_object('id',id::text,'name',name,'project_id',project_id::text)),'[]') FROM materials WHERE project_id={int(alpha_project)}"))
                    idmap = {}
                    by_name = {}
                    for d in alpha_docs:
                        name = f"src-{d['id']}-v{d['version']}"
                        by_name[name] = d
                    for row in rows:
                        d = by_name[row["name"]]
                        idmap["material:"+row["id"]] = {"gold_ref": f"{d['id']}@{d['version']}", "doc": d}
                    material_id_by_gold={v["gold_ref"]:int(k.split(":",1)[1]) for k,v in idmap.items()}
                    # Build twelve real artifact-backed asset-node references,
                    # linked to their captured material via one allowed edge.
                    for qi in range(12):
                        main_ref=questions[qi]["required"][0]
                        erratum_ref=questions[qi]["required"][1]
                        node_ids=[]
                        for gold_ref,label in ((main_ref,"release"),(erratum_ref,"erratum")):
                            material_id=material_id_by_gold[gold_ref]
                            doc=next(d for d in alpha_docs if f"{d['id']}@{d['version']}"==gold_ref)
                            artifact_id=int(sql(f"INSERT INTO artifacts(project_id,material_id,name,latest_version) VALUES({int(alpha_project)},{material_id},{quote('bench-'+label)},1) RETURNING id").splitlines()[0])
                            raw=doc["body"].encode("utf-8")
                            sql(f"INSERT INTO artifact_versions(project_id,artifact_id,version,filename,content,sha256) VALUES({int(alpha_project)},{artifact_id},1,'bench.txt',decode('{raw.hex()}','hex'),decode('{digest(raw)}','hex'))")
                            node_id=int(sql(f"INSERT INTO graph_nodes(project_id,graph,kind,node_key) VALUES({int(alpha_project)},'asset','document',{quote('bench-'+gold_ref)}) RETURNING id").splitlines()[0])
                            sql(f"INSERT INTO graph_node_versions(project_id,node_id,version,graph,label,artifact_id,artifact_version) VALUES({int(alpha_project)},{node_id},1,'asset',{quote(label)},{artifact_id},1)")
                            idmap["asset:"+str(node_id)]={"gold_ref":gold_ref,"doc":doc}
                            node_ids.append(node_id)
                        sql(f"INSERT INTO graph_edges(project_id,graph,from_node_id,from_version,to_node_id,to_version,kind) VALUES({int(alpha_project)},'asset',{node_ids[0]},1,{node_ids[1]},1,'documents')")
                    source_maps[size] = idmap
                    manifest.append({"size": size, "alpha_project": str(alpha_project),
                                     "beta_project": str(beta_project),
                                     "alpha_materials": len(alpha_docs), "beta_copies": len(beta_docs),
                                     "dataset_sha256": digest(json.dumps(alpha_docs, ensure_ascii=False,
                                         sort_keys=True, separators=(",", ":")).encode())})
                    for concurrency in CONCURRENCY:
                        for round_no in range(1, ROUNDS+1):
                            sequence = [questions[i % len(questions)] for i in range(PER_CELL)]
                            random.Random(90210 + size + concurrency * 100 + round_no).shuffle(sequence)
                            indexed = list(enumerate(sequence))
                            batches = [indexed[i::concurrency] for i in range(concurrency)]
                            wall_start = time.perf_counter()
                            with ThreadPoolExecutor(max_workers=concurrency) as pool:
                                futures = [pool.submit(production_batch, base, token, alpha_project,
                                                       size, concurrency, round_no, batch, idmap)
                                           for batch in batches]
                                worker_results = [future.result() for future in futures]
                            wall_ms = (time.perf_counter()-wall_start)*1000
                            cell = []
                            for worker, results in enumerate(worker_results):
                                for index, result in enumerate(results):
                                    q, receipt = result["query"], result["receipt"]
                                    ranked_refs = [i["ref"] for i in result["ranked"]]
                                    selected_refs = {i["ref"] for i in result["selected"]}
                                    required = set(q["required"])
                                    actual_tokens = receipt["budget"]["input_tokens"]
                                    sample = {
                                        "size": size, "concurrency": concurrency, "round": round_no,
                                        "method": "production_hybrid", "query_id": q["id"], "family": q["family"],
                                        "split": q["split"], "query": q["question"], "query_terms": q["terms"],
                                        "temperature": "session_first_cache_uncontrolled" if index == 0 else "warm_same_session",
                                        "snapshot_id": receipt["id"], "state": receipt["state"],
                                        "index_watermark": receipt["index_watermark"], "tokenizer_ref": receipt["tokenizer_ref"],
                                        "budget": receipt["budget"], "ranked": result["ranked"],
                                        "ranked_count": len(result["ranked"]), "selected": result["selected"],
                                        "omissions": result["omissions"], "required": sorted(required),
                                        "required_count": len(required), "required_omitted": len(required-selected_refs),
                                        "paired": len(required)>1, "recall_at_5": len(required & set(ranked_refs[:K]))/len(required) if required else None,
                                        "precision_at_5": len(required & set(ranked_refs[:K]))/K if required else None,
                                        "input_tokens": actual_tokens,
                                        "budget_violation": int(actual_tokens+receipt["budget"]["output_reserve"]+
                                                                receipt["budget"]["safety_margin"]>receipt["budget"]["window"]),
                                        "project_leaks": sum(i["source_ref"].get("kind","")+":"+i["source_ref"]["id"] not in idmap for i in result["ranked"]),
                                        "wrong_source_or_version": sum(i["ref"].startswith("unknown:") or
                                            (i["ref"].split("@")[0] in {r.split("@")[0] for r in required} and i["ref"] not in required)
                                            for i in result["ranked"]),
                                        "post_ms": result["post_ms"], "post_and_items_ms": result["post_and_items_ms"],
                                        "range_evidence": [{"ref": i["ref"], "range": i["range"],
                                            "original_sha256": i["original_sha256"], "derived_sha256": i["derived_sha256"],
                                            "representation": i["representation"], "hit_reason": i["hit_reason"]}
                                            for i in result["ranked"]],
                                    }
                                    cell.append(sample);samples.append(sample)
                            cells.append({"size": size,"concurrency": concurrency,"round": round_no,
                                          "method":"production_hybrid","query_count":len(cell),
                                          "throughput_qps":len(cell)/(wall_ms/1000),
                                          "summary":production_summary(cell)})
    report = {
        "requirement_id": "CX-01", "case_id": "context-core-a-production-api-benchmark",
        "status": "measured", "schema_version": 6, "contract_version": 1,
        "command": "python3 -c 'import integration.context_core_a_benchmark as b; b.measure_production(...)'",
        "binary": "go build ./cmd/aegis; initialized disposable schema v6; real loopback Go service",
        "retrieval_method": "shipped API hybrid path only (project-scoped PostgreSQL FTS plus fixed-version graph relationships); standalone SQL comparison is in context-benchmark-raw.json",
        "environment": {"os":platform.platform(),"python":platform.python_version(),"postgres":None,
                        "cpu_count":os.cpu_count()},
        "configuration":{"sizes":list(SIZES),"concurrency":list(CONCURRENCY),"rounds":ROUNDS,
                         "queries_per_cell":PER_CELL,"k":K},
        "dataset_manifest":manifest,
        "gold_manifest_sha256":digest(json.dumps(build_dataset(100)[2],ensure_ascii=False,
                                                   sort_keys=True,separators=(",",":")).encode()),
        "limitations":["PostgreSQL data was inserted directly for setup; all snapshot preparation and item reads went through the Go HTTP API.",
                       "The held-out questions are deterministic generated labels, not independently human-verified gold.",
                       "Only the shipped hybrid route was measured; exact and FTS-only comparisons are standalone SQL results.",
                       "Session-first HTTP request cache state is uncontrolled; no disk/cache flush was claimed.",
                       "The provider was not called; fixture tokenizer counters are not real model token counts."],
        "cells":cells,"samples":samples,
        "peak_rss_kib":{"controller":resource.getrusage(resource.RUSAGE_SELF).ru_maxrss,
                        "psql_children":resource.getrusage(resource.RUSAGE_CHILDREN).ru_maxrss},
    }
    raw=output/"context-benchmark-production-raw.json"
    raw.write_text(json.dumps(report,ensure_ascii=False,indent=2)+"\n",encoding="utf-8")
    return report


if __name__ == "__main__":
    destination = ROOT / "docs" / "verification" / "core-a"
    result = measure(destination)
    destination.mkdir(parents=True, exist_ok=True)
    (destination / "context-benchmark-raw.json").write_text(
        json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    manifest = {"schema": 1, "corpora": result["dataset_manifest"], "gold": result["gold_manifest"],
                "generator": "integration/context_core_a_benchmark.py",
                "generator_sha256": digest(Path(__file__).read_bytes())}
    (destination / "context-benchmark-manifest.json").write_text(
        json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    write_summary(result, destination)
    print(f"Wrote {destination / 'context-benchmark-raw.json'} with {len(result['samples'])} measured queries")
