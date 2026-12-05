# `observation_context_rejected` 诊断：触发条件已确定，机制未定

2026-12-06。**外部模型调用 0**。
两个案例：`docs-cover-v3-002`、`docs-cover-v5-001`。

## 1. 两次案例完全同型

| | v3-002 | v5-001 |
|---|---|---|
| 目标 | cover | cover |
| 已完成 action | 6 | 6 |
| 构成 | catalog + session_state + 4× inspect_item | 同 |
| 被拒轮次 | round-10（第 7 次执行尝试） | 同 |
| 被拒 act | `inspect_item` | 同 |
| 参数 | `{"json_pointer": "/documents/3/id", "source_observation": "obs:2"}` | **完全相同** |
| citations | `[9]` | `[9]` |
| 覆盖 | 4/4 | 4/4 |

**不是偶发**：8 次 cover 运行里 2 次，且形状逐项一致。

## 2. 关键事实：它派生的是已用过的目标

exec 3–6 的 `response_input.json_pointer` 依次是：

```
exec 3  /documents/0/id
exec 4  /documents/1/id
exec 5  /documents/2/id
exec 6  /documents/3/id   ← 已经被用过
```

被拒的 round-10 act **也用 `/documents/3/id`，源观察也是 `obs:2`**。
所以它在重复派生 exec 6 已经执行过的目标。

两次的模型 thought 都显示它**误以为还有一个对象没查**：

- v3-002：「第4份 onboarding plan（`CiJITgzJcnpLz5Hk`）从未单独检查」
- v5-001：「剩余 1 次执行用于覆盖目录中**唯一未检查**的文档 `kQnrq0zSvaXUX45n`」

**根因链的上游是"模型记错自己的覆盖"**——上一轮已单独确认过这个行为
（见 `FALSE-COVERAGE-CLAIM-ATTEMPT.md`）。本轮看到它的**下游后果**：终止运行。

## 3. 机制：与预期不符，这是未解决的部分

按代码，重复派生应当由 `admitResponseInput` 拦下：

```go
// http_response_input.go:569-573
for _, previous := range current.Actions {
    if previous.Control == action.Control && previous.ResponseInput != nil &&
        previous.ResponseInput.RequestSHA256 == requestSHA {
        return responseInputError("duplicate_request")
    }
}
```

执行顺序是 `admitAction`（line 714-715 先调 `admitResponseInput`）
→ 之后 `observe()`（line 854）才构建 pins 并调 `FreezeV2`（line 927）。

**但实际拒绝来自 `observe()` 的 `FreezeV2`，不是 `duplicate_request`。**
这说明 `admitResponseInput` **通过了**——即 round-10 派生出的 `requestSHA`
**与 exec 6 的 `11ce4aa0…` 不同**，尽管指针与源观察都相同。

**为什么不同，我没有确定。** 可能的方向（均未验证）：
- 派生请求里含有随轮次变化的成分；
- `obs:2` 的 artifact 字节在两次读取间不同；
- `resolveTyped` 对某个 pin 返回 `ErrInvalid`，与重复无关。

`FreezeV2` 的 `ErrInvalid` 来源很多（`fixed_v2.go` 里 20 余处），
我没有逐条排除。**不猜。**

## 4. 为什么这值得优先处理

- 两次都发生在**覆盖最好的运行**上（4/4），且都让它**没有收尾总结**。
- `observation_context_rejected` 不在 `retryableRefusal` 里，**没有修正回合**。
- 它的上游（模型记错覆盖）无法靠改措辞解决（`ef9fd12`、`13d7c53` 两次教训），
  但它的**下游**（一个重复派生就终止整批运行）可能是一个可以修的边界问题：
  如果这是重复派生，就应当落到 `duplicate_request` 这条已有明确语义的路径上。

## 5. 本轮没有改代码

理由：机制未确定。两次案例的**触发条件**已经清楚（6 个 action 之后、
从 `obs:2` 用已用过的指针派生），但**为什么 `FreezeV2` 拒绝**还不知道。
在不知道原因的情况下改边界分类，只会把问题挪到别处。

## 6. 建议的下一步

**先让原因可读**：在这条路径上把 `FreezeV2` 的具体失败原因记录下来
（当前 `admissionError` 只留 `observation_context_rejected` 这一个码，
丢掉了 `resolveTyped`/`resolvePins` 的具体 reason）。
有了原因再判断是：
- (a) 真实的 pin 冲突（那 `duplicate_request` 的检查漏了），还是
- (b) 重复派生导致的 pin 重复（那应当归到已有的重复语义）。

这属于**可观测性补强**，不是新增门或调度框架。

原始材料：`work/docs-cover-v3-002/`、`work/docs-cover-v5-001/`
（`rounds/round-10.json`、`run.json`）、
`internal/exportcheck/advance.go:706-718, 854-933`、
`internal/exportcheck/http_response_input.go:467-573`、
`internal/contextmanager/fixed_v2.go:248-360`。
