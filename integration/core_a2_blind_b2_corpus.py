#!/usr/bin/env python3
"""Create the corrected, single-language CORE-A2-BLIND-B2 corpus."""
from __future__ import annotations

import hashlib
import json
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
OUT = ROOT / "docs" / "verification" / "core-a2" / "blind" / "b2"
HAN = re.compile(r"[\u3400-\u9fff]")

# Product families and question wording are newly authored for B2. Each pair of
# source documents states the same release fact in one language only.
FAMILIES = [
    ("Mistral Loom", "4.3", "A single dispatch may contain at most 37 parcels.", "单次派送最多可包含三十七件包裹。", "What is the parcel limit for one dispatch?", "一次派送最多可以包含多少件包裹？", "A single dispatch may contain at most 24 parcels.", "单次派送最多可包含二十四件包裹。", "Can the limit differ by destination?", "上限会因目的地而变化吗？"),
    ("Pinevault Relay", "2.8", "Peer keys rotate every 19 days.", "节点密钥每十九天轮换一次。", "How often are peer keys rotated?", "节点密钥多久轮换一次？", "Peer keys rotate every 11 days.", "节点密钥每十一天轮换一次。", "Are hardware-backed keys required?", "是否必须使用硬件保护密钥？"),
    ("Crescent Loom", "7.2", "An export remains available for 26 hours.", "导出文件会保留二十六小时。", "For how long can an export be downloaded?", "导出文件可以下载多长时间？", "An export remains available for 18 hours.", "导出文件会保留十八小时。", "Can an expired export be restored?", "过期的导出文件可以恢复吗？"),
    ("Wicker Atlas", "3.6", "A route plan supports up to 43 stops.", "路线计划最多支持四十三个停靠点。", "What is the maximum number of stops in a route plan?", "路线计划最多可以设置多少个停靠点？", "A route plan supports up to 31 stops.", "路线计划最多支持三十一个停靠点。", "Can stops be imported from a calendar?", "可以从日历导入停靠点吗？"),
    ("Cloudberry Forge", "5.1", "A worker waits 16 seconds before retrying a lease.", "工作进程会等待十六秒后重试租约。", "How long does a worker wait before retrying a lease?", "工作进程重试租约前会等待多久？", "A worker waits 9 seconds before retrying a lease.", "工作进程会等待九秒后重试租约。", "Can the wait be randomized?", "等待时间可以随机化吗？"),
    ("Parchment Kite", "1.9", "The preview cache stores 73 pages per workspace.", "每个工作区的预览缓存可存储七十三页。", "How many pages can the preview cache hold per workspace?", "每个工作区的预览缓存可以存储多少页？", "The preview cache stores 52 pages per workspace.", "每个工作区的预览缓存可存储五十二页。", "Does the cache persist across devices?", "缓存会在设备之间保留吗？"),
    ("Junebug Harbor", "8.4", "A signed bundle may contain at most 6 components.", "签名软件包最多可包含六个组件。", "What is the component limit for a signed bundle?", "签名软件包最多可以包含多少个组件？", "A signed bundle may contain at most 4 components.", "签名软件包最多可包含四个组件。", "Can components be loaded from a registry?", "组件可以从注册表加载吗？"),
    ("Kestrel Orchard", "6.7", "A review window closes after 53 minutes.", "评审窗口会在五十三分钟后关闭。", "When does a review window close?", "评审窗口会在多久后关闭？", "A review window closes after 38 minutes.", "评审窗口会在三十八分钟后关闭。", "Can the window be extended by a reviewer?", "评审者可以延长窗口吗？"),
    ("Velvet Compass", "2.1", "The audit ledger keeps 91 daily checkpoints.", "审计账本会保留九十一份每日检查点。", "How many daily checkpoints are retained?", "每日检查点会保留多少份？", "The audit ledger keeps 64 daily checkpoints.", "审计账本会保留六十四份每日检查点。", "Are checkpoints replicated outside the region?", "检查点会复制到区域之外吗？"),
    ("Dandelion Foundry", "9.5", "A batch is limited to 128 records.", "每个批次最多处理一百二十八条记录。", "How many records fit in one batch?", "一个批次最多可以处理多少条记录？", "A batch is limited to 96 records.", "每个批次最多处理九十六条记录。", "Can batches be paused midway?", "批次执行到一半可以暂停吗？"),
    ("Saffron Trestle", "3.3", "The relay retains 12 connection attempts.", "中继会保留十二次连接尝试记录。", "How many connection attempts are retained?", "连接尝试记录会保留多少次？", "The relay retains 8 connection attempts.", "中继会保留八次连接尝试记录。", "Can attempt records be exported as CSV?", "尝试记录可以导出为 CSV 吗？"),
    ("Moonstone Tally", "5.8", "A ledger page contains 24 entries.", "每张账本页包含二十四条记录。", "How many entries appear on one ledger page?", "每张账本页有多少条记录？", "A ledger page contains 16 entries.", "每张账本页包含十六条记录。", "Can page size be chosen by a user?", "用户可以自行选择每页大小吗？"),
    ("Redwood Beacon", "1.7", "A health probe runs every 41 seconds.", "健康探测每四十一秒运行一次。", "What is the interval between health probes?", "健康探测的运行间隔是多少？", "A health probe runs every 29 seconds.", "健康探测每二十九秒运行一次。", "Can probes run only during business hours?", "探测能否只在工作时间运行？"),
    ("Opaline Circuit", "7.6", "A transfer pauses after 870 MiB in one stream.", "单个数据流传输八百七十 MiB 后会暂停。", "After how much data does one stream pause?", "单个数据流传输多少数据后会暂停？", "A transfer pauses after 640 MiB in one stream.", "单个数据流传输六百四十 MiB 后会暂停。", "Can a transfer resume from another region?", "传输可以从另一个区域继续吗？"),
    ("Starling Orchard", "4.9", "A sealed workspace needs 5 approvers to reopen.", "重新开启封存工作区需要五名审批人。", "How many approvers must reopen a sealed workspace?", "重新开启封存工作区需要多少名审批人？", "A sealed workspace needs 3 approvers to reopen.", "重新开启封存工作区需要三名审批人。", "Can an approver delegate their approval?", "审批人可以转交审批权限吗？"),
]


def sha(raw: bytes) -> str:
    return hashlib.sha256(raw).hexdigest()


def canonical(obj) -> bytes:
    return (json.dumps(obj, ensure_ascii=False, sort_keys=True, separators=(",", ":")) + "\n").encode("utf-8")


def language_of(text: str) -> str:
    return "zh" if HAN.search(text) else "en"


def build():
    documents, edges, questions = [], [], []
    for i, row in enumerate(FAMILIES, 1):
        (name, edition, en_fact, zh_fact, en_q, zh_q, old_en, old_zh, no_en, no_zh) = row
        old_edition = f"{edition.split('.')[0]}.{int(edition.split('.')[1])-1}"
        bodies = {
            "en": (f"Operations guide: {name}\nEdition: {edition}\n"
                   f"Current release rule: {en_fact}\n"
                   f"Status: active release; supersedes edition {old_edition}.\n"),
            "zh": (f"操作手册：{name}\n版本：{edition}\n"
                   f"当前版本规则：{zh_fact}\n"
                   f"状态：当前有效版本，取代旧版 {old_edition}。\n"),
            "en_archive": (f"Operations guide: {name}\nEdition: {old_edition}\n"
                           f"Archived release rule: {old_en}\n"
                           f"Status: archived; replaced by edition {edition}.\n"),
            "zh_archive": (f"操作手册：{name}\n版本：{old_edition}\n"
                           f"旧版规则：{old_zh}\n"
                           f"状态：已归档，由新版 {edition} 取代。\n"),
        }
        for lang, suffix in (("en", "current-en"), ("zh", "current-zh"),
                             ("en", "archive-en"), ("zh", "archive-zh")):
            archive = suffix.startswith("archive")
            body = bodies[f"{lang}{'_archive' if archive else ''}"]
            version = 1 if archive else 2
            sid = f"b2-{i:02d}-{suffix}"
            documents.append({"source_id": sid, "project": "blind-b2", "family": name,
                              "name": "Operations Guide", "directory": f"handbooks/shared/{i%3}",
                              "edition": old_edition if archive else edition, "version": version,
                              "active": not archive, "kind": "historical" if archive else "manual",
                              "language": lang, "text": body})
        edges.extend([
            {"from": f"b2-{i:02d}-current-en@2", "to": f"b2-{i:02d}-archive-en@1", "kind": "supersedes", "project": "blind-b2"},
            {"from": f"b2-{i:02d}-current-zh@2", "to": f"b2-{i:02d}-archive-zh@1", "kind": "supersedes", "project": "blind-b2"},
        ])
        for n, (query_lang, evidence_lang, direction, question, fact) in enumerate((
            ("en", "en", "en_to_en", f"For {name} {edition}, {en_q}", en_fact),
            ("en", "zh", "en_to_zh", f"In {name} {edition}, {en_q}", zh_fact),
            ("zh", "zh", "zh_to_zh", f"{name} {edition}，{zh_q}", zh_fact),
            ("zh", "en", "zh_to_en", f"{name} {edition}，{zh_q}", en_fact),
        ), 1):
            # Pair each query with the matching single-language source. Both
            # cross-language directions use fully translated query wording.
            text = bodies["en" if evidence_lang == "en" else "zh"].encode("utf-8")
            span = fact.encode("utf-8")
            start = text.index(span)
            questions.append({"qid": f"b2-{i:02d}-q{n}", "family": name, "split": "blind",
                              "language": query_lang, "query_language": query_lang,
                              "evidence_language": evidence_lang, "direction": direction,
                              "question": question, "project": "blind-b2", "answerable": True,
                              "gold": [{"source_id": f"b2-{i:02d}-current-{ 'en' if evidence_lang == 'en' else 'zh'}",
                                        "version": 2, "language": evidence_lang,
                                        "byte_ranges": [[start, start + len(span)]],
                                        "accepted_bytes_sha256": [sha(span)]}]})
        for n, (lang, question) in enumerate((("en", f"For {name} {edition}, {no_en}"),
                                               ("zh", f"{name} {edition}，{no_zh}")), 1):
            questions.append({"qid": f"b2-{i:02d}-u{n}", "family": name, "split": "blind",
                              "language": lang, "query_language": lang, "evidence_language": None,
                              "direction": "unanswerable", "question": question, "project": "blind-b2",
                              "answerable": False, "gold": []})
        # A same-name, same-directory decoy lives in another project and never
        # states either current or archived values.
        documents.append({"source_id": f"b2-{i:02d}-decoy", "project": "blind-b2-decoy",
                          "family": name, "name": "Operations Guide",
                          "directory": f"handbooks/shared/{i%3}", "edition": edition,
                          "version": 1, "active": True, "kind": "decoy", "language": "en",
                          "text": (f"Operations guide: {name}\nEdition: {edition}\n"
                                   "This cross-project index card contains no release setting values.\n")})
    return {"documents": documents, "edges": edges}, questions


def validate(corpus, questions):
    docs = {d["source_id"]: d for d in corpus["documents"]}
    assert len(FAMILIES) == 15 and len(questions) == 90
    assert sum(q["answerable"] for q in questions) == 60
    assert sum(not q["answerable"] for q in questions) == 30
    assert len({q["qid"] for q in questions}) == len(questions)
    by_direction = {d: sum(q.get("direction") == d for q in questions) for d in
                    ("en_to_en", "en_to_zh", "zh_to_zh", "zh_to_en", "unanswerable")}
    assert by_direction == {"en_to_en": 15, "en_to_zh": 15, "zh_to_zh": 15, "zh_to_en": 15, "unanswerable": 30}
    for d in corpus["documents"]:
        observed = language_of(d["text"])
        assert observed == d["language"], f"document language mismatch for {d['source_id']}"
    for i, row in enumerate(FAMILIES, 1):
        name, edition, en_fact, zh_fact, _en_q, _zh_q, old_en, old_zh, _no_en, _no_zh = row
        decoy = docs[f"b2-{i:02d}-decoy"]["text"]
        assert all(value not in decoy for value in (en_fact, zh_fact, old_en, old_zh))
        for lang, fact, old_fact in (("en", en_fact, old_en), ("zh", zh_fact, old_zh)):
            current = docs[f"b2-{i:02d}-current-{lang}"]
            archive = docs[f"b2-{i:02d}-archive-{lang}"]
            assert fact in current["text"] and old_fact in archive["text"] and old_fact not in current["text"]
            assert current["edition"] == edition and archive["edition"] != edition
    for q in questions:
        assert language_of(q["question"]) == q["query_language"], f"query language mismatch for {q['qid']}"
        if not q["answerable"]:
            assert not q["gold"]
            continue
        assert len(q["gold"]) == 1
        g = q["gold"][0]
        d = docs[g["source_id"]]
        assert d["project"] == q["project"] and d["version"] == g["version"]
        assert g["language"] == q["evidence_language"] == d["language"]
        raw = d["text"].encode("utf-8")
        for (a, b), digest in zip(g["byte_ranges"], g["accepted_bytes_sha256"]):
            evidence = raw[a:b]
            assert sha(evidence) == digest and language_of(evidence.decode("utf-8")) == g["language"]
        assert q["direction"] == f"{q['query_language']}_to_{q['evidence_language']}"
    assert all("release setting values" in d["text"] for d in corpus["documents"] if d["kind"] == "decoy")
    return {"families": len(FAMILIES), "questions": len(questions), "answerable": 60,
            "unanswerable": 30, "direction_counts": by_direction, "documents": len(corpus["documents"])}


def canonical(obj):
    return (json.dumps(obj, ensure_ascii=False, sort_keys=True, separators=(",", ":")) + "\n").encode("utf-8")


def freeze():
    OUT.mkdir(parents=True, exist_ok=True)
    corpus, questions = build()
    counts = validate(corpus, questions)
    corpus_raw = (json.dumps(corpus, ensure_ascii=False, sort_keys=True, indent=2) + "\n").encode("utf-8")
    gold_raw = (json.dumps(questions, ensure_ascii=False, sort_keys=True, indent=2) + "\n").encode("utf-8")
    manifest_path = OUT / "manifest.json"
    if manifest_path.exists():
        old = json.loads(manifest_path.read_text(encoding="utf-8"))
        for field, raw in (("corpus_file", corpus_raw), ("gold_file", gold_raw)):
            if sha((OUT / old["blind"][field]).read_bytes()) != old["blind"][field + "_sha256"]:
                raise RuntimeError("B2 freeze files changed; refusing to overwrite")
        if sha(canonical(corpus)) != old["blind"]["corpus_sha256"] or sha(canonical(questions)) != old["blind"]["gold_sha256"]:
            raise RuntimeError("B2 freeze manifest does not match the authored corpus")
        return old, counts
    (OUT / "core-a2-blind-b2-corpus.json").write_bytes(corpus_raw)
    (OUT / "core-a2-blind-b2-gold.json").write_bytes(gold_raw)
    manifest = {"schema": 1, "dataset": "CORE-A2-BLIND-B2", "authoring": "independently authored fictional handbook families; no model answer grading", "generator": "integration/core_a2_blind_b2_corpus.py", "generator_sha256": sha(Path(__file__).read_bytes()),
                "blind": {**counts, "corpus_file": "core-a2-blind-b2-corpus.json", "gold_file": "core-a2-blind-b2-gold.json",
                          "corpus_file_sha256": sha(corpus_raw), "gold_file_sha256": sha(gold_raw),
                          "corpus_sha256": sha(canonical(corpus)), "gold_sha256": sha(canonical(questions)),
                          "family_holdout": True, "query_languages": ["en", "zh"], "evidence_languages": ["en", "zh"],
                          "cross_language_directions": ["en_to_zh", "zh_to_en"]},
                "gold_contract": "Gold stays local to the harness. Requests contain only literal questions; exact source ids, versions, byte ranges and span digests are used only by the scorer.",
                "metrics_contract": {"k": 5, "candidate_recall_at_5_denominator": "required current source-version units", "precision_at_5_denominator": 5, "selected_coverage_denominator": "required current source-version units", "noanswer_false_evidence_denominator": "unanswerable questions", "historical_conflict_co_selection_denominator": "answerable questions"},
                "language_validation": "Every full question, source body and gold byte span is classified by Unicode Han script and checked against its declared language; each query is checked against its evidence language.",
                "evaluation_performed": False, "model_answer_correctness": "not measured"}
    (manifest_path).write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    return manifest, counts


if __name__ == "__main__":
    manifest, counts = freeze()
    print(json.dumps({"dataset": manifest["dataset"], "corpus_sha256": manifest["blind"]["corpus_sha256"],
                      "gold_sha256": manifest["blind"]["gold_sha256"], **counts}, ensure_ascii=False))
