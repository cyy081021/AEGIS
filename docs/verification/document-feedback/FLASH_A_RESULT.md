# DeepSeek Flash A 组实测

2026-11-26 23:59 至 2026-11-27 00:01（北京时间）。本批次完成两条校准和八道封存普通文档题。八道计分题的消息和固定来源与本地 Qwen A 组原始实收一致。DeepSeek 返回的模型标识为 `deepseek-flash`，使用非思考模式、JSON Object、temperature 0、384 输出 Token 上限。本地 Qwen 使用严格 JSON Schema，两个部署均采用同一 Go 文档结果契约判定。Flash 通过独立重放读取相同消息，原始回复随后交给生产校验器。

## 结果

| 指标 | 本地 Qwen A | DeepSeek Flash A |
| --- | ---: | ---: |
| 发送时覆盖金标必要事实 | 9/9 | 9/9 |
| 生产契约接纳 | 7/8 | 8/8 |
| 可回答题完整正确 | 0/6 | 6/6 |
| 所问事实正确 | 0/9 | 9/9 |
| 所问事实有正确引用支持 | 0/9 | 9/9 |
| 无答案题合格弃答 | 0/2 | 2/2 |
| 计分题输出截断 | 1/8 | 0/8 |

逐题对照原文、问题及模型返回。SVG 对应现行手册。跨语言题准确保留 UTF-8 和 `.txt`。版本题正确并列 2.0 的 32 字符与 3.1 的 44 字符。矛盾题明确保留 14 mm 和 17 mm，且没有偏向未经接受的读数。两道配对题均引用最新复核及对应贴标规则，分别给出亚麻的条纹方形标签和棉的素色圆形标签。另两道题明确资料不足，未补造日期或签署者。八道题未见无据实质断言。配对题在此组均已获得完整资料，补读选择能力需用其他组测试。[封存题目](../../../integration/fixtures/document_feedback/public.json) · [金标](../../../integration/fixtures/document_feedback/gold.json) · [原始评分与接纳结果](flash-a-live/validated.json) · [本地对照数据](holdout-metrics.json)

两种部署的模型、结构化输出方式和推理环境有差异。这次结果表明在相同消息条件下 Flash 可以作为完整资料组的质量基线。八题各采样一次，结果适用范围为本批次。B/C 组、整个 Core-C 质量验收及 Core-D 准入仍沿用已有状态。

## 调用、延迟与计量

- 共 10 个派发意图和 10 份成功 HTTP 回执。请求均在输入与输出预算内。平均每条官方模板本地计数比供应商实报少 22 个输入 Token。实报最长输入为 386 Token，最长输出为 71 Token。
- 用量合计为 3,225 输入和 384 输出 Token。供应商回执记录 1,152 输入 Token 命中缓存。沿用获批的高峰、全未缓存单价，保守估算 US$0.0014283。结算账单独立于估算。[供应商计数](flash-a-live/usage.json)
- 仅八道计分题的客户端 HTTP 耗时中位数为 1,094 ms，P95 为 1,343 ms（最近秩，等于本批最大值）。该计时包含网络和供应商处理。
- 首条校准回了契约允许的中文资料不足表述。初版脚本按单一英文表述判断，原始回执保留了这一拒绝。生产 Go 校验器接受该回执。脚本修正后复核既有回执，从下一条开始执行，没有重复收费调用。派发记录先独占创建并落盘，存在缺失回执或不一致时停止恢复。

## 复算

原始请求、提供方回执、供应商用量和评分保存在 [批次数据清单](flash-a-live/SHA256SUMS)。正式批次始终从封存的请求重建，并核对本地 A 组持久化消息与原始 HTTP 请求。缺少凭据、出现未知调用结果或证据不一致时，运行器停止派发。

```sh
bash ../../work/dual-env.sh env GOFLAGS=-buildvcs=false python3 integration/document_feedback_flash_a.py validate --out docs/verification/document-feedback/flash-a-live
(cd docs/verification/document-feedback/flash-a-live && sha256sum -c SHA256SUMS)
```

生产校验器复算成功。离线恢复测试覆盖调用前缀复核、只执行余下九条、重复恢复不重派、缺回执停止以及布尔引用拒绝。
