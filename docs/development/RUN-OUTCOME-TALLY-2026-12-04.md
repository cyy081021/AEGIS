# 运行结果普查：成本与损失在哪里

2026-12-04。统计对象是 `work/*/result.json` 里**全部**已记录的真实模型运行（不含 `--prepare`）。
这份普查不改产品定义，只回答一个问题：到现在为止，钱和时间花在哪、损失在哪。

## 1. 总计

```
运行 55 次：finished 13（24%）· blocked 34（62%）· 其它（prepare/非研究）8
模型调用 299 次 · 估算花费合计 ¥4.954
其中花在 blocked 运行上的：¥3.213（65%）
```

分批次：

| 批次 | finished | blocked | 调用 | ¥ |
|---|---|---|---|---|
| shared-reports-live | 4 | 16 | 133 | 2.195 |
| shared-reports-narrow | 6 | 11 | 117 | 2.007 |
| docs-live | 2 | 2 | 29 | 0.542 |
| identity-round | 0 | 3 | 4 | 0.046 |
| identity-repaired-live | 0 | 1 | 5 | 0.089 |
| codex-stall-replay | 1 | 1 | 11 | 0.075 |

## 2. blocked 的 34 次分别死在什么上

```
invocation_input_rejected        12   提供方拒收请求（陈旧容量上限，已定位并修复）
finding_admission                 5   记成果被拒：命题方向与账本状态不一致
invocation_invalid_output         5   模型回复不是可用的结构化输出（含三花括号嵌套错误）
question_step_rejected            4   问题/检查步骤被拒
response_input_source_mismatch    3   引用了与所选观察不匹配的来源
invocation_timed_out              2   调用超时
specialist_admission              2   委派被拒
execution_failed                  1   工具执行失败（docs-live-002，已定位为身份数量契约）
```

`invocation_input_rejected` 那 12 次是系统侧缺陷（80 KiB 与 64 KiB 上限不一致），已经修掉，
现在计入历史成本而不是当前缺陷。**剩下的 22 次**全部是模型侧的结构化动作没被接受，
或者调用超时。

## 3. 结论：现在的瓶颈不是研究能力，是记帐协议

已经跑通的几次里，模型对合成对象的判断是站得住的：
`docs-live-003` 找到真实泄露并给出可逐字节复核的依据；
`docs-live-004` 在 4 次执行里也独立找到了同一处泄露。
研究能力出现得比“运行能活到结束”更稳定。

反过来，`finding_admission` 这一类有 5 次、跨三个批次反复出现，说明它不是偶发：
`docs-live-004` 的日志给出的直接原因（`finding_question_not_supported`）是
“`question_outcome=supports` 但问题状态是 `refuted`”。规则本身是对的——
不能登记与账本方向相反的成果——问题在于**模型要到被拒那一刻才知道这条规则**，
而拒绝是致命的：整次 Run 置 `blocked`，剩下的 7 次调用直接作废。

## 4. 两个候选改法（本轮只记录，未实施）

1. **把可用方向显式放进状态**（加法改动，风险最低）：每条形如
   `finding_outcome_available: contradicts | supports | null`，
   由问题当前状态推出；`null` 表示必须先 `reopen_question` 或补检查。
   模型不必再靠“试一次被拒”来学规则。影响面是状态视图，不碰状态机。
2. **把分类错误改成限次可恢复**（改动更深）：`readDecision` 遇到
   `platform.ErrInvalid` 时，不直接 `blocked`，而是把拒绝原因作为下一轮的说明、
   消耗一次模型调用回到 `pending_model`，连续 2 次仍不接受才 block。
   按历史数据，这一条能救回 `finding_admission`、`question_step_rejected`、
   `response_input_source_mismatch`、`invocation_invalid_output` 这几类共 17 次里的一部分。
   它动的是核心循环的转移，需要单独一轮实现加测试，不做顺手改。

## 5. 这份普查的局限

- 只统计已经记录下来的运行；早期未留证据的尝试不在内。
- 花费是“按提供方上报 usage 估算”，不等于账单。
- finished 不等于研究质量合格：`docs-live-003` 就是 finished 但召回 1/2，
  且依据里有一处事实错误（见 [DOCS-LIVE-003-SCORE.md](DOCS-LIVE-003-SCORE.md)）。
- 分母含 `docs-live-001/002`、`identity-round-*` 这些在接线阶段就该失败的运行，
  所以 24% 的完成率不能直接当作“产品可用度”。
