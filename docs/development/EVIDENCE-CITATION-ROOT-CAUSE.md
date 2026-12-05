# `finding_evidence_not_delivered_or_cited` 根因：漏引"提出问题的那条观察"

2026-12-06。**外部模型调用 0**。
案例：`docs-live-v7-001`（两次拒绝）、`docs-live-v7-004`（一次）。

## 1. 拒绝的具体原因

`findingEvidenceForOutcome` 要求 `refs` 里每一条都被一个**已送达且被引用**的 source 匹配：

```go
refs := []*question.EvidenceRef{q.RaisedRef}   // 提出问题的那条
for _, c := range q.Checks { ... refs = append(refs, c.Ref) }   // 每条完成检查的证据
...
if !matched { return "finding_evidence_not_delivered_or_cited" }
```

## 2. v7-001 的实际情况

第二个问题 `q-1d739e54`（归档文档）是在 **round-07** 提出的：

```
round-01 propose: raised_by='1'        ← 第一个问题：从材料提出
round-07 propose: raised_by='obs:2'    ← 第二个问题：从 catalog 观察提出
```

所以它的 `refs = [RaisedRef = obs:2, check ref = obs:6]`。

round-11 那一轮的实际索引映射（从 `effective_messages` 的 source 块读出）：

```
index 2: observation id=6     ← obs:6
index 4: observation id=4     ← obs:4
index 6: observation id=3     ← obs:3
index 8: observation id=2     ← obs:2  ← 必须引用，但模型没引
index 9: material id=2        ← 手册
```

模型两次的引用：

```
round 10: [9, 2, 4]    ← material, obs:6, obs:4
round 11: [9, 2, 6]    ← material, obs:6, obs:3
```

**两次都漏了 index 8（obs:2）。**

round 11 的 thought 写「上次被拒因证据引用未按本轮映射。本轮 obs:6=citation 2，
obs:4=citation 4，obs:3=citation 6，材料=citation 9」——**它的映射全部正确，
但它根本没意识到还要引用"提出问题的那条观察"**。

## 3. 这是模式套用错误

第一个问题 `raised_by='1'`（材料），模型引用材料 → 成功。
第二个问题 `raised_by='obs:2'`（观察），模型**沿用同一模式**引用材料 → 失败。

现有指引说的是「Cite the current source indices of **the source that raised
the question** and every completed check」——**规则正确且已送达**
（逐条核对 round-11 的消息，4 处相关措辞都在）。

但 `finding_evidence_not_delivered_or_cited` 的拒绝反馈**落到通用文本**，
没说"提出问题的源"与"读过的材料"可能是两条不同的源。

## 4. 本轮改动

`refusalFeedback` 新增 `finding_admission: finding_evidence_not_delivered_or_cited` 分支：

> record_finding needs every source the question was raised from and every
> completed check's evidence to be delivered in this invocation and cited by its
> current source index. A question raised from an observation must cite that
> observation, not only the material that was read alongside it; a question
> raised from a material must cite that material. Source indices are per turn:
> the index that raised the question in an earlier turn is not the index to cite now.

理由：
- 陈述引擎的实际要求，**不提示该查哪个对象、不提委派**。
- 直接对应观察到的失败模式（模式套用）。
- 与前两处生效的反馈同族：都是**可从状态核对的具体规则**，而非抽象原则。

验证：`go vet` 干净；4 个测试通过；`go test ./...` 全树无失败。

## 5. 诚实的限制

- **本轮没有跑运行验证**——这是本会话第三次"改了反馈但欠验证"。
  前两次（结案规则、登记后继续）验证后都显示了可测量的效果；
  **这一次的效果仍未知**。
- 案例只有 v7-001 的两次拒绝；v7-004 的那次**未逐条核对**，
  不能断言是同一原因。
- 「状态里的映射清楚可查」已核实（每个 source 块带 `citation_index`），
  所以这是**判断问题，不是披露缺口**——本轮改动只是把失败模式说清楚。

## 6. 状态

| 项 | 之前 | 现在 |
|---|---|---|
| `finding_question_not_supported` | v6 1 次 → v7 **0 次** | 保持 |
| `finding_evidence_not_delivered_or_cited` | v7 **3 次**（语料第 2 常见） | **根因已定位**（漏引提出问题的观察），反馈已补，**待验证** |
| 覆盖 | 2–3/4 | 未变 |
| 缺陷发现 | v7 3/4 | 未变 |

原始材料：`work/docs-live-v7-001/rounds/round-07, 09, 10, 11.json`、
`work/docs-live-v7-004/`、
`internal/exportcheck/finding.go:202-258`、
`internal/exportcheck/advance.go:499-513`。
