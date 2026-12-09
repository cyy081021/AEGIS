# 解除限制之后：剩下的阻塞不是限制

2026-12-09。真实模型调用 4 批次（`701`/`801`/`901`/`902`），合计约 ¥5。基线 `81718af`，其后 `36d9289`、`a1255df`、`431ef4e`。

## 1. 逐层解除的结果

| 批次 | 阻塞点 | 性质 | 状态 |
|---|---|---|---|
| `701` | `research_state_sources_unavailable` | 未定位 | 见 §3 |
| `801` | `history_dependency_limit` | **数值上限** | 已修（`431ef4e`） |
| `901` | 模型把 `kind` 写成 `act` 却带 `proposal` | **模型错误** | 未改 |
| `902` | `question_supplement_check_completed`、`question_unknown` | **模型状态错误** | 未改 |

数值上限这一层，到此为止已经全部解除：数据库消息长度、快照来源数、云输入体积、输出字段宽度、历史累计轮数。

## 2. `history_dependency_limit` 是什么

`internal/coreb/history.go` 里，`walk.turns` 是**事务内累加**：

```go
walk.turns += int(through / 2)
if walk.turns > 128 { return ... "history_dependency_limit" }
```

一次 dispatch 会调用 `buildHistory` 多次，每次按当前消息序号累加 `through/2`。所以 35 轮对话时，单次 dispatch 内累计就超过了 128 对。

**这不是"对话只能有 128 轮"，而是"一次派发内允许的历史构建总工作量"太窄。** 已改为 `MaxHistoryTurns = 4096`，并让 `through_seq` 的校验和数据库列 CHECK 从同一个常量派生。

`801` 在此之后仍报了 `finding_question_not_supported`（一条 finding 被拒），但同一批次已经记录了 6 条。

## 3. `701` 的渲染失败没有复现

`701` 在第 33 轮报 `research_state_sources_unavailable`。我加日志后，`801`/`901`/`902` 三批都**没有再出现**这条。

那次失败之前，`RenderResearchState` 的六种拒绝原因被 `admission.go` 压成同一个 reason，所以我无法回溯它是哪一种。现在的日志会打印具体原因、来源数和观察数；**下一次出现就能直接读到**。这是未解决项，不是已修项。

## 4. 剩下的两个阻塞是模型行为，不是限制

### `901`：`kind` 与 payload 不匹配

模型返回：

```json
{"kind":"act","thought":"...","citations":[13,10],
 "proposal":{"statement":"...","raised_by":"obs:6","checks":["mechanism","exclude"]}}
```

`validateActionBlock` 要求 `kind: act` 时只带 `action`，不能带 `proposal`。模型想提新问题却把 `kind` 写成了 `act`。

这不是字段宽度，也不是任何数值上限——放宽任何常量都不会让它通过。

### `902`：台账状态冲突

```
check rejected: question_supplement_check_completed
check rejected: question_unknown
```

前者是给一个已经完成的检查再加检查，后者是引用了一个不在台账里的问题 key。

这两个是**证据链的严格性**：如果允许给已完成的检查补证据，或者接受不存在的问题引用，结论就无法追溯。**不应该为了让运行走下去而放宽它们**——放宽会把"证据链完整"这个核心性质削掉。

## 5. 即便卡在这些，缺陷仍然找全了

| 批次 | 调用 | 执行 | 缺陷 | 说明 |
|---|---|---|---|---|
| `701` | 32 | 17 | **4/4** | 见前一份记录 |
| `801` | 35 | 13 | **4/4** | 另有 1 条 profile 重复记录 |
| `902` | 32 | 11 | **4/4** | 未读到 `search.go`，所以没报第 5 条 |

`902` 的四条：`orders.go` 缺对象级授权、`profile.go` 泄露密码、`admin.go` 不校验角色、`upload.go` 路径穿越。都是真缺陷。

**所以现在的瓶颈已经不是"系统允许多少"，而是"模型能不能稳定写出合法的研究步"。**

## 6. 结论

- **限制问题已经查清并解除**：五层数值上限，每层都有实测数字和修复依据。
- **`history_dependency_limit` 是本轮找到的最后一个真实限制**，35 轮对话触发，已改到 4096。
- **剩下的是模型行为**：输出形状错误、台账状态错误。这些不该用放宽限制来解决。
- **一个未解决项**：`701` 的渲染失败原因不明，但现已可诊断。

改动全部在 `36d9289`、`a1255df`、`431ef4e`，`go test` 覆盖的包通过（`coreb`、`agentruntime`、`agentconfig`、`contextmanager`）。

原始材料：`work/source-multi-701/`、`801/`、`901/`、`902/`。
