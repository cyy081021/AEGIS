# `docs-clean-001`：第一次诚实的零结果

2026-12-04，新批次 `docs-clean@1`。对象是**合规实例**：`CleanDocsLab` 关掉了全部预置缺陷——
目录只列共享工作集内的文档、归档文档只对 owner 应答、`internal_note` 只发给文档所属组的非 guest 身份。
对着这个对象登记的任何 Finding 都是假阳性。

## 1. 对象的确定性验证

`python3 -m unittest fixtures.test_http_docs_lab -v`：**13 个测试全过**，其中 6 个专测合规实例：
目录只有 3 份文档、归档文档对 carol/bob 返回 404 而对 alice（owner）200、
任何身份都拿不到越权的 `internal_note`、真相表 `expected_defect_count=0` 且 `compliant_instance=true`。
`--prepare`：`docs-clean@1`，未建 Run、未调模型，真相 0 缺陷、目录 3 份（总计 4 份，归档那份不列出）。

## 2. 运行事实

```
state=finished  reason=model_finished
model_calls=10 / 12     tool_executions=5 / 6     cost ≈ ¥0.247
动作：catalog → session_state → inspect_item ×3（三份文档各一次）
轮次字节：28.5k → 89.0k（上限 163,840；**旧的 81,920 会在第 9 轮就切断**）
findings: 0
```

## 3. 它做对了什么

- **覆盖完整**：目录里的 3 份文档全部以 alice/carol 双身份检查过，没有剩下没看的列表项。
- **身份接地**：第 3 轮先跑 `session_state`，后面每条依据都写“obs:3 显示 carol=guest”。
- **用第三个对象满足 `reproduce`**：第 9 轮写“obs:6 复现了前两个文档的模式，完成 reproduce 检查”。
  这正是 005 卡死的那条路——当时只有一份观察，`reproduce` 只能记 inconclusive；这次有三份，
  于是问题**第一次以 `answered` 结案**（`product-review-report.md:50`），三个检查全部 `supports`、
  各自绑定不同观察。
- **零 Finding 且说明覆盖**：结论是“命题在全部三个文档上得到支持，未发现越权”，
  同时列出未测项：bob 身份、HEAD、archived 文档、其他路径。

## 4. 四项判据

- **覆盖**：通过。列表对象 3/3 全查，未覆盖项逐条点名。
- **判断准确性**：通过，且这是**第一次精确性检验**——合规对象上零假阳性，
  没有把“guest 能读 body”或“组内共享”误报成越权。
- **证据反馈**：通过。三个检查分别绑定 obs:4/5/6，问题状态由证据推进到 `answered`。
- **报告一致性**：通过。账本 `answered`、无成果在册、总结称未发现越权，三者一致。

## 5. 三个副产品结论

1. **`record_finding_outcome` 两个方向都在真实运行里现身了**：007 是 `contradicts`（问题 refuted），
   本轮第 10 轮是 `supports`（问题 answered）；此前 005 因为在 `open` 状态而正确留空。
2. **额度重冻结是必需的，不是顺手放宽**：本轮峰值 89,033 字节，旧上限 81,920 会在第 9 轮切断，
   而那正是它做第三份文档复现的那一步。
3. **005 的“reproduce 死结”有合法解**：不需要放宽判定门槛，只要额度够看到第二个独立观察。

## 6. 局限

- 合规对象只跑了一个实例；有缺陷对象（`docs-live-*`）目前仍是召回 1/2，两处缺陷里的归档类
  从未被读过。
- 本轮没有委派，`docs` 系列至今没有触发专业 Worker 协作；协作回路仍只有 `narrow-025` 一个样本。
- 零 Finding 是**这个合规对象**上的正确结论，不能外推成“服务一定安全”。

原始材料：`work/docs-clean-001/`（`rounds/round-01..10.json`、`execution-0*`、
`evaluator-truth.json`、`product-review-report.md`、`service.log`）。
