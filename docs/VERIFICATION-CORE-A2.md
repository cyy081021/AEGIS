# AEGIS Core-A.2 工程验收

**Core-B 整体准入暂缓，C04 继续开放。** 服务端 G3/G4 修复了披露题集的必要来源遗漏，但在新手册族中各遗漏 30/60。离线多语言 Embedding 在相同独立集只遗漏 2/60，同时在 30/30 道无答案题中选入内容。生产工作台继续使用 G2。人工签收仍待完成。

基线为 `88dcca74ac6c4ad87cbd4ebd92296d96f52939ca`，G2–G6 分组、排名及预算规则冻结提交为 `f629866be34a799f84426511534f6d077b3c3c76`。新盲集揭晓后的代码调整限于结果归档路径、评估、回归与读取处理器。旧冻结策略、历史语料、金标及历史验收原件保留。分支为 `dev/core-a2-multilingual-retrieval`。

实现、评测脚本及原始证据提交为 `ab5a70322c5e23062d0860f58d8a546fc0a8f902`。

## G2 根因

PostgreSQL 18.6 使用历史分块函数和查询词典回放了 150 道有答案题，逐题关联原 HTTP 返回的固定版本正文。51 次失败的候选数全部为零；正确材料没有缺少数字词项，没有受到其他严格命中压制。所有失败均触发 55% 覆盖门槛。只统计相邻汉字对时，50 道中文失败题的最佳块覆盖率介于 16.67% 与 46.15%。例如英文离线更改题共享 5/10 个完整词项，最低需要 6 个；对应中文问法命中 7/23，最低需要 13 个。问句与手册措辞差异形成的未命中词项可在逐题记录中查看。[失败分类与 PostgreSQL 回放](verification/core-a2/diagnosis/README.md) · [完整词项与原始请求索引](verification/core-a2/diagnosis/per-question.jsonl.gz)

独立的普通文档对照另外证实两种机制。加入严格匹配的目录后，G2 候选从指南变成仅目录，G3/G4 同时保留指南与目录。在相同问句中加入普通数量 3，G2 从返回指南变为零候选，G3/G4 均保留指南。明确指定 version 2.0 时，G2/G4 返回新版，G3 同时返回两版。数字对自然提问与显式版本限定的作用随语境而变。旧相邻字对机制仍用于 G2，并作为新索引的词法来源。[对照题、原文及逐请求数据](verification/core-a2/history/http.json.gz)

## 披露题集回归

| 策略 | 中文遗漏 /75 | 英文遗漏 /75 | 合计遗漏 /150 | Recall@5 | 无答案误选 /15 |
|---|---:|---:|---:|---:|---:|
| G2 历史词法 | 50 | 1 | 51 | 66.00% | 4 |
| G3 自然问句词法 | 0 | 0 | 0 | 100.00% | 11 |
| G4 词法与汉字匹配 | 0 | 0 | 0 | 100.00% | 11 |
| G5 本地 Embedding | 7 | 18 | 25 | 77.33% | 14 |
| G6 词法与语义混合 | 1 | 3 | 4 | 97.33% | 11 |

这 15 个旧手册族的当前版包含双语正文。另在 10,000 份材料、20 份跨项目副本和 12 条边的历史固定题集回放，每个 HTTP 策略各跑 84 题，G2/G3/G4 均保留 84/84 个必要来源，失败及来源检查错误为零。新增索引表及其索引合计 22,011,904 字节。该次规模回归每组只跑一轮，耗时不作为趋势证据。[手册回归](verification/core-a2/history/summary.json) · [10,000 份材料回归](verification/core-a2/scale/summary.json)

## B2 独立盲测

15 个新手册族，四个问句→目标正文方向各 15 道可答题，另有中英文各 15 道无答案题。60 份项目内单语现版或旧版手册，另设 15 份跨项目干扰材料。语料规范化 SHA-256 为 `07d90559db6e2913af73c8d48c0ed4a3d7d0f8093847d4192d65733bddc73fb8`，金标为 `9518923bc1bf2101be842566b48aff52960f556f36255f114eaaa63f34bcf751`。先前 B1 因问句混语、正文双语未被采用，其封存文件与说明保留。B2 的问句、正文与金标字节范围分别核验；许多同族中英手册表达相同事实，因此指标衡量取回指定来源与版次的能力。[B2 封存清单](verification/core-a2/blind/b2/manifest.json) · [此前 B1 的局限](verification/core-a2/blind/README.md)

| 策略 | 英→英 | 英→中 | 中→中 | 中→英 | 中文遗漏 /30 | 英文遗漏 /30 | 总遗漏率 | 无答案误选 /30 | 金标与同族旧版同时选入 /60 |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| G2 | 15 | 0 | 12 | 0 | 18 | 15 | 55.00% | 13 | 27 |
| G3 | 15 | 0 | 15 | 0 | 15 | 15 | 50.00% | 20 | 30 |
| G4 | 15 | 0 | 15 | 0 | 15 | 15 | 50.00% | 22 | 30 |
| G5 | 15 | 14 | 15 | 14 | 1 | 1 | 3.33% | 30 | 58 |
| G6 | 15 | 0 | 15 | 0 | 15 | 15 | 50.00% | 23 | 30 |

方向列为实际选入的固定金标来源数，每列分母 15。候选全集、前五与最终选集各自独立计量，本轮三者的金标命中数分别都为 27、30、30、58、30，金标区间包含数也同序相等。以固定来源版本去重，Recall@5 为 45%、50%、50%、96.67%、50%，Precision@5 为 9%、10%、10%、19.33%、10%（每组 60×5 个名额）。原评分器另报按结果条目计算的 Precision；同一来源的材料条目与图条目可同时占名额。无答案误选统计有内容进入上下文的题数。检索没有生成最终答案，实际答案正确率未测。[HTTP 抓取](verification/core-a2/blind/b2/live-http-summary.json.gz) · [按原始 HTTP 独立复算](verification/core-a2/blind/b2/independent-audit.json) · [G5/G6 全部分数与字节范围](verification/core-a2/semantic/blind/samples.jsonl.gz)

### 单语项目对照

将同一 B2 语料机械分成只含中文和只含英文的两个可见项目。按冻结的查询方向发送相同问题；无答案题发送到与问题同语言的项目。从而可以检验仅有跨语言材料时的召回。排序与阈值保持冻结。此对照与 B2 共用手册和问题，不合并分母。

| 策略 | 英→英 | 英→中 | 中→中 | 中→英 | 总遗漏 /60 | 无答案误选 /30 |
|---|---:|---:|---:|---:|---:|---:|
| G2 | 15 | 0 | 12 | 0 | 33 | 13 |
| G3 | 15 | 5 | 15 | 0 | 25 | 20 |
| G4 | 15 | 5 | 15 | 0 | 25 | 22 |
| G5 | 15 | 15 | 15 | 15 | 0 | 29 |
| G6 | 15 | 9 | 15 | 6 | 15 | 23 |

G5 是本轮唯一在主盲集和分区对照都达到来源遗漏 ≤10%、各语言建议遗漏 ≤10%、Recall@5 ≥85% 的策略。其无答案与过期版本表现，以及披露手册中 25/150 的遗漏，阻止默认上线。G6 的固定融合规则在主盲集两种跨语言方向均丢掉了 G5 能取回的来源。[五组同口径汇总](verification/core-a2/quality-comparison.json) · [单语项目 HTTP](verification/core-a2/language-control/http.json.gz) · [单语项目语义原始分数](verification/core-a2/semantic/language-control/samples.jsonl.gz)

## 运行环境与读取性能

HTTP 服务和临时 PostgreSQL 在 WSL 运行；本地 MiniLM 通过 Windows CPU ONNX Runtime 1.23.2 执行。量化权重和 tokenizer 均固定版本、校验 SHA-256，并在仓库之外加载。B2 的实际 Python 推理进程峰值工作集约 525.4 MiB；实验没有对外发送问题和材料。最初采集到的 Windows venv 启动器内存已标记排除，正式结果从实际评估进程取峰值。该模型的 Tokenizer 只用于 Embedding 编码，平台预算仍用 fixture-codepoint@1。[依赖、许可与策略](core/CORE_A2_PROTOCOL.md) · [B2 进程资源](verification/core-a2/semantic/blind/resources.json) · [语义模型与版本](verification/core-a2/semantic/blind/summary.json)

主盲集每个 HTTP 策略各执行 90 次快照准备与读取。G2/G3/G4 的 P50 分别为 16.47/17.23/18.19 ms，P95 为 19.94/20.16/21.46 ms，P99 为 51.95/38.82/42.27 ms（nearest-rank）。吞吐分别为 58.7/56.3/53.2 题每秒，Go 服务峰值 RSS 为 17.75/18.16/18.09 MiB。离线语义评估的模型加载为 0.74 秒，建索引为 0.36 秒。两种执行方式的端到端成本需要分别解读。[服务端数据](verification/core-a2/blind/b2/live-http-summary.json) · [离线数据](verification/core-a2/semantic/blind/summary.json)

下表将旧版与仅替换出处读取处理器的版本配对，固定 Core-A.1 其余代码及 schema 7。每条路径每版本 150 次，分三轮，并发 1、4，合计 1,200 个实测操作。准备路径分别新建快照并检查规范化结果一致。其余三条路径读取同一不可变快照，完整读取每次 10 页、100 条出处，HTTP 响应体总计均为 24,074 字节。

| 路径 | 旧→新 P50（ms） | 旧→新 P95（ms） | 旧→新 P99（ms） |
|---|---:|---:|---:|
| 快照准备 | 30.50 → 30.42 | 37.90 → 36.58 | 44.82 → 39.70 |
| 浏览一页 | 5.54 → 5.43 | 7.88 → 6.73 | 33.45 → 33.29 |
| 完整出处 | 63.59 → 60.47 | 95.52 → 98.03 | 105.14 → 100.86 |
| 客户端快照出处审计导出 | 59.92 → 58.94 | 80.81 → 76.06 | 302.30 → 303.15 |

逐页查询减少一次往返后，完整读取的中位数下降，但 P95 上升；审计导出的 P99 仍超过 300 ms。导出为 100 条、33,684 字节的具名快照出处 JSONL。每格两个版本共用 PostgreSQL，吞吐与数据库资源按共享运行区间报告。读取端的超大游标、旧版单出处末页、撤权和跨项目用例均通过。[环境与返回字节](verification/core-a2/read-perf/README.md) · [逐次配对测量](verification/core-a2/read-perf/paired-raw.jsonl) · [资源与正确性](verification/core-a2/read-perf/paired-summary.json)

另用同一方法将旧、新服务分开计时，按轮交换先后顺序，补测 1,200 次。600 对业务结果摘要与返回内容字节数逐一相等。各版本单独计时后得到如下数据。

| 路径 | 旧→新 P95（ms） | 旧→新吞吐（操作/秒） | 旧→新出处 SQL 次数（各 150 次操作） |
|---|---:|---:|---:|
| 快照准备 | 39.13 → 41.71 | 54.59 → 53.04 | 0 → 0 |
| 浏览一页 | 8.91 → 7.22 | 210.43 → 239.79 | 300 → 150 |
| 完整出处 | 91.41 → 85.90 | 27.27 → 27.96 | 3,000 → 1,500 |
| 快照出处审计导出 | 75.63 → 203.54 | 26.15 → 25.85 | 3,000 → 1,500 |

两种安排都测到单页 P95 下降。整组读取 P95 的变化方向随安排改变。审计导出在并发 4 的分开计时中出现较长尾部，新版三轮 P95 依次为 323.48、66.82、207.27 ms，原因尚待定位。旧、新 Go 进程在该路径的峰值 RSS 分别为 19.21、19.43 MiB。每页出处查询次数减半可由独立 PostgreSQL 计数确认，端到端的导出尾延迟仍是技术债务。[逐轮延迟、资源与 SQL 完整记录](verification/core-a2/read-perf/isolated/paired-summary.json) · [原始配对样本](verification/core-a2/read-perf/isolated/paired-raw.jsonl)

## 回归及证据

| 项目 | 结果与入口 |
|---|---|
| Go 检查与历版后端短回归 | `sh integration/verify_v041.sh` 通过，包括 go vet、race、历史服务/容器、执行、模型、授权和公共 API。见[日志](verification/core-a2/regression/prior-short.log)。 |
| 最终读取处理器复核 | `go vet ./...`、`go vet -tags integration ./integration`、`go test -race -count=1 ./...` 及 `python3 integration/context_core_a1_cases.py` 均通过。[最终运行记录](verification/core-a2/regression/final-checks.log) |
| Core-A 与 Core-A.1 | 历史迁移、工作流幂等及公平性、上下文、固定出处、跨项目与成员代次回归通过。见[工作流](verification/core-a2/regression/core_a_acceptance.log)和[来源](verification/core-a2/regression/context_core_a1_cases.log)。 |
| v7→v8、备份及恢复 | `python3 integration/migration_core_a2.py` 使用 88dcca74 构建旧程序，验证晚期 DDL 失败保留 v7、索引回填、重复迁移、历史快照、固定出处、Blob 与 v7/v8 独立恢复。首次测试夹具材料名与已有制品同名导致 HTTP 409，修正夹具名称后通过。[首次日志](verification/core-a2/regression/migrate7.log) · [复测](verification/core-a2/regression/migrate7-retry.log) |
| 前端及真实浏览器 | 类型检查、Lint、测试、构建、Core-A 核心流程与 17 页工作台短回归通过。Windows 浏览器前两次在 WSL 端口对 Windows 可用前连接失败，增加从浏览器所在主机探测同一回环端口后通过。[构建](verification/core-a2/regression/frontend.log) · [Core-A](verification/core-a2/regression/browser-core.log) · [工作台](verification/core-a2/regression/browser-workbench-final.log) |
| 权限、来源与预算 | B2 真实服务的 4 个负向探针通过。对两个语料分区分别复核 270 个 HTTP 快照，校验原始响应哈希、材料/图节点身份、固定版本映射、选入字节范围和预算。本地 G5/G6 的合成材料按项目筛选；服务端动态撤权尚未集成到语义检索。 |
| 后续验收 | 无答案判别、冲突版次共选、线上语义权限、真实回答质量，以及 C04 的生产 Tokenizer、动态预算、跨会话和历史压缩仍开放。人工专业签收及原 2/4 小时长稳继续延期。 |

## 复算命令

从仓库根使用 Go、PostgreSQL 与 Python 的本地 WSL 环境。语义评估命令使用已安装固定版本 numpy 2.2.6、tokenizers 0.22.1、onnxruntime 1.23.2 的独立 Python。将新实测写入独立工作副本可保留本轮的原始证据。

```sh
python3 integration/core_a2_diagnose.py
python3 integration/core_a2_history.py
python3 integration/core_a2_scale.py
python3 integration/core_a2_blind_eval.py --production-freeze-sha f629866be34a799f84426511534f6d077b3c3c76 --dataset-dir docs/verification/core-a2/blind/b2 --out docs/verification/core-a2/blind/b2/live-http-summary.json
python3 integration/core_a2_language_control.py
python3 integration/core_a2_audit.py --fixture docs/verification/core-a2/blind/b2 --raw docs/verification/core-a2/blind/b2/live-http-summary.json.gz --out docs/verification/core-a2/blind/b2/independent-audit.json
python3 integration/core_a2_audit.py --fixture docs/verification/core-a2/language-control --raw docs/verification/core-a2/language-control/http.json.gz --out docs/verification/core-a2/language-control/independent-audit.json
python integration/core_a2_profile.py --dataset historical --lexical-http docs/verification/core-a2/history/http.json.gz --model-dir "$MODEL_DIR" --out docs/verification/core-a2/semantic/historical/resources.json
python integration/core_a2_profile.py --dataset blind --blind-dir docs/verification/core-a2/blind/b2 --lexical-http docs/verification/core-a2/blind/b2/live-http-summary.json.gz --model-dir "$MODEL_DIR" --out docs/verification/core-a2/semantic/blind/resources.json
python integration/core_a2_profile.py --dataset blind --blind-dir docs/verification/core-a2/language-control --lexical-http docs/verification/core-a2/language-control/http.json.gz --model-dir "$MODEL_DIR" --out-dir docs/verification/core-a2/semantic/language-control --out docs/verification/core-a2/semantic/language-control/resources.json
python3 integration/core_a2_quality_tables.py
python3 integration/core_a2_read_perf.py
```
