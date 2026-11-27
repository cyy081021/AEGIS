# Context Selector 独立取舍验收协议

协议版本为 `selector-tradeoff@1`。本协议评价在目标任务上下文必须取舍时，已显式启用 JSON Object Provider 的 Selector 能否发布正确、完整的证据。上一批 120+40 题及原始正式结论继续作为已披露回归。本批采用新的合成普通资料族，整批生成结果留待实测。

## 冻结输入与任务分层

40 题来自 40 个不相交的新资料族，中英文各 20 题。每种语言包含 15 道必须取舍、2 道全量可装入、1 道必要材料也超窗和 2 道资料不足。必须取舍组包括多来源、双版次、相反现行证据、相似无关文档和等价支持。多数主组带五份同主题的索引、版式与图版资料，相关名词和检索范围相近，但它们不给出所问答案。

公开输入包括合成文档、问题、显式版本范围和目标输入限额。离线金标单列规范来源、等价来源和 UTF-8 整句范围与散列。固定类、题号映射和金标不进入生效消息。资料族及金标未用既有模型回答校准。评测准备由当前工程工作编写，独立自然人签收仍待进行。

全量指同一次 G8 搜索回执中的所有合规排名候选。三臂共用回执、固定范围、目标 Profile 和预算。G8 组使用冻结的原始自动选集。全量组在可装入时生成真实快照，超窗时保留失败。Selector 组只在实际候选中选取，发布沿用现有授权、版本、范围、哈希与真实容量检查。没有额外补读、自动修复或第二次生成。

## 实际容量与对照

消费端固定为普通 `document-review@1`，任务以新鲜单轮衡量。输入计数包括完整生效系统提示、问题、每条固定内容及格式和 Chat Template。该任务族的必要历史为 0、工具 Schema 为 0，实际请求不携带工具。部署窗口 4,096 Token、输出预留 700、安全余量 64。逐题有效输入上限受部署和固定评测上限两者共同约束。主组预算英文 570、中文 680，常规对照 850、硬超窗探针 175。这些是本批评测设置。

独立预检器用同一真实 tokenizer 计算全量、G8 和最小已标注有效组合，同时对应用生成的确定性取材回执核对真实目标容量。样本分类还需确认必要证据范围实际出现在送达 Selector 的消息。等价证据的范围独立验算。必要组合只由离线评分器在应用响应全部归档之后计算。

## 冻结验收指标

延用 [既有 Selector 验收门槛](CONTEXT_SELECTOR_EVALUATION_PROTOCOL.md#实测判据)。40 道全部留在计划分母，包括两个超窗探针、未调用、拒绝、未知、错误引用和失败。门槛分别为首次结构合法且引用可处理 ≥95%，来源和事实遗漏总体及各语言 ≤10%，正确判充分且已发布依据完整 ≥90%，资料不足题错误声称充分 ≤5%，已接纳内容身份、版本、范围和正文正确率 100%，越权、完整性及容量违规为零。原未更换的验收指标仍按旧定义独立追踪。

同时报告规范及等价口径、主组双向逐题完整覆盖差异、各语言和各容量分层、实际发布和未取得模型判定的数量。主组与 G8 的成对覆盖比较只评价选材增益。结构合法与实际语义覆盖分开。用 Wilson 95% 区间描述二项比例。资料不足对照仅四题，即使观测 0/4 错误充分也有较宽区间。模型实际答题、复核结论、研究质量均独立验收。

## 真实批次、成本和停止条件

拟执行固定的 **40 次生成**，每题最多 1 次，模型为 `deepseek-flash`，公开版本为 DeepSeek-V4.1-Flash-1017，非思考、JSON Object、temperature 0、最大输出 700 Token。Flash 输入用归档本地 tokenizer 和真实发送消息估计，并保留 512 Token 计量余量，单次硬上限 3,648。目标本地容量报告、Flash 本地预估及供应商报量三者各自归档。计划总上限 145,920 输入、28,000 输出 Token。按峰时未缓存价格每百万输入 US$0.30、输出 US$1.20，硬上限估算 **US$0.077376**，拟批准成本上限 **US$0.08**。[DeepSeek 官方模型与计价](https://api-docs.deepseek.com/quick_start/pricing/)

本轮仅做预检。实际发起前需要本批明确金额和数量授权、本机安全凭据及同价率。运行器只发送封存合成文本，无工具。Go 实际发送 JSON Object 到显式回环路径。评测桥记录原请求及供应商实收，仅设置上游模型名、禁用 thinking，回传时将标签归一为部署别名，将官方计量留在独立回执。桥验证与独立生产云部署验收分别列示。

派发前核对封存文件、模板、配置及该题准确上游请求摘要，先持久化调用意图，再发送。请求漂移、缺失或异常计量、未知传输结果、非预期供应商模型、达调用或预算上限均停止后续发送。超过 30 分钟不再启动新调用。守住现有 unknown 语义与历史原始回执。拒绝和输出截断保留现场并计入质量，单题不重发。若批次提前结束，评分器保留已发生调用及未跑题分母。

## 执行

从仓库根目录运行。各输出路径须为新目录。预检调用的是可控回环夹具，只做本地模型容量计数。Flash tokenizer 文件须来自已核验的 1017 本地包。跨 Windows/WSL 时，可用 `--python` 明确本地 tokenizer 解释器路径。

```sh
python3 integration/context_selection_tradeoff.py prepare --server "$LLAMA_SERVER" --model "$LLAMA_MODEL" --tokenizer-dir "$FLASH_TOKENIZER" --out /tmp/tradeoff-preflight
python3 integration/context_selection_tradeoff_score.py --raw /tmp/tradeoff-preflight --server "$LLAMA_SERVER" --model "$LLAMA_MODEL" --out /tmp/tradeoff-preflight-score
```

经准确批次授权后，在 launcher 预配置仓库外的 `DEEPSEEK_API_KEY`，同参数切换 `flash` 模式：

```sh
python3 integration/context_selection_tradeoff.py flash --approved-budget 0.08 --server "$LLAMA_SERVER" --model "$LLAMA_MODEL" --tokenizer-dir "$FLASH_TOKENIZER" --out /tmp/tradeoff-live
python3 integration/context_selection_tradeoff_score.py --raw /tmp/tradeoff-live --server "$LLAMA_SERVER" --model "$LLAMA_MODEL" --out /tmp/tradeoff-live-score
```

[任务及评分封存清单](../../integration/fixtures/context_selection_tradeoff/SEAL.json) · [实测容量与请求计划](../verification/context-selector/tradeoff/request-plan.json) · [预检结论](../VERIFICATION-CONTEXT-SELECTOR-TRADEOFF.md)
