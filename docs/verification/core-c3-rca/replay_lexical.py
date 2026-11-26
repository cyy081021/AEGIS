"""Re-evaluate recorded G8 lexical scores with migrations in a disposable PostgreSQL."""
import json
from pathlib import Path
import sys
import tempfile

from recompute import BASE, ROOT, read

sys.path.insert(0, str(ROOT / "integration"))
from acceptance import database
from research_acceptance import environment

CASES = ("q03", "q06", "q07", "q14", "q15")


def quote(value):
    return "'" + value.replace("'", "''") + "'"


def main():
    rows = read(BASE / "primary/searches.json.gz")
    catalog = {v["material_id"]: v for v in read(BASE / "primary/catalog.json").values()}
    report = {}
    with tempfile.TemporaryDirectory(dir="/tmp", prefix="aegis-c3-rca-") as folder:
        tmp = Path(folder)
        with database(tmp) as (dsn, sql, _):
            environment(tmp, dsn)
            for case in CASES:
                trace = rows[case]
                query = quote(trace["request"]["query"])
                material = []
                for hit in trace["response"]["items"]:
                    doc = catalog[hit["material_id"]]
                    assert len(doc["body"]) <= 1024 and doc["title"] == hit["name"]
                    material.append(f"({quote(doc['key'])},{quote(doc['title']+' '+doc['body'])})")
                statement = f"""WITH q AS (SELECT aegis_search_words_v2({query}) AS terms),
                  docs(id,body) AS (VALUES {','.join(material)}),
                  matches AS (SELECT id,ARRAY(SELECT t FROM unnest(terms) t
                       WHERE t=ANY(aegis_search_words_v2(body))) AS matched,terms FROM docs CROSS JOIN q)
                  SELECT json_build_object('query_terms',(SELECT terms FROM q),
                    'documents',json_agg(json_build_object('id',id,'matched',matched,
                        'lexical',cardinality(matched)::float8/greatest(1,cardinality(terms))) ORDER BY id))
                  FROM matches"""
                actual = json.loads(sql(statement))
                expected = {catalog[i["material_id"]]["key"]: i["lexical"] for i in trace["response"]["items"]}
                assert all(abs(row["lexical"] - expected[row["id"]]) < 1e-12 for row in actual["documents"])
                report[case] = actual
            print(json.dumps({"postgres":sql("SHOW server_version"), "queries":report}, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
