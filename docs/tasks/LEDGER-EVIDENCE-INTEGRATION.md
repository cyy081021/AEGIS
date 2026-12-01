# 任务：把问题账本的证据引用并入 context manager

**实施状态**　问题、检查和事件的固定证据引用已接入，实库验证使用追加迁移 017。下文保留原设计。实现差异、复算命令和剩余边界见[工程验收记录](LEDGER-EVIDENCE-VERIFICATION.md)。
**范围：** `internal/question`、`internal/exportcheck`、迁移 016。
**不要动：** 运行状态机、`findings` / `finding_reviews` / `goal_acceptances` 的语义、既有契约的形状。

---

## 1. 现状与问题

系统里现在有**两套互不相通的引用体系**：

| 体系 | 标识 | 由谁分配 | 存在哪 |
|---|---|---|---|
| context manager | `citation_index`（1、2、3…） | 快照选择时按本轮选中顺序分配 | `FixedSourceV2` + `SourceRef`（kind/id/version/sha256/字节区间） |
| 问题账本 | `obs:<ObservationID>` | 执行观察落库时由 `research.ExecutionObservation` 给出 | `r1_questions.raised_by`、`checks[].evidence`（纯文本） |

后果：

- 模型同时看到两套编号，提问时写 `obs:3`，而"这份证据对应哪段原文"由 `citation_index` 表达；
- 账本里的 `raised_by: "obs:3"` **无法被 context manager 翻译成具体的来源与字节区间**；
- 因此可以证明"这个观察存在"，但**不能证明"这条主张对应哪段原文"**。

这违反设计稿 §8 第 3 条不变量：证据链只被引用，不被改写。账本实际上另建了一条链。

---

## 2. 关键约束：不能直接存 citation_index

`citation_index` 是**每轮现分配**的。第 2 轮里 `[1]` 指向 A 来源，第 3 轮可能指向 B。账本是跨轮持久的，存一个会漂移的编号等于又造一条不可回放的链。

**正确做法：序号只做输入，解析后的固定引用才入库。**

---

## 3. 设计

### 3.1 中立引用类型（放在 `internal/question`）

```go
// EvidenceRef 是账本对"哪份来源、哪个版本、哪段字节"的唯一表达。
// 它刻意不依赖 contextmanager：域逻辑不该 import 上下文设施。
type EvidenceRef struct {
	Kind   string `json:"kind"`   // material / artifact / execution_output / observation / evidence
	ID     int64  `json:"id"`
	Version int64 `json:"version"`
	SHA256 string `json:"sha256"` // 该版本内容的摘要
	Offset int64  `json:"offset,omitempty"`
	Length int64  `json:"length,omitempty"`
}
```

### 3.2 观察引用带上 citation

`internal/exportcheck/question_step.go` 里的 `ObservationRef` 改为：

```go
type ObservationRef struct {
	ID       string                   // 保留 obs:<id>，仅供人读与日志
	Citation int                      // 本轮快照里该观察的 citation_index
	Source   contextmanager.SourceRef // 解析后的固定引用
	Control  string
	Digest   string
}
```

`observationRefs(run)` 的改写方式：不要自己拼 `obs:<id>`，而是从**本轮快照的 pinned 来源**里找 `kind=observation && id=ObservationID` 的那条，读它的 `Citation` 与 `SourceRef`。找不到说明该观察没进快照——此时应**报错，不得降级**。

### 3.3 提案与检查的入参

- `question.Proposal.RaisedBy` → `RaisedRef EvidenceRef`
- `question.Check.Evidence` → `Ref EvidenceRef`
- `Admit(ledger, proposal, observed []EvidenceRef)`：`observed` 由运行层从快照构造
- `Record(key, check)`：要求 `check.Ref` 非空且属于已记录集合

### 3.4 模型侧输入不变

模型看到的仍是 `observations: [{citation: 3, control: "read_vpn_log", digest: "..."}]`，它写 `raised_by: 3`。运行层用 `3` 在**本轮**引用表里查到 `SourceRef`，转成 `EvidenceRef` 交给账本。

模型不需要知道 `SourceRef` 存在。

### 3.5 存储

迁移 016 增列（v16 尚未进入任何正式库，可直接改）：

```sql
ALTER TABLE r1_questions ADD COLUMN raised_ref jsonb;
ALTER TABLE r1_question_events ADD COLUMN evidence_ref jsonb;
```

`raised_by` 保留为可读标签（如 `obs:3`），但**判定只认 `raised_ref`**。

---

## 4. 验收

1. `Admit` 拒绝 `EvidenceRef.SHA256` 为空的输入。
2. `Record` 拒绝与问题来源不属于同一批次快照的引用。
3. 同一 `citation_index` 在下一轮指向不同来源时，账本仍能定位到第一轮的来源（证明存的是解析值而非序号）。
4. 集成：一次真实运行里 `raised_ref.kind == "observation"` 且 `sha256` 等于该观察落库摘要。
5. 回归：`internal/question` 全部测试通过（预计需同步改约 10 处断言）。
6. 不变量：`answered` / `refuted` 的判定规则不变。

---

## 5. 迁移影响（写进操作说明）

- 已存在的账本记录 `raised_ref` 为空。读取时按"仅标签"处理：**可以显示，不能作为合格证据**。
- 不做数据回填：无法凭 `obs:<id>` 可靠还原当时的字节区间，硬填等于伪造。

---

# 附：另一处独立断点（同属"新流程接旧界面"）

**研究流程收尾与复核草稿接不上。**

- 新流程 `research-step` 正常收尾写 `finished / model_finished`（`internal/exportcheck/question_step.go`）；
- 现有草稿读取器要求 `r.Reason == "bounded_model_stop"`，并依赖 `fixed_context_invocations` 与固定结果 schema（`internal/exportcheck/workbench.go` 的 `loadReviewDraft`）。

所以新流程走完也拿不到复核草稿。这与多轮冲突不是同一个根因，二者独立。

**需要先定的设计问题（不宜直接打补丁）：** 当结论来自账本（`answered` / `refuted` 的问题 + 观察）而不是固定结果时，复核草稿应当呈现什么？建议形态：

```
结论：问题 <key> 在 <条件> 下得到证据支持 / 被证据排除
证据：每个 check 的 EvidenceRef + 对应字节区间
未决：仍为 open 的问题、被标记 unanswerable 的问题
```

定完再写读取器，否则会做出一个"看起来能开、其实对不上原件"的页面。
