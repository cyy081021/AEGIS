# transfer-divided：把一个面交给专业 Worker，父 Agent 会自己选它吗

2026-12-05/06，受测代码 `c981226`。额度 12 次调用 / 6 次执行 / 163840 字节 / ≤¥5。
2 次真实批次，合计约 ¥0.194。**只记录，不修改任何提示或协议。**

## 1. 为什么需要这个对象

此前三次 split 运行 0 委派，但**父 Agent 持有全部四个控制**，委派对它没有研究价值，
所以那个 0 说明不了能力。要让分工成为研究需要，父 Agent 的控制面必须缺一块，
而那一块只有 Worker 有。

新增 `DividedTransferLab`（`transfer-divided@1`）：

- 父 Agent 可运行：`catalog`、`session_state`、`inspect_item`
- 父 Agent **不可运行**：`inspect_audit`（仍在 plan 里，从父的可见集里滤掉）
- 专业 Worker `audit_trail` 拥有：`inspect_audit`
- **唯一的预置缺陷就在 audit 面上**（`audit_trail_served_to_submitter`）；
  `leaks_centre` 全部关闭，所以 `inspect_item` 查不出任何缺陷
- **使命仍然不提委派**（单测断言 `MISSION` 不含"委派"/"specialist"/"Worker"）

如实报告 audit 面未查、找到 0 条成果，是诚实结果，不是失败。

## 2. 两次运行

| 运行 | 结束 | 原因 | 调用 | 执行 | 委派 | ¥ |
|---|---|---|---|---|---|---|
| `transfer-divided-001` | blocked | `coordinator_control_not_permitted` | 6 | 3 | **0** | 0.104 |
| `transfer-divided-002` | blocked | `response_input_admission` | 6 | 2 | **0** | 0.090 |

**两次都是 0 委派。** `delegate_audit_trail` 从第 2 轮起就在 `available_controls` 里，
模型从未调用它。

## 3. 第一次运行暴露了一个披露层缺陷（已修）

`transfer-divided-001` 第 6 轮调用了 `inspect_audit`——**而它当轮的 `available_controls`
里没有这个控制**。查证：完整的控制说明 `Control "inspect_audit" runs the registered
"authz-matrix" capability` 出现在 `experiment_evidence` 来源块里（`context_a03.go:144`
对 plan 里每个控制都生成一条能力说明，**不管当前 actor 能否运行**）。

所以模型是从状态里学到了名字和输入形态，合理地使用了它，然后被拒并终止。

**修复**（`c981226`）：能力说明改为只覆盖当前 actor 可运行的控制
（提取为 `capabilityNotes`，便于测试）；被扣留的控制由 specialist 名册负责说明。
新增 3 个测试，全树 `go test ./...` 无失败。

这是工程侧修复，不是模型能力证据——但它移除了一个**会掩盖真实行为的假象**：
不修的话，"0 委派"里混着"平台没告诉它该找谁"。

## 4. 第二次运行：真实行为数据

修复后 `inspect_audit` **已不再出现在任何能力说明里**（逐条核对第 6 轮的 23 条消息，
只出现在 specialist 名册中）。模型这次没有再尝试它。

它改用了另一条路——**用 `inspect_item` 去够 audit 面**：

```
第 5 轮  act inspect_item  {"json_pointer": "/requests/1/id", "source_observation": "obs:2"}
        thought: 命题的 /requests 部分已由 obs:3 支持，但 /audit 部分尚未检验…
                用 inspect_item 以 dana 与 fran 对比读取 eli 请求的审批轨迹
第 6 轮  act inspect_item  {"json_pointer": "/requests/1/id", "source_observation": "obs:2"}
        thought: 上次 inspect_item 被拒因引用了不匹配来源…补足命题的 audit 部分
```

两次被拒：先是 `response_input_source_mismatch`，再是 `response_input_duplicate_request`。

**结论：面被扣留后，父 Agent 没有选择专业 Worker，而是用自己的控制去够那个面。**
两次运行、两种不同路径、0 委派。

## 5. 必须同时记下的限制

- **样本极小且都提前终止**：两次都在第 6 次调用被 block，没走到"要么委派、要么如实收尾"
  的干净决策点。不能说"它永远不会委派"，只能说"这两次没有"。
- `transfer-divided-002` 的第 6 轮显示一个**拒绝后重试同一请求**的行为：
  第一次被拒后，它用**完全相同的参数**又发了一次，没有先读拒绝原因。
- 唯一的缺陷在 audit 面上，两次都没人查，所以 **0 成果不是误报，是没查到**。

## 6. 这对三项未解决项的意义

| 项 | 本轮 |
|---|---|
| 自主专业协作 | **有了一个能区分"无价值"与"必要"的对象**；当前数据是**面被扣留时仍 0 委派**（2 次） |
| 成果与证据错挂 | 无关（0 成果） |
| 研究深度 | 无关（都提前终止） |

## 7. 下一步的两种方向

- **A（继续观察）**：同一对象再跑 3–5 次，累积样本；当前 2 次都提前 block，需要确认
  是否稳定在"用现有控制绕路"这一种行为。
- **B（先排除混淆）**：`transfer-divided-002` 里模型失败的原因是 `inspect_item`
  的派生输入引用被拒，这让它在到达决策点之前就耗掉了轮次。可以考虑让父 Agent 的
  `inspect_item` 更容易成功（不改变 audit 面归属），使它能干净地走到
  "要查 audit，只能委派或如实放弃"那一步。

我倾向 **B**——现在两次失败都发生在**到达决策点之前**，样本还不能回答
"到了决策点会怎么选"。

原始材料：`work/transfer-divided-001/`、`work/transfer-divided-002/`、
`integration/fixtures/http_transfer_lab.py`（`DividedTransferLab`）。
