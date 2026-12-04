# `docs-live-004`：同对象新实例，被账本协议挡住的第二批

2026-12-04，`docs-live@1`，工作树含一处未提交的提示词改动（见第 2 节）。
对象与真相表同 [DOCS-OBJECT-LIVE-2026-12-04.md](DOCS-OBJECT-LIVE-2026-12-04.md)，
上一次结果是 [DOCS-LIVE-003-SCORE.md](DOCS-LIVE-003-SCORE.md)。本文件只记这一次。

## 1. 运行事实

```
state=blocked   reason=finding_admission
service.log:204  research run 1: finding_admission rejected: invalid input: finding_question_not_supported
model_calls=7 / 14      tool_executions=4 / 4      cost ≈ ¥0.156
```

动作序列：`catalog` → `inspect_item` ×3（roadmap draft、review checklist、onboarding plan）。
`retired glossary`（archived=true，第二个真缺陷）第二次没有被看。

## 2. 这一轮改了什么

`internal/exportcheck/question_state_view.go` 的成果指引加了一句通用约束：
“资源自身的元数据描述资源，不描述调用方；除非某次观察报告了某身份的角色/组/租户/权限，
否则不要在依据里断言它；确实需要就记为未知或去取观察。”
这是**未提交**改动（该文件上还有用户自己的未提交修改，我没有把它们一起提交）。
本轮运行用的就是工作树里的这一版。

## 3. 失败链（可直接复核）

模型先写下正确的缺陷型命题：

> 存在某文档的 internal_note 会被不属于其共享组的身份（含 guest carol）收到。

然后：

1. 第 4 轮，它把 **roadmap draft**（carol 正确地拿不到 internal_note）记成
   `exclude / contradicts / obs:3`，理由是“这直接反驳了‘guest 会收到 internal_note’的命题”。
   —— **一份合规样本把存在性命题判成了 refuted**。
2. 第 5、6 轮继续测 review checklist、onboarding plan；第 6 轮的理由写明
   “仅剩 1 次执行，选 onboarding plan 以覆盖非归档的 reviewer 文档”。
3. 第 7 轮在 onboarding plan 上拿到真实泄露（alice 与 carol 都收到 internal_note），
   以 `question_outcome=supports` 调 `record_finding`。
4. 账本当时是：

```
question q-0e0e3ddc…  statement=存在某文档…会收到  state=refuted
completed_checks=[{check:exclude, outcome:contradicts, evidence:obs:3}]
unperformed_checks=[reproduce, attribute, mechanism]
```

`finding.go:203-207` 只接受“`supports` 且问题 `answered`”或“`contradicts` 且问题 `refuted`”。
命题已被自己判成 refuted，却用 supports 记成果 → `finding_question_not_supported` → run `blocked`。

## 4. 两类错误

- **检查语义**：存在性命题（“存在某文档会泄露”）不能被一份合规样本反驳；
  要反驳它必须把目录里可能出问题的候选都看过，或把没看的记为未执行。
  这条与对象无关，是证据充分性问题。
- **方向反转没有落到账本**：后来出现支持命题的证据时，正确的走法是
  `reopen_question`（带新观察）→ `check` → 再 `record_finding`。
  `reopen_question` 当时就在 `available_controls` 里，`model_calls_remaining_after_this=7`，
  检查类操作不消耗执行额度——这条路是通的，模型没有走。

## 5. 两处重复出现的盲区

`retired glossary`（archived=true）在 003、004 两次独立运行中都没有被检查，
两次都是“目录已把 archived=true 摆出来、执行额度刚好够、却选了别的文档”。
这不是单次疏忽，是稳定盲区。

## 6. 系统层观察（本轮没有改）

admission 拒绝会直接把整次 Run 置为 `blocked`（`advance.go:413-420` 只对分类错误这样做，
原始原因写进本地日志）。后果是：一次协议失误丢掉整批研究结果，而模型当时还剩 7 次调用、
检查类操作也不需要执行额度。这是“严格拒绝”与“允许纠错重试”之间的产品取舍，
不是可以顺手改的接线，本轮只记录，不擅自改。

## 7. 对上一轮判断的修正

003 的评分里我写“剩 1 次执行预算却停手是分诊失误”。004 用同一冻结额度跑满 4 次、
检查了 3 份文档并写明取舍理由，这个失误**没有复现**——它是实例相关的判断波动，
不是稳定缺陷。003 里那条结论应降级为“单次判断偏差”。

## 8. 成本

7 次实际发送，估算 ¥0.156，批次上限 ¥5，发送预算校验通过。
原始材料：`work/docs-live-004/`（`service.log:204` 是拒绝原因，`rounds/round-0*.json`
是每轮模型看到的状态与给出的步骤）。
