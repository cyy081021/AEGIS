# Core-C.3 历史失败复核

## 数据与分母

B2 与 B4 都是已披露的回归集。本轮将原语料重新登记到隔离的 PostgreSQL 项目，使用固定的本地多语言 MiniLM 和冻结的 G8，经真实 Go HTTP 路由逐题检索。B2 保留原请求的默认当前版范围，B4 仅传原请求声明的版本和历史标志。两批分别有 90 和 76 次请求、60 和 60 个必要来源。B2 的历史指标按固定来源身份计数，B4 还要求选中的字节范围覆盖金标。模型回答由另一套实验评价。

复算器用持久化回执、正文摘要、原始字节范围、项目及登记版本还原来源。两批候选顺序、最终选择、逐题遗漏、无答案误选标志与回执状态，合计 166 题均与历史记录一致。下述排名是当次请求的返回顺序；G8 为诊断而附加的版本拒绝项从候选数排除。开发夹具另验证 `search_id` 与选中摘录在同一用户的 v2 快照中绑定、另一项目返回 HTTP 403、指定不存在的版本时得到零来源。[G8 原始回执及复算结果](../verification/core-c3/retrieval/) · [复算入口](../../integration/core_c3_historical.py)

## 1. B2 英文必要来源遗漏

英文 4/30（13.33%），中文 0/30，总体 4/60（6.67%）。四条必要资料均在初始候选前二。冻结 G8 在整个项目的适用候选最高语义分低于 0.66 时给全组标记 `insufficient_relevance`。四次请求均因此选入零份资料，未进入预算筛选。英文同语言和英问中档各占两条。[逐样本原始回执](../verification/core-c3/retrieval/historical-b2.jsonl.gz) · [B2 逐题复算](../verification/core-c3/retrieval/b2-diagnosis.json) · [冻结排序策略](../../internal/server/semantic_rank.go)

| 题号 | 必要来源候选名次 | 该来源语义分 | 当次最高语义分 |
| --- | ---: | ---: | ---: |
| b2-13-q1 | 1 | 0.6559 | 0.6559 |
| b2-13-q2 | 2 | 0.6382 | 0.6504 |
| b2-14-q1 | 2 | 0.6077 | 0.6559 |
| b2-14-q2 | 2 | 0.6165 | 0.6165 |

## 2. B4 无答案题选材

16 题中有 8 题选入超出该题允许集合的资料。按互斥的金标成因分组，同版记录相互矛盾 3/4，未记载该属性 2/4，缺少指定语言的译名 2/4，仅在其他项目存在所需资料 1/4。后者选中的是本项目其他材料，所有回执的项目身份均与登记记录一致。八题最高语义分为 0.6782–0.8710，均通过相关性门槛。G8 的选材依据覆盖相关词和语义相近的段落，未检验问题要求的事实、译名或唯一结论是否成立。原回归集没有生成模型回答，无法从此数推断八次错误回答。[B4 逐题、选入文档及分数](../verification/core-c3/retrieval/b4-diagnosis.json) · [B4 原始语料与允许来源](../verification/core-a3/holdout/b4/core-a3-holdout.json)

## 3. B4 隐式当前版本

隐式当前版 3/36（8.33%），显式当前版 0/12，显式历史版 0/12。三条必需来源均登记为当前版。服务没有给这三条返回版本不符或预算超限原因。三条发生在两个不同文本的问题上，有两题使用相同中文问题、指定不同语言的固定金标。[本轮全部 G8 回执](../verification/core-c3/retrieval/historical-b4.jsonl.gz) · [检索与选材实现](../../internal/server/semantic.go)

| 题号 | 最早可见的遗漏环节 | 记录 |
| --- | --- | --- |
| b4-zh_to_en-03 | 候选生成 | 要求的英文版未进入两个通道的候选并集。池内最高分 0.6176，整组也过不了 0.66 门槛。公开回执未记录池外文档的完整通道名次。 |
| b4-zh_to_zh-03 | 全查询弃选 | 要求的中文版排第 1，语义分 0.6176，全组被标记为 `insufficient_relevance`。 |
| b4-zh_to_en-13 | 候选选择 | 英文固定来源排第 4，语义分 0.6584；同一查询最高 0.8291，单来源下限约 0.6691，最终标记为 `weak_support`。中文版进入选集。 |

冻结策略首先按项目和版次限定范围，再分别取词法与语义候选，合并后作相关性判断。译本命中与指定来源命中使用不同分母。上述三个结果说明隐式当前版切片内的下游遗漏，尚不能证明系统误解了“当前”或调用者应强制传入金标版号。[源码中的候选、阈值与平行段落](../../internal/server/semantic_rank.go)

## 4. C.1 多来源漏答与矛盾限制

原归档及本轮两个重放中，三来源请求的实收消息均在第一条执行输出登记 `paper.count=7`。原始输出、解析产物和文字观察同时在场。三次回答均只复述“一条 paper 记录”，遗漏请求的数值。固定来源、传输和实际输入在这一例已核验，问题发生在读数、生成回答的阶段。样本不足以把原因进一步归结为特定提示措辞、来源数量或模型架构。

单来源对照的历史回答逐字引用含 7 的 JSON，却又声称其中没有所问信息。本轮在冻结 C.1 代码和当前模型调用路径上重放，实收仍有 7；前者仅回答 public_id，后者甚至否认 paper 出现在数组中，两者均漏掉计数。错误措辞有变化，不能声称生成结果逐字复现。当前完整旧脚本先因固定组件版本断言（期望 2，当前 3）中止；当前模型子套件另行通过，日志保留两者。各回执均可从 wire SHA 和逐序号 source 消息定位。[C.1 原始模型回执](../verification/core-c1/joint-model.json) · [冻结代码重放](../verification/core-c3/regressions/c1-replay/frozen-joint/joint-model.json) · [当前模型路径重放](../verification/core-c3/regressions/c1-replay/current-models/joint-model.json) · [旧脚本中止日志](../verification/core-c3/regressions/c1-replay/current-joint.log)

## 5. C.1 近窗口输出截断

历史和本轮的同条件组均为 12 次，输入 3858 Token、窗口 4096、输出预留 128、安全余量 64。可选元数据已按预算省略，必要资料完整进入请求。11/12 次模型用尽 128 个输出 Token，原始 `finish_reason=length`，返回正文解析为 JSON 失败；余下 1 次生成有效草稿。全矩阵每批另有 12 次必要来源溢出，于派发前拒绝，两类失败分别计数。此实验没有单独改变输入长度或输出预留量，故只能确认这组发生了输出截断。[C.1 全部试次](../verification/core-c1/platform-benchmark.json) · [本轮同条件试次](../verification/core-c3/regressions/c1-replay/platform.json)

## 6. C.2 压缩前后回答不完整

同一长会话的历史与本轮各有一对实收请求。按封存的 12 项金标逐项核验，两个条件送达的消息均含 12/12 项。未压缩输入 3161 Token，回答仅称已列出日期和数量，四项要求（两版日期和数量）命中 0/4。压缩后输入 1171 Token，保留新版日期 2032-04-16 和 11 卷，漏掉旧版日期 2032-04-09 和 17 卷，命中 2/4。两组均产生完整 JSON。事实在 wire 正文中、回答仍漏项，故这里可以定位到输入之后；单题的差异不支持对压缩改善模型正确率作普遍归因。[封存金标](../verification/core-c2/summary-and-gold.json) · [本轮未压缩实收](../verification/core-c3/regressions/joint/native-original.json) · [本轮压缩实收](../verification/core-c3/regressions/joint/native-packed.json)

## 7. C.2 短会话压缩负收益

取消和服务重启两个故障样本使用相同摘要、相同最终输入摘要和相同 wire 摘要，实测均从 646 增至 677 Token，增加 31（4.80%）。按唯一输入计只算一个短会话反例。两个调用均已派发，状态最终为 `unknown`；没有可评分的完成回答。封装带出处摘要的成本超过该例能省下的历史内容。长会话的 3161 → 1171（节省 62.95%）另报，两个长度点不能确定通用压缩临界点。[原始故障记录](../verification/core-c2/migration-and-faults.json) · [本轮故障重放](../verification/core-c3/regressions/joint/migration-and-faults.json) · [长会话配对](../verification/core-c3/regressions/joint/paired-measurements.json)

## 独立复算与复跑

仓库根目录的 Linux 验证环境中，以下命令只读原始回执，将指标、各阶段证据和新旧对照打印为 JSON。它重新读取必要来源、字节范围、原始请求和生成正文，不依赖汇总报告推导答案，另检查复算与已保存汇总一致。

```sh
python3 integration/core_c3_historical.py --rescore
```

需要重新测试真实 G8 时，按原集成环境配置 PostgreSQL、Go 和已登记的本地编码器。给 `--out` 传入全新路径；已有目录会在建库、启动服务前被拒绝。单独验证 G8 与固定来源绑定可追加 `--smoke-only`。

```sh
python3 integration/core_c3_historical.py --out /tmp/aegis-c3-g8-new-run
python3 integration/core_c3_historical.py --rescore --saved /tmp/aegis-c3-g8-new-run
```
