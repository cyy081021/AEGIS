# 普通文档模型质量基线复审

正式批次已完成。实际质量指标、用量和逐题失败分类见 [同题对照结果](MODEL_BASELINE_RESULT.md)。

基线为 `4ac5b6c1bd6e0f3174aa83d9d9e427a13068d432`。从 60 个现有文档族的 A 组原始请求提取逐条消息，逐条核对原始请求摘要、实际输入账本、题目、全文顺序与引用序号。45 道可回答题、15 道资料不足题均参加同题对照。原始本机 Qwen 数据、379 次本机调用记录以及此前的 Flash 数据可随 Git 历史和校验清单复查。[前次扩样](../../VERIFICATION-DOCUMENT-FEEDBACK-EXPANDED.md) · [本次逐题预检](model-baseline-preflight.json)

## 实验条件与费用

本轮使用 DeepSeek API 的 `deepseek-flash`、关闭思考、temperature 0 和 JSON Object。每题一次生成，请求只有固定系统消息、实际来源、问题以及生成参数。结果交给原 `document-review@1` Go 校验器。原本机 Qwen 使用严格 JSON Schema，比较时应保留两种部署的格式约束差异。两组采用同一结果契约和评分分母。[Chat Completions](https://api-docs.deepseek.com/api/create-chat-completion/) · [DeepSeek 当前价格](https://api-docs.deepseek.com/quick_start/pricing/)

预检采用固定的 Flash-1017 分词器。本地输入共 17,667 Token，单题 280–325。各题预留 512 个额外输入 Token，合计 48,387 输入及 23,040 输出额度。按高峰缓存未命中价，逐题预留的费用估算为 US$0.0421641。若按 60 题各 4,096 输入、384 输出计算，则为 US$0.101376。本轮获批的费用上限为 US$0.11，只覆盖该批次 60 次生成。请求前写入记录，逐题保存供应商实报用量，身份、传输或计量异常时停止批次。已存在批次目录将拒绝再次派发。供应商最终账单由实际计费决定。

## 结果契约复审

384 输出 Token 限制生成量和费用，500 Unicode 码点是摘要字段的产品预算，前端负责展示接纳后的全文。历史 Flash 冲突题以 stop 正常结束，使用 120 个输出 Token，508 码点摘要保留了正确冲突及引用，生产校验仍拒绝。扩样 h60 也生成了 508 码点并被拒绝，同时存在资料不足的业务状态误判。两条原始响应保留供复核。

定长摘要有利于把当前裁定、引用和完整证据分开保存。既有设计记录只规定了 500 的单位和数值，现有证据尚不足以确认这一具体数值对复杂回答的必要性。新对照仍使用原契约，区分含义正确而越限、生成截断、结构错误、错置业务状态、事实和引用不足等结果。是否需要新版本的业务长度契约，应依据新对照中的越限构成和可独立复核的内容损失。[既有边界证据](expanded/boundary-replay.json) · [契约复审](../../core/DOCUMENT_RESULT_CONTRACT_REVIEW.md)

## 复算

原始语义正确、可交付完整、合格弃答、无据实质断言分别按前次标准逐题判读。正确事实和引用支持按封存的事实模式及当前来源索引独立复算。只有 Go 接纳且语义、状态和引用均满足要求的可回答题计入可交付。生成次数、原始收件和评分覆盖率分别记录。评分文件只将真实回执作为本轮数据。

离线复现生成了字节一致的 60 题预检包。使用模拟收件验证了 60 次派发上限、重复批次拒绝、未知结果立即停止以及生产 Go 校验器拒绝 501 码点答复。正式批次等待本机新凭据，当前生成请求为零。

在本机读取已配置且从未公开的新凭据。`DEEPSEEK_API_KEY` 由 Windows 用户环境提供时直接读取，仓库外的本机文件可通过 `--key-file` 指定。实际发送的正式记录目录为 `docs/verification/document-feedback/model-baseline-live`。Go 评分与本地凭据无关。命令从当前 AEGIS 工作树根目录执行。

```powershell
& ../../work/a2-semantic-env/Scripts/python.exe -X utf8 integration/document_feedback_model_baseline.py run --approved-usd 0.11 --tokenizer-dir ../../work/flash-1017-tokenizer --out docs/verification/document-feedback/model-baseline-live
```

```sh
python3 integration/document_feedback_model_baseline.py score --out docs/verification/document-feedback/model-baseline-live
```
