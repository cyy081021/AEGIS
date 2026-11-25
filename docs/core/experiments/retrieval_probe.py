"""Small design experiment on a fresh, socket-only PostgreSQL cluster."""
import argparse
import hashlib
import json
import math
import platform
import statistics
import sys
import tempfile
import time
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parents[2] / "integration"))
from acceptance import database


def fixture_table(sql, name, columns, rows):
    # Rows come from the published fixture; hex-encode JSON for a data-only insert.
    encoded = json.dumps(rows, ensure_ascii=False).encode().hex()
    sql(f"CREATE TABLE {name} ({columns}); INSERT INTO {name} SELECT * FROM "
        f"json_populate_recordset(NULL::{name},convert_from(decode('{encoded}','hex'),'UTF8')::json)")


def query_sql(question_index, method, limit):
    queries = {
        "exact": "SELECT d.*, 1.0 AS score FROM visible d,q WHERE d.key=q.exact_key",
        "fts": "SELECT f.*, 1.0/(60+f.rn) AS score FROM fulltext f",
        "fts_graph": """SELECT d.*,sum(v.points) AS score FROM visible d
          JOIN (SELECT project,id,version,1.0/(60+rn) AS points FROM fulltext
                UNION ALL SELECT project,id,version,1.0/(60+rn) FROM adjacent) v
            USING(project,id,version) GROUP BY d.project,d.id,d.version,d.active,d.key,d.body""",
    }
    return f"""WITH q AS (SELECT * FROM questions WHERE idx={question_index}),
    visible AS (SELECT d.* FROM documents d JOIN q USING(project) WHERE d.active),
    fulltext AS (
        SELECT d.*,row_number() OVER(ORDER BY ts_rank(to_tsvector('simple',d.body),
                    plainto_tsquery('simple',q.terms)) DESC,d.id,d.version) AS rn
        FROM visible d,q WHERE to_tsvector('simple',d.body) @@ plainto_tsquery('simple',q.terms)
    ), adjacent AS (
        SELECT hits.*,row_number() OVER(ORDER BY first_rank,id,version) AS rn FROM (
            SELECT d.project,d.id,d.version,min(f.rn) AS first_rank FROM fulltext f
            JOIN edges e ON (f.project,f.id,f.version)=(e.project,e.from_id,e.from_version)
            JOIN visible d ON (d.project,d.id,d.version)=(e.project,e.to_id,e.to_version)
            WHERE e.kind='references' AND f.rn<=20 GROUP BY d.project,d.id,d.version
        ) hits
    ), chosen AS ({queries[method]} ORDER BY score DESC,id,version LIMIT {limit})
    SELECT coalesce(json_agg(json_build_object('project',project,'id',id,'version',version,
      'body',body) ORDER BY score DESC,id,version),'[]'::json) FROM chosen"""


def percentile(values, p):
    return sorted(values)[math.ceil(len(values)*p) - 1]


def measure(output):
    corpus_bytes = (HERE / "corpus.v1.json").read_bytes()
    corpus = json.loads(corpus_bytes)
    doc_keys = ("project", "id", "version", "active", "key", "body")
    edge_keys = ("project", "from_id", "from_version", "to_id", "to_version", "kind")
    docs = [dict(zip(doc_keys, row, strict=True)) for row in corpus["documents"]]
    edges = [dict(zip(edge_keys, row, strict=True)) for row in corpus["edges"]]
    queries = [dict(idx=i, project=corpus["project"], terms=q["terms"], exact_key=q["exact_key"])
               for i,q in enumerate(corpus["questions"])]
    gold_bytes = {(d["project"],d["id"],d["version"]): d["body"] for d in docs}
    samples = []
    with tempfile.TemporaryDirectory(prefix="aegis-c0-", dir="/tmp") as folder:
        with database(Path(folder)) as (_, sql, _):
            version = sql("SHOW server_version")
            fixture_table(sql, "documents", "project text,id text,version int,active bool,key text,body text", docs)
            fixture_table(sql, "edges", "project text,from_id text,from_version int,to_id text,to_version int,kind text", edges)
            fixture_table(sql, "questions", "idx int,project text,terms text,exact_key text", queries)
            sql("CREATE UNIQUE INDEX ON documents(project,id,version); CREATE INDEX ON documents USING gin(to_tsvector('simple',body)); ANALYZE")
            methods = ["exact", "fts", "fts_graph"]
            for cycle in range(3):
                # Rotate order; this is a warm microexperiment, not a cold capacity test.
                for method in methods[cycle:] + methods[:cycle]:
                    for i, q in enumerate(corpus["questions"]):
                        begin = time.perf_counter_ns()
                        rows = json.loads(sql(query_sql(i, method, corpus["k"])))
                        fetched = time.perf_counter_ns()
                        prefix = "Cite the documents.\n" + q["question"]
                        budget = corpus["window"] - corpus["output_reserve"] - corpus["margin"]
                        selected = []
                        omitted = []
                        count = len(prefix)
                        for row in rows:
                            key = f"{row['id']}@{row['version']}"
                            needed = 1 + len(row["body"])
                            if count + needed > budget:
                                omitted.append(key)
                            else:
                                selected.append(key)
                                count += needed
                        finished = time.perf_counter_ns()
                        ids = [f"{r['id']}@{r['version']}" for r in rows]
                        required = set(q["required"])
                        leaks = sum(r["project"] != corpus["project"] for r in rows)
                        mismatches = sum(gold_bytes.get((r["project"],r["id"],r["version"])) != r["body"] for r in rows)
                        samples.append(dict(round=cycle+1, method=method, query=q["id"],
                            ranked=ids, selected=selected, budget_omitted=omitted,
                            source_mismatches=mismatches, project_leaks=leaks,
                            recall=len(required.intersection(ids))/len(required) if required else None,
                            precision=len(required.intersection(ids))/corpus["k"] if required else None,
                            required_omitted=len(required.difference(selected)), required=len(required),
                            false_answerable=int(not required and bool(ids)), tokens=count,
                            over_budget=int(count>budget), read_ms=(fetched-begin)/1e6,
                            pack_ms=(finished-fetched)/1e6))
    summaries = {}
    for method in methods:
        rows = [s for s in samples if s["method"] == method]
        answerable = [s for s in rows if s["required"]]
        durations = [s["read_ms"] for s in rows]
        summaries[method] = dict(macro_recall=statistics.mean(s["recall"] for s in answerable),
            macro_precision=statistics.mean(s["precision"] for s in answerable),
            required_omission_rate=sum(s["required_omitted"] for s in answerable)/sum(s["required"] for s in answerable),
            leaks=sum(s["project_leaks"] for s in rows), wrong_bytes=sum(s["source_mismatches"] for s in rows),
            budget_violations=sum(s["over_budget"] for s in rows), false_answerable=sum(s["false_answerable"] for s in rows),
            read_p50_ms=percentile(durations,.50),read_p95_ms=percentile(durations,.95),
            read_p99_ms=percentile(durations,.99),pack_p95_ms=percentile([s["pack_ms"] for s in rows],.95))
    report = dict(corpus_sha256=hashlib.sha256(corpus_bytes).hexdigest(),postgres=version,
                  kernel=platform.release(),python=platform.python_version(),k=corpus["k"],
                  rounds=3, token_counter="fixture-codepoint@1", summaries=summaries,samples=samples)
    output.parent.mkdir(parents=True, exist_ok=True)
    output.write_text(json.dumps(report,indent=2)+"\n", encoding="utf-8")
    if any(s["leaks"] or s["wrong_bytes"] or s["budget_violations"] for s in summaries.values()):
        raise SystemExit("FAIL isolation, source integrity or budget; see output.")
    print(f"PASS {len(samples)} measured reads; ranking and omissions reported per method.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, required=True)
    measure(parser.parse_args().out)
