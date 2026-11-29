# Track-C 研究工作台服务端工程验收

以 `70b9d54cf5743884e4dbe602d9355a05ac8b4332` 建立独立工作树。该提交直接继承 `71da7587310d8f8910c1ea9e9c3f3636ae9615aa`，两者源码差别是既有导出器提示修订及验证。导出器历史结果和证据继续保留于原分支。

## 实际交付

- 在既有研究运行路由补齐发起者级运行列表和复核草稿读取。服务端核对成员代次、正式结果、当前会话修订、版本化 Manifest 和快照绑定。
- 草稿的陈述、条件、未知项和停止理由来自已受理结果。投影只列当轮被引用的固定来源、范围和工件身份。用户可沿现有接口读取原件、Invocation 和 Execution。
- 复用现有 Workflow、Scheduler、Invocation、Execution、Observation 和 Finding。复核读取零写入、零派发。没有数据库迁移或授权含义改变。 [服务端接口交接](core/TRACK_C_RESEARCH_WORKBENCH.md) · [限制增量](core/PUBLIC_LIMITS_REGISTER.md)

## 真实隔离数据库工程验证

`integration/track_c_research_review_brief.py` 使用私有 PostgreSQL、独立 Blob 目录和本机服务。计数程序的频数处理与可执行文件结构读取均由已有固定适配器实际执行。确定性 Provider 在本机回环返回草稿，实际消息用既有本地模板和 tokenizer 处理。

| 验证对象 | 结果 |
| --- | --- |
| 正常运行 | 确定性三轮完成、两次固定执行，实际 stdout 能从下一轮消息核对。复核草稿引用最终 Invocation 及对应快照。 |
| 证据不足 | 另有一次确定性结果，运行到 `needs_evidence`，复核草稿为空。 |
| 私有范围 | `viewer` 拒绝；同项目其他编辑器不能发现或读取原发起者运行；降级与重新授为编辑器后，旧成员代次仍不能读。 |
| 失效修订 | 调整独立测试库的会话 revision 后，旧草稿读取返回 409。 |
| 结果独立性 | GET 复核前后派发计数一致。Finding 仍为 `candidate`。付费和外部模型调用 0。 |

原始轨迹 `work/track-c-composable/review-brief-04.json`，SHA-256 `429427adfef469ae5de82470e58ad96b09da729c077c0dc88f07c8757644227f`。保留了 8,192 Token 工程窗口的三轮输入拒绝和直接删除成员时遇到已有外键的尝试证据。通过用例固定 12,288 Token 的隔离工程部署，成员测试经现有角色变更接口。 [实库复核摘要](verification/track-c-composable/review-brief-04-summary.json)

全库 Go 静态检查（go vet ./...）与并发短测（go test -race -count=1 ./...）均通过。

## 联合验收边界

当前代码只扩充工作台的私有运行消费，既有有限固定 Profile 的接纳及恢复语义继续适用。通用参数化动作接纳、两种不同任务的全链路、B 线工作台实际消费和专业签收需要各自的工程证据。固定计数结果不计入真实模型研究质量。按照当前工作范围，不实现可由模型自主探测的跨主体访问路径。既有 AUD-020、AUD-021、AUD-022、LIM-18、Core-C 与 Core-D 的判定不改。
