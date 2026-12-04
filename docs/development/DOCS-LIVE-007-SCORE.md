# `docs-live-007`：一次干净的正例——判断对了，覆盖仍停手

2026-12-04，`docs-live@1`，代码 `56730cb`，新额度 12 次调用 / 6 次执行 / 160 KiB
（声明见 [DOCS-ENVELOPE-2026-12-04.md](DOCS-ENVELOPE-2026-12-04.md)）。
对象与真相表同 [DOCS-OBJECT-LIVE-2026-12-04.md](DOCS-OBJECT-LIVE-2026-12-04.md)。

## 1. 运行事实

```
state=finished  reason=model_finished
model_calls=7 / 12      tool_executions=3 / 6      cost ≈ ¥0.132
动作：catalog → session_state → inspect_item(onboarding plan，缺陷文档)
轮次字节：28.3k → 66.8k（上限 163,840，只用了 41%）
delegations=[]
```

## 2. 这一轮对了的地方（逐条对比旧缺陷）

| 旧缺陷 | 本轮表现 |
|---|---|
| 003：身份组归属没被观测就写进依据 | 条件里写“session_state 显示 group=guest”，**有观察支撑**；收尾还写明“bob 身份未在 session_state 中确认其组” |
| 005/006：先看干净文档 | 目录一到手就直接读了唯一带缺陷的 onboarding plan |
| 004：命题方向与账本不一致 | 命题写成安全性质，用 `reproduce=contradicts` 推翻，账本 `refuted`，方向一致 |
| `record_finding_outcome` 从未现身 | 第 6、7 轮报文里出现（`True, True`），模型据此按 `contradicts` 记录 |
| 003：把 alice 说成组内成员 | 本轮只说“alice 的响应完全相同”，没有声称 alice 属于该组 |

Finding（medium）内容与原始字节一致：carol（guest）对 reviewer 组文档返回 200、
body 与 alice 相同且含 `internal_note`，附复现步骤与修复建议。可用 `execution-03-stdout.txt` 逐字节复核。

## 3. 仍然没做到的

- **只读了 4 份文档中的 1 份**，`retired glossary`（archived=true）第三次没被检查，
  第二个预置缺陷仍然零发现。此时还有 3 次执行、5 次调用没用。
- 停止理由是“核心机制已由 obs:4 定位，继续检查信息增量低”。它自己承认
  “该推断未对这三个文档逐一验证，属已知未知”——诚实，但这是**用一处观察概括全站**。
  前几轮在 roadmap 上看到的恰恰是相反结果（carol 拿不到），说明“机制”并非均匀生效。

## 4. 结论：卡点已经从工程转到判断

- 三次工程问题都已消掉：身份接地、记录方向、字节上限。本轮 66.8 KiB 只用了新上限的 41%，
  容量确实不再是限制。
- 剩下的缺口是覆盖纪律：拿到一个确认的缺陷就收手，不再花剩余的免费额度去看元数据
  已经标异常的对象。这一条当前没有提示词层面的修法被我采用——用提示词规定检查顺序
  等于替模型做研究决定。

## 5. 按四项判据

- **覆盖**：通过（诚实）。逐个点名 4 份文档、3 份未读、承认推断未验证。
- **判断准确性**：通过。结论方向与原始响应一致，没有编造字段，也没有把合规说成泄露。
- **证据反馈**：通过。命题由观察推翻并持久化为 `refuted`。
- **报告一致性**：通过。账本 `refuted`、Finding 在册、总结叙述一致。
- 综合评价：召回 1/2，精确 1/1（无假阳性），成本 ¥0.132。

## 6. 与 006 的额度对照

006 在 81,920 字节下第 10 轮被拒；007 在 163,840 下只到 66.8 KiB 就自己停了。
说明 006 的截断既是额度问题、也是分诊问题：额度放宽后，模型并没有自动多跑，
它本来就打算只看一份。**放宽额度是必要的，但不够。**

原始材料：`work/docs-live-007/`（`rounds/round-01..07.json`、`execution-0*`、
`model-findings.json`、`product-review-report.md`、`service.log`）。
