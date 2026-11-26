# Core-A.2 出处读取配对实测

完成时间：2026-11-26T05:25:05.292020+00:00。基线：`88dcca7` / schema 7；处理版从同一归档构建，只替换 `internal/server/core_retrieval.go`。两服务共用同一临时 PostgreSQL、同一项目和固定快照。

## 读取本次记录

```sh
python3 -c "import hashlib,json,pathlib; p=pathlib.Path('docs/verification/core-a2/read-perf'); s=json.loads((p/'paired-summary.json').read_bytes()); r=(p/'paired-raw.jsonl').read_bytes(); assert hashlib.sha256(r).hexdigest()==s['raw_samples']['sha256']; assert len(r.splitlines())==1200; print(s['paths'])"
```

在仓库根目录运行以上命令可校验本轮交错测量的原始文件并读取汇总。独立计时的复测入口为 `python3 integration/core_a2_read_perf.py`。历史样例短回归 `python3 integration/context_core_a1_cases.py` 通过，覆盖旧响应形状、出处分页、摘要、固定版本、跨项目与成员代次。`go test -count=1 ./internal/server` 通过。

## 方法与限制

100 个同文材料形成固定出处组；每页 10 项。准备、单页浏览、完整读取、客户端 JSONL 审计导出各自进行 3 轮、并发 1 和 4，每格每版本 25 个配对操作；轮次改变 old/new 首发次序，配对 ID 使用固定种子打乱。准备每次使用从未用过的 request_key，仅计首次 POST，未把幂等重放混入冷准备。读取类均读取同一个不可变 owner 快照。延迟为端到端 HTTP（含 JSON 解析和连接创建）；分位数用 nearest-rank。HTTP 响应封装字节与规范出处字节分别记录。

采样进程 Go 与 PostgreSQL 进程树的峰值 RSS、`/proc/<pid>/io` 增量和隔离数据库 `pg_stat_statements` 增量。old/new 在相同进程区间运行、共享数据库，PG 资源是每格合计，不能解释成单次请求归因；Go 的每个进程各自记录。没有清缓存；操作系统与 PostgreSQL 缓存保持自然状态。该实验只测固定 100 项出处组，不包含长稳或生产负载结论。

## 汇总

| 路径 | 版本 | 样本 | P50 ms | P95 ms | P99 ms | 共享格吞吐 ops/s | HTTP 字节均值 | 结果字节均值 | Go 峰值 RSS MiB | PG SQL 次数 |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| prepare | old | 150 | 30.498 | 37.901 | 44.820 | 27.24 | 270 | 176 | 19.12 | 37824 |
| prepare | new | 150 | 30.416 | 36.579 | 39.696 | 27.24 | 270 | 176 | 18.90 | 37824 |
| single_page | old | 150 | 5.535 | 7.879 | 33.452 | 122.58 | 2407 | 2380 | 18.38 | 1956 |
| single_page | new | 150 | 5.432 | 6.733 | 33.285 | 122.58 | 2407 | 2380 | 18.44 | 1956 |
| complete_read | old | 150 | 63.593 | 95.517 | 105.137 | 13.27 | 24074 | 23793 | 19.33 | 19542 |
| complete_read | new | 150 | 60.466 | 98.031 | 100.859 | 13.27 | 24074 | 23793 | 18.98 | 19542 |
| audit_export | old | 150 | 59.924 | 80.805 | 302.295 | 13.00 | 24074 | 23793 | 19.52 | 19548 |
| audit_export | new | 150 | 58.944 | 76.055 | 303.151 | 13.00 | 24074 | 23793 | 19.13 | 19548 |

## 文件

- `paired-summary.json`：每格吞吐、配对检验、P50/P95/P99、PG/进程资源和环境信息。
- `paired-raw.jsonl`：逐次操作延迟、返回字节数、出处/导出 SHA-256、轮次、并发与配对 ID。
- `snapshot-provenance.jsonl`：可复算的具名快照出处导出，每行一条来源，含项目、快照、ordinal、序号、固定 source_ref、原文摘要和名称。

权限用例验证：有权访问另一个项目的 editor 无法用本项目快照 ID 读取来源；删除快照创建者成员后旧 generation 请求被拒；不存在 ordinal 为 404；100 项组在 `after=2147483647` 和 `MaxInt64` 返回空页；NULL material_members 旧式单来源快照末页保持旧/new 响应一致，MaxInt64 也安全返回空页。
