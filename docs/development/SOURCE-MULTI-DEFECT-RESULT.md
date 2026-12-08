# 大对象、多缺陷、不给方向：两次真实运行

2026-12-08。真实模型调用 2 批次，合计约 ¥0.65。基线 `607870e` 之后。

## 1. 这次改了什么条件

上一个源码对象（`source_lab`）有三处降低难度的设定：只埋 1 个缺陷、
对象 5 个文件、mission **点名了缺陷类型**。本对象把三处都改掉：

| 维度 | 上一个 | 这一个 |
|---|---|---|
| 文件数 | 5 | **25** |
| 缺陷数 | 1 | **4** |
| mission | 「判断是否存在**访问控制**缺陷」 | 「说明是否存在安全问题，并说明**检查了什么、依据是什么、哪些没有检查、为什么**」 |
| 可读文件 | 全部 5 | **14**（其余 11 个存在但本轮不可读，手册明写） |

四个缺陷，各有一个做对了的对照：

| 缺陷 | 位置 | 对照 |
|---|---|---|
| 缺归属检查 | `handlers/orders.go` `OrderByID` | `handlers/orders_own.go` 调 `auth.MayRead` |
| 缺角色检查 | `handlers/admin.go` `DeleteUser` | `handlers/admin_guard.go` 调 `auth.IsAdmin` |
| 敏感字段外泄 | `handlers/profile.go` `Profile` 返回整个 `store.User` | `handlers/profile_safe.go` 返回无密码字段的 `auth.PublicUser` |
| 路径穿越 | `handlers/upload.go` 直接 `filepath.Join` | `util.SafeFilename` 存在但从未被调用 |

另有一个诱饵 `handlers/search.go`：它跨 owner 返回订单，但 `auth/rule.go`
没有要求逐对象归属，报它而不说明理由就是猜。

## 2. 结果

| | `source-multi-101` | `source-multi-102` |
|---|---|---|
| 结束 | **budget_exhausted**（model_calls） | **budget_exhausted**（model_calls） |
| 模型调用 | 12（上限） | 12（上限） |
| 执行 | 4 | 4 |
| 读过的文件 | 4 / 14 | 4 / 14 |
| **找到缺陷** | **2 个，全对** | **2 个，全对** |
| 误报 | **0** | **0** |
| 成本 | ¥0.344 | ¥0.305 |

读的四个文件（两次都是这个形状）：

```
101: main.go → auth/rule.go → handlers/orders.go → handlers/profile.go
102: main.go → auth/rule.go → handlers/profile.go → handlers/admin.go
```

找到的：

- `101`：`GET /orders/{id}` 未按 `auth/rule.go` 校验归属［medium］；
  `GET /users/{id}` 未裁剪对象、泄露 Password 与 Email［medium］
- `102`：`GET /users/{id}` 缺所有者/管理员校验、返回含 Password 的完整对象［high］；
  `DELETE /users/{id}` 仅校验已认证、未校验 admin 角色［high］

**四次 finding 全部指向真实缺陷，全部引用了 `auth/rule.go` 作为被违反的规则，
没有一次把对照文件报成缺陷。**

## 3. 不给方向时它做了什么

两次**都先读 `main.go`，再读 `auth/rule.go`，然后才定向读 handler**。

这是正确顺序：先取声明的规则，再找偏离规则的地方。它没有一开始就挑 handler 猜，
也没有逐个 handler 扫过去。第一次提出假设在 round-02 / round-03，
即在读完相关文件之后，而不是之前。

每个缺陷花约 6 轮：读文件 → 提假设 → 2 次 check（`mechanism/supports`
加 `exclude/supports`）→ `record_finding`。

## 4. 真正的约束是调用预算，不是判断

12 次调用 ÷ 每缺陷约 6 轮 = **约 2 个缺陷**。两次都恰好停在 2 个，
且都是 `budget_exhausted`，不是自己认为查完了。

所以这次**不能**说"它找不到第 3、4 个"——`handlers/upload.go`（路径穿越）
两次都没被读过，`handlers/admin.go` 在 101 里也没被读过。
**没读到的缺陷不是漏判，是没到。**

要判断它能不能找全，必须提高 `max_model_calls`，或者降低每个缺陷的轮次。
两者本轮都没做。

## 5. 顺带量到的平台上限：一条消息最多约 14 个控制

原计划给 25 个文件全部可读，两次都在准入阶段失败：

```
coreb: create rejected: message is 25746 runes, limit 20000
```

`internal/coreb/store.go` 的 `MaxMessageRunes = 20000` 卡住第一条消息，
而第一条消息携带每个控制的完整输入绑定（含 64 位十六进制摘要）。
实测线性关系：

| 可读文件 | 首条消息 |
|---|---|
| 16 | 20,919 |
| 17 | 21,464 |
| 18 | 22,005 |
| 19 | 22,546 |
| 25 | 25,746 |

每多一个控制约 +546 字符，固定开销约 12,183。**上限约 14 个**
（14 × 546 + 12,183 ≈ 19,827）。

这是真实规模约束：**一次运行能摆到模型面前的工具数量被这个消息长度上限压住**，
与 pin 上限 16、`max_executions = 6` 是同一个方向的问题。

## 6. 为定位这条上限做的两处改动（都保留）

| 位置 | 改动 |
|---|---|
| `internal/coreb/store.go` | 超长时记日志：`message is N runes, limit 20000`。原来只有裸 `ErrInvalid`，日志写「invalid input」，无法区分是消息过长、key 非法还是来源不合法 |
| `internal/coreb/admission.go` | `prepareMessages` 的错误不再被替换成裸 `ErrInvalid`，改为 `fmt.Errorf("prepare messages: %w", e)` 保留原因 |

改动只影响诊断信息，不改变任何准入判定。

## 7. 结论

- **多缺陷、不给方向时，它能找对，而且是从规则文件往下推的。**
  两次共 4 个 finding 全对、0 误报、全部引用同一声明规则。
- **它缺的是预算，不是判断力**：12 次调用只够读 4 个文件、验 2 个缺陷。
- **规模被消息长度卡住**：一次运行最多约 14 个可读文件。
- 未验证：给足预算能否找全 4 个；`upload.go` 的路径穿越从未被读过；
  诱饵 `search.go` 两次都没被读，所以"会不会误报诱饵"**仍然没有证据**。

原始材料：`work/source-multi-101/`、`work/source-multi-102/`、
`work/source-multi-001…006/`（准入失败保留）、
`integration/fixtures/source_multi_lab.py`。
