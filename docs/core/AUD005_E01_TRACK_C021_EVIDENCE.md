# AUD005-E01 Track-C02.1 早期证据核定

## 已确认的影响

[原验收报告](../VERIFICATION-TRACK-C02.1.md#重跑与记录)记载，事务夹具早期试跑修正了未调用序列的起点和用于确认阻塞的 SQL 语句。修正后重跑使用同一个结果位置，早期试跑输出被覆盖。[工具](../../integration/track_c021_transactions.py#L185)接受调用方指定的 `--out`，并用 [write_text](../../integration/track_c021_transactions.py#L315)写入，未防止替换已有文件。

核查了独立工作树 `AEGIS-Track-C02-1`、旧试验目录 `work/track-c021`、B11 联合树和 `docs/verification/track-c021` 现存 Git 历史。早期被覆盖事务输出的原始内容、逐轮文件名与摘要均未找到。无法凭当前材料核定覆盖的文件数、原始失败分母或每一轮的中间状态。另有已保留的初次脚本诊断日志，继续按其独立原记录解释。

## 最终记录与工程身份

| 身份 | 可核对记录 |
| --- | --- |
| Track-C02.1 实现 | `05cb3c0e883603f117177ee6cc62cbe7ae4e13ae` |
| Track-C02.1 最终独立记录 | `eda26279f93669b79c936946d6ff7a8c652c82c9`，[事务结果](../verification/track-c021/transaction-orders.json)和[实际基线](../verification/track-c021/baseline.txt) |
| B11 最终被测联合工程 | `ca63e4a6259eb72845ecab2997ee82ad95c283c3`，[B11 基线](../verification/b11/baseline.txt) |
| B11 联合验收封存 | `d7c7727b7449bb8e860c7133ea5a8710d6bc7340`，[B11 验收](../VERIFICATION-B11.md) |

当前 Track-C 复核了 [Track-C02.1 的 20 份摘要](../verification/track-c021/SHA256SUMS) 和 [B11 的 23 份摘要](../verification/b11/SHA256SUMS)，43/43 与当前文件相符。核对范围是现存的封存文件。两个清单均未保存所涉早期试跑摘要。原事务结果可追到最终独立验收，个别早期运行没有单独的工程树与试验脚本版本绑定。B11 的最终验收封存是被测工程提交的直接后继，生产源码和测试入口相同。

## 本轮归档措施

Track-C03 冻结后才进行本机生成。首次 WSL 工作树定位失败与实际生成分开保存。每次测试使用唯一目录，正式模型试验的逐项 JSON 用排他创建写入。保留失败、原始响应、结束原因及有效结果检查点。此整改记录供 B12 纳入共同归档。独立监察验收另行记录。
