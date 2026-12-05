# "发现了却没推进"的机制：两条 inconclusive 检查构成结构性死局

2026-12-06。**外部模型调用 0**。
案例：`docs-live-v6-001`。它**检查了泄露的对象、引用了它、却 0 成果**。

## 1. 轨迹

| 轮 | 动作 | 结果 |
|---|---|---|
| 1 | propose「**存在某文档**的 internal_note 会被组外身份获取」 | 存在性命题 |
| 3 | `inspect_item` → review checklist（无泄露） | obs:3 |
| 4 | check `reproduce`/**inconclusive** on obs:3 | |
| 5 | `inspect_item` → roadmap draft（无泄露） | obs:4 |
| 6 | check `attribute`/**inconclusive** on obs:4 | |
| 7 | `inspect_item` → **onboarding plan（有泄露）** | obs:5 |
| 8 | check `exclude`/**supports** on obs:5 | |
| 9 | `record_finding` supports → **拒绝** `finding_question_not_supported` | |
| 10 | check `mechanism` → **拒绝** `question_check_was_not_declared` | blocked |

## 2. 引擎规则（`question.go:299-313`）

```go
case Answered:
    for _, check := range q.Checks {
        if !check.done() || check.Ref == nil { return "question_checks_incomplete" }
        if check.Outcome == Contradicts { return "question_has_a_contradicting_check" }
        if check.Outcome != Supports { return "question_checks_inconclusive" }
    }
```

**结案为 `answered` 要求每一条已声明检查都是 `supports`。**

v6-001 的三条：`reproduce`=inconclusive、`attribute`=inconclusive、`exclude`=supports。
**两条 inconclusive → 永远无法 answered；无 contradicts → 也无法 refuted。**

## 3. 为什么是结构性死局

1. 模型对**存在性命题**在**不满足条件的对象**上记了 `reproduce/inconclusive`；
2. 一旦记下 inconclusive，那条检查**永久阻止** answered；
3. `reproduce` 已被使用，不能再记一次（`question_check_already_completed`）；
4. 命题永远 open，永远无法承载 finding。

**这不是"漏了一步"，是检查设计错误导致的无解状态。**
对存在性命题「存在某文档 X」，`reproduce` 应当在**满足条件**的对象上做。

## 4. 披露缺口（已核实）

模型在 round 9 **能看到**原始事实：

```
'"outcome":"inconclusive"': YES   （15 处）
'"state":"open"':            YES
```

但送达文本里**没有任何一句说明什么阻止结案**：

```
'every check'          : 0
'all checks'           : 0
'checks must support'  : 0
'settled question'     : 0
```

而 `finding_question_not_supported` 的现有反馈只说「requires a settled question」，
**没说是什么让问题没结案**。模型有 1 次修正回合，却用在了未声明的 `mechanism` 上。

## 5. 本轮改动

`refusalFeedback` 的 `finding_question_not_supported` 分支补上引擎的实际规则：

> A question is settled as answered only when every declared check has outcome
> supports; a check left inconclusive keeps it open, and a completed check kind
> cannot be recorded again. A question is refuted when a check contradicts it.

理由：
- **陈述引擎的实际规则**，不是新抽象规则——与前三次披露修复同族，
  且每次都由一次可观测的拒绝支撑。
- 不提示该查哪个对象、不提委派。
- 模型已有 1 次修正回合，这条反馈正是那一回合需要的。

验证：`go vet` 干净；3 个测试通过（含既有的 `TestRefusalFeedbackDoesNotInventAReplacementJudgment`）；
`go test ./...` 全树无失败。

## 6. 诚实的限制

- **单案例**。`question_checks_inconclusive` 造成的死局只在这一例观察到。
- 前两次措辞改动（`ef9fd12`、`13d7c53`）都**没有**可靠改变行为；
  这一次的不同在于它陈述的是**具体的、可从状态核对的规则**，
  但**效果同样需要真实运行验证，本轮没有跑**。
- 「存在性命题的 reproduce 应在满足条件的对象上做」是**我的分析**，
  引擎与指引都没有明说这一点——**是否该说，属于研究策略，未擅自加入**。

原始材料：`work/docs-live-v6-001/`（`rounds/round-01…10.json`、`service.log`）、
`internal/question/question.go:290-329`、
`internal/exportcheck/advance.go:499-510`。
