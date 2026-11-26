# Core-C.3.1 检索扩样复测

**原先 14 道题提示了风险，样本不足以判定总体和英文的实际遗漏率持续高于 10%。** 同口径扩样后，字面资料支持策略对直接使用属性名的手册漏选 0/240。将部分手册改为自然等义表达时，漏选变为 108/240。两轮的 Recall@5 都是 100%，遗漏发生在候选入围后的选材。

## 样本与复测范围

48 个新手册系列，192 份合成资料，12 个临时 PostgreSQL 项目。240 道新问题，包括 192 个可回答题、48 个无答案题，240 个严格必要来源位置，中英文各 120 个位置。48 道比较题各要求两版，一道题内的多个位置都保留。四份手册通过现行设置、旧版、准备规则和目录建立配对结构。另一独立代理提供了一半的系列草案。第二轮只自然改写 60 份资料的目标术语或规则标题，保持同题、同金标、同版次、同项目。共 1,440 次真实 HTTP 选材和快照，三策略各条件 240 次，第二轮不增加独立问题数量。先封存主试验，再封存自然改写敏感性试验。使用既有 Go 服务、PostgreSQL 18.6、本地 MiniLM，冻结三种既有选材策略，无生成模型请求。[协议](core/CORE_C31_RETRIEVAL_EXPANSION.md) · [主样本封存](../integration/fixtures/core_c31_expansion/SEALED.json) · [改写清单](../integration/fixtures/core_c31_expansion_paraphrased/rewrites.json)

## 严格必要来源遗漏

| 选材策略 | 手册用词与题目直接对应 | 部分手册等义改写 | 改写条件英文 | 改写条件中文 |
| --- | ---: | ---: | ---: | ---: |
| G8 | 59/240（24.6%） | 70/240（29.2%） | 24/120（20.0%） | 46/120（38.3%） |
| G8 去整题硬门槛 | 15/240（6.3%） | 19/240（7.9%） | 7/120（5.8%） | 12/120（10.0%） |
| 字面资料支持 | 0/240（0.0%） | 108/240（45.0%） | 60/120（50.0%） | 48/120（40.0%） |

- 原来的字面支持总体 **2/14** 与英文 **2/8**，按位置计算的 Wilson 95% 区间分别为 **4.0%–39.9%**、**7.1%–59.1%**，均跨 10%。
- 扩样仍按项目成簇计算 95% 区间。G8 去整题硬门槛两轮的总体 95% 区间分别为 **2.5%–10.8%** 和 **4.2%–11.7%**，均跨 10%。改写轮的英文为 **1.7%–11.7%**，中文为 **5.0%–15.0%**，同样跨线。该组的 95% 区间体现了项目之间的变化。
- 字面支持直配轮 0/240 的 Wilson 位置区间为 **0%–1.6%**，中英文各 0/120 的区间均为 **0%–3.1%**。这组无遗漏，项目自助重采样也只能抽到 0。改写轮按项目固定配置等量改写，每个项目都遗漏相同数量的来源，重采样产生 45%–45% 的退化区间。这两个退化区间都无法估计真实手册中等义改写出现的比例和用户总体请求的误差。各轮语言分组也受题型分配影响。
- 字面支持的 108 条遗漏均已进入前五候选，并因 `unsupported_facets` 被筛掉。改写只替换术语，原文的数值或要求仍可读取。跨语题为 **80/136**，同语题为 **28/104**。字面策略在明确方面与原文措辞一致时有效，其漏选率对措辞分布高度敏感。[直配逐题与指标](verification/core-c31-expansion/scored) · [改写逐题与指标](verification/core-c31-expansion/paraphrased-scored) · [配对差值](verification/core-c31-expansion/sensitivity.json)

所有策略两轮的 Recall@5 为 100%，Precision@5 为 240/960。项目内仅 16 份短材料，候选池较小。选集的来源身份、版次、摘录和快照绑定全部通过，跨项目来源及搜索预算违规观察为 0。无答案误选在两轮中分别为 G8 **6/48、6/48**，取消整题门槛 **29/48、30/48**，字面支持 **12/48、12/48**。后者误选的 12 道问题要求具体到期日，文档只有保修咨询附注。这是同义表达遗漏之外的独立例子，主题相关性没有解决属性充分性。

**原小样本不能支持一个统一的总体或英文遗漏率。** 扩样支持更具体的结论：根据字面方面选材时，精确措辞和等义措辞会产生显著不同的覆盖结果。取消整题门槛的遗漏点估计较低，但区间仍可跨 10%，且无答案误选大幅超线。由此仍无法确认检索准出，更无足够证据调整 Core-C 或 Core-D 的综合准入。

## 复算

以下在仓库根目录运行。真实 HTTP 回放需要原有 WSL Go、PostgreSQL 及本地编码器环境。

```sh
E=docs/verification/core-c31-expansion
F=integration/fixtures/core_c31_expansion_paraphrased
O=$(mktemp -d)
python3 integration/core_c31_expansion.py score --raw "$E/raw" --out "$O/direct"
python3 integration/core_c31_expansion.py score --fixtures "$F" --raw "$E/paraphrased" --out "$O/rewritten"
python3 integration/core_c31_expansion.py compare --reference "$O/direct" --raw "$O/rewritten" --out "$O/sensitivity.json"
(cd "$E" && sha256sum -c SHA256SUMS)
```

新运行可用 `python3 integration/core_c31_expansion.py run --out "$O/new-direct"` 和 `python3 integration/core_c31_expansion.py run --fixtures "$F" --out "$O/new-rewritten"`。原始环境、实际 HTTP 和快照按项目归档。[直配请求](verification/core-c31-expansion/raw) · [改写请求](verification/core-c31-expansion/paraphrased) · [文件校验](verification/core-c31-expansion/SHA256SUMS)
