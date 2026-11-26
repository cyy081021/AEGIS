"""Replay disclosed manual questions and isolate G2 lexical gates on counterexamples."""
import gzip
import json
import tempfile
from pathlib import Path

import core_a1_blind_eval as old
from acceptance import ROOT
from context_core_a_resources import private_database, build_environment, tracked_service

OUT = ROOT / "docs/verification/core-a2/history"


def controls(rec, base, token):
    import core_a1_ablation as net
    cases = [
        ("strict_off", "marble sidebar layout preferences", [
            ("Guide", "marble sidebar layout\nThe settings persist across restarts.")]),
        ("strict_on", "marble sidebar layout preferences", [
            ("Guide", "marble sidebar layout\nThe settings persist across restarts."),
            ("Index", "marble sidebar layout preferences\nDirectory heading only.")]),
        ("without_number", "Give examples of document export formats", [
            ("Guide", "Document export formats\nUse text, JSON or CSV for interchange.")]),
        ("ordinary_number", "Give 3 examples of document export formats", [
            ("Guide", "Document export formats\nUse text, JSON or CSV for interchange.")]),
        ("explicit_edition", "cedar version 2.0 export format", [
            ("Old guide", "Cedar version 1.0\nDocument export format is plain text."),
            ("New guide", "Cedar version 2.0\nDocument export format is JSON.")]),
    ]
    results = []
    for label, query, docs in cases:
        project = net.api(base, token, "POST", "", {"name": label})["id"]
        ids = {str(net.api(base, token, "POST", f"/{project}/materials", {"name":title,"body":body})["id"]):title
               for title, body in docs}
        for policy in (3,4,5):
            result = old.request_snapshot(rec, project, policy, {"question":query}, 1)
            assert "error" not in result, result
            results.append(dict(case=label, policy=policy, query=query, sources=[
                ids[str(item["source_ref"]["id"])] for item in result["items"]], http=result["traces"]))
    return results


def main():
    OUT.mkdir(parents=True,exist_ok=True)
    _, fixture = old.load_frozen()
    docs, edges, questions, _ = old.normalize(fixture)
    with tempfile.TemporaryDirectory(dir="/tmp") as folder, private_database(Path(folder)) as (dsn,sql,*_):
        binary, env, tokens = build_environment(Path(folder), dsn)
        with tracked_service(binary,env) as (base,_):
            rec = old.Recorder(base,tokens)
            project, _, idmap, by_ref, _ = old.load_primary(sql,tokens["owner"],base,docs,edges)
            runs = []
            for policy in (3,4,5):
                rows, _ = old.sample_policy(rec, project, policy, questions, idmap, by_ref, {d["source_id"]:d for d in docs})
                assert all(r["status"]=="ok" for r in rows)
                runs.extend(rows)
            controls_raw = controls(rec, base, tokens["owner"])
    result = {}
    for policy in (3,4,5):
        group = [r for r in runs if r["policy"]==policy]
        data = {}
        for lang in ("en","zh","all"):
            subset = [r for r in group if r["answerable"] and (lang=="all" or r["language"]==lang)]
            data[lang] = {"units":len(subset),"omitted":sum(r["required_omitted"] for r in subset),
                          "recall_at_5":sum(r["candidate_recall_at_5"] for r in subset)/len(subset),
                          "stale_selected":sum(r["stale_or_refuting_selected"] for r in subset)}
        result[policy] = dict(coverage=data, noanswer_false=sum(bool(r["noanswer_false_evidence"]) for r in group),
            noanswer=sum(not r["answerable"] for r in group), leaks=sum(r["project_leaks"] for r in group),
            budget_violations=sum(r["budget_violation"] for r in group))
    assert result[3]["coverage"]["zh"]["omitted"] == 50 and result[3]["coverage"]["en"]["omitted"] == 1
    known = {(r["case"],r["policy"]):r["sources"] for r in controls_raw}
    assert known["strict_off",3]==["Guide"] and known["strict_on",3]==["Index"]
    assert known["without_number",3]==["Guide"] and known["ordinary_number",3]==[] and known["explicit_edition",3]==["New guide"]
    output = dict(coverage=result, controlled_cases=[{k:v for k,v in r.items() if k!="http"} for r in controls_raw])
    (OUT/"summary.json").write_text(json.dumps(output,ensure_ascii=False,indent=2)+"\n")
    (OUT/"http.json.gz").write_bytes(gzip.compress(json.dumps(dict(rows=runs,controls=controls_raw),ensure_ascii=False).encode(),mtime=0))
    print(json.dumps(output,ensure_ascii=False))

if __name__=="__main__":
    main()
