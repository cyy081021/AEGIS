#!/usr/bin/env python3
"""Create and freeze the independent Core-A1 retrieval blind corpus.

Questions and gold never enter production request fields. This generator is
kept with the evaluation harness; production developers should receive only
the manifest hashes and the unblinded result after their freeze.
"""
from __future__ import annotations

import hashlib
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
OUT = ROOT / "docs" / "verification" / "core-a1" / "blind"

# Hand-authored fictional software manuals. The values and question forms are
# intentionally not generated from a common query template.
FAMILIES = [
    ("Lattice Notes", "2025.4", "mobile note editor", "sync queue", "17 items", "Offline changes remain queued until the device reconnects.", "offline queue", "How many unsent changes can Lattice Notes 2025.4 keep on a device without a connection?", "Lattice Notes 2025.4 离线时，设备最多会暂存多少条尚未同步的更改？"),
    ("Cairn Studio", "4.8", "desktop audio editor", "waveform cache", "384 MiB", "The cache is discarded when the project closes; source audio is never removed.", "waveform cache", "When does Cairn Studio 4.8 clear its waveform cache, and what happens to the source audio?", "Cairn Studio 4.8 在什么时机会清除波形缓存？源音频会因此被删除吗？"),
    ("Pollen Deploy", "3.2", "release orchestration tool", "rollback window", "36 hours", "A rollback target is available for thirty-six hours after a production promotion.", "rollback window", "For how long after a production promotion can Pollen Deploy 3.2 roll back?", "Pollen Deploy 3.2 生产发布后，回滚目标会保留多久？"),
    ("Kestrel Forms", "2026.1", "hosted form builder", "draft retention", "12 days", "An unpublished draft expires twelve days after its last edit.", "draft retention", "How long does Kestrel Forms 2026.1 retain an unpublished draft after its last edit?", "Kestrel Forms 2026.1 未发布的草稿在最后一次编辑后会保留几天？"),
    ("Mosaic Ledger", "7.0", "accounting application", "export checksum", "SHA-512", "The downloadable journal archive includes a SHA-512 digest in its manifest.", "export checksum", "Which digest algorithm does Mosaic Ledger 7.0 put in the journal archive manifest?", "Mosaic Ledger 7.0 的日记账归档清单使用哪种摘要算法？"),
    ("Bracken Vault", "2.6", "team file vault", "recovery approval", "two custodians", "Recovering a sealed workspace requires approval from two different custodians.", "recovery approval", "How many separate custodians must approve recovery of a sealed Bracken Vault 2.6 workspace?", "恢复 Bracken Vault 2.6 的封存工作区需要几位不同的保管员批准？"),
    ("Sable Reader", "5.3", "document reader", "annotation backup", "every 6 hours", "Annotations are copied to the account backup every six hours while the reader is open.", "annotation backup", "While Sable Reader 5.3 is open, how often are annotations copied to the account backup?", "Sable Reader 5.3 打开期间，批注多久复制到一次账户备份？"),
    ("Tern Relay", "1.9", "local network bridge", "peer timeout", "11 seconds", "A peer is marked unavailable after eleven seconds without a heartbeat.", "peer timeout", "After how many seconds without a heartbeat does Tern Relay 1.9 mark a peer unavailable?", "Tern Relay 1.9 多久收不到心跳后会将节点标记为不可用？"),
    ("Juniper Build", "6.1", "build runner", "artifact retention", "45 days", "Successful build artifacts remain downloadable for forty-five days.", "artifact retention", "How long are successful build artifacts downloadable in Juniper Build 6.1?", "Juniper Build 6.1 的成功构建产物可以下载多少天？"),
    ("Copperline CRM", "2025.2", "customer relationship manager", "session idle limit", "28 minutes", "An inactive browser session expires after twenty-eight minutes.", "session idle limit", "What idle period causes a Copperline CRM 2025.2 browser session to expire?", "Copperline CRM 2025.2 的浏览器会话空闲多久会过期？"),
    ("Fable Exporter", "3.7", "report export utility", "maximum bundle", "240 MiB", "The service rejects a single export bundle larger than two hundred forty mebibytes.", "maximum bundle", "What is the largest single export bundle accepted by Fable Exporter 3.7?", "Fable Exporter 3.7 单次接受的最大导出包是多少？"),
    ("Oriole Mailroom", "8.2", "mail processing service", "retry schedule", "4 attempts", "A temporary delivery failure is retried at most four times, with increasing delays.", "retry schedule", "At most how many retries does Oriole Mailroom 8.2 make after a temporary delivery failure?", "Oriole Mailroom 8.2 遇到临时投递失败时最多重试几次？"),
    ("Pebble Planner", "2.3", "shared project planner", "calendar horizon", "18 months", "The shared availability view displays dates through the next eighteen months.", "calendar horizon", "How far ahead does Pebble Planner 2.3 show dates in its shared availability view?", "Pebble Planner 2.3 的共享可用性视图最多显示未来多久？"),
    ("Rill Monitor", "4.0", "service monitoring console", "metric granularity", "30 seconds", "The shortest selectable metric interval is thirty seconds.", "metric granularity", "What is the shortest metric interval available in Rill Monitor 4.0?", "Rill Monitor 4.0 可选择的最短指标间隔是多少？"),
    ("Vesper Catalog", "1.5", "package catalog", "review quorum", "3 reviewers", "A package marked for public release needs sign-off from three reviewers.", "review quorum", "How many reviewers must sign off before Vesper Catalog 1.5 marks a package for public release?", "Vesper Catalog 1.5 将软件包标为公开发布前需要几位审核者签字？"),
]
UNANSWERABLE = [
    "Does Lattice Notes 2025.4 synchronize while the device is in airplane mode?",
    "Lattice Notes 2025.4 在飞行模式下是否会继续同步？",
    "Can Cairn Studio 4.8 restore a waveform cache after the project has been deleted?",
    "Cairn Studio 4.8 能否恢复已删除项目的波形缓存？",
    "Which cloud region hosts Pollen Deploy 3.2 production workers?",
    "Pollen Deploy 3.2 的生产工作节点部署在哪个云区域？",
    "Does Kestrel Forms 2026.1 encrypt draft text with a customer-managed key?",
    "Kestrel Forms 2026.1 是否使用客户自管密钥加密草稿？",
    "What tax jurisdiction does Mosaic Ledger 7.0 select by default?",
    "Mosaic Ledger 7.0 默认选择哪个税务管辖区？",
    "Can one Bracken Vault 2.6 custodian approve their own recovery request?",
    "Bracken Vault 2.6 的一位保管员能否单独批准自己的恢复请求？",
    "Does Sable Reader 5.3 back up annotations when the reader is closed?",
    "Sable Reader 5.3 关闭时是否会备份批注？",
    "Which encryption cipher does Tern Relay 1.9 use for peer traffic?",
]
ZH_OBSERVATIONS = [
    "设备离线期间，更改会留在队列中，直到重新连接。", "关闭项目时会清除缓存；源音频不会被删除。",
    "生产环境提升后，回滚目标会保留三十六小时。", "未发布的草稿在最后编辑十二天后过期。",
    "可下载的日记账归档清单中包含 SHA-512 摘要。", "恢复封存工作区需要两位不同保管员批准。",
    "阅读器打开时，每六小时将批注复制到账户备份。", "连续十一秒未收到心跳后，节点会被标记为不可用。",
    "成功构建的产物可下载四十五天。", "浏览器会话空闲二十八分钟后过期。",
    "服务会拒绝大于二百四十 MiB 的单个导出包。", "临时投递失败最多重试四次，并逐步延长间隔。",
    "共享可用性视图会显示未来十八个月的日期。", "最短可选指标间隔为三十秒。",
    "软件包公开发布前需要三位审核者签字。",
]
GENERATED_FACTS = [
    ("maximum import", lambda i: f"{12 + 3*i} MiB", lambda i: f"单个导入文件不得超过 {12 + 3*i} MiB。", lambda i: f"The largest accepted single import is {12 + 3*i} MiB.",
     lambda i,n: f"What is the largest single import accepted by {n}?", lambda i,n: f"{n} 单个导入文件的大小上限是多少？"),
    ("audit retention", lambda i: f"{61 + 4*i} days", lambda i: f"审计记录会保留 {61 + 4*i} 天，之后自动删除。", lambda i: f"Audit records are retained for {61 + 4*i} days and then deleted automatically.",
     lambda i,n: f"How many days does {n} keep its audit records?", lambda i,n: f"{n} 会保留审计记录多少天？"),
    ("support hours", lambda i: f"{7 + i%3:02d}:00–{17 + i%4:02d}:00 UTC", lambda i: f"人工支持时间为每日 {7 + i%3:02d}:00 至 {17 + i%4:02d}:00 UTC。", lambda i: f"Human support is available daily from {7 + i%3:02d}:00 to {17 + i%4:02d}:00 UTC.",
     lambda i,n: f"During which UTC hours is human support available for {n}?", lambda i,n: f"{n} 的人工支持服务每天按 UTC 时间几点到几点提供？"),
    ("CSV delimiter", lambda i: (",", ";", "tab")[i%3], lambda i: "CSV 导出字段使用 " + ("逗号", "分号", "制表符")[i%3] + "分隔。", lambda i: "CSV export fields are separated by " + ("commas", "semicolons", "tabs")[i%3] + ".",
     lambda i,n: f"Which character separates fields in a {n} CSV export?", lambda i,n: f"{n} 导出的 CSV 使用什么字符分隔字段？"),
]

DEV = [
    ("SampleDesk", "3.0", "desktop catalog", "local index refresh", "9 minutes", "The local index refreshes every nine minutes while the application is idle.", "local index refresh", "When does SampleDesk 3.0 refresh its local index?", "SampleDesk 3.0 空闲时多久刷新一次本地索引？"),
    ("Example Relay", "2.1", "network relay", "maximum peers", "64 peers", "A relay accepts up to sixty-four simultaneous peers.", "maximum peers", "How many simultaneous peers can Example Relay 2.1 accept?", "Example Relay 2.1 最多接受多少个并发节点？"),
    ("Plain Archive", "1.4", "backup utility", "verification mode", "read-back", "The restore check reads each written block back before declaring the archive valid.", "verification mode", "How does Plain Archive 1.4 verify that archived blocks were written correctly?", "Plain Archive 1.4 用什么方式校验归档写入结果？"),
]

def sha(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()

def build(rows, split):
    docs, questions, edges = [], [], []
    for i, row in enumerate(rows):
        name, edition, kind, feature, value, observation, key, q_en, q_zh = row
        # Every family gets an independent manual and a near-duplicate stale
        # edition. Duplicate directory labels are deliberate retrieval noise.
        extra = [(fact[0], fact[1](i), fact[2](i), fact[3](i), fact[4](i,name), fact[5](i,name)) for fact in GENERATED_FACTS]
        manual = (f"{name} Operator Handbook — Edition {edition}\n"
                  f"Product: {name}. Edition: {edition}. Document type: {kind}.\n"
                  f"\nOperational notes\n"
                  f"{feature}: {value}. {observation}\n"
                  f"中文说明：{ZH_OBSERVATIONS[i]}\n"
                  + "".join(f"{label}: {value}. {en_text}\n中文说明：{zh_text}\n" for label,value,zh_text,en_text,_,_ in extra)
                  + f"Support: {name} service desk; include the edition number in a ticket.\n")
        stale_edition = edition.rsplit(".", 1)[0] + ".0"
        stale = (f"{name} Operator Handbook — Edition {stale_edition}\n"
                 f"Product: {name}. Edition: {stale_edition}. Document type: {kind}.\n"
                 f"\nOperational notes\n"
                 f"{feature}: see the archived {stale_edition} schedule. This page is retained for migration history only.\n"
                 f"Support: contact the retired {name} desk.\n")
        # Same title collisions across projects plus duplicate directories are
        # stored as metadata; evaluation setup reproduces these without altering
        # the canonical source bytes.
        docs.append({"source_id": f"blind-{i+1:02d}-current", "project": "blind-alpha",
                     "name": f"Operator Handbook", "directory": f"manuals/{i%3}/archive",
                     "family": name, "edition": edition, "version": 2,
                     "active": True, "kind": "manual", "text": manual,
                     "supporting": observation, "refuting": None})
        docs.append({"source_id": f"blind-{i+1:02d}-stale", "project": "blind-alpha",
                     "name": "Operator Handbook", "directory": f"manuals/{(i+1)%3}/archive",
                     "family": name, "edition": stale_edition, "version": 1,
                     "active": False, "kind": "historical", "text": stale,
                     "supporting": None, "refuting": "retained for migration history only"})
        # A same-name source in another project tests scope isolation.
        if i < 6:
            docs.append({"source_id": f"foreign-{i+1:02d}", "project": "blind-beta",
                         "name": "Operator Handbook", "directory": f"manuals/{i%2}/archive",
                         "family": name, "edition": edition, "version": 1,
                         "active": True, "kind": "foreign-decoy",
                         "text": manual.replace(value, "999 units"),
                         "supporting": None, "refuting": "different project; decoy value"})
        encoded = manual.encode("utf-8")
        ranges = []
        for accepted in (observation, ZH_OBSERVATIONS[i]):
            line_start = encoded.index(accepted.encode("utf-8"))
            byte_start = encoded.rfind(b"\n", 0, line_start) + 1
            byte_end = encoded.find(b"\n", line_start)
            byte_end = len(encoded) if byte_end < 0 else byte_end
            ranges.append([byte_start, byte_end])
        query_cases = [("en", q_en, observation, ZH_OBSERVATIONS[i]),
                       ("zh", q_zh, observation, ZH_OBSERVATIONS[i])]
        for label,value,zh_text,en_text,en_question,zh_question in extra:
            query_cases.extend([("en", en_question, en_text, zh_text),
                                ("zh", zh_question, en_text, zh_text)])
        for lang, question, accepted_en, accepted_zh in query_cases:
            byte_ranges=[]
            for accepted in (accepted_en, accepted_zh):
                at=encoded.index(accepted.encode("utf-8"))
                start=encoded.rfind(b"\n", 0, at)+1
                end=encoded.find(b"\n", at)
                byte_ranges.append([start, len(encoded) if end < 0 else end])
            questions.append({"qid": f"{split}-{i+1:02d}-{len(questions)+1:03d}-{lang}", "family": name,
                              "split": split, "language": lang, "question": question,
                              "project": "blind-alpha", "answerable": True,
                              "gold": [{"source_id": f"blind-{i+1:02d}-current", "version": 2,
                                        "byte_ranges": byte_ranges,
                                        "accepted_bytes_sha256": [sha(encoded[a:b]) for a,b in byte_ranges],
                                        "required_observation": accepted_en,
                                        "required_observation_zh": accepted_zh}]})
        # Fixed descriptive relationship connects current and historical pages;
        # the relation itself cannot override explicit edition/active wording.
        edges.append({"from": f"blind-{i+1:02d}-current@2", "to": f"blind-{i+1:02d}-stale@1",
                      "kind": "supersedes", "project": "blind-alpha"})
    return {"documents": docs, "edges": edges}, questions

def freeze():
    # A frozen primary corpus is immutable under the ordinary generator entry
    # point. Verify all three committed hashes and return without rewriting any
    # fixture or manifest. A drifted/incomplete freeze fails closed.
    existing_manifest = OUT / "manifest.json"
    if existing_manifest.exists():
        manifest = json.loads(existing_manifest.read_text(encoding="utf-8"))
        fixture_name = manifest.get("fixture_file")
        if not fixture_name:
            raise RuntimeError("existing manifest uses a split-file layout; refusing to replace it")
        fixture_path = OUT / fixture_name
        raw = fixture_path.read_bytes()
        if sha(raw) != manifest.get("fixture_file_sha256"):
            raise RuntimeError("frozen fixture file hash mismatch; no files were rewritten")
        parsed = json.loads(raw.decode("utf-8"))
        blind = parsed["blind"]
        corpus_commit = (json.dumps(blind["corpus"], ensure_ascii=False, sort_keys=True,
                                    separators=(",", ":")) + "\n").encode("utf-8")
        gold_commit = (json.dumps(blind["questions"], ensure_ascii=False, sort_keys=True,
                                  separators=(",", ":")) + "\n").encode("utf-8")
        if sha(corpus_commit) != manifest["blind"]["corpus_sha256"] or sha(gold_commit) != manifest["blind"]["gold_sha256"]:
            raise RuntimeError("frozen canonical corpus/gold digest mismatch; no files were rewritten")
        if len(blind["questions"]) != manifest["blind"]["question_count"]:
            raise RuntimeError("frozen question count mismatch; no files were rewritten")
        return manifest
    OUT.mkdir(parents=True, exist_ok=True)
    dev_corpus, dev_questions = build(DEV, "dev")
    blind_corpus, blind_questions = build(FAMILIES, "blind")
    no_answer = [{"qid": f"blind-u-{i+1:02d}", "family": FAMILIES[i][0],
                  "split": "blind", "language": "zh" if any(ord(c)>127 for c in question) else "en",
                  "question": question, "project": "blind-alpha", "answerable": False, "gold": []}
                 for i, question in enumerate(UNANSWERABLE)]
    dev_bytes = (json.dumps({"corpus":dev_corpus,"questions":dev_questions}, ensure_ascii=False,
                            sort_keys=True, indent=2)+"\n").encode("utf-8")
    blind_corpus_pretty = (json.dumps(blind_corpus, ensure_ascii=False, sort_keys=True, indent=2)+"\n").encode("utf-8")
    blind_gold = (json.dumps(blind_questions + no_answer, ensure_ascii=False, sort_keys=True, indent=2)+"\n").encode("utf-8")
    (OUT / "core-a1-dev-fixtures.json").write_bytes(dev_bytes)
    (OUT / "core-a1-blind-corpus.json").write_bytes(blind_corpus_pretty)
    (OUT / "core-a1-blind-gold.json").write_bytes(blind_gold)
    blind_corpus_bytes = (json.dumps(blind_corpus, ensure_ascii=False, sort_keys=True,
                                     separators=(",", ":")) + "\n").encode("utf-8")
    manifest = {
        "schema": 1,
        "dataset": "CORE-A1-BLIND-1",
        "authoring": "automated independently authored fictional software-manual fixtures; no human gold sign-off",
        "generator": "integration/core_a1_blind_corpus.py",
        "generator_sha256": sha(Path(__file__).read_bytes()),
        "dev_fixture_file": "core-a1-dev-fixtures.json",
        "dev_fixture_sha256": sha(dev_bytes),
        "dev": {"families": len(DEV), "answerable_questions": len(dev_questions),
                "unanswerable_questions": 0},
        "blind": {"families": len(FAMILIES), "answerable_questions": len(blind_questions),
                  "unanswerable_questions": len(no_answer),
                  "question_count": len(blind_questions) + len(no_answer),
                  "corpus_file": "core-a1-blind-corpus.json", "gold_file": "core-a1-blind-gold.json",
                  "corpus_file_sha256": sha(blind_corpus_pretty), "gold_file_sha256": sha(blind_gold),
                  "corpus_sha256": sha(blind_corpus_bytes), "gold_sha256": sha((json.dumps(blind_questions + no_answer, ensure_ascii=False, sort_keys=True, separators=(",", ":"))+"\n").encode("utf-8")),
                  "family_holdout": True, "full_natural_language_en_zh": True},
        "gold_contract": "Source IDs and fixed versions are canonical; accepted ranges are half-open UTF-8 byte offsets into exact source text; accepted bytes are separately hashed.",
        "metrics_contract": {"k": 5, "recall_denominator": "unique required source-version units per answerable question",
                             "precision_denominator": 5, "unanswerable_success": "no returned source asserted as answer evidence",
                             "omission": "required source-version unit absent from final selected items", "latency": "per HTTP POST plus item GET; report p50/p95 and throughput"},
        "freeze_only": True,
        "no_evaluation_performed": True
    }
    (OUT / "manifest.json").write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    return manifest

if __name__ == "__main__":
    m = freeze()
    print(json.dumps({"dataset": m["dataset"], "fixture_sha256": m.get("fixture_file_sha256", m.get("blind",{}).get("corpus_file_sha256")),
                      "blind_corpus_sha256": m["blind"]["corpus_sha256"],
                      "blind_gold_sha256": m["blind"]["gold_sha256"],
                      "answerable": m["blind"]["answerable_questions"],
                      "unanswerable": m["blind"]["unanswerable_questions"]}, ensure_ascii=False))
