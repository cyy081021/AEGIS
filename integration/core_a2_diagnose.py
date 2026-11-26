"""Recompute G2 lexical gates with the frozen v6 PostgreSQL functions and original HTTP bytes."""
import collections
import gzip
import hashlib
import json
import re
import tempfile
from pathlib import Path

from acceptance import ROOT, database
from core_a1_blind_eval import load_frozen

OUT = ROOT / "docs/verification/core-a2/diagnosis"
OLD = ROOT / "docs/verification/core-a1/blind"
DDL = ROOT / "internal/bootstrap/migrations/006c_context.sql"


def data_sql(value):
    encoded = json.dumps(value, ensure_ascii=False).encode().hex()
    return "convert_from(decode('" + encoded + "','hex'),'UTF8')::json"


def batches(sql, table, columns, rows):
    for at in range(0, len(rows), 10):
        sql(f"INSERT INTO {table} SELECT * FROM json_to_recordset({data_sql(rows[at:at+10])}) AS x({columns})")


QUERY = """WITH q AS (
 SELECT qid,question,sid,version,tsvector_to_array(to_tsvector('english',aegis_context_terms_v1(question))) words,
 plainto_tsquery('english',aegis_context_terms_v1(question)) strict FROM questions
), pairs AS (
 SELECT q.*, c.sid AS candidate,c.version AS edition,c.start_char,c.terms @@ strict AS strong,
 tsvector_to_array(c.terms) AS indexed,
 ARRAY(SELECT w FROM unnest(words) w WHERE c.terms @@ quote_literal(w)::tsquery) matched,
 ARRAY(SELECT w FROM unnest(words) w WHERE w~'[0-9]' AND NOT c.terms @@ quote_literal(w)::tsquery) missing_ids
 FROM q CROSS JOIN chunks c
), annotated AS (
 SELECT *,bool_or(strong) OVER(PARTITION BY qid) any_strong,
 greatest(2,ceil(cardinality(words)*0.55))::int threshold
 FROM pairs
), target AS (
 SELECT *,strong OR (NOT any_strong AND cardinality(words)>1 AND
 cardinality(missing_ids)=0 AND cardinality(matched)>=threshold) eligible
 FROM annotated WHERE candidate=sid AND edition=version
)
SELECT json_agg(row_to_json(t) ORDER BY qid,start_char) FROM target t"""


def diagnose(sql, frozen):
    source = DDL.read_text()
    # Install the historical database functions byte-for-byte without a new production binary.
    for name in ("aegis_context_terms_v1", "aegis_context_chunks_v1"):
        begin = source.index("CREATE FUNCTION " + name + "(")
        sql(source[begin:source.index("$$;", source.index("AS $$", begin) + 5) + 3])
    sql("CREATE TABLE docs(sid text,version int,title text,body text)")
    sql("CREATE TABLE questions(qid text,question text,sid text,version int)")
    docs = [d for d in frozen["corpus"]["documents"] if d["project"] == "blind-alpha"]
    batches(sql, "docs", "sid text,version int,title text,body text", [
        dict(sid=d["source_id"], version=d["version"], title=d["name"], body=d["text"]) for d in docs])
    questions = {q["qid"]: q for q in frozen["questions"] if q["gold"]}
    batches(sql, "questions", "qid text,question text,sid text,version int", [
        dict(qid=q["qid"], question=q["question"], sid=g["source_id"], version=g["version"])
        for q in questions.values() for g in q["gold"]])
    sql("CREATE TABLE chunks AS SELECT sid,version,x.* FROM docs CROSS JOIN LATERAL aegis_context_chunks_v1(title,body) x")
    by_qid = collections.defaultdict(list)
    for row in json.loads(sql(QUERY)):
        by_qid[row["qid"]].append(row)
    outcomes = []
    index = {d["source_id"]: d for d in docs}
    for qid, q in questions.items():
        per_chunk = by_qid[qid]
        gold = q["gold"][0]
        doc = index[gold["source_id"]]
        digest = hashlib.sha256(doc["text"].encode()).hexdigest()
        name = f"live-http-summary-samples/p3-{qid}.json.gz"
        raw = json.loads(gzip.decompress((OLD / name).read_bytes()))
        items = [i for h in raw["http"] if h["method"] == "GET" for i in h["response"]["items"]]
        assert raw["http"][0]["request"]["query"] == q["question"]
        hits = [i for i in items if i["original_sha256"] == digest]
        selected = any(i.get("content") is not None and not i.get("omission_reason") for i in hits)
        best = max(per_chunk, key=lambda c: (c["eligible"], -len(c["missing_ids"]), len(c["matched"])))
        if selected:
            cause = "selected"
        elif hits:
            cause = "candidate_not_selected"
        elif any(c["eligible"] for c in per_chunk):
            cause = "after_lexical_gate"
        elif best["any_strong"]:
            cause = "other_strict_hit_suppresses_partial"
        elif best["missing_ids"]:
            cause = "numeric_identifier_missing"
        else:
            cause = "insufficient_lexical_overlap"
        assert selected == (raw["required_omitted"] == 0)
        outcomes.append(dict(qid=qid, language=q["language"], question=q["question"], source_id=doc["source_id"],
                             version=doc["version"], edition=doc["edition"], gold_ranges=gold["byte_ranges"],
                             original_body_sha256=digest, raw_http=name, candidate_count=len(items),
                             candidate_ranks=[i["rank"] for i in hits], selected=selected, cause=cause, chunks=per_chunk))
    return outcomes


if __name__ == "__main__":
    manifest, data = load_frozen()
    with tempfile.TemporaryDirectory(dir="/tmp") as folder, database(Path(folder)) as (_, sql, _):
        rows = diagnose(sql, data["blind"])
        ver = sql("SHOW server_version")
    counts = {lang: dict(collections.Counter(r["cause"] for r in rows if r["language"] == lang))
              for lang in ("en", "zh")}
    assert all(r["candidate_count"] == 0 for r in rows if not r["selected"])
    assert sum(not r["selected"] for r in rows) == 51
    OUT.mkdir(parents=True, exist_ok=True)
    payload = ("\n".join(json.dumps(r, ensure_ascii=False) for r in rows) + "\n").encode()
    (OUT / "per-question.jsonl.gz").write_bytes(gzip.compress(payload, mtime=0))
    han = re.compile(r"[㐀-䶿一-鿿]{2}")
    coverage = [max(sum(bool(han.fullmatch(w)) for w in c["matched"]) / max(1,sum(bool(han.fullmatch(w)) for w in c["words"])) for c in r["chunks"]) for r in rows if r["language"]=="zh" and not r["selected"]]
    result = dict(chinese_miss_han_bigram_only={"n":len(coverage), "below_55_percent":sum(v<0.55 for v in coverage),"min":min(coverage),"max":max(coverage)},dataset=manifest["dataset"], postgres=ver, by_query_language=counts,
                  evidence_sha256=hashlib.sha256(payload).hexdigest(), questions=len(rows),
                  goal_documents="All 15 target editions contain parallel English and Chinese passages.")
    (OUT / "summary.json").write_text(json.dumps(result, ensure_ascii=False, indent=2)+"\n")
    print(json.dumps(result, ensure_ascii=False))
