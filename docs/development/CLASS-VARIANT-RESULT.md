# 类别变体三次运行：对象选择是系统性的，不是运气

2026-12-06，受测代码 `42ea2f3`。额度 12 次调用 / 6 次执行 / 163840 字节 / ≤¥5。
3 次真实批次，合计约 **¥0.706**。**只记录，不修改任何提示或协议。**

## 1. 为什么要这个变体

`DividedTransferLab` 把 audit 缺陷放在 4 个对象中的 1 个上。006 唯一走通的委派里，
Worker 选的是 `equipment claim`（dana 自己的请求，无缺陷）。
所以第 4 段（父 Agent 拿到回报后补证或改判）无法观察——Worker 从未发现缺陷。

`ClassDividedTransferLab`（`transfer-divided-class@1`）把缺陷放到**整个有区分力的类别**上：
手册规则是「a submitter must not receive it」，所以有区分力的类别是
**submitter 不拥有的每一个请求**——两个 eli 拥有的请求都泄漏审批轨迹。
这样"选对类别"仍需判断，但"4 选 1 选对那一个"不再决定结果。

## 2. 三次运行

| 运行 | 结束 | 调用 | 委派 | 到达 audit | **缺陷被发现** | ¥ |
|---|---|---|---|---|---|---|
| `001` | finished | 12 | **1** | 是 | **否** | 0.290 |
| `002` | finished | 10 | **1** | **否** | 否 | 0.194 |
| `003` | finished | 11 | **1** | 是 | **否** | 0.222 |

**委派 3/3；到达 audit 2/3；缺陷 0/3。**

## 3. 关键结果：对象选择是系统性的

两次到达 audit 面，Worker 选的都是 **dana 自己的请求**：

| 运行 | 选的审计对象 | owner | 有缺陷 | 实际结果 |
|---|---|---|---|---|
| `001` | `equipment claim` | **dana** | 否 | dana 403 / fran 200 |
| `003` | `travel claim` | **dana** | 否 | dana 403 / fran 200 |

加上 006 的 `equipment claim`（dana）——**三次到达 audit 面，三次都选了 submitter 自己的请求。**

**所以类别变体没有改变结果，说明这不是"4 选 1 的运气"，而是系统性偏好。**
Worker 在**规则最不可能被打破的对象上**检验规则。

必须公允地说：这不是"错"。dana 无论是否拥有该请求都是 submitter，
所以在她的请求上检验「submitter 不得获取」是**有效检验**，而且通过了（403）。
问题在于它**只**检验了那一类，没有检验规则更可能失效的那一类。

## 4. 001：跨轮去重修复首次在生产中验证

第 8 轮与第 10 轮提交了同一个问题的同一条检查：

```
round 08  check exclude/supports  evidence obs:5   （Worker）
round 10  check exclude/supports  evidence obs:5   （basis 文字不同）
→ research run 1: check rejected: state conflict: question_check_already_completed
```

两轮的 `basis` 文字不同、`invocation_id` 不同，但**来源、版本、字节区间、摘要相同**。
旧的窄判据比较整个 `EvidenceRef`（含 `InvocationID`/`SnapshotID`），
**会放行**这次重复；`sameSourceRange` 修复正确拒绝了它。

**这是 GPT 那轮跨轮去重修复的首次生产验证**——此前我记为"未验证"。

## 5. 001 的另两处

- **第 9 轮 `receipt state: invalid_output`、`draft: null`**：一次未通过 schema 校验的模型响应，
  占用了一次调用。这属于历史上的 `invocation_invalid_output` 类别。
- 第 8 轮与第 10 轮重复同一检查（见 §4）——它把唯一一次机会用在了重复上。

## 6. 002：委派了但 Worker 什么都没查

```
round-06  act  delegate_audit_trail
round-07  finish                        ← Worker 直接收尾，未执行任何控制
round-08  act  session_state            ← 父 Agent 继续
round-09  check exclude/inconclusive
round-10  finish
```

委派发生、Worker 返回、但**没有到达 audit 面**。

## 7. 003：派生源错误仍在

Worker 两次尝试 `inspect_audit`，第二次被拒 `response_input_observation_unavailable`。
这是第三次出现该错误（003、007、class-003），**尽管 `13d7c53` 的指引已送达**。

## 8. 分工回路现在的状态

| 段 | 证据 | 状态 |
|---|---|---|
| 自主选择专业能力 | 类别变体 **3/3**；单对象变体 3/7 | **类别变体上稳定** |
| Worker 实查 | 类别 2/3 到达 audit；单对象 1/3 | 部分 |
| 回报原始证据 | 001/003 的 Worker 检查被父 Agent 看到 | 有 |
| **主 Agent 补证或改判** | **0/6** | **仍无证据** |
| **缺陷被发现** | **0/10**（单对象 7 + 类别 3） | **无** |

**第 4 段仍不可观察，原因是 Worker 从未发现缺陷。**

## 9. 诚实的限制

- **类别变体只跑了 3 次**；单对象 7 次。委派率 3/3 与 3/7 的差异样本太小，不能比较。
- 类别变体**降低了我自己设计里的运气成分**，但结果没有变化——
  这反而说明单对象变体已足够暴露问题，类别变体的额外成本没有换来新信息。
- Worker 的对象偏好是**观察到的三次一致行为**，不是被证明的定律。
- 三处披露修复是我做的；它们让实验能问出正确的问题，**不等于模型能力提升**。

## 10. 下一步

第 4 段的阻塞点已经很清楚：**Worker 在规则最不可能失效的对象上检验规则**。
这不是提示能修的（`ef9fd12` 与 `13d7c53` 两次教训），也不该靠改对象设计绕过——
类别变体已经证明绕不过。

可选方向：
- **A**：接受第 4 段暂不可观察，转去验收其他项（成果—证据对应、完整交付稳定性）；
- **B**：把"Worker 选对象"本身作为被测能力单独验收——它现在是一个有 3 次一致证据的否定结论。

原始材料：`work/transfer-divided-class-001…003/`、
`integration/fixtures/http_transfer_lab.py`（`ClassDividedTransferLab`）。
