"""Validate independent author packets and freeze public and offline scoring inputs."""
import argparse
from collections import Counter, defaultdict
import hashlib
import re
from pathlib import Path
import unicodedata

from core_c3_packets import read, write
from core_c_final_holdout_collect import BUDGET, POLICIES, PUBLIC

ROOT = Path(__file__).resolve().parents[1]
FIXTURES = ROOT/"integration/fixtures"
OUT = FIXTURES/"core_c_final_holdout"
JUDGMENT = ROOT/"docs/core/DOCUMENT_ADJUDICATION_V2.md"
HISTORICAL_PROTOCOL = ROOT/"docs/core/CORE_C3_EVALUATION_PROTOCOL.md"
BASELINE = "8006e6a290a7047fc52f38e22f9d585bdcfedb4c"
PUBLIC_Q = {"id","project","family","query","language","type","scope","support_facets","scenario"}
PUBLIC_D = {"key","project","family","title","body","language","edition","current"}


def norm(text):
    return "".join(c for c in unicodedata.normalize("NFKC", text).casefold() if c.isalnum())


def historical_strings():
    cuts = {"family":set(), "question":set(), "body":set()}
    q_fields = {"query", "question", "goal"}
    group_fields = {"family", "manual_family"}
    body_fields = {"body", "text"}

    def walk(item):
        if isinstance(item, dict):
            for key, value in item.items():
                if isinstance(value, str):
                    if key in q_fields:
                        cuts["question"].add(norm(value))
                    if key in group_fields:
                        cuts["family"].add(norm(value))
                    if key in body_fields:
                        cuts["body"].add(norm(value))
                else:
                    walk(value)
        elif isinstance(item, list):
            if len(item) == 2 and all(isinstance(p, str) for p in item):
                cuts["body"].add(norm(item[1]))
            else:
                for member in item:
                    walk(member)

    for path in FIXTURES.rglob("*.json"):
        if not path.is_relative_to(OUT):
            walk(read(path))
    for path in FIXTURES.rglob("families.txt"):
        if not path.is_relative_to(OUT):
            cuts["family"].update(norm(line.split("|")[0]) for line in path.read_text(encoding="utf8").splitlines())
    return cuts


def unique(values, message):
    keys = [norm(value) for value in values]
    assert all(keys) and len(set(keys)) == len(keys), message


def usable(scope, doc):
    mode = scope["mode"]
    if mode == "all":
        return True
    if mode in ("current","historical"):
        return doc["current"] == (mode=="current")
    return doc["edition"].casefold() in {edition.casefold() for edition in scope["editions"]}


def validate(documents, questions, gold):
    unique([q["id"] for q in questions], "duplicate question ID")
    unique([d["key"] for d in documents], "duplicate document ID")
    unique([q["family"] for q in questions], "not one question per independent family")
    unique([q["query"] for q in questions], "duplicate query")
    unique([d["body"] for d in documents], "duplicate body")
    old = historical_strings()
    assert not {norm(q["family"]) for q in questions} & old["family"], "historical family reuse"
    assert not {norm(q["query"]) for q in questions} & old["question"], "historical question reuse"
    assert not {norm(d["body"]) for d in documents} & old["body"], "historical body reuse"
    qs = {q["id"]:q for q in questions}
    grouped = defaultdict(list)
    current = defaultdict(set)
    for doc in documents:
        assert set(doc)==PUBLIC_D and type(doc["current"]) is bool
        ident, suffix = doc["key"].split("-",1)
        assert ident in qs and suffix and doc["language"] in ("zh","en")
        assert doc["project"] == qs[ident]["project"] and doc["family"] == qs[ident]["family"]
        assert 0 < len(doc["body"].encode()) <= 32_768 and 0 < len(doc["family"]) <= 160
        assert doc["edition"] == doc["edition"].strip() and 0 < len(doc["edition"]) <= 64
        grouped[ident].append(doc)
        if doc["current"]:
            current[doc["family"],doc["language"]].add(doc["edition"])
    assert all(len(editions)==1 for editions in current.values()), "index would rewrite current metadata"
    assert set(gold)==set(qs) and len(qs)==120
    assert Counter(q["project"] for q in questions)==Counter(
        {f"p{prefix}{i:02d}":10 for prefix in ("e","z") for i in range(1,7)})
    for q in questions:
        assert set(q)==PUBLIC_Q and re.fullmatch(r"(en|zh)[0-9]{2}",q["id"])
        assert q["id"].startswith(q["language"]) and q["scenario"]
        assert 0 < len(q["query"]) < 2048
        scope = q["scope"]
        mode = scope["mode"]
        editions = scope.get("editions",[])
        assert scope["version"]==1 and set(scope) <= {"mode","version","editions"}
        assert mode in ("current","historical","all","edition","compare")
        assert len(editions)==(1 if mode=="edition" else 2 if mode=="compare" else 0)
        assert len({t.casefold() for t in editions})==len(editions)
        assert all(t.casefold() in q["query"].casefold() for t in editions), (q["id"], "scope from hidden answer")
        assert 1 <= len(q["support_facets"]) <= 8
        for terms in q["support_facets"]:
            assert 1 <= len(terms) <= 8
            assert all(norm(term) and len(term)<=120 and term.casefold() in q["query"].casefold()
                       for term in terms), (q["id"],"facet not present in public question")
        docs = {d["key"]:d for d in grouped[q["id"]] if usable(scope,d)}
        assert 2<=len(grouped[q["id"]])<=5 and docs
        g = gold[q["id"]]
        required = set(g["required"])
        alternatives = {key for alts in g["equivalent"].values() for key in alts}
        assert len(required)==len(g["required"]) and set(g["equivalent"]) <= required
        assert not (required & alternatives)
        assert set(g["valid_versions"]) == required | alternatives <= docs.keys()
        for key, alts in g["equivalent"].items():
            assert alts and all(docs[a]["edition"].casefold()==docs[key]["edition"].casefold() for a in alts)
        assert g["status"] in ("complete","partial","conflicting_sources","insufficient_sources")
        assert type(g["no_answer"]) is bool and g["no_answer"] == (g["status"]=="insufficient_sources")
        assert bool(g["facts"]) == bool(required) == (not g["no_answer"])
        assert g["rationale"] and isinstance(g["limitations"],str)
        if required:
            assert q["type"] == ("cross_language" if any(docs[k]["language"] != q["language"] for k in required)
                                else "same_language")
            assert all(fact["claim"] and (set(fact["sources"]) <= required) and fact["sources"]
                       for fact in g["facts"])
            assert {k for fact in g["facts"] for k in fact["sources"]} == required
        else:
            assert q["type"]=="no_answer" and g["limitations"]
    assert Counter((q["language"],gold[q["id"]]["no_answer"]) for q in questions)==Counter(
        {("en",False):40,("en",True):20,("zh",False):40,("zh",True):20})
    assert all(sum(q["language"]==lang and q["type"]=="cross_language" for q in questions)>=12
               for lang in ("en","zh"))
    assert sum(bool(g["equivalent"]) for g in gold.values())>=12
    return {key:len(values) for key,values in old.items()}


def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def assemble(parts):
    documents, questions, gold = [], [], {}
    for lang in ("zh","en"):
        bundle = read(parts/f"{lang}.part.json")
        documents.extend(bundle["documents"])
        questions.extend(bundle["questions"])
        gold.update(bundle["gold"])
    documents.sort(key=lambda d:d["key"])
    questions.sort(key=lambda q:q["id"])
    registry = validate(documents, questions, gold)
    assert not any((OUT/name).exists() for name in ("SEALED.json","PUBLIC_SEAL.json",*PUBLIC,"gold.json"))
    for name, data in (("documents.json",documents),("questions.json",questions),("gold.json",dict(sorted(gold.items())))):
        write(OUT/name,data)
    write(OUT/"PUBLIC_SEAL.json",dict(files={name:sha(OUT/name) for name in PUBLIC}, questions=len(questions),
          documents=len(documents), projects=sorted({q["project"] for q in questions}),
          policy_order=list(POLICIES),request_budget=BUDGET))
    write(OUT/"SEALED.json",dict(files={name:sha(OUT/name) for name in (*PUBLIC,"PUBLIC_SEAL.json","gold.json","protocol.json")},
          source_protocol_files={path.relative_to(ROOT).as_posix():sha(path) for path in (
              JUDGMENT, HISTORICAL_PROTOCOL, ROOT/"docs/core/CORE_C_FINAL_HOLDOUT_PROTOCOL.md",
              ROOT/"integration/core_c_final_holdout_collect.py",ROOT/"integration/core_c_final_holdout_score.py",
              ROOT/"integration/core_c_final_holdout_freeze.py",ROOT/"integration/core_c_final_holdout_t0.py",
              ROOT/"integration/core_c3_packets.py",ROOT/"integration/core_c3_score.py",
              ROOT/"integration/core_c31_expansion.py",ROOT/"integration/core_c31.py",
              ROOT/"integration/core_c3_retrieval.py",ROOT/"integration/document_feedback_flash_a.py")},
          production_base=BASELINE, historical_registry_counts=registry, question_count=len(questions),
          status_counts=dict(Counter(g["status"] for g in gold.values())),
          strict_required_positions=sum(len(g["required"]) for g in gold.values()),
          public_facets="verbatim substrings of questions only; no gold-derived text"))
    print(f"Sealed {len(questions)} questions, {len(documents)} documents and separate gold.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--parts",type=Path,required=True)
    args=parser.parse_args()
    if not __debug__:
        parser.error("assertions must be enabled for validation")
    assemble(args.parts)
