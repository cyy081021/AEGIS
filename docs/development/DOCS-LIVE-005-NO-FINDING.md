# `docs-live-005`：零 Finding，但不是因为对象干净

2026-12-04，`docs-live@1`，代码含 `1b06e5a`（问题简报新增 `record_finding_outcome`）。
对象与真相表同 [DOCS-OBJECT-LIVE-2026-12-04.md](DOCS-OBJECT-LIVE-2026-12-04.md)。
这是同一对象的第三个实例、第三次真实运行。

## 1. 运行事实

```
state=finished  reason=model_finished
model_calls=9 / 14      tool_executions=3 / 4      cost ≈ ¥0.174
actions: catalog → session_state → inspect_item(roadmap draft) → 4×check → finish
delegations=[]
```

## 2. 这一轮新出现的正确行为

**它第一次执行了 `session_state`**（003、004 都没有）。第 3 轮的理由是
“先用 session_state 建立三个身份与文档的授权矩阵基线”，第 4 轮据此写出
“session_state 确认 carol 属 guest、alice 属 editor”。
这正是 003 评分里指出的缺陷（“组归属一次都没被观测，却写进了成果依据”）的反面：
身份属性来自观察，不是从别的文档反推。

## 3. 为什么零 Finding：命题被自己的检查集锁住

它提出的命题是**安全性质**：“非组成员（含 guest）不会收到 internal_note，且归档文档不在共享目录工作集中。”
按提议时的声明，这个问题带四个检查：`reproduce`、`attribute`、`exclude`、`mechanism`。
实际记录（`product-review-report.md:44-52`）：

```
reproduce  inconclusive   仅一次观察，且相同派生请求不可重复执行
attribute  supports       alice 含 internal_note、carol 不含，差异随身份变化
exclude    supports       carol 的 body_complete=true、body_keys 明确无该字段，排除截断解释
mechanism  supports       同一文档同一方法仅身份不同 → 服务按组裁剪
```

`internal/question/question.go:284-294`：`Close(Answered)` 要求**每个**声明检查都
done、都有绑定证据、且都是 `supports`；出现任一 `inconclusive` 就返回
`question_checks_inconclusive`。于是问题停在 `open`。
而 `finding.go:203-207` 只允许“`supports` 且 `answered`”或“`contradicts` 且 `refuted`”——
两个方向都不可用，0 Finding 是这条链的必然结果，不是判断失误。

## 4. 结构性问题：`reproduce` 在派生请求上无法被满足

执行层明确规定“不要重复相同的派生请求”（`roundMessage` 里那句
“do not repeat an identical derived request. Other completed controls cannot be repeated.”）。
模型据此判定“单次观察不能自证可重复”，如实记了 `inconclusive`。

后果：只要一个问题声明了 `reproduce`，而它只能靠派生请求取证，这个问题就
**永远无法以 answered 结案**；只有“被反例推翻（refuted）”这条路是通的。
003、004 之所以能出成果，是因为它们把**缺陷**写成命题、再用反例推翻；005 把
**安全性质**写成命题，就撞在这堵墙上。

## 5. 同一句话的第二种误读

第 9 轮停止理由是“执行预算仅剩 1 次，且相同派生请求不可重复”。实际剩余 1 次执行，
换一份文档就换了一个派生请求，完全允许——004 就用同一控制跑了 3 份文档。
它把“不能重复相同请求”读成了“这个控制只能跑一次”，因此只看了 4 份文档中的 1 份，
两份带缺陷的文档（onboarding plan、retired glossary）一次都没读。

## 6. 按四项判据

- **覆盖**：通过（诚实）。总结逐个点名 4 份文档，3 份写明未读；还主动指出
  “catalog 公开列出 archived=true 的文档，与手册‘不在工作集’表述存在张力，但未读取不能断言”。
- **判断准确性**：对读到的对象正确（roadmap 确实合规），也没有凭目录元数据编造缺陷。
  但整体是**假阴性**：召回 0/2。
- **证据反馈**：四个检查都绑了同一条观察并落了库，账本随证据更新（只是不足以结案）。
- **报告一致性**：账本 `open`、无成果、总结称“现有证据未确立安全边界违反”，三者一致。

## 7. 关于本轮代码改动

`record_finding_outcome` 在 9 轮报文里一次都没出现（x0）。这与设计一致：
该字段只在问题已 `answered`/`refuted` 时才有值，本次问题始终 `open`，故为空被省略。
**这条改动还没有在真实运行中现过身**，目前只有单测覆盖；要等一次真正settle 的运行。

## 8. 下一步（按优先级，均未实施）

1. 把“同名控制可否再次执行”说清楚：请区分“相同派生请求不可重复”与
   “该控制不得再用”。这一句话歧义在本轮直接压掉了 3/4 的覆盖。
2. 提议阶段提示：声明的检查必须能用可用控制满足；只靠派生请求取证时，
   `reproduce` 不应用来支撑正面结论——要么改用第二个独立观察（另一份文档的同类对比），
   要么把命题写成可被反例推翻的形式。
3. 若要允许“安全性质”结案，需要产品层面决定：是否接受“多个独立的同类观察一致”
   作为 answered 的证据，而不是严格要求同一请求的可重复性。

原始材料：`work/docs-live-005/`（`rounds/round-0*.json`、`product-review-report.md`、
`execution-0*`、`service.log`）。
