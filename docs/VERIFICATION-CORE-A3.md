# Core-A.3 多语言检索验收

基线工程 ab5a703，验收 66d1f49。分支 `dev/core-a3-retrieval`。G7 排序冻结于 `8f17bf3f3616bd853f954922dd7d4fdb8f376fff`，G8 冻结于 `cc36c273e261660523900fc5662c9fbe27d1fa41`，HTTP/前端与容量测试工程提交为 `4ef505dc6b69f61a1c8abfa47df1268ac405bcca`。

**G8 在新留出 B4 上达到总体及中英文查询的固定来源遗漏门槛，历史 B2 的英文查询仍超标。B4 有 8/16 道无答案题选入了资料。C04 继续开放，Core-B 使用显式来源。**

## 根因与工程改动

在 A.2 的逐来源分数上复算，G5 已命中、G6 丢失的 28 个跨语言来源各方向 14 个。它们均无词法命中，融合缩小了语义分值，28 个均低于该题的最终门槛，其中 16 个低于独立的 0.52 绝对门槛。G7 分别生成语义与词法候选，再做相关性、版次和预算判断。G8 额外用同手册族、同版次的唯一双向最近邻段落提供支持。G0–G6 仍保留原实现和实验。[逐题分数](verification/core-a3/g6-losses.json) · [检索与索引契约](core/CORE_A3_SEMANTIC.md)

## 固定来源覆盖与资料不足

固定来源按有答案题的必要来源计数，每组 60 项，每种提问语言 30 项。无答案题单独计数。B3 在 G7 首次实测后已披露，G8/B3 成绩属于回归。B4 在 G8 冻结后用不同手册族封存，包含同版不同章节和单语材料。两策略在 B4 均完成 76/76 次真实 HTTP 查询。[B3 封存更正与披露时间](verification/core-a3/holdout/seal-history.md) · [B4 封存与原始文件](verification/core-a3/holdout/b4/measurement-index.json)

| 题集 | 策略 | 总体遗漏 | 中文查询遗漏 | 英文查询遗漏 | 无答案误选 |
|---|---|---:|---:|---:|---:|
| B2 历史 | G7 | 6/60 | 1/30 | 5/30 | 8/30 |
| B2 历史 | G8 | 4/60 | 0/30 | 4/30 | 8/30 |
| B3 | G7 | 7/60 | 0/30 | 7/30 | 5/16 |
| B3 | G8 | 0/60 | 0/30 | 0/30 | 5/16 |
| B4 独立留出 | G7 | 6/60 | 6/30 | 0/30 | 8/16 |
| B4 独立留出 | G8 | **3/60** | **3/30** | **0/30** | **8/16** |

B4 的固定来源 Recall@5 为 59/60，两策略相同。G8 最终选入 57/60 个指定来源，若允许有固定出处的等价译文，58/60 题至少有一条可接受来源。只计指定来源时 Precision@5 为 59/300。3 个遗漏都属于隐式当前版，两个为中文问英文手册，一个为中文问中文手册。显式当前版与显式历史版分别为 12/12。选入记录的版次、出处摘要、字节范围、预算违规和跨项目曝光均为零。B4 四类无答案题各 4 道，误选数分别为同版冲突 3、未记载 2、缺少译本 2、答案仅在无权项目 1；后一项选中了本项目干扰材料。测试只评价准备好的来源，未评价答案生成。[B4 配对对照](verification/core-a3/holdout/b4/paired-comparison.json) · [语言、版次及无答案明细](verification/core-a3/holdout/b4/g8.metrics.json) · [B2 G8](verification/core-a3/historical-b2-g8-summary.json)

## 平台与回归验收

| 范围 | 实测证据 |
|---|---|
| HTTP 语义编码、模型固定 | 本机运行校验过的 MiniLM ONNX 权重。独立测试原生 HTTP 端点、384 维向量、UTF-8 范围、确定性和错误模型 400。平台测试使用本机 HTTP 到 WSL/Windows 管道适配，运行同一模型。[原生实测](verification/core-a3/encoder-native.log) |
| 索引更新、授权与恢复 | owner 登记、同摘要复用、历史/当前/指定版、跨项目拒绝、撤权后重加、审计失败回滚、实例重启、索引和准备快照随整库与 Blob 配对恢复成功。[API 回归](verification/core-a3/http-regression.json) |
| 组件迁移 | 从真实 66d1f49 程序创建含材料和外部 Blob 的历史库；故障注入回滚、重复升级、升级前后独立恢复和原文逐字节检验通过。[迁移原始结果](verification/core-a3/migration.log) |
| 前端与旧版 | Chrome 实测登记、G8 选择、检索、出处与刷新恢复。17 页工作台、10,000 节点分页、跨项目/撤权清理、Core-A 工作流、A.1 归属、A.2 迁移与 v0.1–v0.4.1 短回归通过。[浏览器](verification/core-a3/browser-g8.log) · [截图](verification/core-a3/browser/prepared-search.png) · [历史回归](verification/core-a3/prior-short.log) |
| 构建 | Go vet、Go race、前端类型检查/构建、Lint 与单元测试。[Go](verification/core-a3/go-race.log) · [前端](verification/core-a3/frontend-semantic.log) |

## 有鉴权的 HTTP 检索容量

单机 PostgreSQL 上使用一个精确匹配来源和大量正文相同、主题无关的材料。固定向量只在字节相同的干扰正文之间复制，各材料仍有独立 ID，检索请求经过真实编码器、SQL、授权、准备与审计。每格 3 轮，每轮 100 次，2,700/2,700 次索引材料数量及选集断言通过。分位数按汇总后的 300 个观测取最近秩。每个规模有独立装载后首查，未清空操作系统缓存。RSS 为服务进程至该时点的高水位。

| 材料数 | 并发 | P50/P95/P99（毫秒） | 请求/秒 | 峰值 RSS（KiB） |
|---:|---:|---:|---:|---:|
| 100 | 1 | 18 / 22 / 24 | 53.2 | 18,708 |
| 100 | 4 | 24 / 36 / 73 | 148.2 | 19,924 |
| 100 | 8 | 38 / 69 / 80 | 96.4 | 19,924 |
| 1,000 | 1 | 73 / 84 / 93 | 13.5 | 20,448 |
| 1,000 | 4 | 101 / 108 / 148 | 39.0 | 21,612 |
| 1,000 | 8 | 146 / 178 / 220 | 50.4 | 25,420 |
| 10,000 | 1 | 618 / 693 / 779 | 1.6 | 29,756 |
| 10,000 | 4 | 785 / 848 / 935 | 5.0 | 53,636 |
| 10,000 | 8 | 1,041 / 1,119 / 1,168 | 7.4 | 84,628 |

采用全项目索引扫描。该负载衡量读取和持久化，不覆盖万份互不相同的长手册、线上混合查询、G8 相对 G7 的同规模尾延迟、真实生成模型 Tokenizer 或 16 MiB 文件进入语义索引。原始数据包含逐请求选择、遗漏原因、耗时、CPU ticks、数据库计数差值和吞吐。[原始测量](verification/core-a3/capacity-full.json) · [逐请求轨迹](verification/core-a3/capacity-full.traces.jsonl.gz)

## 复跑

在仓库根目录设置本机 PostgreSQL、Go、已安装的前端依赖及编码器环境。验收端可设置 AEGIS_ENCODER_PYTHON 与 AEGIS_ENCODER_MODEL_DIR，或指定已启动的回环 AEGIS_EMBEDDING_URL。盲测评估可直接使用已公布且验证摘要的自制明文语料。

```sh
go vet ./...
go test -race -count=1 ./...
python3 integration/core_a3_diagnose.py
python3 integration/migration_core_a3.py
python3 integration/core_a3_acceptance.py
python3 integration/core_a3_historical.py --strategy g8
python3 integration/core_a3_holdout.py docs/verification/core-a3/holdout/b4/g8.jsonl --fixture-dir docs/verification/core-a3/holdout/b4 --dataset-id CORE-A3-B4-HOLDOUT
python3 integration/core_a3_capacity.py --samples 100 --out /tmp/aegis-capacity.json
python3 integration/browser_core_a3.py --windows-browser
sh integration/verify_v041.sh
```

Core-C 可设计与固定来源的接口联调。自动选材用于事实确认的准入仍待无答案判别、历史分语言回归和独立人工复核。审计导出尾延迟进入 v0.8 性能专项。真实 Tokenizer、历史压缩、动态预算与跨会话知识继续开放。
