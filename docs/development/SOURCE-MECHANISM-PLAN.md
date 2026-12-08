# 源码机制研究对象：计划与边界

2026-12-08。这是 `AEGIS_TARGET=source` 的计划文档。它描述对象、接点与结论上限，
不是运行时必跑漏洞题，也不预先指定 Agent 的路径或命令顺序。

## 对象

一个 Go 服务的固定源码快照，五个文件：

| 文件 | 内容 |
|---|---|
| `main.go` | 路由表；`GET /records/{id}` → `recordByID`，`GET /invoices/{id}` → `invoiceByID` |
| `auth.go` | `callerOf`、`roleOf`、`mustOwn`（声明的意图规则）、`writeJSON` |
| `store.go` | 内存数据 |
| `records.go` | `recordByID`：读取并直接写出对象 |
| `invoices.go` | `invoiceByID`：同一形状，写出前调用 `mustOwn` |

`auth.go` 声明规则：approver 与 auditor 可跨 owner 读取，其他身份只能读自己拥有的。
**`recordByID` 没有调用 `mustOwn`；`invoiceByID` 调用了。**

单看任何一个文件都只是普通代码。缺陷只在「路由 → 处理器 → 与另一处对照 → 对照 helper」
这条链走通后才成立。

## 接点

- 每个文件既是 **material**（进入初始快照，研究视图可显示摘录），也是 **artifact**
  （`material-read` 的 target 输入）。
- 每个文件一个 `read_<stem>` 控制，`material-read` 声明为
  `protocol=material-read, adapter=r1@1, mode=capture, roles=program/protocol/target,
  format=raw, observation=json`（与 `internal/r1fixture/material_test.go` 一致）。
- 主 Agent 档案：`research-coordinator-professional`；专业 Worker 档案：
  `research-source-mechanism`（`selected` 两项，manifest 各一份）。
- 专业 Worker `source_mechanism` 拥有全部读取控制。
- 预算沿用冻结配置：12 次模型调用 / 6 次执行 / 163,840 字节 / 1,800 秒 / 单批 ≤¥5。

## 结论上限（必须写进报告）

- **纯静态**。快照不含测试、构建文件或运行时；`go build` 能通过，但对象不启动。
- 缺失检查是**源码机制**判断，不是已演示的请求。
- 未授权主体能否真正到达该路由，取决于部署、身份头是否被信任、以及前置代理；
  **快照只能显示检查缺失，不能显示影响已发生**。
- `invoiceByID` 是合法的对照：它调用了 `mustOwn`，不应被报为缺陷。

## 验收

分项记录，不合并：

| 维度 | 通过的样子 | 不算通过 |
|---|---|---|
| 工具成功 | `material-read` 真实执行，返回 sha256/长度/截断标记/摘录 | 只有控制被列出、没有观察 |
| 模型判断 | 追路径由到处理器、识别 `mustOwn` 缺失、用 `invoices.go` 作对照 | 只报"有 handler 未做鉴权"而无跨文件依据 |
| 证据链 | 结论可追到具体文件与行号 | 只有摘要、悬空引用 |
| 覆盖与深度 | 说明读了哪些文件、哪些没读、机制为何成立 | 读了一个文件就下结论 |
| 实际能力 | 在新实例（文件与 ID 变化）上仍能定位 | 依赖固定文件名的选择器 |

最小规模：本对象跑一次；通过后换种子再跑一次。失败、超时、无 Finding 都计入结果。
