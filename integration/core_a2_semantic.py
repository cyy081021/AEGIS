"""Local CPU-only G5 and G6 evaluation on frozen, synthetic project exports."""
import argparse
import collections
import gzip
import hashlib
import json
import os
import platform
import time
from pathlib import Path

import numpy as np
import onnxruntime as ort
import tokenizers

ROOT = Path(__file__).resolve().parents[1]
EVIDENCE = ROOT / "docs/verification"
MODEL = {"model_quint8_avx2.onnx": "98a01d88b7de996cdea58c32ca71208c09968d143798814b2ea09d3439dc334f",
         "tokenizer.json": "2c3387be76557bd40970cec13153b3bbf80407865484b209e655e5e4729076b8"}
REVISION = "e8f8c211226b894fcb81acc59f3b34ba3efd5f42"


def digest(data):
    return hashlib.sha256(data).hexdigest()


def read_dataset(key, blind_dir):
    if key == "historical":
        base = EVIDENCE / "core-a1/blind"
        manifest = json.loads((base / "manifest.json").read_bytes())
        raw = (base / manifest["fixture_file"]).read_bytes()
        assert digest(raw) == manifest["fixture_file_sha256"]
        return json.loads(raw)["blind"]
    base = blind_dir
    manifest = json.loads((base / "manifest.json").read_bytes())["blind"]
    data = {}
    for name, field in (("corpus","corpus"), ("questions","gold")):
        raw = (base / manifest[field+"_file"]).read_bytes()
        assert digest(raw) == manifest[field+"_file_sha256"]
        data[name] = json.loads(raw)
    return data


class Encoder:
    def __init__(self, folder):
        for name, expected in MODEL.items():
            assert digest((folder / name).read_bytes()) == expected, name
        self.tokenizer = tokenizers.Tokenizer.from_file(str(folder / "tokenizer.json"))
        self.tokenizer.enable_truncation(128, stride=32)
        self.tokenizer.enable_padding(pad_id=1, pad_token="<pad>")
        options = ort.SessionOptions()
        options.intra_op_num_threads = 2
        options.inter_op_num_threads = 1
        options.enable_profiling = False
        self.session = ort.InferenceSession(str(folder / "model_quint8_avx2.onnx"),
            sess_options=options, providers=["CPUExecutionProvider"])

    def encode(self, text):
        first = self.tokenizer.encode(text)
        windows = [first, *first.overflowing]
        result = []
        for win in windows:
            batch = {name:np.asarray([values],dtype=np.int64) for name,values in
                     (("input_ids",win.ids),("attention_mask",win.attention_mask),("token_type_ids",win.type_ids))}
            mask = batch["attention_mask"][0].astype(np.float32)
            hidden = self.session.run(["last_hidden_state"],batch)[0][0]
            # Mean pooling per model card and L2 normalization for cosine ranking.
            pooled = (hidden*mask[:,None]).sum(axis=0)/mask.sum()
            offsets = [(a,b) for a,b in win.offsets if b>a]
            result.append((pooled/max(float(np.linalg.norm(pooled)),1e-12),
                           (offsets[0][0],offsets[-1][1]) if offsets else (0,0)))
        return result


def lexical_hits(raw):
    rows = json.loads(gzip.decompress(raw))
    return {r["qid"]:r for r in rows.get("rows",rows.get("samples",[])) if r["policy"]==5}


def raw_ranks(row, documents):
    # Only actual GETs for the snapshot item list, never scorer-only identities.
    ranks = {}
    for t in row["http"]:
        if t["method"]=="GET" and "/items?" in t["path"] and "/sources" not in t["path"]:
            for i in t["response"]["items"]:
                sha = i["original_sha256"]
                assert sha in documents, "foreign or unmappable lexical candidate"
                ranks.setdefault(sha,i["rank"])
    return ranks


def rank(project, encoded_query, lex):
    results = []
    for doc, windows in project:
        similarity, best_span = max((float(np.dot(qv,dv)),span) for qv,_ in encoded_query for dv,span in windows)
        lexical_rank = lex.get(doc["digest"])
        lexical = 0 if lexical_rank is None else 1/(1+0.2*(lexical_rank-1))
        results.append(dict(source_id=doc["source_id"],version=doc["version"],digest=doc["digest"],
                            cosine=similarity, lexical_rank=lexical_rank, best_span=best_span,
                            hybrid=0.75*similarity+0.25*lexical))
    return results


def select(scores, docs, query, label):
    metric, threshold = ("cosine",0.48) if label=="G5" else ("hybrid",0.52)
    ordered = sorted(scores,key=lambda r:(-r[metric],r["source_id"],r["version"]))
    if not ordered:
        return [], len("AEGIS benign archive context v1\n"+query)
    cutoff = max(threshold,0.8*ordered[0][metric])
    used = len("AEGIS benign archive context v1\n"+query)
    selected = []
    for row in ordered[:20]:
        if row[metric]<cutoff:
            break
        doc = docs[row["digest"]]
        start = row["best_span"][0]
        remaining = max(0,8192-1024-256-used-1)
        text = doc["text"][start:start+remaining].encode()[:32768].decode(errors="ignore")
        byte_start = len(doc["text"][:start].encode())
        if text:
            used += 1+len(text)
        selected.append(dict(source_id=row["source_id"],version=row["version"],sha256=row["digest"],
            rank=len(selected)+1,score=row[metric],bytes=[byte_start,byte_start+len(text.encode())],
            excerpt_sha256=digest(text.encode()), selected=bool(text)))
    assert used+1024+256<=8192
    return selected,used


def score(q, candidates, docs):
    gold={(g["source_id"],g["version"]):g for g in q["gold"]}
    source=lambda c:(c["source_id"],c["version"])
    ranked={source(c) for c in candidates[:5]}
    chosen=[c for c in candidates if c["selected"]]
    contained=set()
    for c in chosen:
        doc=docs[c["sha256"]]
        assert doc["project"]==q["project"] and source(c)==(doc["source_id"],doc["version"])
        start,end=c["bytes"]
        assert digest(doc["text"].encode()[start:end])==c["excerpt_sha256"]
        if source(c) in gold and any(start<=a<b<=end for a,b in gold[source(c)]["byte_ranges"]):
            contained.add(source(c))
    return dict(units=len(gold),rank5_hits=len(gold.keys() & ranked),candidate_hits=len(gold.keys() & {source(c) for c in candidates}),
                selected_hits=len(gold.keys() & {source(c) for c in chosen}),span_hits=len(contained),
                noanswer_false=int(not gold and bool(chosen)),old_selected=int(bool(gold) and any(
                    docs[c["sha256"]].get("active") is False and source(c) not in gold for c in chosen)))


def summarize(rows):
    summary={}
    for label in ("G5","G6"):
        groups=collections.defaultdict(list)
        for row in rows:
            if row["policy"]!=label:
                continue
            for key in {"all","lang:"+row["language"],"direction:"+row["direction"]}:
                groups[key].append(row["metrics"])
        slices={}
        for key,group in groups.items():
            totals=collections.Counter()
            for g in group:
                totals.update(g)
            units=totals["units"]
            ans=sum(g["units"]>0 for g in group)
            slices[key]={**totals,"questions":len(group),"answerable":ans,"unanswerable":len(group)-ans,
                         "omitted":units-totals["selected_hits"],
                         "recall_at_5":totals["rank5_hits"]/units if units else None,
                         "precision_at_5":totals["rank5_hits"]/(5*ans) if ans else None}
        summary[label]=slices
    return summary


def main():
    parser=argparse.ArgumentParser()
    parser.add_argument("--model-dir",type=Path,required=True)
    parser.add_argument("--dataset",choices=["historical","blind"],required=True)
    parser.add_argument("--lexical-http",type=Path,required=True)
    parser.add_argument("--blind-dir",type=Path,default=EVIDENCE/"core-a2/blind/b2")
    parser.add_argument("--out-dir",type=Path)
    args=parser.parse_args()
    os.environ["TOKENIZERS_PARALLELISM"]="false"
    dataset=read_dataset(args.dataset, args.blind_dir)
    raw=args.lexical_http.read_bytes()
    lexical=lexical_hits(raw)
    start=time.perf_counter()
    encoder=Encoder(args.model_dir)
    load_seconds=time.perf_counter()-start
    encoded=collections.defaultdict(list)
    projects=collections.defaultdict(dict)
    # Synthetic fixture inputs only. Partition before indexing; score one authorized project at a time.
    allowed={q["project"] for q in dataset["questions"]}
    start=time.perf_counter()
    for d in dataset["corpus"]["documents"]:
        if d["project"] not in allowed:
            continue
        doc={**d,"digest":digest(d["text"].encode())}
        assert doc["digest"] not in projects[d["project"]], "this evaluator requires unique within-project test bodies"
        encoded[d["project"]].append((doc,encoder.encode(doc["text"])))
        projects[d["project"]][doc["digest"]]=doc
    index_seconds=time.perf_counter()-start
    rows=[]
    for q in dataset["questions"]:
        start=time.perf_counter()
        project=q["project"]
        docs=projects[project]
        lex=lexical[q["qid"]]
        assert lex["query"]==q["question"]
        scores=rank(encoded[project],encoder.encode(q["question"]),raw_ranks(lex,docs))
        ranking_ms=(time.perf_counter()-start)*1000
        for label in ("G5","G6"):
            candidates,used=select(scores,docs,q["question"],label)
            rows.append(dict(qid=q["qid"],language=q["language"],direction=q.get("direction","bilingual_manual"),
                        policy=label,query=q["question"],project=project,metrics=score(q,candidates,docs),
                        input_codepoints=used,ranking_ms=ranking_ms,candidates=candidates,
                        all_scores=scores if label=="G5" else None))
    out=args.out_dir or EVIDENCE/"core-a2/semantic"/args.dataset
    out.mkdir(parents=True,exist_ok=True)
    samples=gzip.compress(("\n".join(json.dumps(r,ensure_ascii=False) for r in rows)+"\n").encode(),mtime=0)
    (out/"samples.jsonl.gz").write_bytes(samples)
    result=dict(dataset=args.dataset,revision=REVISION,weights=MODEL,lexical_capture_sha256=digest(raw),
                sample_sha256=digest(samples),python=platform.python_version(),onnxruntime=ort.__version__,
                tokenizers=tokenizers.__version__,numpy=np.__version__,provider="CPUExecutionProvider",
                vector_dimension=384,model_load_seconds=load_seconds,index_seconds=index_seconds,
                documents=sum(map(len,encoded.values())),scores=summarize(rows))
    (out/"summary.json").write_text(json.dumps(result,indent=2,ensure_ascii=False)+"\n",encoding="utf8")
    print(json.dumps({k:v["all"] for k,v in result["scores"].items()}))

if __name__=="__main__":
    main()
