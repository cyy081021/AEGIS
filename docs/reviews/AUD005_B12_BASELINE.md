# AUD-005 裁决同步与 B12 基线

依据 AUD-005、AUD-006 正式决定。实际共同开发基线为 `d7c7727b7449bb8e860c7133ea5a8710d6bc7340`，直接父提交及被测联合工程为 `ca63e4a6259eb72845ecab2997ee82ad95c283c3`。两者的 `cmd`、`internal`、`integration`、`frontend` 和 Go 依赖一致。Track-C02.1 独立验收 `eda26279f93669b79c936946d6ff7a8c652c82c9` 与原起点 `56adcb444a08ad2351430f0f98972a6aea84a65c` 均实际位于共同基线历史。B12 使用独立工作树 `dev/b12-signed-reference` 和隔离 PostgreSQL／Blob。继承 Schema v12。

| 条款 | 正式判定及后续责任 |
| --- | --- |
| C01／WF-01、WF-02 | 当前 v4 多步骤及纯步骤事务边界仍按原证据解释。过期租约替换与跨事务迟到完成在当前同步纯步骤不适用，未来引入相应模式时由 Track-C 验收。 |
| C02／RT-01、AUD002-RT-09 | AUD-005 已批准 RT-09 在已验证 Runtime 范围内限定补齐。原 30 项成绩按 27 完整、3 部分保留。全项 Runtime 及第二种任务仍独立验收。 |
| C09／UI-01、LIM-22 | AUD-005 已批准当前 Workflow v4 首次激活私有输入复读缺口限定关闭。仍需在新 Profile、API 及缓存变化时回归隔离、权限与固定出处。完整工作台验收保持开放。 |

B11 与 Track-C02.1 限定阶段收口。原验收与历史失败文件保持当时语义。[B11 联合报告](../VERIFICATION-B11.md) · [Track-C02.1 报告](../VERIFICATION-TRACK-C02.1.md) · [统一限制登记](../core/PUBLIC_LIMITS_REGISTER.md)

## AUD005-E01

Track-C02.1 早期事务夹具试运行曾修正 Invocation 序列起点和观察的阻塞语句。早期输出使用与复跑相同的文件名，后续记录覆盖了部分早期原件。当前 Git 中的 `transaction-orders.json` 与 `lifecycle-01.json` 为执行侧最终封存记录。B11 的两轮浏览器修正前失败日志仍分别留在 B11 证据目录。

B 线和 Track-C 各自复算 B11 共 23 份及 Track-C02.1 共 20 份摘要。该结果仅属于两条执行线的核验。Track-C03 已核对共享归档与残留目录，早期覆盖的事务试跑原件未找到。现有通过记录无法重建原始失败，登记为不可取得。已分别留存的 `atomic.json`、`atomic-02.json` 及 `fixed-01` 等不计入遗失范围。最终事务证据对应 `05cb3c0` 的 Go 工程，并以 Track-C02.1 验收 `eda2627` 入共同树 `ca63e4a`。B11 联合工程与最终归档 `d7c7727` 的生产树一致。

新的试运行使用唯一目录并单独保存调用、失败、拒绝、取消及修订后的结果。不可取得的原件不以重新运行替代。

[Track-C 核定原文](../core/AUD005_E01_TRACK_C021_EVIDENCE.md)源自 Track-C03 的 `09403e7af6cbfe7ea57be510df9fe5b48424ca29`，本线以受控拾取归档。[B11 清单](../verification/b11/SHA256SUMS) · [Track-C02.1 清单](../verification/track-c021/SHA256SUMS)
