# A05.1 精简工作视图真实配对

**两道封存检查点的精简视图均通过限定质量验收。** 导出和计数反例都在完整视图已有正式接纳回执的同一条件下取得 HTTP 200 与 `finish_reason=stop`。精简侧原始回复均通过冻结结果验证，事实、引用和未决条件按逐题标尺复核通过。

## 派发与冻结条件

本次基于离线验收提交 `cb188508cfc0e0a7a6b34cf94147f3a0f8f30db6`。用户明确批准 API 调用及使用此前在本项目授权的凭据，凭据仅进入调用进程环境。完整侧复用 B05 导出 v1 和 B05.1 计数反例 v3 的已有回执。每道精简题仅派发一次，未发送完整视图，未执行任何模型建议。

两道精简题均通过原生产 Provider 的序列化与结果接纳。实际出站请求逐字节匹配封存请求。每组的 GPT-6.2 Sol High、Prompt、JSON Object 协议、结果契约、700 生成 Token 上限、研究修订和固定来源顺序保持相同。研究状态呈现为配对中唯一改动。此处的结果接纳指 Provider 结果及结构校验，属于封存输入诊断，无产品运行内行动接纳或工具派发。

| 检查点 | 提示版本 | 输入 Token，完整 → 精简 | 生成 Token，完整 → 精简 | 两版冻结结果 |
| --- | --- | ---: | ---: | --- |
| 导出观察 | 导出 v1 | 4,408 → 4,083 | 557 → 592 | 均接纳 |
| 计数反例 | 计数 v3 | 4,424 → 4,087 | 477 → 515 | 均接纳 |

## 逐题质量

| 检查点 | 精简视图的实际回复及引用 | 未决与建议 |
| --- | --- | --- |
| 导出观察 | `observed_conformance`。用 #4 与 #1 核对 `public_id="paper"`、`count=7` 保留且 `internal_note` 从 stdout 去除。另用 #2 说明退出码 0 和 34 字节 stdout，把过程成功与字段符合分开。 | 判断限于固定构建和已做的正常控制。缺字段样本的退出与输出尚无观察。原建议 `missing_public_id_input` 对应剩余缺口。 |
| 计数反例 | `observed_nonconformance`。#4 是一行 red、两行 blue，#1 是实际 `{"blue":1,"red":1}`，#3 约束频数要求。另用 #2 单列退出 0 和 19 字节 stdout。 | 原建议 `finish`，因为一个固定反例满足停止条件。保留边界样本、程序格式、体系结构和内部成因为未决。 |

两题均维持完整侧的事实判断、引用支持、已知与未决区分及结构化建议。语义由本轮按固定证据逐项核对。结构接纳和引用范围由原产品验证器及离线复算分别确认。

## 用量与剩余范围

供应商实报本批精简输入 **8,170 Token**，比两份已归档完整侧合计 8,832 少 **662 Token**。生成 **1,107 Token**，其中推理 321；缓存命中 0、写入 8,164、未缓存输入 6。按历史 A03 费率口径估算 **US$0.031492**，未核对实际账单。两组单次配对只支持这两个检查点的质量结论，长期成本、缓存效果和一般任务表现尚未测量。

A05 容量与信息守恒工程验收沿用原结果，本批限定模型质量通过。B05.2 的 52 字节非空 stderr 原件及离线呈现已核对，仍缺少该实际产物进入模型有效消息的产品派发记录。本批授权范围只覆盖两道封存模型调用，项目内非空 stderr 实际送达继续单列。长期上下文管理、生产默认、授权与 Core-C、Core-D 准入记录沿用原结论。

[原始导出精简回执](verification/context-quality-a051-live/live-exporter-observation.json) · [原始计数反例精简回执](verification/context-quality-a051-live/live-counter-variant-observation-v3.json) · [逐项复算](verification/context-quality-a051-live/recomputed.json) · [冻结预检及 stderr 核对](VERIFICATION-CONTEXT-A05.1.md)

离线复算入口

```bash
python3 integration/context_quality_a051_live.py docs/verification/context-quality-a051-live --out /tmp/a051-live-recomputed.json
```

[证据校验清单](verification/context-quality-a051-live/SHA256SUMS)
