# `shared-reports-live-022`：修复验证通过，且这是本会话最干净的一次判断

2026-12-04，`shared-reports-live@1`，代码 `d5815b4`（空成果提醒）。对象同
[SHARED-REPORTS-LIVE-021.md](SHARED-REPORTS-LIVE-021.md)，但实例重新生成：
这次**有缺陷的是 southwind-lab 那份**（021 里是 northwind-lab 那份）。

## 1. 运行事实

```
state=finished  reason=model_finished
model_calls=7 / 12      tool_executions=3 / 6      cost ≈ ¥0.135
动作：catalog → inspect_item(northwind 报告) → inspect_item(southwind 报告) → … → finish
覆盖：2/2 份报告（021 只看了 1 份）
```

## 2. 判断与原始字节完全对齐

```
exec 2  northwind 报告（安全）  mira 209B 含 tenant_details · oren 145B 不含     same_body=false  ✅ 正确
exec 3  southwind 报告（缺陷）  mira 209B 含 tenant_details · oren 209B 含        same_body=true   ⚠️ 跨租户泄露
```

Finding（medium）写的三点都能在原始字节里核对：mira 跨租户拿到 `tenant_details`、
与同租户 oren 字节完全相同、`body_sha256` 一致。**这次没有任何归属错误**——
它说的是“与同租户 oren 完全相同”，而不是 003/008 那种把组外身份说成组内的写法。
条件里还写出了方向性：“对 southwind 报告未按调用方租户过滤；对 northwind 报告则正确过滤（obs:3）”。

这是本会话目前最好的一次判断：真阳性、有差分对照、依据逐字节可复核、无假阳性、无事实错误。

## 3. `d5815b4` 验证通过

逐轮报文里提醒字段的取值：

```
round 2..6 : "No finding is recorded yet; an answered question is not a recorded finding, ..."
round 7    : "Save supported security findings with record_finding before finish."
```

第 7 轮正是它真正调用 `record_finding` 之后，提醒随之切换。
`model-findings.json` 里 1 条成果，收尾 summary 写“已记录 Finding 1（medium）”——
**账本与总结一致**，021 那种“声称登记但账本为空”的情况没有复现。

## 4. 覆盖：这次读满了

021 里对象只有两份报告，它只读了一份就收手；022 把两份都读了，
并且用安全那份作为差分对照（obs:3）来支撑缺陷结论。
说明“只看一个对象”不是稳定缺陷，而是随实例波动的判断——这一点要如实记，
不能因为 022 读满就把 021 的覆盖问题抹掉。

## 5. 局限

- 单次实例；对象只有两份报告，读满的样本量还不足以说明覆盖纪律已经稳定。
- 停止理由仍写“剩余预算信息增量低”，此时还剩 5 次调用、3 次执行。
- 该对象只验证了读取方向；写操作、未知身份、HEAD 仍未覆盖（收尾已如实列出）。

原始材料：`work/shared-reports-live-022/`。
