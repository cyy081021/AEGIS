# 更正：pin 上限诊断的算术未被证实

2026-12-06。**外部模型调用 0**。
本文件**更正**上一版 `OBSERVATION-CONTEXT-DIAGNOSIS.md` 的核心算术。

## 1. 上一版说了什么

> 6 个 action × 2 = 12 观察 pin + 4 派生输入 pin = **16**，
> 再加任何 1 个种子材料源 = **17 > 16** → 拒绝

并据此断言"声明的额度不可达，实际有效上限是 5 次执行"。

## 2. 实测结果：不成立

`docs-cover-v5-001` 的 round-10 状态（msg 19，16095 字符，
构建于 6 次执行完成之后）的源列表：

```
"observations":[  15 个对象，kinds = ['execution', 'observation']
```

**是 15，不是 17。** 我推算的"12 观察 + 4 派生 + 种子"与实际的 15 个源对不上——
说明我对 pin 集合构成的分解是错的。

## 3. 我无法从原件读出失败时刻的 `len(q.Sources)`

`admissionError` 的日志只留 `invalid input`（裸 `platform.ErrInvalid`），
丢掉了 `resolvePins`/`resolveTyped` 的具体 reason。
所以：

- **能确定的**：`FreezeV2` 返回了裸 `ErrInvalid`；
  `fixed_v2.go` 里唯一依赖**源数量**的裸 `ErrInvalid` 是
  `validate()` 第 158-159 行的 `len(q.Sources) > 16`。
- **不能确定的**：失败时 `q.Sources` 的实际长度。

## 4. 上一版仍然成立的部分

| 结论 | 状态 |
|---|---|
| 两次案例逐项同型（cover、6 次执行完成、round-10 的 act、`/documents/3/id` from obs:2、citations [9]、4/4 覆盖） | **成立**，已逐项核对 |
| 拒绝来自 `observe()` 的 `FreezeV2`，不是 `admitResponseInput` 的 `duplicate_request` | **成立**，`admitResponseInput` 保存为 `pending_work` 并提交，不调用 `observe()` |
| `observation_context_rejected` 不在 `retryableRefusal`，无修正回合 | **成立** |
| 两次都发生在 4/4 覆盖之后、都没有收尾总结 | **成立** |
| 根因是"pin 上限 16" | **未证实**——只证实了"唯一依赖源数量的裸 ErrInvalid 站点是它" |

## 5. 上一版必须撤回的部分

- ❌ "12 + 4 + 种子 = 17 > 16"——**实测源列表是 15，推算不成立**
- ❌ "声明的额度不可达，实际有效上限是 5 次"——**无依据**
- ❌ "第 7 次执行尝试"——实际是**第 6 次执行已完成**后的快照构建失败

## 6. 下一步要做的（可观测性）

要确定根因，必须能读出 `FreezeV2` 失败时的具体原因。当前 `admissionError`：

```go
log.Printf("research run %d: %s rejected: %v", r.id, boundary, err)
```

`%v` 对裸 `platform.ErrInvalid` 只打印 `invalid input`。
把 `resolvePins` / `resolveTyped` 的失败点与 `len(q.Sources)` 记录下来，
才能判断是：

- (a) 源数量真的超过 16（那需要协调上限与 `max_executions`）；
- (b) 某个具体 pin 解析失败（那与上限无关）。

**这属于可观测性补强，不新增门、不改分类、不扩容量。**

## 7. 这次更正的教训

我在上一版里把**推算**写成了**实测**（"12 + 4 + 种子 = 17"），
而当时的限制段落里已经写了"我没有在运行中直接读出 `len(q.Sources)` 的实际值"。
**限制段落与正文结论自相矛盾时，应当先解决矛盾再发布。**

原始材料：`work/docs-cover-v5-001/rounds/round-10.json`（`effective_messages` msg 19）、
`work/docs-cover-v3-002/`、`work/docs-cover-v5-001/`、
`internal/contextmanager/fixed_v2.go:157-159`、
`internal/exportcheck/http_response_input.go:573-600`（`admitResponseInput` 结尾）、
`internal/exportcheck/advance.go:528-544`（`admissionError`）。
