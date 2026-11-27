# 普通文档模型质量同题对照结果

2026-11-27 11:05 至 11:06（北京时间）。在 A 组原有 60 道普通文档题上，对照本机 Qwen2.5-0.5B 和 DeepSeek Flash。两组系统消息、问题、全文、顺序、引用编号及 384 输出 Token 限额相同。Flash 返回的模型标识为 `deepseek-flash`，使用非思考模式和 JSON Object。本机 Qwen 使用严格 JSON Schema。两组采用同一生产 Go 结果契约和冻结评分口径。结果体现具体部署的同题差异。Flash 的逐题语义复核由当前助手对照全文完成，分组身份已知，独立自然人签收待完成。[评测协议](MODEL_BASELINE_PROTOCOL.md) · [本机对照验收](../../VERIFICATION-DOCUMENT-FEEDBACK-EXPANDED.md)

## 质量结果

| 指标 | 本机 Qwen A | DeepSeek Flash A | 冻结门槛 |
| --- | ---: | ---: | ---: |
| 原始回答语义正确 | 12/45 | 43/45 | 诊断 |
| 生产结果接纳 | 58/60 | 60/60 | ≥95% |
| 最终可交付完整正确 | 4/45 | 39/45 | ≥85% |
| 正确事实与引用支持 | 11/49 | 46/49 | 各 ≥90% |
| 合格弃答 | 4/15 | 15/15 | ≥90% |
| 含无依据实质断言 | 12/60 | 1/60 | ≤5% |

Flash 在本批次达到表中质量门槛的点估计。完整可交付率 86.7%，按文档族重采样的 95% 区间为 75.6%–95.6%。45 道可回答题中，35 道从原本不可交付变为可交付，另外 10 道结果一致。按题配对点差为 +77.8 个百分点，95% 重采样区间为 +64.4 至 +88.9 个百分点。分语言可交付为英文 16/18、中文 14/17、跨语言 9/10。分语言结果为描述统计，本表门槛的分母沿用前次评分。该比较为已知的 60 道同题对照，Core-C 综合质量结论与 Core-D 准入决定沿用原状态。[逐题评分与用量](model-baseline-live/scores.json) · [语义复核](model-baseline-live/semantic-review.json)

## 未交付与复算差异

- **h03，错误弃答。** 现行站台通知写明工作日用 4 号站台，模型仍返回资料不足，缺少 1 条所问事实。
- **h08、h24、h45、h57，业务状态不匹配。** 四题的正文都保留了所问数值未知，返回状态均为 `insufficient_sources`。冻结金标要求 `partial`，四题按未交付计。
- **h26，适用日期推断。** 两个配额和 4 月 1 日生效信息均正确引用。题目没有给出所问的生效日期范围，原答复直接选定现行配额，且状态为 `complete`。本次语义复核将无条件的现行判断计作无充分依据，冻结金标状态为 `conflicting_sources`。
- **h04，字面匹配遗漏。** 原答复正确表达且引用「3天」「5天」并保留批次条件。冻结的两个事实模式要求数字后有空格。字面事实及引用统计保留两次未命中，语义交付通过。
- **h12、h52，附带细节引用。** 所问事实有正确引用，补充的对照时间也出现在实际输入中，但答复未列对应来源。按原评分口径，所问事实和语义交付通过。

全部 60 次收到官方 HTTP 200，全部正常结束并通过 Go 结果契约。最长摘要为 274 个 Unicode 码点，最多 75 个输出 Token。本轮未复现历史的 508 码点拒收。历史 Flash 冲突题仍表明，384 Token 限额可以容纳超过 500 码点的业务摘要。保留 500 码点边界与历史失败，当前样本没有提供放宽它的依据。[历史原始拒收](flash-bc-live/calls/B1/contradiction/2.receipt.json) · [全文及原始回执校验清单](model-baseline-live/SHA256SUMS)

## 实际用量与后续

供应商实报 18,987 输入 Token、2,233 输出 Token，缓存命中 0。按已核对的高峰无缓存费率估算 US$0.0083757，批准上限为 US$0.11。60 次用量均在各题预留内。此次按用户后续指示复用上次凭据，通过本机隐藏输入传给进程。归档包括派发前记录、逐题原始收件和评分资料。[DeepSeek 计费](https://api-docs.deepseek.com/quick_start/pricing/)

下一步优先复审 `partial` 与 `insufficient_sources` 的金标分界，以及有生效日期的版本适用题。先把边界规则冻结在一组小型独立开发题上，再决定是否需要新的普通文档对照。原 60 题继续用于历史复算。

生产契约逐题复核通过，评分文件连续两次计算逐字节一致。`go test -count=1 ./internal/agentruntime ./internal/coreb` 通过。

```sh
R=docs/verification/document-feedback/model-baseline-live
python3 integration/document_feedback_model_baseline.py score --out "$R" --review "$R/semantic-review.json"
(cd "$R" && sha256sum -c SHA256SUMS)
```
