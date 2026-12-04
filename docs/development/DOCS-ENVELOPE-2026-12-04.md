# 文档对象的新额度：为什么现在改成 12 次 / 6 次执行 / 160 KiB

2026-12-04。这是在**下一次运行之前**写的声明，不是跑完之后改口。

## 1. 依据

四次 `docs-live` 运行的实测（`work/docs-live-*/rounds/round-*.json` 的 `capacity.input_bytes`）：

```
003  8 轮  27.9k → 70.5k   平均每轮 +6.1k
004  7 轮  28.2k → 74.4k   平均每轮 +7.7k
005  9 轮  28.2k → 71.3k   平均每轮 +5.4k
006 10 轮  28.3k → 71.7k   第 10 轮被 81,920 字节的档案预算拒绝（capacity_status=profile_byte_limit）
```

结论：在这个对象上，**先绑住的是字节，不是调用次数**。计划给 14 次调用，
实际 7–10 轮就到达 80 KiB 上限，剩下的调用额度根本用不到。

同时 4 次执行也不够覆盖对象：`catalog` + `session_state` + 4 份文档各一次 = 6 次执行；
执行之间还夹着 check/propose 轮次，按每轮 +5~8 KiB 估算约需 100–130 KiB。

## 2. 新额度（本次声明）

| 项 | 旧 | 新 |
|---|---|---|
| 单次输入字节 | 81,920 | **163,840**（160 KiB） |
| 模型调用 | 14 | **12** |
| 工具执行 | 4 | **6** |
| 墙钟 | 1800s | 1800s（不变） |
| 每批成本上限 | ¥5 | **¥5（不变）** |

成本核算（驱动内的保守口径，把字节当 token）：
`12 × ((163,840+1024)×2 + 2048×8) / 1e6 ≈ ¥4.15`，仍在 ¥5 内。
提供方侧：deepseek-flash 报告的上下文是 1M token（[模型与价格](https://api-docs.deepseek.com/quick_start/pricing/)），
160 KiB 远低于该窗口。

## 3. 涉及的三处代码

1. `internal/agentconfig/agentconfig.go`：`MaxBudget` 81920 → 163840（档案预算校验上限）。
2. `internal/agentruntime/cloud.go`：`maxCloudDeploymentInputBytes` 80 KiB → 160 KiB。
   `MaxCloudRequestBytes` 由它推导，存储侧 CHECK 约束在启动 migrate 时按同一常量重建并校验，
   所以不需要新增迁移文件。
3. `integration/http_identity_deepseek.py`：`CALLS/EXECUTIONS/INPUT_BYTES` 与档案 `budget=INPUT_BYTES`。
   另把 `internal/coreb` 集成测试里写死的 `82944` 改成从 `agentruntime.MaxCloudRequestBytes`
   推导，避免下次再漂移。

验证：`go build ./...`、`go vet`（含 `-tags integration`）、
`go test ./internal/agentruntime/ ./internal/agentconfig/ ./internal/coreb/` 全过；
`--prepare` 显示 `max_model_calls=12, max_tool_executions=6`，未创建 Run、未调模型。

## 4. 这条声明不改变的东西

- 不改变判定门槛：`record_finding` 与 `Close(Answered)` 的规则一个字没动。
- 不改变对象、真相表、身份对比对。
- 不因为某次发送失败而临时抬高上限：006 那次失败已经作为未完成记录在案，
  不会被重跑成“通过”。
