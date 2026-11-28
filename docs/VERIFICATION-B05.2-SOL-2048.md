# B05.2 · Sol High 2048 Token 单变量复测

**唯一获批请求取得完整正文并通过原严格校验。模型正确核对实际输入和输出。行动表达仍存在缺口，正式结果为 `request_evidence`，说明才提到现有的 `compare_boundary`。**

## 真实对照

冻结基线 `5bdb3107d9f3732db6472f3aae39647a326730d3`，工程与本地验收 `47ec5a293406bc1a3cd2fddb3ca6443e452619d0`。只派发一次，批准费用上限 US$0.08。以原生产 Provider 组包并发送，校验实际请求 SHA 与封存候选一致。将新请求的 `max_completion_tokens` 从 2048 改回 700，可逐字节还原原 v3 请求。GPT-6.2 Sol High、JSON Object、18,456 字节有效消息、来源顺序、Prompt 与结果契约保持原值。凭据仅传递给调用进程。

| 指标 | 原 v3 700 | 本次 v3 2048 |
| --- | ---: | ---: |
| HTTP / 结束原因 | 200 / `length` | 200 / `stop` |
| 输入 Token | 4,424 | 4,424 |
| 供应商实报生成 Token | 700 | 1,046 |
| 其中推理 Token | 700 | 649 |
| 可见正文 | 空 | 1,645 UTF-8 字节 |
| 冻结结构校验 | `invalid_output` | `succeeded` |
| 观察理解 | 未评分 | 通过。引用实际输入 `#4` 与 stdout `#1`，确认 blue=2、red=1，结论限于已做控制 |
| 行动表达 | 未评分 | 结构内 `request_evidence` 合法，但说明中的 `compare_boundary` 是已有可执行控制。该不一致保留 |

新版原始正文区分了进程成功与频数正确，保留边界输入及内部实现为未决。判断枚举、观察对象、当前引文和 300 码点说明均通过。同样的样本在此配置取得了可交付判断。一题单次对照无法给出稳定通过率或最小所需额度。

没有从说明提取行动，也没有提交实验。工具派发为 0。在原正式反馈链路中，结构化 `request_evidence` 将结束本轮实验接纳并进入缺证状态，尽管其说明描述了一个可用控制。本次走封存 Provider 诊断，保留原始标签，没有实际产生该运行终态。

本次由供应商报告缓存命中 4,421、未缓存 3、缓存写入 0。按历史 A03 口径估算 **US$0.0109081**，账单未核对。旧 700 回执和其计费记录分别保留。

[实际请求、可见正文及原始回执](verification/b052-sol-2048/live-counter-known-observation-v3-2048.json) · [逐项复算](verification/b052-sol-2048/recomputed.json) · [本轮授权范围](verification/b052-sol-2048/authorized-attempt.json)

## 版本化使用与 A05.1

继续复用现有 Manifest v2，显式使用 `result_profile=counter-comparison` 和 `prompt_profile_version=3`。Schema 仍为 `counter-comparison@1`。2048 上限由独立云端部署配置承载，摘要 `0689944828cdc9486884324dc5a9b84743c7933b84d97073949c3d07336ae96c` 与隔离实库中新 Manifest 回归的容量摘要一致。700 的旧 Manifest 在该测试部署派发前被拦截。历史提示和模型账本保持原版本。架构和生产默认无需变更。

A05.1 可使用本次已生成的完整视图 2048 回执，不需再次调用完整视图。精简配对只能改变同位置研究状态的呈现，保留 Prompt、模型、推理、生成、格式和固定来源。模型标签与说明不一致也作为原始质量记录交接。既有 700 计数反例和非空 stderr 实际产物继续保留。

[2048 完整视图交接](verification/b052-sol-2048/handoff-a051-2048.json) · [容量、旧 Manifest 及 stderr 回归](VERIFICATION-B05.2-BUDGET-CONTRACT.md) · [证据校验清单](verification/b052-sol-2048/SHA256SUMS)

**准入结论。** v3 加 2048 已具备现有固定合成任务的受控验证条件。动作表达是否足以持续推进仍需通过正式闭环验收。下一项应单独验证 action 的补证边界。正式生产默认和 Core-C、Core-D 判定继续按原记录。
