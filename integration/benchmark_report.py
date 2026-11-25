#!/usr/bin/env python3
"""Render the checked-in v0.2 benchmark report and copy its JSON evidence."""
import argparse
import hashlib
import json
import shutil
from pathlib import Path


FILES = ("v020-graph.json", "v020-queue.json", "v011-paired.json")
OPERATIONS = ("create", "read", "update", "adjacency", "evidence_page", "archive")
EXPECTED_CELLS = {(n, c) for n in (100, 1000, 10000) for c in (1, 4, 8, 16)}


def load_json(path):
    with path.open(encoding="utf-8") as stream:
        return json.load(stream)


def require(condition, message):
    if not condition:
        raise ValueError(message)


def num(value):
    return f"{value:,.3f}"


def metric_row(name, stats):
    return (f"| {name} | {stats['count']} | {num(stats['p50'])} | {num(stats['p95'])} "
            f"| {num(stats['p99'])} | {num(stats['ops_per_second'])} |")


def pct_change(old, new):
    return "n/a" if old == 0 else f"{(new / old - 1) * 100:+.1f}%"


def correctness_summary(data):
    c = data["correctness"]
    return (f"恰好一次={c.get('exactly_once_successes')}，结果一致="
            f"{c.get('all_processing_results_match')}，错误结果="
            f"{c.get('database_counts', {}).get('wrong_result')}，重复成功="
            f"{c.get('duplicate_successes')}，审计={c.get('audit_event_counts')}")


def build_report(graph, queue, paired, sources):
    cells = graph["cells"]
    observed = {(cell["nodes"], cell["concurrency"]) for cell in cells}
    require(len(cells) == 12 and observed == EXPECTED_CELLS,
            f"需要完整的 12 个节点数/并发组合；实际为 {sorted(observed)}")
    for cell in cells:
        require(cell.get("correctness") == "passed", f"基准单元未通过正确性断言：{cell}")
        require(set(cell.get("metrics", {})) == set(OPERATIONS),
                f"单元缺少六项图操作数据：{(cell['nodes'], cell['concurrency'])}")
        for operation in OPERATIONS:
            stats = cell["metrics"][operation]
            require(all(k in stats for k in ("count", "p50", "p95", "p99", "ops_per_second")),
                    f"{operation} 数据不完整")
            require(stats["count"] == graph["samples_per_operation"],
                    f"{operation} 样本数与配置不符：{(cell['nodes'], cell['concurrency'])}")
    require(queue.get("version") == "0.2.0", "队列数据版本不是 v0.2.0")
    require(paired.get("version") == "0.1.1", "配对基线版本不是 v0.1.1")
    require(queue.get("workload") == paired.get("workload"), "配对运行的工作负载不一致")
    require(queue.get("environment") == paired.get("environment"), "配对运行的记录环境不一致")
    for label, data in (("v0.2.0", queue), ("v0.1.1", paired)):
        correctness = data.get("correctness", {})
        require(correctness.get("all_processing_results_match") is True
                and correctness.get("exactly_once_successes") is True
                and correctness.get("duplicate_successes") == 0
                and correctness.get("database_counts", {}).get("wrong_result") == 0,
                f"{label} 队列处理正确性未通过")
        require(data["measurements"]["contention"].get("one_winner_in_every_round") is True,
                f"{label} 领取竞争正确性未通过")

    lines = [
        "# AEGIS v0.2.0 基准实测报告",
        "",
        "## 范围与方法",
        "",
        "本报告由同目录三份 JSON 证据生成；使用 `--source-dir` 指向临时目录时，会将源 JSON 原样复制到本目录。图操作延迟为客户端单调时钟测得的 loopback HTTP 请求/响应时间，包含鉴权、数据库处理、审计提交及 JSON 编解码。分位数沿用采集器的最近秩算法。",
        "",
        f"图基准每项操作采集 {graph['samples_per_operation']} 个样本。固定数据为 asset 与 exploration 各半、N-2 条固定版本端点的边、N/2 条 observation/evidence 关联；12 格矩阵使用节点数 100、1,000、10,000 与并发 1、4、8、16。每格创建独立项目，但全矩阵在同一个临时 PostgreSQL 服务和活跃数据库中依次运行。夹具通过 SQL 预置，SQL 准备与 ANALYZE 不计入 HTTP 操作计时。六项操作是创建、读取、更新、邻接查询、证据分页和逻辑归档；读取使用 viewer 的 GET 请求，不写入审计事件。表中吞吐为采集器记录的各操作吞吐，不是矩阵总吞吐。正确性字段均为 `passed`。",
        "",
        f"环境：{graph['cpu_count']} 个逻辑 CPU；内核 {graph['kernel']}；{graph['postgres']}；{graph['go']}；Python {graph['python']}。",
        "",
        "## 图基准 12 格结果",
        "",
        "延迟单位为毫秒，列出 P50/P95/P99；吞吐单位为次/秒。`n` 是样本数。",
        "",
    ]
    for cell in sorted(cells, key=lambda c: (c["nodes"], c["concurrency"])):
        lines.extend([
            f"### {cell['nodes']:,} 个节点，并发 {cell['concurrency']}",
            "",
            f"夹具：{cell['edges']:,} 条固定版本边、{cell['evidence_links']:,} 条证据关联。正确性：**{cell['correctness']}**。",
            "",
            "| 操作 | n | P50 毫秒 | P95 毫秒 | P99 毫秒 | 次/秒 |",
            "|---|---:|---:|---:|---:|---:|",
        ])
        operation_names = {"create": "创建", "read": "读取", "update": "更新",
                           "adjacency": "邻接查询", "evidence_page": "证据分页", "archive": "归档"}
        for operation in OPERATIONS:
            lines.append(metric_row(operation_names[operation], cell["metrics"][operation]))
        lines.append("")

    qm, pm = queue["measurements"], paired["measurements"]
    lines.extend([
        "## 队列配对调度比较",
        "",
        "v0.1.1 与 v0.2.0 使用相同工作负载配置和记录环境。变化率为 `(v0.2.0 / v0.1.1 - 1) × 100`；延迟负值表示降低，吞吐正值表示提高。此处是两次配对实测差异，不能据此断言差异由版本中的单一改动造成。",
        "",
        f"配置：{queue['workload']['jobs']} 个处理任务，入队并发 {queue['workload']['enqueue_concurrency']}，{queue['workload']['worker_count']} 个 worker，{queue['workload']['claim_rounds']} 轮领取竞争、每轮 {queue['workload']['claim_contenders_per_round']} 个竞争请求。v0.2.0：{correctness_summary(queue)}。v0.1.1：{correctness_summary(paired)}。",
        "",
        "| 指标 | v0.1.1 | v0.2.0 | 变化 |",
        "|---|---:|---:|---:|",
    ])
    pairs = [
        ("持久化入队 P50 延迟（毫秒）", pm["persisted_enqueue_api_latency_ms"]["p50"], qm["persisted_enqueue_api_latency_ms"]["p50"], "latency"),
        ("持久化入队 P95 延迟（毫秒）", pm["persisted_enqueue_api_latency_ms"]["p95"], qm["persisted_enqueue_api_latency_ms"]["p95"], "latency"),
        ("持久化入队 P99 延迟（毫秒）", pm["persisted_enqueue_api_latency_ms"]["p99"], qm["persisted_enqueue_api_latency_ms"]["p99"], "latency"),
        ("持久化入队吞吐（任务/秒）", pm["persisted_enqueue_throughput_jobs_per_second"], qm["persisted_enqueue_throughput_jobs_per_second"], "throughput"),
        ("领取响应 P50 延迟（毫秒）", pm["contention"]["request_latency_ms"]["p50"], qm["contention"]["request_latency_ms"]["p50"], "latency"),
        ("领取响应 P95 延迟（毫秒）", pm["contention"]["request_latency_ms"]["p95"], qm["contention"]["request_latency_ms"]["p95"], "latency"),
        ("领取响应 P99 延迟（毫秒）", pm["contention"]["request_latency_ms"]["p99"], qm["contention"]["request_latency_ms"]["p99"], "latency"),
        ("领取尝试吞吐（次/秒，含冲突）", pm["contention"]["attempts_per_second"], qm["contention"]["attempts_per_second"], "throughput"),
        ("成功领取吞吐（次/秒）", pm["contention"]["successful_claims_per_second"], qm["contention"]["successful_claims_per_second"], "throughput"),
        ("自动处理端到端 P50（毫秒）", pm["automatic_processing_end_to_end_ms"]["p50"], qm["automatic_processing_end_to_end_ms"]["p50"], "latency"),
        ("自动处理端到端 P95（毫秒）", pm["automatic_processing_end_to_end_ms"]["p95"], qm["automatic_processing_end_to_end_ms"]["p95"], "latency"),
        ("自动处理端到端 P99（毫秒）", pm["automatic_processing_end_to_end_ms"]["p99"], qm["automatic_processing_end_to_end_ms"]["p99"], "latency"),
        ("处理吞吐（任务/秒）", pm["processing_throughput_jobs_per_second"], qm["processing_throughput_jobs_per_second"], "throughput"),
        ("数据库入队至终态 P50（毫秒）", pm["db_enqueue_to_terminal_update_ms"]["p50"], qm["db_enqueue_to_terminal_update_ms"]["p50"], "latency"),
        ("数据库入队至终态 P95（毫秒）", pm["db_enqueue_to_terminal_update_ms"]["p95"], qm["db_enqueue_to_terminal_update_ms"]["p95"], "latency"),
        ("数据库入队至终态 P99（毫秒）", pm["db_enqueue_to_terminal_update_ms"]["p99"], qm["db_enqueue_to_terminal_update_ms"]["p99"], "latency"),
    ]
    for label, old, new, _kind in pairs:
        lines.append(f"| {label} | {num(old)} | {num(new)} | {pct_change(old, new)} |")
    lines.extend([
        "",
        f"领取正确性：v0.1.1 每轮恰有一个赢家={pm['contention']['one_winner_in_every_round']}，状态计数 `{pm['contention']['status_counts']}`；v0.2.0 每轮恰有一个赢家={qm['contention']['one_winner_in_every_round']}，状态计数 `{qm['contention']['status_counts']}`。两版处理结果均匹配且恰好完成一次。",
        "",
        "## 方法与限制",
        "",
        "* 图基准在本机共享的临时数据库实例上依次运行各格，每格使用独立项目。它测量 HTTP API，而不是纯 PostgreSQL 执行时间、跨主机网络或生产数据分布。夹具 SQL 准备不计入计时。",
        "* 每项只有 100 个样本且仅运行一轮，不构成置信区间或长期方差估计；分位数只是本次样本的描述统计。",
        "* 平台端到端计时边界按输入 JSON 所记录的定义。领取尝试吞吐包含预期冲突，成功领取吞吐只计算赢家。",
        "* 配对比较控制了声明的负载和环境，但不能隔离单项代码改动或证明因果，也不构成生产 SLO。",
        "* 正确性结论仅指基准断言通过，不是安全认证或模拟任务结果的独立领域审查。",
        "",
        "## 原始测量文件",
        "",
    ])
    for source in sources:
        lines.append(f"* [{source.name}]({source.name})　SHA-256 `{hashlib.sha256(source.read_bytes()).hexdigest()}`")
    lines.append("")
    return "\n".join(lines)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", type=Path, default=Path.cwd(), help="AEGIS repository root (default: current directory)")
    parser.add_argument("--source-dir", type=Path,
                        help="JSON 输入目录；默认使用仓库 docs/benchmarks")
    args = parser.parse_args()
    repo = args.repo.resolve()
    source_dir = (args.source_dir or repo / "docs" / "benchmarks").resolve()
    sources = [source_dir / name for name in FILES]
    for source in sources:
        if not source.is_file():
            parser.error(f"input missing: {source}")
    graph, queue, paired = (load_json(source) for source in sources)
    destination = repo / "docs" / "benchmarks"
    destination.mkdir(parents=True, exist_ok=True)
    report = build_report(graph, queue, paired, sources)
    for source in sources:
        target = destination / source.name
        if source.resolve() != target.resolve():
            shutil.copyfile(source, target)
    (destination / "REPORT-v0.2.0.md").write_text(report, encoding="utf-8", newline="\n")
    print(f"已更新 {destination / 'REPORT-v0.2.0.md'}；输入 JSON 位于 {destination}。")


if __name__ == "__main__":
    main()
