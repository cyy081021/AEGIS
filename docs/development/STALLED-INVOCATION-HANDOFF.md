# 交接：accepted 调用停滞导致运行卡死

## 现象（三次独立复现）

| 运行 | 卡住位置 | 前置 |
|---|---|---|
| `work/shared-reports-narrow-010` | 第 6 条 `accepted` | — |
| `work/shared-reports-narrow-019` | 第 7 条 `accepted` | 已有 1 份成果 |
| `work/shared-reports-narrow-020` | 第 6 条 `accepted` | 两个对象均检查 |

三次表现一致：前面的调用全部 `decided`，下一条停在 `accepted`，运行停在 `awaiting_model`，直到外部终止进程。`service.log` 无任何错误输出。

## 已核实的代码事实

- `internal/coreb/invoke.go` 的调用状态机为 `accepted → running → 结算`，其中有一句
  `UPDATE coreb_invocations SET state='running' WHERE project_id=$1 AND id=$2 AND state='accepted'`。
  卡住时这一步没有发生，说明 Provider 请求根本没有发出；因此 provider 侧 100 秒超时（只覆盖已发出的请求）不生效。
- `internal/coreb/schema.go` 存在唯一约束
  `UNIQUE (project_id, conversation_id) WHERE state IN ('accepted','running')`，
  一条孤儿 `accepted` 会让该会话永久堵塞，后续调用无法登记。
- 目前没有任何代码回收孤立的 `accepted`：`stop.go` 只在显式取消时处理这两种状态。

## 未证实的部分

"谁把 accepted 变成孤儿"没有运行时证据：没有 provider 请求记录，服务日志为空。上述是代码推断，不是实证。

## 建议的修复

1. 在 `internal/exportcheck/advance.go:141` 的 `case "awaiting_model"` 中，若当前调用为 `accepted` 且创建时间早于阈值（建议 120 秒），先结算再继续。
2. 结算逻辑放在 coreb：将满足条件的调用置为 `timed_out`，写审计，并且
   **只处理 `accepted`，绝不触碰 `running`**（`running` 可能确有请求在飞）。
3. 阈值做成常量。
4. 测试两条：陈旧 `accepted` 被回收且会话可继续登记；新鲜 `accepted` 不受影响。
5. 验收：`narrow-020` 那种场景不再停在 `awaiting_model`。

## 相关背景

- 该停滞与容量上限、模型行为、纠错路径无关；`narrow-020` 是在纠错修复之后复现的。
- 在它修好之前，任何真实运行都有概率卡死，因此 Worker 端到端验证缺乏稳定的实验条件。
