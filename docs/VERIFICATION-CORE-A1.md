# AEGIS Core-A.1 · 检索质量验收

基线 `c9d36ba4a049bdd7f8d65e1101e2432ca346aba5`；实现与排序冻结 `0e68628fdfce713d83e7d94cb438852059d2e205`；分支 `dev/core-a1-retrieval-quality`。实测数据、测量脚本和回归证据提交为 `1ccf8ec86b6f0dc09ec3d0528589021a27a6194f`。

**判定**　历史 10,000 份材料排程达到门槛，独立盲测未通过。Core-B 暂缓准入，C04 保持开放。

## 原问题复现

重新计算原 Core-A 生产 HTTP 原始归档，在 10,000 份材料的混合路径中，固定有答案题 Recall@5 为 91.67%，固定题遗漏 8/84（9.52%），实际排程 900 次遗漏 99/927（10.68%）。99 个遗漏都发生在候选生成时。下表每道题都返回 20 个候选，组内只有一个正文 SHA-256。遗漏的版本引用使用原金标 ID。六题在排程中的 72 次请求均出现遗漏。

| 冻结题号 | 未出现的必要来源 |
|---|---|
| a000 | 1@1、2@2 |
| a014 | 18@1 |
| a028 | 34@1 |
| a036 | 43@1、44@2 |
| a050 | 60@1 |
| a064 | 76@1 |

归档复算见 `verification/core-a1/ablation/archive/archived-http-recomputation.json`。原始数据和失败样例继续保存在原版本目录。历史 HTTP 请求使用冻结查询词，独立盲测另外使用完整自然语言问题。

## 工程核验

| 核验 | 执行命令 | 记录 |
|---|---|---|
| Go 静态及竞态检查 | `go vet -tags integration ./...`、`go test -race -count=1 ./...` | `verification/core-a1/go.log` |
| 历版后端短回归 | `sh integration/verify_v041.sh` | `verification/core-a1/legacy.log` |
| Core-A 工作流、公平性、故障恢复、权限、固定引用、历史迁移 | `python3 integration/{migration_core_a,core_a_acceptance,workflow_core_a_cases,workflow_core_a_fairness,context_core_a_cases}.py`（依次运行各脚本） | `verification/core-a1/core-regression.log` |
| 分组、反向关系、异文修订、身份撤销、快照幂等与历史页 | `python3 integration/context_core_a1_cases.py` | `verification/core-a1/context-cases.log` |
| 旧二进制生成 v6 数据，v7 最终 DDL 注入失败，升级及配对备份独立恢复 | `python3 integration/migration_core_a1.py` | `verification/core-a1/migration.log` |
| 前端类型、Lint、单元及构建 | `npm run typecheck`、`npm run lint -- --max-warnings=0`、`npm test`、`npm run build` | `verification/core-a1/frontend.log` |
| Windows Chrome 真实交互 | `python3 integration/workbench_browser_v06.py --windows-browser --out docs/verification/core-a1/browser-workbench`，另运行 `--core-a --out docs/verification/core-a1/browser-core` | `verification/core-a1/browser-{workbench,core}.log`、对应截图目录 |
| 冻结契约 | `python3 docs/core/contracts/check_examples.py --schema` | `verification/core-a1/contracts.log` |

以上短回归已正常结束。真实模型 tokenizer、跨会话上下文、动态预算和历史压缩继续留在 C04；人工签收及延期长稳保持开放。

## G0/G1/G2 配对实验

同一台单机、同一项目语料和预算，比较旧策略 G0、截断前正文分组 G1、分组加改进词法排序 G2。每种策略在 100、1,000、10,000 份材料上各运行 900 次。每个规模按并发 1/4/8 各做三轮，每轮 100 次真实 HTTP 请求，覆盖同样的 84 题再重复 16 次。共 8,100 次请求，HTTP 和读取失败均为零。历史基准发送冻结查询词；独立盲测发送原始自然问句。

| 材料数 | 策略 | 固定题初始候选召回 | 固定题 Recall@5 | 固定题 Precision@5 | 固定题遗漏 | HTTP 排程遗漏 |
|---:|---|---:|---:|---:|---:|---:|
| 100 | G0 | 100.00% | 100.00% | 23.33% | 0/84 | 0/927 |
| 100 | G1 | 100.00% | 100.00% | 23.33% | 0/84 | 0/927 |
| 100 | G2 | 100.00% | 100.00% | 23.33% | 0/84 | 0/927 |
| 1,000 | G0 | 91.67% | 91.67% | 21.11% | 8/84 | 99/927 |
| 1,000 | G1 | 100.00% | 100.00% | 23.33% | 0/84 | 0/927 |
| 1,000 | G2 | 100.00% | 100.00% | 23.33% | 0/84 | 0/927 |
| 10,000 | G0 | 91.67% | 91.67% | 21.11% | 8/84 | 99/927 |
| 10,000 | G1 | 100.00% | 100.00% | 23.33% | 0/84 | 0/927 |
| 10,000 | G2 | 100.00% | 100.00% | 23.33% | 0/84 | 0/927 |

每个规模有 72 道有答案题和 12 道无答案题，固定题分母共 84 个必要来源。实际 900 次排程含 927 个必要来源。10,000 份材料的执行加权 Recall@5 分别为 90.91%、100%、100%。G0 的 3,357 个材料候选名额中有 2,502 个重复，占 74.53%；G1/G2 都是 0/927。此指标按每次请求计算重复正文后累加，独立保留的图证据不计入材料名额。取前五个唯一来源组计算 Precision@5，少于五项时分母仍为五。G1 已经消除历史题的候选挤占，G2 在这批题上没有额外增加召回。

| 历史失败题 | 必要来源 | G0 完整取回次数 | G1 | G2 |
|---|---|---:|---:|---:|
| a000 | 1@1、2@2 | 0/18 | 18/18 | 18/18 |
| a014 | 18@1 | 0/18 | 18/18 | 18/18 |
| a028 | 34@1 | 0/9 | 9/9 | 9/9 |
| a036 | 43@1、44@2 | 0/9 | 9/9 | 9/9 |
| a050 | 60@1 | 0/9 | 9/9 | 9/9 |
| a064 | 76@1 | 0/9 | 9/9 | 9/9 |

在 10,000 份材料的 900 次排程中，六题合计出现 72 次，G0 全部缺少必要资料，G1 和 G2 全部取回；两个策略的 112,500 个出处条目分别通过身份、正文与返回区间核查。各规模跨项目泄漏、不可映射来源、无效出处、组成员数不一致与预算违规均为零。测量及复算资料见[逐请求 HTTP 归档](verification/core-a1/ablation/paired-http-raw.jsonl.gz)、[81 个实验格的汇总](verification/core-a1/ablation/paired-http-summary.json)、[独立复算](verification/core-a1/quality-audit.json)及[历史逐题哈希](verification/core-a1/historical-duplicates.json)。

## 独立盲测

15 个留出手册族共 150 道中英文有答案题和 15 道无答案题，三种策略均完成 165 次请求。完整语料、金标及组合文件的初始 SHA-256 全部复核一致。金标由独立编写者生成，排序代码在揭晓之前冻结，人工专业签收仍待完成。每题每策略执行一次，此处固定题与实际请求的分母相同。

| 策略 | 固定来源 Recall@5 | Precision@5 | 最终必要来源遗漏 | 无答案题返回内容 | 同时选入旧版材料的有答案题 |
|---|---:|---:|---:|---:|---:|
| G0 | 21.33% | 4.27% | 118/150（78.67%） | 0/15 | 32/150 |
| G1 | 21.33% | 4.27% | 118/150（78.67%） | 0/15 | 32/150 |
| G2 | 66.00% | 13.20% | 51/150（34.00%） | 4/15 | 99/150 |

G2 的 51 个遗漏均未进入候选，预算导致的必要来源遗漏为零。99 题的实际摘录完整包含金标字节范围，但摘录边界都比金标宽；严格边界相等为 0 题。G2 声明的 402 个区间全部逐字节匹配来源，四项授权与跨项目拒绝均通过。检索到的旧版在其自身版本下可追溯，但它仍是回答当前版问题时的干扰资料。盲测未达到冻结的 Recall@5 ≥85% 与最终遗漏 ≤10% 门槛。结果取自原始 HTTP 的独立复算，保留了初版评分器的输出；复算分别统计前五排名、最终选集和真正声明了字节区间的候选。[原始 HTTP](verification/core-a1/blind/live-http-summary.json.gz) · [复算结果](verification/core-a1/blind/live-http-rescored-summary.json) · [冻结清单](verification/core-a1/blind/manifest.json)

G2 盲测遗漏集中在中文问题：英文 75 题中遗漏 1 个必要来源（Recall@5 为 98.67%），中文 75 题中遗漏 50 个（33.33%）。G0/G1 的英文 Recall@5 均为 42.67%，中文均为 0%。仅凭这组数据无法把差距归因于分词、词汇匹配或版次筛选中的某一项。历史混合语料中的 12 道成对题也分别核查原指南与修订公告：G0 两侧在实际排程中各遗漏 27/135，G1/G2 两侧均为 0/135。

## 性能与资源

环境为 Intel Core i9-14900HX、WSL2 Linux 6.18.58.1、Go 1.26.8、PostgreSQL 18.6、本地 HTTP。以下复测使用 10,000 份授权材料、另一项目的 20 份副本和 12 条固定版本边。每条路径各 2,700 次请求，以并发 1/4/8 分三轮，每格 100 次。轮间轮换策略顺序；每种策略先预热一次，不清理 OS 缓存。分位数按全部 900 个样本的近秩计算，吞吐用 900 除以九个实验格总时长。全部请求均成功。

| 测量路径 | 策略 | P50 ms | P95 ms | P99 ms | 请求/s | Go 峰值 RSS MiB | PG 进程树峰值 RSS MiB | PG 执行 ms/请求 |
|---|---|---:|---:|---:|---:|---:|---:|---:|
| 准备 POST | G0 | 15.26 | 36.06 | 45.24 | 132.49 | 20.25 | 495.86 | 4.18 |
| 准备 POST | G1 | 16.65 | 30.31 | 36.24 | 147.11 | 20.39 | 487.66 | 4.33 |
| 准备 POST | G2 | 17.95 | 32.86 | 39.56 | 136.55 | 20.34 | 502.05 | 5.27 |
| 准备＋全部出处及校验 | G0 | 22.91 | 47.76 | 61.28 | 106.27 | 20.06 | 472.55 | 4.19 |
| 准备＋全部出处及校验 | G1 | 23.26 | 122.01 | 179.22 | 68.37 | 20.18 | 486.89 | 4.52 |
| 准备＋全部出处及校验 | G2 | 24.78 | 123.51 | 175.46 | 65.13 | 19.93 | 492.99 | 5.45 |

首轮完整消融中，三种策略全量读取的 P95 为 46.75、148.75、110.45 ms。独立轮换次序复测为 47.76、122.01、123.51 ms。G1/G2 的全量读取均超出 G0 的 20% 退化观察线。两者在首轮各核对 112,500 条出处并额外读取 1,215 页；G0 核对 3,465 条，无额外分页。准备 POST 的复测 P95 在 G1/G2 均低于 G0。可复现的代价出现在读取全部同文出处的整条路径，其中包括 HTTP 往返及客户端逐条校验。初次 G1 的 P99 为 1,764.87 ms，轮换复测为 179.22 ms，这个尾部尖峰保留在原始数据中。PG RSS 为各进程采样值之和，可能重复计入共享页。PG 语句执行时间来自隔离库中的 pg_stat_statements。

[准备 POST 原始样本与资源](verification/core-a1/prepare-perf/summary.json) · [完整读取复测](verification/core-a1/full-read-retest/summary.json) · [完整消融汇总](verification/core-a1/ablation/paired-http-report.md)

## 补充压力样例

额外的目录压力集有 64 份相同正文的目录、24 份结构近似但字节不同的修订注记，以及结论相反的两版手册。中英文问题各需两条出处，另有一个无答案查询。G0 遗漏 4/4 个必要来源，G1 和 G2 均为 0/4；实际返回的出处、版本摘要和摘录逐条核对。此定向压力集的结果与家族留出盲测分开记录。[压力语料](verification/core-a1/catalog-stress/fixture.json) · [实际响应](verification/core-a1/catalog-stress/results.json)

单独冻结的版本与反驳压力集包括 4 道有答案题和 2 道无答案题，每种策略的必要来源分母为 5。G0、G1 各遗漏 5/5；G2 遗漏 2/5（40.00%），有答案题宏 Recall@5 为 75.00%。G2 三次返回了同文出处组，实际 9/9 条出处通过核查。涉及两个版本的中文问题仍缺两侧来源，两道无答案题均返回空结果。此集与主盲集分别计分。[原始响应](verification/core-a1/blind/stress/live-http-summary.json.gz) · [纠正评分字段后的复算](verification/core-a1/blind/stress/live-http-rescored-summary.json)

## 复核入口与准入

| 检查 | 从仓库根运行的命令 |
|---|---|
| 原 HTTP 失败样例 | `python3 integration/core_a1_historical_failures.py` |
| 三组完整消融 | `python3 integration/core_a1_ablation.py --out /tmp/aegis-a1-fresh/paired-http-summary.json` |
| 复核已归档的 81 格逐样本数据 | `python3 integration/core_a1_quality_report.py` |
| 主盲集 | `python3 integration/core_a1_blind_eval.py --production-freeze-sha 0e68628fdfce713d83e7d94cb438852059d2e205 --out /tmp/aegis-a1-blind/live-http-summary.json` |
| 独立压力样例 | `python3 integration/core_a1_blind_stress.py --production-freeze-sha 0e68628fdfce713d83e7d94cb438852059d2e205 --out /tmp/aegis-a1-stress/live-http-summary.json`；`python3 integration/core_a1_catalog_stress.py` |
| 性能复测 | `python3 integration/core_a1_prepare_perf.py` 测准备回执，追加 `--with-sources` 测完整读取；`--summarize-only` 复算已有样本 |

在单独的工作树或副本中重跑可保留本次所有原始文件。基准均使用临时 PostgreSQL 实例和自制普通材料。首轮主机中断、建库和夹具错误均保留说明；附加压力集首轮未持久化的请求不计入分母。主盲集初版评分将没有声明区间的元数据也纳入区间分母；正式验收依据原始 HTTP 的离线复算，原评分保留可查。

**Core-B 整体准入暂缓。** 历史结果证明正文分组解决了重复目录挤占，独立盲测证明词法排序仍会遗漏普通资料。下一轮对版次约束、中英文问句词项及语义候选设计预注册对照，再使用新家族盲测。C04 的真实 tokenizer、跨会话检索、动态预算与历史压缩继续开放；人工专业签收及此前延期的两项长稳测试维持原状态。[策略与实验设计](core/RETRIEVAL_QUALITY.md) · [ADR 0009](adr/0009-context-content-groups.md) · [技术债务](TECHNICAL_DEBT.md)
