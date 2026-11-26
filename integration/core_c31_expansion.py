"""Build, execute, and independently rescore the frozen C.3.1 retrieval expansion."""
import argparse
from collections import Counter, defaultdict
import gzip
import hashlib
import json
import math
from pathlib import Path
import random
import statistics
import tempfile

from core_c3_packets import read, write
from core_c3_score import retrieval_rates, search

ROOT = Path(__file__).resolve().parents[1]
FIXTURES = ROOT / "integration/fixtures/core_c31_expansion"
POLICIES = ("g8", "g8-no-query-gate", "evidence-v1")
FILENAMES = ("families.txt", "documents.json", "questions.json", "gold.json")
SEED = 770513
REPLICATES = 20_000
LIMIT = 0.10


def hashes(folder):
    return {name: hashlib.sha256((folder / name).read_bytes()).hexdigest() for name in FILENAMES}


def build(folder):
    names = (folder / "families.txt").read_text(encoding="utf8").splitlines()
    assert len(names) == len(set(names)) == 48
    docs, questions, gold = [], [], {}
    for i, record in enumerate(names):
        family, subject, zh_subject, attr, zh_attr, unit, zh_unit, condition = record.split("|")
        en_rule, zh_rule = condition.split("/")
        key, project = f"m{i+1:02d}", f"p{i//4+1:02d}"
        e0, e1 = [("1.4", "2.1"), ("1.4", "2.1"), ("3.2", "4.0"), ("1.4", "4.0")][i % 4]
        old, new = 3 + (i * 7) % 23, 6 + (i * 7) % 23
        lang = "en" if i % 4 < 2 else "zh"
        old_lang = lang if i % 3 else ("zh" if lang == "en" else "en")
        lang_rule = "en" if i % 3 else "zh"
        en_number = [
            f"For {subject}, the {attr} is {new} {unit}.",
            f"The {subject} preparation table lists {attr}: {new} {unit}.",
            f"When preparing {subject}, use {new} {unit} for {attr}.",
        ][i % 3]
        zh_number = [
            f"{zh_subject}操作时，{zh_attr}设为{new}{zh_unit}。",
            f"{zh_subject}的准备表把{zh_attr}列为{new}{zh_unit}。",
            f"开始{zh_subject}前设置{zh_attr}，建议值为{new}{zh_unit}。",
        ][i % 3]
        parts = [
            ("old", e0, old_lang, False, "Archived settings", "归档设置",
             f"Retired reference for {subject}. In this edition the {attr} was {old} {unit}.",
             f"{zh_subject}旧版参考表。本版本{zh_attr}为{old}{zh_unit}。"),
            ("now", e1, lang, True, "Settings table", "参数表", en_number, zh_number),
            ("rule", e1, lang_rule, True, "Preparation instruction", "准备规定",
             f"Before starting {subject}, check the preparation instruction: {en_rule}",
             f"开始{zh_subject}前查阅准备规定：{zh_rule}"),
            ("contents", e1, lang, True, "Index and routine notes", "目录与通用附注",
             f"Index for {subject}: settings table, preparation instruction and change notes. "
             f"The {attr} is listed only in the settings table. Revision warranty enquiries go to the office.",
             f"{zh_subject}目录包括参数表、准备规定和版本变更附注。{zh_attr}查阅参数表。保修相关问题请向办公室咨询。"),
        ]
        doc_langs = {}
        for part, edition, language, current, en_title, zh_title, en, zh in parts:
            ident = f"{key}-{part}"
            title = en_title if language == "en" else zh_title
            body = f"{family} {edition}\n" + (en if language == "en" else zh)
            docs.append(dict(key=ident, project=project, title=f"{family} {edition} · {title}", body=body,
                             family=family, language=language, edition=edition, current=current))
            doc_langs[ident] = language

        def add(part, en, zh, language, mode, editions, terms, required):
            qid = f"{key}-{part}"
            query = en if language == "en" else zh
            scope = dict(version=1, mode=mode)
            if editions:
                scope["editions"] = editions
            ids = [f"{key}-{name}" for name in required]
            any_cross = any(doc_langs[j] != language for j in ids)
            questions.append(dict(id=qid, project=project, family=family, query=query, language=language,
                                  type="no_answer" if not ids else "cross_language" if any_cross else "same_language",
                                  scope=scope, support_facets=[terms]))
            gold[qid] = dict(required=ids, equivalent={}, valid_versions=ids, no_answer=not ids)

        first, second = ("en", "zh") if i % 2 == 0 else ("zh", "en")
        now_question = [
            (f"What {attr} should I use in the current {family} guide?",
             f"按{family}现行手册，{zh_attr}要用多少？"),
            (f"I'm preparing {subject} with {family}. Can you look up the current {attr} and its unit?",
             f"我用{family}做{zh_subject}。查一下现行{zh_attr}和单位。"),
            (f"For the active release of {family}, report the value and unit for {attr}.",
             f"请给出{family}有效版里{zh_attr}的设定值和单位。"),
        ][i % 3]
        add("now", *now_question, first, "current", [], [attr, zh_attr], ["now"])
        if i % 2 == 0:
            add("past", f"I have an archived {family} project. What was the earlier {attr}?",
                f"我在读{family}旧项目。存档手册当时规定的{zh_attr}是多少？",
                second, "historical", [], [attr, zh_attr], ["old"])
        else:
            add("past", f"For {family} edition {e0}, please quote the {attr}.",
                f"只看{family}的{e0}版，{zh_attr}写的是多少？",
                second, "edition", [e0], [attr, zh_attr], ["old"])
        add("compare", f"Compare {family} {e0} and {e1}. State the {attr} from each edition.",
            f"把{family}的{e0}与{e1}版并列：各版的{zh_attr}分别是多少？",
            first, "compare", [e0, e1], [attr, zh_attr], ["old", "now"])
        add("rule", f"What preparation instruction does {family} give for {subject}?",
            f"{family}在开始{zh_subject}前规定了什么准备事项？",
            second, "current", [], ["preparation instruction", "准备规定"], ["rule"])
        impossible = [
            (f"What exact date does the active {family} warranty expire?",
             f"{family}当前版本的保修到期日是哪天？", ["warranty", "保修"]),
            (f"Which named person signed the {family} {subject} instructions?",
             f"{family}的{zh_subject}说明由哪位具名人员签署？", ["signatory", "签署人"]),
            (f"Which print shop manufactured the current {family} quick guide?",
             f"{family}当前简明手册由哪家印刷厂制作？", ["print shop", "印刷厂"]),
            (f"What is the warranty registration number for the current {family} guide?",
             f"{family}现行手册所附保修登记编号是多少？", ["warranty registration number", "保修登记编号"]),
        ][i % 4]
        en, zh, terms = impossible
        add("insufficient", en, zh, first, "current", [], terms, [])
    write(folder / "documents.json", docs)
    write(folder / "questions.json", questions)
    write(folder / "gold.json", gold)
    write(folder / "SEALED.json", dict(files=hashes(folder), families=48, projects=12, documents=len(docs),
                                      queries=len(questions), source_positions=sum(len(x["required"]) for x in gold.values())))


def verify(folder):
    seal = read(folder / "SEALED.json")
    assert seal["files"] == hashes(folder), "fixture changed after sealing"
    return seal


def save_lines(path, rows):
    raw = "".join(json.dumps(row, ensure_ascii=False, separators=(",", ":")) + "\n" for row in rows).encode()
    path.write_bytes(gzip.compress(raw, mtime=0))


def run_trial(folder, out):
    # The inference-facing process reads public questions and bodies. It records hashes but
    # never decodes the labels or adds answer values to the v2 search request.
    import platform
    import time
    from acceptance import database, service, run
    from core_a3_encoder_fixture import encoder
    from core_c31 import POLICIES as existing, freeze, from_hits, project, request
    from core_c3_retrieval import seed_index
    from http_fixture import Client
    from research_acceptance import environment

    assert POLICIES == existing
    seal = verify(folder)
    docs = read(folder / "documents.json")
    qs = read(folder / "questions.json")
    out.mkdir(parents=True, exist_ok=False)
    start = time.perf_counter()
    with tempfile.TemporaryDirectory(prefix="c31-expand-", dir="/tmp") as name:
        tmp = Path(name)
        with database(tmp) as (dsn, sql, _), encoder() as endpoint:
            binary, env, tokens = environment(tmp, dsn)
            env["AEGIS_EMBEDDING_URL"] = endpoint
            write(out / "environment.json", dict(fixture=seal, os=platform.platform(),
                  go=run(["go", "version"]).stdout.strip(), postgres=sql("SHOW server_version"),
                  engine="Production v2 HTTP on temporary local PostgreSQL with pinned MiniLM"))
            with service(binary, env) as origin:
                v1 = Client(origin, tokens)
                v2 = Client(origin.replace("/v1/projects", "/v2/projects"), tokens)
                catalog = {}
                for group in sorted({q["project"] for q in qs}):
                    route = project(v1, f"Expanded ordinary documents {group}")
                    catalog.update(seed_index(v1, route, [d for d in docs if d["project"] == group]))
                    rows = []
                    for i, q in enumerate(x for x in qs if x["project"] == group):
                        for policy in POLICIES[i%3:] + POLICIES[:i%3]:
                            receipt = request(v2, route, q, policy)
                            response = receipt["response"]
                            pins = from_hits(response["items"])
                            snapshot = freeze(v2, route, pins, response["id"])
                            rows.append(dict(id=q["id"], project=group, policy=policy, snapshot=snapshot, **receipt))
                    save_lines(out / f"{group}.jsonl.gz", rows)
                    print(group, "ok", len(rows), flush=True)
                write(out / "catalog.json", catalog)
    write(out / "duration.json", {"seconds": time.perf_counter() - start})


def wilson(n, d):
    z = 1.959963984540054
    p = n / d
    scale = 1 + z*z/d
    center = (p + z*z/(2*d)) / scale
    delta = z*math.sqrt((p*(1-p)+z*z/(4*d))/d)/scale
    return [max(0, center-delta), min(1, center+delta)]


def quantiles(xs):
    xs.sort()
    return [xs[math.floor((len(xs)-1)*0.025)], xs[math.ceil((len(xs)-1)*0.975)]]


def strata(rows):
    groups = {"overall": rows}
    for column in ("lang", "scope", "type"):
        for v in sorted({r[column] for r in rows}):
            groups[f"{column}/{v}"] = [r for r in rows if r[column] == v]
    return groups


def cluster_data(groups, projects, field):
    counts = {p: [0, 0] for p in projects}
    for row in groups:
        if field == "omission" and row["required"]:
            counts[row["project"]][0] += len(row["omission"])
            counts[row["project"]][1] += len(row["required"])
        if field == "false_pick" and row["no_answer"]:
            counts[row["project"]][0] += int(bool(row["selected"]))
            counts[row["project"]][1] += 1
    return list(counts.values())


def bootstrap(blocks, samples):
    estimates = []
    for indices in samples:
        d = sum(blocks[i][1] for i in indices)
        estimates.append(sum(blocks[i][0] for i in indices) / d if d else None)
    return estimates


def evaluate(folder, raw, out):
    seal = verify(folder)
    questions = {q["id"]: q for q in read(folder / "questions.json")}
    gold = read(folder / "gold.json")
    assert set(questions) == set(gold)
    docs = read(folder / "documents.json")
    catalog = read(raw / "catalog.json")
    assert all(all(catalog[d["key"]][k] == v for k,v in d.items()) for d in docs)
    assert read(raw/"environment.json")["fixture"] == seal
    ids = {d["material_id"]: k for k, d in catalog.items()}
    results = defaultdict(list)
    seen = set()
    for file in sorted(raw.glob("p*.jsonl.gz")):
        for line in gzip.decompress(file.read_bytes()).splitlines():
            r = json.loads(line)
            q = questions[r["id"]]
            ident = q["id"], r["policy"]
            assert ident not in seen
            seen.add(ident)
            assert r["project"] == q["project"]
            response = r["response"]
            assert response["scope"] == q["scope"] == r["request"]["scope"]
            assert response["query"] == q["query"] == r["request"]["query"]
            hits = response["items"]
            ranked = [h for h in hits if h.get("candidate_rank")]
            assert [h["candidate_rank"] for h in ranked] == list(range(1,len(ranked)+1))
            assert all(catalog[ids[h["material_id"]]]["project"] == q["project"] for h in hits)
            mode=q["scope"]["mode"]
            for h in hits:
                if mode in ("edition","compare"):
                    allowed=h["edition"].casefold() in {v.casefold() for v in q["scope"]["editions"]}
                else:
                    allowed=h["current"] == (mode=="current")
                assert allowed == bool(h.get("candidate_rank"))
                assert allowed or not h["selected"]
            selected = [h for h in hits if h["selected"]]
            snapshot = r["snapshot"]
            members = snapshot.get("fixed_sources", [])
            assert len(members) == len(selected)
            assert bool(snapshot.get("no_sources")) == (not selected)
            assert int(response["id"]) == snapshot["search_id"]
            for h, m in zip(selected, members):
                assert int(m["id"]) == h["material_id"] and m["version"] == 1
                assert m["content"] == h["content"]
                assert m["range"] == {"start":h["range_start"], "end":h["range_end"]}
                assert m["original_sha256"] == h["sha256"]
                assert m["excerpt_sha256"] == hashlib.sha256(h["content"].encode()).hexdigest()
            trace = dict(candidates=[ids[h["material_id"]] for h in ranked],
                         selected=[ids[h["material_id"]] for h in selected], http_status=201,
                         errors=[], request=r["request"],response=response)
            row = search(q, gold[q["id"]], trace, catalog)
            results[r["policy"]].append(dict(row, project=q["project"], family=q["family"],
                                            scope=q["scope"]["mode"], snapshot_id=snapshot["id"],
                                            search_ms=r["elapsed_ms"], support=response.get("support")))
    assert seen == {(q, p) for q in questions for p in POLICIES}
    projects = sorted({q["project"] for q in questions.values()})
    rand = random.Random(SEED)
    samples = [rand.choices(range(len(projects)), k=len(projects)) for _ in range(REPLICATES)]
    metrics, boots = {}, {}
    for policy in POLICIES:
        metrics[policy] = {}
        for label, sub in strata(results[policy]).items():
            row = retrieval_rates(sub)
            row["omission_reasons"] = dict(Counter(m["reason"] for x in sub for m in x["omission"].values()))
            row["median_latency_ms"] = statistics.median(x["search_ms"] for x in sub)
            for field, key in (("omission", "canonical_final_omission"), ("false_pick", "no_answer_selection")):
                n,d = row[key]["n"],row[key]["d"]
                if d:
                    blocks = cluster_data(sub, projects, field)
                    samples_for_rate = bootstrap(blocks, samples)
                    interval = quantiles([v for v in samples_for_rate if v is not None])
                    boots[policy,label,field] = samples_for_rate
                    row[key].update(wilson95=wilson(n,d),cluster95=interval,
                                    blocks_with_data=sum(b>0 for a,b in blocks),
                                    against_10_percent=("above" if interval[0]>LIMIT else "below" if interval[1]<LIMIT else "uncertain"))
            metrics[policy][label] = row
    differences = {}
    for label in ("overall", "lang/en", "lang/zh"):
        differences[label] = {}
        for baseline in POLICIES[:2]:
            a = boots["evidence-v1",label,"omission"]
            b = boots[baseline,label,"omission"]
            diff = [x-y for x,y in zip(a,b) if x is not None and y is not None]
            delta = (metrics["evidence-v1"][label]["canonical_final_omission"]["rate"]
                     -metrics[baseline][label]["canonical_final_omission"]["rate"])
            differences[label][baseline] = {"delta":delta,"paired_cluster95":quantiles(diff)}
    write(out/"per-question.json",results)
    write(out/"metrics.json",dict(policies=metrics, comparisons=differences,
                                  requests=len(seen), projects=len(projects), seed=SEED,
                                  bootstrap_replicates=REPLICATES, scope_violations=0, budget_violations=0))


def compare_conditions(original, revised, out):
    first = read(original / "per-question.json")
    second = read(revised / "per-question.json")
    projects = sorted({r["project"] for r in first[POLICIES[0]]})
    rand = random.Random(SEED)
    samples = [rand.choices(range(len(projects)), k=len(projects)) for _ in range(REPLICATES)]
    result = {}
    for policy in POLICIES:
        before = {r["id"]: r for r in first[policy]}
        after = {r["id"]: r for r in second[policy]}
        assert set(before) == set(after)
        for key in before:
            assert all(before[key][f] == after[key][f] for f in ("required","lang","project","scope","type"))
        metrics = {}
        for label in ("overall","lang/en","lang/zh"):
            a = strata(list(before.values()))[label]
            b = strata(list(after.values()))[label]
            old_counts = cluster_data(a,projects,"omission")
            new_counts = cluster_data(b,projects,"omission")
            old_boot = bootstrap(old_counts,samples)
            new_boot = bootstrap(new_counts,samples)
            old_rate = sum(n for n,d in old_counts) / sum(d for n,d in old_counts)
            new_rate = sum(n for n,d in new_counts) / sum(d for n,d in new_counts)
            metrics[label] = dict(delta=new_rate-old_rate,
                                 paired_cluster95=quantiles([y-x for x,y in zip(old_boot,new_boot)]))
        result[policy] = metrics
    write(out, result)


if __name__ == "__main__":
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("mode", choices=("build","run","score","compare"))
    parser.add_argument("--fixtures", type=Path, default=FIXTURES)
    parser.add_argument("--raw", type=Path)
    parser.add_argument("--out", type=Path)
    parser.add_argument("--reference", type=Path)
    args=parser.parse_args()
    if args.mode=="build":
        if (args.fixtures/"SEALED.json").exists():
            parser.error("fixtures already sealed")
        build(args.fixtures)
    elif not args.out or (args.mode=="score" and not args.raw):
        parser.error("provide --out and, for scoring, --raw")
    elif args.mode=="compare":
        if not args.raw or not args.reference:
            parser.error("compare requires --reference and --raw scored directories")
        compare_conditions(args.reference,args.raw,args.out)
    elif args.mode=="run":
        run_trial(args.fixtures,args.out)
    else:
        evaluate(args.fixtures,args.raw,args.out)
