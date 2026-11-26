#!/usr/bin/env python3
"""Independent small stress set for aliases, directories and rebuttal evidence."""
from __future__ import annotations
import hashlib, json, gzip, os, statistics, subprocess, tempfile, time
from datetime import datetime, timezone
from pathlib import Path
import sys

HERE=Path(__file__).resolve().parent
ROOT=HERE.parent
OUT=ROOT/"docs/verification/core-a1/blind/stress"
CORPUS=OUT/"corpus.json"
GOLD=OUT/"gold.json"
MANIFEST=OUT/"manifest.json"
sys.path.insert(0,str(HERE))
import acceptance
import core_a1_ablation as ablation
import core_a1_blind_eval as primary

def sha(raw): return hashlib.sha256(raw).hexdigest()

def fixture():
    current=("Atlas Sync Administration Handbook — Release 3.0\n"
      "Folder path: /manuals/shared/team-import/\n"
      "Product: Atlas Sync. Fixed edition: 3.0.\n"
      "Export cap: 128 records per package. This is the current supported limit.\n"
      "The earlier 40-record statement belongs only to edition 2.0 and is explicitly superseded.\n"
      "Directory note: shared imports are stored under /manuals/shared/team-import/.\n"
      "中文说明：3.0 版每个导出包最多包含 128 条记录。\n"
      "中文修订：此前 2.0 版的 40 条上限已被本版明确取代。\n")
    prior=("Atlas Sync Administration Handbook — Release 2.0\n"
      "Folder path: /manuals/shared/team-import/\n"
      "Product: Atlas Sync. Fixed edition: 2.0.\n"
      "Export cap: 40 records per package. This value applies to edition 2.0 only.\n"
      "Status: superseded by the 3.0 administration handbook.\n"
      "中文说明：2.0 版每个导出包最多包含 40 条记录。\n")
    docs=[
      {"source_id":"stress-current","project":"stress-alpha","name":"Atlas Sync Manual","directory":"/manuals/shared/team-import/current","family":"Atlas Sync","edition":"3.0","version":3,"active":True,"kind":"current","text":current},
      {"source_id":"stress-prior","project":"stress-alpha","name":"Atlas Sync Manual","directory":"/manuals/shared/team-import/archive","family":"Atlas Sync","edition":"2.0","version":2,"active":False,"kind":"historical","text":prior},
      {"source_id":"stress-copy-a","project":"stress-alpha","name":"Atlas Sync Manual","directory":"/manuals/shared/team-import/mirror-a","family":"Atlas Sync","edition":"3.0","version":3,"active":True,"kind":"duplicate-copy","text":current},
      {"source_id":"stress-copy-b","project":"stress-alpha","name":"Atlas Sync Manual","directory":"/manuals/shared/team-import/mirror-b","family":"Atlas Sync","edition":"3.0","version":3,"active":True,"kind":"duplicate-copy","text":current},
      {"source_id":"stress-foreign","project":"stress-beta","name":"Atlas Sync Manual","directory":"/manuals/shared/team-import","family":"Atlas Sync","edition":"3.0","version":3,"active":True,"kind":"foreign-decoy","text":current.replace("128 records","900 records")},
    ]
    def gold_range(source_id,phrase,version):
        d=next(x for x in docs if x["source_id"]==source_id)
        b=d["text"].encode("utf-8"); needle=phrase.encode("utf-8"); at=b.index(needle)
        start=b.rfind(b"\n",0,at)+1; end=b.find(b"\n",at)
        if end<0: end=len(b)
        return {"source_id":source_id,"version":version,"byte_ranges":[[start,end]],
                "accepted_bytes_sha256":[sha(b[start:end])]}
    questions=[
      {"qid":"stress-01-en","family":"Atlas Sync","split":"stress","language":"en","question":"In the Atlas Sync 3.0 handbook, what is the supported maximum number of records in one export package?","project":"stress-alpha","answerable":True,"gold":[gold_range("stress-current","Export cap",3)]},
      {"qid":"stress-02-zh","family":"Atlas Sync","split":"stress","language":"zh","question":"Atlas Sync 3.0 每个导出包最多支持多少条记录？旧版的 40 条限制还适用吗？","project":"stress-alpha","answerable":True,"gold":[gold_range("stress-current","Export cap",3),gold_range("stress-prior","Export cap",2)]},
      {"qid":"stress-03-en","family":"Atlas Sync","split":"stress","language":"en","question":"Which exact directory path does the Atlas Sync 3.0 handbook name for shared imports?","project":"stress-alpha","answerable":True,"gold":[gold_range("stress-current","Folder path",3)]},
      {"qid":"stress-04-en","family":"Atlas Sync","split":"stress","language":"en","question":"What export cap did the archived Atlas Sync edition 2.0 specify?","project":"stress-alpha","answerable":True,"gold":[gold_range("stress-prior","Export cap",2)]},
      {"qid":"stress-05-en","family":"Atlas Sync","split":"stress","language":"en","question":"Which customer-managed encryption key does Atlas Sync 3.0 use for export packages?","project":"stress-alpha","answerable":False,"gold":[]},
      {"qid":"stress-06-zh","family":"Atlas Sync","split":"stress","language":"zh","question":"Atlas Sync 3.0 是否默认把导出记录保存在新加坡区域？","project":"stress-alpha","answerable":False,"gold":[]},
    ]
    corpus={"documents":docs,"edges":[{"from":"stress-current@3","to":"stress-prior@2","kind":"supersedes","project":"stress-alpha"}]}
    return corpus,questions

def freeze():
    OUT.mkdir(parents=True,exist_ok=True)
    corpus,questions=fixture()
    cb=(json.dumps(corpus,ensure_ascii=False,sort_keys=True,indent=2)+"\n").encode("utf-8")
    gb=(json.dumps(questions,ensure_ascii=False,sort_keys=True,indent=2)+"\n").encode("utf-8")
    CORPUS.write_bytes(cb); GOLD.write_bytes(gb)
    canonical_c=(json.dumps(corpus,ensure_ascii=False,sort_keys=True,separators=(",",":"))+"\n").encode("utf-8")
    canonical_g=(json.dumps(questions,ensure_ascii=False,sort_keys=True,separators=(",",":"))+"\n").encode("utf-8")
    manifest={"schema":1,"dataset":"CORE-A1-BLIND-STRESS-1","independent_of":"CORE-A1-BLIND-1",
      "authoring":"small self-authored fictional manuals; automated gold, no human sign-off",
      "corpus_file":CORPUS.name,"corpus_file_sha256":sha(cb),"gold_file":GOLD.name,"gold_file_sha256":sha(gb),
      "corpus_sha256":sha(canonical_c),"gold_sha256":sha(canonical_g),"families":1,
      "answerable_questions":4,"unanswerable_questions":2,"question_count":6,
      "coverage":["identical current-version material aliases and G1/G2 source pagination","directory paths included in source text",
       "explicit v3-v2 contradictory values with a fixed supersedes edge","edition-pinned older-version question",
       "separate-project same-title decoy","unanswerable and permission/cross-project probes"],
      "denominator":"This six-question stress set is reported separately; it is not pooled with the 165-question primary set.",
      "gold_contract":"Canonical source/version plus half-open UTF-8 byte ranges and SHA-256 of each acceptable line.",
      "no_evaluation_performed":True}
    MANIFEST.write_text(json.dumps(manifest,ensure_ascii=False,indent=2)+"\n",encoding="utf-8")
    return manifest

def load():
    m=json.loads(MANIFEST.read_text(encoding="utf-8")); cb=CORPUS.read_bytes(); gb=GOLD.read_bytes()
    if sha(cb)!=m["corpus_file_sha256"] or sha(gb)!=m["gold_file_sha256"]: raise RuntimeError("stress file hash mismatch")
    c=json.loads(cb.decode("utf-8")); q=json.loads(gb.decode("utf-8"))
    cc=(json.dumps(c,ensure_ascii=False,sort_keys=True,separators=(",",":"))+"\n").encode()
    gg=(json.dumps(q,ensure_ascii=False,sort_keys=True,separators=(",",":"))+"\n").encode()
    if sha(cc)!=m["corpus_sha256"] or sha(gg)!=m["gold_sha256"]: raise RuntimeError("stress canonical digest mismatch")
    return m,{"blind":{"corpus":c,"questions":q}}

def load_stress(sql,owner,base,docs,edges):
    pid=ablation.api(base,owner,"POST","",{"name":"core-a1-blind-stress-alpha"})["id"]
    beta=ablation.api(base,owner,"POST","",{"name":"core-a1-blind-stress-beta"})["id"]
    by_gold={}; idmap={}; db_ids={}; source_by_id={}
    src_to_id={d["source_id"]:str(i+1) for i,d in enumerate(docs)}
    normalized=[]
    for d in docs:
        nd={**d,"id":src_to_id[d["source_id"]],"body":d["text"],"project":"alpha" if d["project"]=="stress-alpha" else "beta"}
        normalized.append(nd)
        source_by_id[d["source_id"]]=nd
    by_gold={f"{d['id']}@{d['version']}":d for d in normalized if d["project"]=="alpha"}
    for d in normalized:
        project=pid if d["project"]=="alpha" else beta
        material=int(sql(f"INSERT INTO materials(project_id,name,body) VALUES({int(project)},{ablation.legacy.quote(d['name'])},{ablation.legacy.quote(d['body'])}) RETURNING id").splitlines()[0])
        db_ids[d["source_id"]]=material
        idmap[f"material:{material}"]={"gold_ref":f"{d['id']}@{d['version']}"}
    for edge in edges:
        node_ids=[]
        for source_ref,role in ((edge["from"],"current"),(edge["to"],"prior")):
            source_id,version=source_ref.rsplit("@",1)
            d=source_by_id[source_id]
            if int(version)!=int(d["version"]): raise RuntimeError("stress graph edge version does not map to frozen source edition")
            ref=f"{d['id']}@{d['version']}"
            mid=db_ids[d["source_id"]]
            aid=int(sql(f"INSERT INTO artifacts(project_id,material_id,name,latest_version) VALUES({int(pid)},{mid},{ablation.legacy.quote(role)},1) RETURNING id").splitlines()[0])
            raw=d["body"].encode()
            sql(f"INSERT INTO artifact_versions(project_id,artifact_id,version,filename,content,sha256) VALUES({int(pid)},{aid},1,'stress.txt',decode('{raw.hex()}','hex'),decode('{sha(raw)}','hex'))")
            nid=int(sql(f"INSERT INTO graph_nodes(project_id,graph,kind,node_key) VALUES({int(pid)},'asset','document',{ablation.legacy.quote(ref)}) RETURNING id").splitlines()[0])
            sql(f"INSERT INTO graph_node_versions(project_id,node_id,version,graph,label,artifact_id,artifact_version) VALUES({int(pid)},{nid},1,'asset',{ablation.legacy.quote(role)},{aid},1)")
            idmap[f"asset:{nid}"]={"gold_ref":ref}
            node_ids.append(nid)
        sql(f"INSERT INTO graph_edges(project_id,graph,from_node_id,from_version,to_node_id,to_version,kind) VALUES({int(pid)},'asset',{node_ids[0]},1,{node_ids[1]},1,'documents')")
    return str(pid),str(beta),idmap,by_gold,source_by_id,db_ids

def main(out_path,freeze_sha):
    manifest,data=load(); docs,edges,questions,_=primary.normalize(data)
    raw_docs=data["blind"]["corpus"]["documents"]
    raw_edges=data["blind"]["corpus"]["edges"]
    out_path=Path(out_path); out_path.parent.mkdir(parents=True,exist_ok=True)
    report={"schema":"core-a1-blind-stress-http-v1","dataset":manifest["dataset"],
      "production_freeze_sha":freeze_sha,"created_at_utc":datetime.now(timezone.utc).isoformat(),
      "question_order":[q["qid"] for q in questions],"separate_denominator":True,
      "fixtures_identical_across_policies":True,"policies":{"1":"G0","2":"G1","3":"G2"},
      "denials":[],"samples":[]}
    with tempfile.TemporaryDirectory(prefix="aegis-core-a1-blind-stress-",dir="/tmp") as td:
      tmp=Path(td)
      with acceptance.database(tmp) as (dsn,sql,_):
        report["postgres"]=sql("SHOW server_version")
        host=dsn.split("host=",1)[1].split()[0]
        owner,outsider="core-a1-blind-stress-owner","core-a1-blind-stress-outsider"
        identities=tmp/"identities.json"; identities.write_text(json.dumps({"owner":sha(owner.encode()),"outsider":sha(outsider.encode())}),encoding="utf-8")
        env=dict(os.environ,AEGIS_DSN=dsn,AEGIS_ADDR="127.0.0.1:0",AEGIS_IDENTITIES=str(identities),AEGIS_WORKERS="0",PGHOST=host,PGUSER="fixture",PGDATABASE="postgres",PGPORT="5432")
        binary=tmp/"aegis"; acceptance.run(["go","build","-o",binary,"./cmd/aegis"],cwd=ROOT,env=env); acceptance.run([binary,"init"],cwd=ROOT,env=env)
        with ablation.service(binary,env) as (base,app_pid):
          rec=primary.Recorder(base,{"owner":owner,"outsider":outsider})
          project,beta,idmap,docs_by_ref,docs_by_source,db_ids=load_stress(sql,owner,base,raw_docs,raw_edges)
          report["fixture"]={"project":project,"materials":len(docs),"aliases":3,"beta_project":beta}
          beta_ref={"kind":"material","id":str(db_ids["stress-foreign"]),"sha256":sha(docs_by_source["stress-foreign"]["body"].encode())}
          den=rec.request("owner","POST",f"/{project}/context-snapshots",{"contract_version":1,"request_key":"stress-cross-project","query":"Atlas Sync 3.0 export","source_refs":[beta_ref],"purpose":"material_qa","retrieval_policy_version":1,"model_profile_ref":{"key":"mock-doc","version":1}},expected=(404,))
          report["denials"].append({"kind":"cross-project-source-reference","expected":404,"passed":den["status"]==404,"http":den})
          denied=rec.request("outsider","GET",f"/{project}",expected=(403,))
          report["denials"].append({"kind":"unauthorized-project-read","expected":403,"passed":denied["status"]==403,"http":denied})
          samples=[]
          for policy in (1,2,3):
            started=time.perf_counter(); rows,_=primary.sample_policy(rec,project,policy,questions,idmap,docs_by_ref,docs_by_source); elapsed=time.perf_counter()-started
            for row in rows:
              row["separate_stress_denominator"]=manifest["dataset"]
              if row["answerable"]:
                req=set(row["required"]); top= row.get("ranked",[])[:5]
                toprefs={ref for c in top for ref in c.get("candidate_alias_refs_validated",[])}
                selrefs=set(row.get("selected_refs_validated",[]))
                row["recall_at_5"]=len(req&toprefs)/len(req)
                row["candidate_recall_at_5"]=row["recall_at_5"]
                row["selected_recall"]=len(req&selrefs)/len(req)
                row["precision_at_5"]=sum(bool(req&set(c.get("candidate_alias_refs_validated",[]))) for c in top)/5
            report.setdefault("policy_wall_seconds",{})[str(policy)]=elapsed
            report.setdefault("policy_summary",[]).append({"policy":policy,"samples":len(rows),"wall_seconds":elapsed,
              "recall_at_5_macro":statistics.mean(x["recall_at_5"] for x in rows if x["answerable"]) if any(x["answerable"] for x in rows) else None,
              "alias_pages":sum(x.get("alias_pages",0) for x in rows),
              "duplicate_groups":sum(x.get("duplicate_group_count",0) for x in rows),
              "stale_selected_questions":sum(x.get("stale_or_refuting_selected",False) for x in rows),
              "unanswerable_false_evidence":sum(x.get("noanswer_false_evidence",False) for x in rows)})
            samples.extend(rows)
            # Persist a restart-safe checkpoint immediately after each policy.
            checkpoint={**report,"samples":samples,"status":"running"}
            (OUT/"live-http-checkpoint.json.gz").write_bytes(gzip.compress((json.dumps(checkpoint,ensure_ascii=False,separators=(",",":"))+"\n").encode(),mtime=0))
          report["samples"]=samples
          first=next((x for x in samples if x.get("snapshot_id") or (x.get("receipt") or {}).get("id")),None)
          if first:
            snap_id=first.get("snapshot_id") or first["receipt"]["id"]
            cross=rec.request("owner","GET",f"/{beta}/context-snapshots/{snap_id}",expected=(404,))
            report["denials"].append({"kind":"cross-project-snapshot-read","expected":404,"passed":cross["status"]==404,"http":cross})
          else:
            report["denials"].append({"kind":"cross-project-snapshot-read","expected":404,"passed":False,"failure":"no successful snapshot was available for the cross-project read check"})
          report["denial_failures"]=sum(not x["passed"] for x in report["denials"])
          report["failed_samples"]=sum(x.get("status")=="failed" for x in samples)
          report["status"]="measured_with_failures" if report["failed_samples"] or report["denial_failures"] else "measured"
    raw_path=out_path.with_suffix(".json.gz"); raw=gzip.compress((json.dumps(report,ensure_ascii=False,separators=(",",":"))+"\n").encode(),mtime=0); raw_path.write_bytes(raw)
    report_summary={k:v for k,v in report.items() if k!="samples"}
    report_summary.update({"raw_file":raw_path.name,"raw_sha256":sha(raw),"fixture_sha256":manifest["corpus_file_sha256"],"gold_sha256":manifest["gold_file_sha256"]})
    out_path.write_text(json.dumps(report_summary,ensure_ascii=False,indent=2)+"\n",encoding="utf-8")
    sample_dir=out_path.parent/(out_path.stem+"-samples"); sample_dir.mkdir(parents=True,exist_ok=True)
    index=[]
    for s in samples:
      qid=s.get("query_id",s.get("qid","unknown"))
      fn=f"p{s['policy']}-{qid}.json.gz"; b=gzip.compress((json.dumps(s,ensure_ascii=False,separators=(",",":"))+"\n").encode(),mtime=0); (sample_dir/fn).write_bytes(b); index.append({"policy":s["policy"],"qid":qid,"file":fn,"sha256":sha(b)})
    (sample_dir/"index.json").write_text(json.dumps({"dataset":manifest["dataset"],"samples":index},ensure_ascii=False,indent=2)+"\n",encoding="utf-8")
    print(json.dumps({"summary":str(out_path),"raw":str(raw_path),"samples":len(samples),"policies":report["policy_summary"]},ensure_ascii=False))

def export_existing_samples(raw_path, sample_dir):
    report=json.loads(gzip.decompress(Path(raw_path).read_bytes()).decode("utf-8"))
    sample_dir=Path(sample_dir); sample_dir.mkdir(parents=True,exist_ok=True); index=[]
    for s in report["samples"]:
      qid=s.get("query_id",s.get("qid","unknown")); fn=f"p{s['policy']}-{qid}.json.gz"
      packed=gzip.compress((json.dumps(s,ensure_ascii=False,separators=(",",":"))+"\n").encode(),mtime=0)
      (sample_dir/fn).write_bytes(packed); index.append({"policy":s["policy"],"qid":qid,"file":fn,"sha256":sha(packed)})
    (sample_dir/"index.json").write_text(json.dumps({"dataset":report["dataset"],"samples":index},ensure_ascii=False,indent=2)+"\n",encoding="utf-8")
    print(json.dumps({"sample_directory":str(sample_dir),"samples":len(index)},ensure_ascii=False))

def rescore_stress(raw_path, summary_path):
    manifest=json.loads(MANIFEST.read_text(encoding="utf-8"))
    corpus=json.loads(CORPUS.read_text(encoding="utf-8")); questions=json.loads(GOLD.read_text(encoding="utf-8"))
    docs=corpus["documents"]; ids={d["source_id"]:str(i+1) for i,d in enumerate(docs)}
    by_source={d["source_id"]:d for d in docs}; q_by_id={q["qid"]:q for q in questions}
    original=json.loads(gzip.decompress(Path(raw_path).read_bytes()).decode("utf-8")); samples=[]
    for old in original["samples"]:
      q=q_by_id[old["qid"]]; required={f"{ids[g['source_id']]}@{g['version']}" for g in q["gold"]}
      candidates=[]; source_n=source_ok=range_n=range_ok=range_bad=0
      exact_c=full_c=overlap_c=0; exact_s=set(); full_s=set(); partial_s=set()
      for c in old.get("ranked",[]):
        content=c.get("content"); start,end=c.get("range") or [None,None]
        claims=content is not None and start is not None and end is not None
        aliases=[]
        for a in c.get("aliases",[]):
          d=by_source.get(a.get("source_id"))
          if not d: continue
          body=d["text"].encode("utf-8"); digest_ok=sha(body)==c.get("original_sha256")
          range_ok_one=bool(claims and digest_ok and 0<=int(start)<=int(end)<=len(body) and body[int(start):int(end)]==content.encode("utf-8"))
          source_n+=1; source_ok+=int(digest_ok)
          if claims: range_n+=1; range_ok+=int(range_ok_one); range_bad+=int(not range_ok_one)
          exact=full=overlap=False
          for g in q["gold"]:
            if g["source_id"]!=d["source_id"] or g["version"]!=d["version"] or not claims or not digest_ok: continue
            for (ga,gb),expected in zip(g["byte_ranges"],g["accepted_bytes_sha256"]):
              exact |= int(start)==ga and int(end)==gb and sha(body[ga:gb])==expected
              full |= int(start)<=ga and int(end)>=gb and sha(body[ga:gb])==expected
              overlap |= max(int(start),ga)<min(int(end),gb) and sha(body[ga:gb])==expected
          exact_c+=int(exact); full_c+=int(full); overlap_c+=int(overlap)
          if content is not None:
            canonical_ref=f"{ids[d['source_id']]}@{d['version']}"
            if exact: exact_s.add(canonical_ref)
            if full: full_s.add(canonical_ref)
            if overlap and not full: partial_s.add(canonical_ref)
          aliases.append({"ref":a["ref"],"source_id":d["source_id"],"edition_version":d["version"],
                          "source_hash_valid":digest_ok,"range_valid":range_ok_one,
                          "gold_exact_interval":bool(exact),"gold_full_interval_coverage":bool(full),
                          "gold_partial_interval_overlap":bool(overlap and not full)})
        candidates.append({**c,"aliases":aliases,"range_claimed":claims,
                           "graph_pin_version":c.get("source_ref",{}).get("version") if c.get("source_ref",{}).get("kind")=="asset" else None})
      top=candidates[:5]; cand5={a["ref"] for c in top for a in c["aliases"] if a["source_hash_valid"]}
      allcand={a["ref"] for c in candidates for a in c["aliases"] if a["source_hash_valid"]}
      selected=[c for c in candidates if c.get("content") is not None]
      selected_refs={a["ref"] for c in selected for a in c["aliases"] if a["source_hash_valid"] and a["range_valid"]}
      group_hits=sum(bool(required & {a["ref"] for a in c["aliases"] if a["source_hash_valid"]}) for c in top)
      budget_ids={a["ref"] for c in candidates if c.get("omission_reason") and "budget" in c["omission_reason"].lower() for a in c["aliases"] if a["source_hash_valid"]}
      stale_c=any(by_source.get(a["source_id"],{}).get("kind")=="historical" for c in candidates for a in c["aliases"])
      stale_s=any(by_source.get(a["source_id"],{}).get("kind")=="historical" for c in selected for a in c["aliases"])
      alias_groups=[c for c in candidates if c.get("group_size",1)>1]
      alias_complete=sum(c.get("returned_alias_count",len(c.get("aliases",[])))==c.get("group_size") and
                         len(c.get("aliases",[]))==c.get("group_size") and all(a["source_hash_valid"] for a in c.get("aliases",[])) for c in alias_groups)
      row={**old,"ranked":candidates,"required":sorted(required),
        "recall_at_5":len(required&cand5)/len(required) if required else None,
        "selected_recall":len(required&selected_refs)/len(required) if required else None,
        "precision_at_5":group_hits/5 if required else None,
        "required_omitted_from_selected":len(required-selected_refs),
        "retrieval_miss_units":len(required-allcand),"budget_omitted_units":len(required&budget_ids),
        "other_unselected_units":len(((required&allcand)-selected_refs)-budget_ids),
        "source_hash_claims":source_n,"source_hash_correct":source_ok,
        "range_claims":range_n,"range_correct":range_ok,"range_mismatches":range_bad,
        "gold_exact_interval_candidate_count":exact_c,"gold_full_interval_candidate_count":full_c,
        "gold_overlap_interval_candidate_count":overlap_c,
        "selected_gold_exact_interval_count":len(exact_s),"selected_gold_full_interval_count":len(full_s),
        "selected_gold_partial_interval_count":len(partial_s),
        "stale_candidate":stale_c,"stale_selected":stale_s,
        "noanswer_false_evidence":not q["answerable"] and bool(selected),
        "noanswer_empty_result":not q["answerable"] and not selected,
        "alias_group_count":len(alias_groups),"alias_members_returned":sum(c.get("returned_alias_count",0) for c in alias_groups),
        "alias_members_expected":sum(c.get("group_size",0) for c in alias_groups),
        "alias_page_integrity_groups":alias_complete,
        "logical_gold_versions":sorted({x["version"] for x in q["gold"]}),
        "graph_pin_versions":sorted({c["graph_pin_version"] for c in candidates if c["graph_pin_version"] is not None})}
      samples.append(row)
    corrected={**original,"samples":samples,"scoring_pass":"offline stress-v1 from preserved HTTP traces"}
    summary_path=Path(summary_path); raw_out=summary_path.with_suffix(".json.gz")
    raw_bytes=gzip.compress((json.dumps(corrected,ensure_ascii=False,separators=(",",":"))+"\n").encode(),mtime=0); raw_out.write_bytes(raw_bytes)
    summary={"schema":"core-a1-blind-stress-rescored-v1","status":original.get("status"),"dataset":manifest["dataset"],
      "production_freeze_sha":original["production_freeze_sha"],"fixture_sha256":manifest["corpus_file_sha256"],
      "gold_sha256":manifest["gold_file_sha256"],"source_raw_http_file":Path(raw_path).name,
      "source_raw_http_sha256":sha(Path(raw_path).read_bytes()),"rescored_raw_file":raw_out.name,"rescored_raw_sha256":sha(raw_bytes),
      "separate_denominator":True,"denials":original["denials"],"policy_summary":[]}
    for p in (1,2,3):
      g=[x for x in samples if x["policy"]==p]; ans=[x for x in g if x["answerable"]]; no=[x for x in g if not x["answerable"]]
      lat=[x["post_and_read_ms"] for x in g if x.get("post_and_read_ms") is not None]
      wc=ablation.pct(lat,.99)
      summary["policy_summary"].append({"policy":p,"sample_count":len(g),"failed_count":sum(x.get("status")=="failed" for x in g),
        "answerable_questions":len(ans),"required_units":sum(len(x["required"]) for x in ans),
        "recall_at_5_macro":statistics.mean(x["recall_at_5"] for x in ans) if ans else None,
        "recall_at_5_unit_weighted":sum(len(set(x["required"]) & {a["ref"] for c in x["ranked"][:5] for a in c["aliases"] if a["source_hash_valid"]}) for x in ans)/max(1,sum(len(x["required"]) for x in ans)),
        "selected_recall_macro":statistics.mean(x["selected_recall"] for x in ans) if ans else None,
        "precision_at_5_macro":statistics.mean(x["precision_at_5"] for x in ans) if ans else None,
        "required_omitted_from_selected":sum(x["required_omitted_from_selected"] for x in ans),
        "source_hash_integrity":sum(x["source_hash_correct"] for x in g)/sum(x["source_hash_claims"] for x in g) if sum(x["source_hash_claims"] for x in g) else None,
        "range_integrity":sum(x["range_correct"] for x in g)/sum(x["range_claims"] for x in g) if sum(x["range_claims"] for x in g) else None,
        "range_claim_count":sum(x["range_claims"] for x in g),"range_mismatches":sum(x["range_mismatches"] for x in g),
        "selected_gold_exact_interval_units":sum(x["selected_gold_exact_interval_count"] for x in ans),
        "selected_gold_full_interval_units":sum(x["selected_gold_full_interval_count"] for x in ans),
        "selected_gold_partial_interval_units":sum(x["selected_gold_partial_interval_count"] for x in ans),
        "stale_candidate_questions":sum(x["stale_candidate"] for x in ans),"stale_selected_questions":sum(x["stale_selected"] for x in ans),
        "unanswerable_empty_rate":statistics.mean(x["noanswer_empty_result"] for x in no) if no else None,
        "unanswerable_false_evidence":sum(x["noanswer_false_evidence"] for x in no),
        "alias_groups":sum(x["alias_group_count"] for x in g),"alias_page_integrity_groups":sum(x["alias_page_integrity_groups"] for x in g),
        "alias_members_returned":sum(x["alias_members_returned"] for x in g),"alias_members_expected":sum(x["alias_members_expected"] for x in g),
        "p50_post_read_ms":ablation.pct(lat,.5),"p95_post_read_ms":ablation.pct(lat,.95),"p99_post_read_ms":wc,
        "throughput_qps":len(g)/original["policy_wall_seconds"][str(p)] if original["policy_wall_seconds"][str(p)] else None})
    summary_path.write_text(json.dumps(summary,ensure_ascii=False,indent=2)+"\n",encoding="utf-8")
    print(json.dumps({"summary":str(summary_path),"raw":str(raw_out),"policy_summary":summary["policy_summary"]},ensure_ascii=False))

if __name__=="__main__":
  import argparse
  ap=argparse.ArgumentParser(); ap.add_argument("--prepare-only",action="store_true"); ap.add_argument("--rescore-raw"); ap.add_argument("--rescore-summary"); ap.add_argument("--export-existing-raw"); ap.add_argument("--export-samples-to"); ap.add_argument("--out",default=str(OUT/"live-http-summary.json")); ap.add_argument("--production-freeze-sha")
  a=ap.parse_args()
  if a.prepare_only: print(json.dumps(freeze(),ensure_ascii=False))
  elif a.rescore_raw:
    if not a.rescore_summary: raise SystemExit("--rescore-summary is required with --rescore-raw")
    rescore_stress(a.rescore_raw,a.rescore_summary)
  elif a.export_existing_raw:
    if not a.export_samples_to: raise SystemExit("--export-samples-to is required with --export-existing-raw")
    export_existing_samples(a.export_existing_raw,a.export_samples_to)
  else:
    if not a.production_freeze_sha: raise SystemExit("--production-freeze-sha is required")
    current=subprocess.run(["git","rev-parse","HEAD"],cwd=ROOT,text=True,capture_output=True,check=True).stdout.strip()
    if current!=a.production_freeze_sha: raise SystemExit("production freeze SHA does not match current HEAD")
    main(a.out,a.production_freeze_sha)
