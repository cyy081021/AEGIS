# Context Selector 正式质量验收

**`llm_semantic_v1` 的正式语义选材验收未通过。** 40 道新留出题有 29 道结果可处理、27 道发布快照，必要来源遗漏率为 31.4%，必要事实片段遗漏率为 32.7%。这两个遗漏率优于同条件 G8。全量原文可装入目标时，直接提供的完整性更高。当前 Selector 继续由调用方显式启用，保持现有默认策略。

## 基线和计分

使用 `dev/context-llm-selector` 上的准备提交 `b0c3b29ab7c1a64ceae3d78696a5ea26000c536d`。160 道题各调用一次 DeepSeek Flash，包括 120 道已披露历史回归题及来自全新文档族的 40 道封存题。共用冻结 G8 候选、固定版本和目标模板。选材器看到的是候选原文片段，金标和等价来源答案独立用于离线计分。常规目标上限为 720 Token，两道预注册容量探测题为 216 Token。全部计划题保留在原分母。

官方模型通过隔离桥以 JSON Object 返回。Go 的请求、实际生效消息、固定范围、上游请求及原始回复均已归档。后续普通文档 Profile 用真实本地模板核算已发布上下文。历史集没有精确事实片段标注，事实统计使用必要文档全文作为保守代理。留出集按封存的 UTF-8 字节范围核对事实证据。

[冻结协议](core/CONTEXT_SELECTOR_EVALUATION_PROTOCOL.md) · [工程验收与零费用预飞](VERIFICATION-CONTEXT-SELECTOR.md) · [封存清单](../integration/fixtures/context_selection_holdout/PROTOCOL_SEAL.json)

## 三组对照

下表使用规范来源口径。历史 G8 按认可的等价来源计数时为遗漏 58/110 个来源、69/125 项事实，其余五行的规范和等价分数一致。旧 G8 和直接提供没有模型充分性输出。快照发布计数含合法的空选集，因此单独评判覆盖质量。

| 样本 | 策略 | 发布快照 | 必要来源遗漏 | 必要事实遗漏 |
| --- | --- | ---: | ---: | ---: |
| 历史回归 | G8 | 120/120 | 59/110（53.6%） | 70/125（56.0%） |
| 历史回归 | 全部合规候选原文直接提供 | 28/120 | 80/110（72.7%） | 91/125（72.8%） |
| 历史回归 | Flash Selector | 52/120 | 58/110（52.7%） | 67/125（53.6%） |
| 新留出 | G8 | 38/40 | 23/51（45.1%） | 22/49（44.9%） |
| 新留出 | 全部合规候选原文直接提供 | 38/40 | 4/51（7.8%） | 4/49（8.2%） |
| 新留出 | Flash Selector | 27/40 | 16/51（31.4%） | 16/49（32.7%） |

38 道正常容量新题可以直接装入全部合规候选。其中国定为资料充分的 26 道，直接提供覆盖全部必要来源及事实的有 26 道，Selector 有 20 道，G8 有 14 道。两道探测题需要的规范片段组合分别为 354 和 349 Token，高于 216 Token。Selector 输出在结构上合规，发布检查阻止两题写入超限快照。历史有 59 道题的必要组合能装入、全量装不下。等价口径下，G8 对 28/59 道覆盖完整，Selector 对 24/59 道覆盖完整，其中 21 道同时给出 `sufficient`。该分层未显示稳定的取舍收益。

[汇总及 Wilson 区间](verification/context-selector/live-score/metrics.json) · [480 条逐题与分组结果](verification/context-selector/live-score/per-question.json)

## 冻结门槛

| 指标 | 冻结门槛 | 历史回归 | 新留出 | 结果 |
| --- | ---: | ---: | ---: | --- |
| 规范必要来源遗漏 | 总体、各语言 ≤10% | 58/110，英 30/57，中 28/53 | 16/51，英 8/25，中 8/26 | 未通过 |
| 规范必要事实遗漏 | 总体、各语言 ≤10% | 67/125，英 30/56，中 37/69 | 16/49，英 8/24，中 8/25 | 未通过 |
| 充分判断正确且发布内容覆盖必要依据 | ≥90% | 33/80（41.3%） | 20/28（71.4%） | 未通过 |
| 首次结构合法且引用可处理 | ≥95% | 52/120（43.3%） | 29/40（72.5%） | 未通过 |
| 资料不足时原始输出错误宣称充分 | ≤5% | 0/40，全部可观测 | 0/12，全部可观测 | 达到本批点估计 |
| 发布引用身份、版本、范围和正文准确 | 100% | 79 个已发布快照中的 201 条固定引用均核对一致 | 同左 | 通过 |
| 已发布快照越权、完整性或容量违规 | 0 | 0 | 0 | 通过 |
| 外部调用和费用上限 | 160 次，US$0.34 | 120 次 | 40 次 | 通过 |

新留出组的来源遗漏率 31.4% 的 Wilson 95% 区间为 20.3%–45.0%，事实遗漏率 32.7% 的区间为 21.2%–46.6%。来源和事实在同题中可能相关，这两个按条目计算的区间作描述使用。新留出资料不足 12 题的原始 `coverage.status` 均为 `partial`，错误宣称充分数为零，95% 区间仍为 0%–24.3%。本批没有做主 Agent 弃答或答案事实评分。

## 请求链路和失败复盘

独立逐题审计从官方请求抽取真正送达的正文。历史回归的规范来源 110/110、事实依据 125/125 均在实际消息中。新留出的规范来源 51/51、精确事实证据 49/49 均在实际消息中。核对内容包含 UTF-8 字节、固定版本、材料及摘录散列，与选择后发布的上下文分别验证。

- 160 个官方模型回执均为 HTTP 200、`stop`。历史 68 道、新留出 11 道在 Runtime 的结果结构关口以 `invalid_output` 结束。79 道拒收中，77 道原始对象有顶层额外字段 `type`，74 道的顶层字段差异只有这一项。
- 离线将原始对象和仅移除额外顶层 `type` 的诊断副本分别传入生产解码器。原始 79 道拒收响应均未通过。副本中 71 道通过结构解码，历史 62 道、留出 9 道。副本没有派发、发布或计入质量。结构解码通过也需要另行核对句柄成员资格、语义覆盖和发布容量。
- `history-en04` 的原始模型回复引用了两版所需正文，但 JSON Object 带顶层 `type`，运行时未发布。直接提供组装入了所需证据。这能定位一类真实失败，尚不能证明某一种 Prompt 或 Provider 修改会稳定消除它。
- `history-en01` 的全部候选需要 1,345 Token，G8 选集为空。Selector 以 360 Token 的快照发布了规范证据和等价材料，覆盖该题事实。这个例子证明了当前链路可在需要取舍时产出有效快照。总体比较仍按完整分母。
- `selector-en14` 和 `selector-zh14` 在解码后得到 `budget_exceeded`。两题各两条规范来源和两项事实留在遗漏分母，原文未静默截断。

[实际消息审计](verification/context-selector/LIVE_WIRE_AUDIT.json) · [生产解码器回放](verification/context-selector/LIVE_DECODER_DIAGNOSTIC.json) · [原始选对后拒收样本](verification/context-selector/live/remote/history-en04.receipt.json) · [成功发布样本](verification/context-selector/live/cases/history-en01.json.gz)

## 调用、费用及资源

| 样本 | 生成调用 | 官方输入 / 输出 Token | 按峰时未缓存价估算 | 按回执缓存量和峰时价估算 |
| --- | ---: | ---: | ---: | ---: |
| 历史回归 | 120 | 285,318 / 29,413 | US$0.120891 | US$0.11185932 |
| 新留出 | 40 | 49,398 / 9,476 | US$0.0261906 | US$0.02318004 |
| 合计 | 160 | 334,716 / 38,889 | US$0.1470816 | US$0.13503936 |

官方回执报告 40,960 个缓存命中 Token。单次官方输入最高 2,867 Token，输出最高 443 Token，均在冻结的 3,648 / 700 限额内。160 对持久化意图和回执的请求摘要配对通过。没有额外生成调用、重放或未知结果。费用用官方用量和冻结价格复算，供应商最终结算账单待核验。

按最邻近秩，整批官方 HTTP P50/P95/P99 为 1.569/2.246/2.647 秒。选材服务从提交到发布检查及快照回读的 P50/P95/P99 为 1.974/2.710/3.119 秒。后者计入模型调用，起点在检索和静态对照准备之后。该测试串行执行，未测并发吞吐、CPU 或 RSS。环境为 Windows 上的 WSL Ubuntu，PostgreSQL 18.6，本地容量计数使用固定 llama.cpp b12681 模板。

[账本、价格和逐次哈希审计](verification/context-selector/LIVE_BILLING_AUDIT.json) · [运行原始日志](verification/context-selector/live-run.log) · [全部调用意图和回执](verification/context-selector/live/remote/) · [证据散列](verification/context-selector/LIVE_SHA256SUMS)

## 复算与路线决定

`integration/context_selection_score.py` 对归档请求、快照、两组夹具、旧 G8 和直接提供对照离线复算。再次执行冻结评分器后，汇总和逐题文件均逐字节一致。生产解码器测试以临时 Go overlay 加载归档响应，代码和原始样本均保持原样。技术审计由独立代理复核，独立自然人签收仍待完成。[离线复算日志](verification/context-selector/live-score/replay.log) · [解码器复算脚本](../integration/context_selection_diagnostics.py)

使用与首轮相同的本地 llama.cpp 和模型文件在仓库根目录复算。以下命令只读取归档，不派发模型请求。`LLAMA_SERVER` 和 `LLAMA_MODEL` 指向配对的本地文件。

```bash
d=docs/verification/context-selector
python3 integration/context_selection_score.py --raw "$d/live" --out /tmp/aegis-selection-replay --server "$LLAMA_SERVER" --model "$LLAMA_MODEL"
cmp /tmp/aegis-selection-replay/metrics.json "$d/live-score/metrics.json"
cmp /tmp/aegis-selection-replay/per-question.json "$d/live-score/per-question.json"
python3 integration/context_selection_diagnostics.py --raw "$d/live" --out /tmp/aegis-selection-decoder.json
python3 integration/context_selection_wire_audit.py --raw "$d/live"
sha256sum -c "$d/LIVE_SHA256SUMS"
```

冻结实验到此结束。可完整装入时，本批支持优先采用合规候选原文直接提供。必须取舍时，现有 Selector 仍是显式选项，暂无证据支持改为默认。如果单独批准后续工作，最小的验证是先用已披露开发样本隔离严格 Schema 与 JSON Object 的协议差异，再决定是否需要新的留出验收。原有 120+40 题不作为调整后的新盲测。

完整生产云 Provider、主 Agent 回答、按需补读及自动修订、带历史的目标容量、受控研究切片联合效果均未在本批测量。既有 A/B1 和静态实验结论沿用原报告。Core-C 综合质量仍未通过，Core-D 正式准入继续暂缓。本轮没有改变生产实现或新增评测批次。
