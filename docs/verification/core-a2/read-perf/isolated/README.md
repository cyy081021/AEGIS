# Core-A.2 出处读取配对实测

完成时间：2026-11-26T05:32:45.668311+00:00。基线：`88dcca7` / schema 7；处理版从同一归档构建，只替换 `internal/server/core_retrieval.go`。两服务共用同一临时 PostgreSQL、同一项目和固定快照。

## 复算

```sh
wsl -d Ubuntu -- bash work/core-a-env.sh python3 -u integration/core_a2_read_perf.py
```

此命令重建隔离 PostgreSQL、两份二进制和测试数据，重写本目录下 JSON/JSONL 证据。历史样例短回归：`wsl -d Ubuntu -- bash work/core-a-env.sh python3 integration/context_core_a1_cases.py`（通过：旧响应形状、出处分页、摘要、固定版本、跨项目与成员代次）。Go 定向回归：`wsl -d Ubuntu -- bash work/core-a-env.sh go test -count=1 ./internal/server`。

## 方法与限制

100 个同文材料形成固定出处组；每页 10 项。准备、单页浏览、完整读取、客户端 JSONL 审计导出各自进行 3 轮、并发 1 和 4，每格每版本 25 个操作；每轮 old/new 首发次序轮替，配对 ID 使用固定种子打乱。准备每次使用从未用过的 request_key，仅计首次 POST，未把幂等重放混入冷准备。读取类均读取同一个不可变 owner 快照。延迟为端到端 HTTP（含 JSON 解析和连接创建）；分位数用 nearest-rank。HTTP 响应封装字节与规范出处字节分别记录。

old/new 按平衡顺序分开计时，每个测量格只承载一个服务版本；两服务仍共用隔离数据库。采样各格的 Go 与 PostgreSQL 进程树峰值 RSS、`/proc/<pid>/io` 增量、`pg_stat_statements` 全部 SQL 增量及出处读取 SQL 形态增量。没有清缓存；操作系统与 PostgreSQL 缓存保持自然状态。该实验只测固定 100 项出处组，不包含长稳或生产负载结论。

## 汇总

| 路径 | 版本 | 样本 | P50 ms | P95 ms | P99 ms | 吞吐 ops/s | HTTP 字节均值 | 结果字节均值 | 来源查询次数 | Go 峰值 RSS MiB | PG SQL 次数 |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| prepare | old | 150 | 29.099 | 39.134 | 42.332 | 54.59 | 270 | 176 | 0 | 19.41 | 18912 |
| prepare | new | 150 | 29.223 | 41.707 | 61.915 | 53.04 | 270 | 176 | 0 | 19.49 | 18918 |
| single_page | old | 150 | 5.417 | 8.911 | 45.123 | 210.43 | 2407 | 2380 | 300 | 18.60 | 1056 |
| single_page | new | 150 | 5.338 | 7.216 | 30.293 | 239.79 | 2407 | 2380 | 150 | 18.98 | 906 |
| complete_read | old | 150 | 59.963 | 91.411 | 101.469 | 27.27 | 24074 | 23793 | 3000 | 19.54 | 10518 |
| complete_read | new | 150 | 57.746 | 85.903 | 90.300 | 27.96 | 24074 | 23793 | 1500 | 19.47 | 9030 |
| audit_export | old | 150 | 60.921 | 75.629 | 254.904 | 26.15 | 24074 | 23793 | 3000 | 19.21 | 10536 |
| audit_export | new | 150 | 56.603 | 203.535 | 323.481 | 25.85 | 24074 | 23793 | 1500 | 19.43 | 9018 |

## 文件

- `paired-summary.json`：每格吞吐、配对检验、P50/P95/P99、PG/进程资源和环境信息。
- `paired-raw.jsonl`：逐次操作延迟、返回字节数、出处/导出 SHA-256、轮次、并发与配对 ID。
- `snapshot-provenance.jsonl`：可复算的具名快照出处导出，每行一条来源，含项目、快照、ordinal、序号、固定 source_ref、原文摘要和名称。

权限用例验证：有权访问另一个项目的 editor 无法用本项目快照 ID 读取来源；删除快照创建者成员后旧 generation 请求被拒；不存在 ordinal 为 404；100 项组在 `after=2147483647` 和 `MaxInt64` 返回空页；NULL material_members 旧式单来源快照末页保持旧/new 响应一致，MaxInt64 也安全返回空页。
