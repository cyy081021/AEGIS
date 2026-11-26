#!/usr/bin/env python3
"""Author and seal the independent CORE-A2-BLIND-1 retrieval corpus."""
from __future__ import annotations

import hashlib
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
OUT = ROOT / "docs" / "verification" / "core-a2" / "blind"

# New fictional families authored for A2. Each family has one English-only
# current fact and one Chinese-only current fact, plus a conflicting old edition.
FAMILIES = [
    ("Asterion Queue", "5.2", "7 retries", "任务失败后最多重试七次。", "What is the retry limit?", "失败任务的重试上限是多少？", "Can retry attempts be customized per user?", "用户能否自定义每人的重试次数？"),
    ("Blueforge Canvas", "3.4", "21 days", "分享链接在创建后二十一天失效。", "How long does a share link remain valid?", "分享链接会有效多久？", "Can a link be revoked by its recipient?", "接收者能否撤销分享链接？"),
    ("Cinderpeak Index", "8.1", "512 MiB", "单个索引分片不得超过 512 MiB。", "What is the maximum shard size?", "单个分片的最大容量是多少？", "Are encrypted shards supported?", "是否支持加密分片？"),
    ("Dovetail Fleet", "2.7", "14 minutes", "车辆失联十四分钟后会触发告警。", "When is an offline vehicle alarm raised?", "车辆离线多久会触发告警？", "Can the alarm notify a second operator?", "告警能否通知第二位操作员？"),
    ("Emberline Archive", "6.3", "9 copies", "归档清单会保存九份轮换副本。", "How many rotating copies are kept?", "轮换副本会保留多少份？", "Can an administrator restore a deleted copy?", "管理员能恢复已删除的副本吗？"),
    ("Frostwell Relay", "1.8", "32 nodes", "每个中继组最多容纳 32 个节点。", "What is the node limit per relay group?", "每个中继组的节点上限是多少？", "Does the relay support IPv6-only peers?", "中继是否支持仅 IPv6 的节点？"),
    ("Glimmerpath Forms", "4.6", "6 hours", "未提交表单会在六小时后清除。", "When are unsubmitted forms cleared?", "未提交表单何时会被清除？", "Can cleared forms be recovered from an audit log?", "能否从审计日志恢复已清除表单？"),
    ("Harborlight Meter", "7.5", "250 ms", "采样间隔最短为 250 毫秒。", "What is the shortest sampling interval?", "最短采样间隔是多少？", "Does the meter smooth outlier readings?", "仪表会平滑异常读数吗？"),
    ("Inkstone Package", "3.9", "Ed25519", "发布签名使用 Ed25519 算法。", "Which algorithm signs a release?", "发布使用哪种算法签名？", "Can a release be signed by two keys?", "一个版本可以由两把密钥共同签名吗？"),
    ("Jadecurrent Monitor", "2.5", "48 hours", "已确认事件会保留四十八小时。", "How long are acknowledged events retained?", "已确认事件会保留多久？", "Are muted events included in exports?", "静音事件会包含在导出中吗？"),
    ("Kitebridge Studio", "9.2", "18 tracks", "一个项目最多可包含十八条轨道。", "What is the project track limit?", "项目的轨道数量上限是多少？", "Can tracks use independent time zones?", "各轨道能否使用不同的时区？"),
    ("Lumenroot Vault", "1.6", "3 custodians", "解封密钥至少需要三名保管员共同确认。", "How many custodians must confirm an unlock?", "解封需要几名保管员确认？", "Can a custodian confirm while offline?", "保管员能否在离线状态下确认？"),
    ("Morrowfield Runner", "5.7", "84 minutes", "单个作业运行八十四分钟后超时。", "When does a job time out?", "作业运行多久会超时？", "Are timed-out jobs resumed automatically?", "超时作业会自动续跑吗？"),
    ("Northglass Ledger", "4.1", "ISO 8601", "导出时间戳统一采用 ISO 8601 格式。", "Which format is used for exported timestamps?", "导出的时间戳使用什么格式？", "Are timestamps normalized to the account locale?", "时间戳会按账户地区格式转换吗？"),
    ("Opalwind Gateway", "6.8", "11 MB/s", "单条连接的上传速率上限为每秒 11 MB。", "What is the upload rate limit per connection?", "每条连接的上传速率上限是多少？", "Can the limit be raised for a trusted subnet?", "可信子网能否提高速率上限？"),
]


def sha(raw: bytes) -> str:
    return hashlib.sha256(raw).hexdigest()


def canon(obj) -> bytes:
    return (json.dumps(obj, ensure_ascii=False, sort_keys=True, separators=(",", ":")) + "\n").encode()


def make():
    docs, edges, questions = [], [], []
    for i, (name, edition, en_value, zh_fact, en_q, zh_q, no_en, no_zh) in enumerate(FAMILIES, 1):
        major = edition.split(".")[0]
        old_edition = f"{major}.{int(edition.split('.')[1])-1}"
        old_en = f"{i+2} retries" if "retries" in en_value else f"legacy {en_value}"
        en_fact = f"The current release allows {en_value} per operation."
        current = (f"{name} Operations Handbook | Edition {edition}\nProduct: {name}\nEdition: {edition}\n"
                   f"English operational rule: {en_fact}\nChinese operational rule: {zh_fact}\n"
                   f"Revision note: this edition supersedes {old_edition}.\n")
        stale = (f"{name} Operations Handbook | Edition {old_edition}\nProduct: {name}\nEdition: {old_edition}\n"
                 f"Archived English rule: the previous release allowed {old_en} per operation.\n"
                 f"Archived Chinese rule: 本旧版规则已被后续版本取代。\nStatus: archived; do not use for current operations.\n")
        for suffix, ver, body, active, kind in (("current", 2, current, True, "manual"), ("archive", 1, stale, False, "historical")):
            docs.append({"source_id": f"a2-{i:02d}-{suffix}", "project": "blind-a2", "name": "Operations Handbook",
                         "directory": f"ops/{i%4}/handbook", "family": name, "edition": edition if active else old_edition,
                         "version": ver, "active": active, "kind": kind, "text": body})
        edges.append({"from": f"a2-{i:02d}-current@2", "to": f"a2-{i:02d}-archive@1", "kind": "supersedes", "project": "blind-a2"})
        en_span, zh_span = en_fact.encode(), zh_fact.encode()
        eb = current.encode(); er = [eb.index(en_span), eb.index(en_span)+len(en_span)]
        zr = [eb.index(zh_span), eb.index(zh_span)+len(zh_span)]
        # Same-language controls and both directions of cross-language lookup.
        entries = [("en", "en_to_en", en_q+f" for {name} {edition}", [er]),
                   ("en", "en_to_zh", f"For {name} {edition}, {zh_q}", [zr]),
                   ("zh", "zh_to_zh", f"{name} {edition}：{zh_q}", [zr]),
                   ("zh", "zh_to_en", f"{name} {edition}：{en_q}", [er])]
        for n, (lang, direction, question, ranges) in enumerate(entries, 1):
            questions.append({"qid": f"a2-{i:02d}-q{n}", "family": name, "split": "blind", "language": lang,
                              "direction": direction, "question": question, "project": "blind-a2", "answerable": True,
                              "gold": [{"source_id": f"a2-{i:02d}-current", "version": 2,
                                        "byte_ranges": ranges, "accepted_bytes_sha256": [sha(eb[a:b]) for a,b in ranges]}]})
        for n, (lang, question) in enumerate((("en", no_en+f" for {name} {edition}"), ("zh", f"{name} {edition}：{no_zh}")), 1):
            questions.append({"qid": f"a2-{i:02d}-u{n}", "family": name, "split": "blind", "language": lang,
                              "direction": "unanswerable", "question": question, "project": "blind-a2", "answerable": False, "gold": []})
    return {"documents": docs, "edges": edges}, questions


def freeze():
    OUT.mkdir(parents=True, exist_ok=True)
    corpus, gold = make()
    corpus_raw, gold_raw = tuple((json.dumps(x, ensure_ascii=False, sort_keys=True, indent=2)+"\n").encode() for x in (corpus, gold))
    # Idempotence and fail-closed behavior: a prepared freeze is never silently replaced.
    manifest_path = OUT / "manifest.json"
    if manifest_path.exists():
        manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
        if sha((OUT / manifest["blind"]["corpus_file"]).read_bytes()) != manifest["blind"]["corpus_file_sha256"] or sha((OUT / manifest["blind"]["gold_file"]).read_bytes()) != manifest["blind"]["gold_file_sha256"]:
            raise RuntimeError("sealed A2 corpus drift; refusing to rewrite")
        return manifest
    (OUT / "core-a2-blind-corpus.json").write_bytes(corpus_raw)
    (OUT / "core-a2-blind-gold.json").write_bytes(gold_raw)
    manifest = {"schema": 1, "dataset": "CORE-A2-BLIND-1", "authoring": "independently authored fictional handbook families; gold byte spans independently recorded by source and edition", "generator": "integration/core_a2_blind_corpus.py", "generator_sha256": sha(Path(__file__).read_bytes()),
                "blind": {"families": len(FAMILIES), "answerable_questions": sum(q["answerable"] for q in gold), "unanswerable_questions": sum(not q["answerable"] for q in gold), "question_count": len(gold), "corpus_file": "core-a2-blind-corpus.json", "gold_file": "core-a2-blind-gold.json", "corpus_file_sha256": sha(corpus_raw), "gold_file_sha256": sha(gold_raw), "corpus_sha256": sha(canon(corpus)), "gold_sha256": sha(canon(gold)), "family_holdout": True, "languages": ["en", "zh"], "cross_language_directions": ["en_to_zh", "zh_to_en"]},
                "gold_contract": "Required source ids and versions are separate from accepted UTF-8 byte spans; accepted span hashes are computed from exact canonical source text.", "metrics_contract": {"k": 5, "answerable_recall_denominator": "one required source-version unit per question", "unanswerable_false_evidence": "any final selected source", "language_and_direction_slices": True}, "evaluation_performed": False, "model_answer_correctness": "not measured"}
    (manifest_path).write_text(json.dumps(manifest, ensure_ascii=False, indent=2)+"\n", encoding="utf-8")
    return manifest


if __name__ == "__main__":
    m = freeze()
    print(json.dumps({"dataset": m["dataset"], "corpus_sha256": m["blind"]["corpus_sha256"], "gold_sha256": m["blind"]["gold_sha256"], "question_count": m["blind"]["question_count"], "answerable": m["blind"]["answerable_questions"], "unanswerable": m["blind"]["unanswerable_questions"]}))
