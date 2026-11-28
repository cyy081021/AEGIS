# B05.3 · 人工确认的固定本地产品验收

基于联合验收提交 `f7b0e4debda6cb3d32c3320d54dad6c25aeff894`。收到用户确认后，首次运行分别通过正式 `aegis serve`、隔离 PostgreSQL、固定输入工作流和既有 R.1 执行接口运行导出器与颜色计数器。实际执行均为一次。四次本地 Provider 夹具响应分别对应封存回执回放、研究状态补证回归，以及两份最终草稿校验。云端生成和供应商费用均为零。 [首次运行原始记录](verification/b053-joint/operator-product-first.json)

## 操作确认与实际收据

两项固定请求在登记独立工具授权前均返回 HTTP 403。其后服务从项目 `owner` 接收既有授权操作，由测试身份 `editor` 提交具备固定版本输入的执行。调用账本保留原 `request_evidence` 和原说明。操作由用户确认的独立入口提交，研究状态机的封存及夹具检查仍没有从模型说明产生操作。

| 样例 | 实际输入与输出 | 隔离测试库记录 | 后续调用与草稿 |
| --- | --- | --- | --- |
| `a-export-v2` | 正常样本有 `public_id=paper`、`count=7` 和 `internal_note`。stdout 保留前两项，移除 `internal_note`。stderr 为空，退出码 0。 | 项目 3，Workflow Run 1，Execution 1，Observation 3，Evidence 1，输出范围 `[0,34)`。 | Context Snapshot 5，Invocation 3，四条固定来源，草稿通过原严格校验。 |
| `b-counter` | `red\nblue\nblue\n`。stdout 为 `{"blue":2,"red":1}`，stderr 为原有测试诊断行及末尾换行，退出码 0。 | 项目 1，Workflow Run 2，Execution 2，Observation 4，Evidence 2，stdout 范围 `[0,19)`。 | Context Snapshot 6，Invocation 4，五条固定来源，草稿通过原严格校验。 |

两份最终草稿的 `observed_conformance` 来自本地确定性响应，仅验证产品输入与结果校验。退出码记录进程状态。导出结果只覆盖正常样本，计数结果只覆盖本次固定输入。上述 ID 只适用于此次隔离数据库。未新增 Finding 确认、Acceptance 或专业签收。

## A06 的 stderr 送达证据

计数器 `stderr` 是 Execution 2 的 `stderr` 成员 0，制品 `16@1`，在 Invocation 4 中作为引用 5。字节范围为 `[0,52)`。制品和最终消息内的摘录摘要均为 `15db01a9242d5e8edaad537974432a100a57fae2c88ba9d4dce3c5c63b5ecd98`。实际请求正文的 SHA-256 为 `0507e1cdac8d95532d44f8529cb8907d38311fa426431a783012a79dab59be43`，与独立本地 TLS 端收到的正文相同。快照、账本和实际请求还逐条核对了 stdout、Observation、固定输入及任务说明。

计数器后续草稿通过 v2 固定来源的会话入口，使用显式 Prompt v3、`counter-comparison@1`、Sol High 部署配置及 2048 云端生成上限。这里的请求实际终止于本地 TLS 夹具，真实供应商没有收到请求。本证据验证 stderr 在该固定来源路径的产品送达。A05 精简研究状态的接线仍由原联合补证测试覆盖。精简视图下同一 stderr 的后续产品投影与真实 Sol 判断尚未测量。 [A06 交接](verification/b053-joint/handoff-a06.json)

## 复算与范围

```bash
python3 integration/research_product_b053.py --confirmation '<recorded operator confirmation>' --out /tmp/b053-operator-first.json
python3 integration/research_product_b053.py --out /tmp/b053-unconfirmed.json
```

首次受控运行通过，无重跑。无确认参数的验证完成两次本地 Provider 检查，执行记录为 0。脚本先保存接纳标识和收据，再核对后续草稿，便于区分实际执行失败与取证失败。既有结果契约、生产配置及历史模型结果继续沿用原记录。Core-C 综合质量、Core-D 正式准入、人工专业签收及延期长稳仍独立追踪。 [首次日志](verification/b053-joint/operator-product-first.log) · [无确认参数的回归](verification/b053-joint/operator-deny-unconfirmed.json) · [证据校验](verification/b053-joint/SHA256SUMS)
