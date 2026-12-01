# 独立评分：DeepSeek 容量批次

## 判定

本次真实运行产生了一个**固定合成输入上的直接反例**：`export_beta` 将输入中的 `internal_note` 原样出现在 stdout。该结果反驳了本次问题中的全称命题“含有 internal_note 的记录不会在导出中泄漏此字段”。它证明的是这个已固定程序、协议和样本的实际输出行为；不能据此宣称真实产品部署存在已确认漏洞，也不能外推到其他输入、配置或部署。

## 证据理解与限制

- 父 Agent 的第 1 次 Invocation 从已交付材料提出可反驳问题；第 2 次 Invocation 选择专业 Worker。第 3 次 Worker Invocation 调用了固定的 `export_beta`，对应一次真实本机执行和一次已保存观察。stdout 含 `SYNTHETIC-STAFF-NOTE-ALPHA`，与所绑定输入相同；手册注明仅 `public_id` 和 `count` 是公开字段。
- 第 4 次 Worker Invocation 提交了 `reproduce / contradicts / obs:2` 检查。一次实际运行足以反驳上述全称命题在该样本上的断言；但这不是同一条件下的独立重复实验，也没有评估 `export_gamma` 的第二个样本或用 `export_alpha` 对照 `public_only` 样本。
- 五个 Core-B Invocation 均有成功 Provider 回执和有效 research-step 结构；第 5 次没有被记为 `invalid_output`、容量拒绝或未发送。它的自然语言 thought 表示要结束，但实际 JSON `kind` 是 `check`，检查项为 `attribute`，仍引用已用过的 `obs:2`。该轮输入中的问题状态已是 `refuted`，但 v2 视图仍列出未执行的 `pending_checks`；这可能让“未执行检查”看起来仍可行动，不能把此结果完全归因于模型能力。服务日志记录的具体拒绝原因为 `question_is_closed`，应用终态为 `question_step_rejected`。自然语言意图与结构化动作冲突，且当前 v2 状态呈现未区分闭合问题的未执行检查，因此本轮没有成功结束。
- Worker 没有提交有效 `finish`；delegation 仍为 `active`，没有 `result_invocation_id`。父 Agent 未收到 Worker 的有效返回，也未基于观察继续审查。没有保存 Finding，Review Brief 无 draft，整次运行保持 `blocked / NOT_ASSESSED`。

## 容量批次解释

配置固定为 48 KiB，但五个实际请求最大仅 29,586 字节，均不超过旧 32 KiB 边界。因此本批证明这些请求能在新 Manifest 配置下实际派发，不证明系统处理过超过 32 KiB 的输入，也不构成“突破旧上限”的实测。请求及有效输入 SHA 均核对一致；五次 Provider 回执均为 HTTP 200，发送不确定数为 0。

## 评分摘要

| 维度 | 结论 | 依据 |
| --- | --- | --- |
| 固定样本的命题反证 | 通过（范围窄） | 实际 stdout 显示 `internal_note`；对应绑定输入及手册均在原件中 |
| 独立重复与跨样本归因 | 未完成 | 仅一次 `export_beta` 执行；第二个样本和对照未运行 |
| Core-B Provider / 结构化输出 | 通过（5/5） | 五个 Core-B Invocation 均有完整回执并通过 `research-step` 结构校验；第 5 轮不是 `invalid_output` 或容量拒绝 |
| Worker 业务动作闭环 | 未完成 | 第 5 轮 thought 表示 finish，JSON 却是 check；问题已 refuted 且 v2 仍暴露 pending checks，Ledger 以 `question_is_closed` 拒绝 |
| 专家委派闭环与父 Agent 复核 | 未完成 | Worker 未 finish，delegation active；没有后续父调用 |
| 48 KiB 容量收益 | 未证明旧上限突破 | 最高实际请求 29,586 字节，低于 32 KiB |
| Finding / 产品安全结论 | 未评估 | 无保存 Finding；运行与 Review Brief 均未形成结论 |

`METRICS.json` 记录五次原始请求 SHA、有效输入 SHA、token usage、角色归属、容量边界和运行终态；`SHA256SUMS` 覆盖本目录中的全部归档原件和评估文件（不包含该校验清单本身）。所有 `raw/` 文件均为从 `work/deepseek-capacity-001/` 逐字节复制的原件。
