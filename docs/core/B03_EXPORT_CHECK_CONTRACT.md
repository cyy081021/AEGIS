# B03 固定导出检查与 A03 状态读取契约

## 启用与边界

B03 使用本地分支上的 `aegis migrate` 安装独立的 `export_check_runs` 附加表。基础 schema 9、固定上下文组件版本和 B01 派发表保持原编号。生产默认路径沿用旧行为。设置 `AEGIS_EXPORT_CHECK=1` 且启用既有 `AEGIS_WORKERS` 后，正式服务发布以下接口。项目仍需单独授权既有 Workflow scheduler、模型调用、注册能力、R.1 导出器和本机执行。旧二进制与启用 B03 的服务同库并行写入未验收。

启用范围为两个部署登记、摘要固定的自制合成资料导出器，`a-export-v1` 和 `a-export-v2`。本地 Execution 已有的沙箱、输出限额、权限代次和进程清理继续生效。业务 Profile 的两个样例名映射至启动者预绑定的 Artifact 版本。模型只能提议这些固定控制、请求补证或结束。A02 的工作历史投影和固定 Context 由原模块处理，功能运行不改变 A03 的投影算法。

## 项目 API

| 方法与路径（均在 `/v1/projects/{project}` 下） | 契约 |
| --- | --- |
| `POST /export-checks` | 202。提交 `request_key`、`purpose`、目标 ID／版本、Manifest ID／版本、Workflow 定义 ID／版本、Context 初始快照 ID、部署登记的 `tool`、固定 `program`、`protocol`、`normal_input`、`missing_input`，以及 `max_model_calls`（1–4）、`max_executions`（1–2）、`wall_seconds`（20–300）。每个 Artifact 输入使用现有 `{kind,role,id,version,sha256}`，其 `id` 是十进制字符串，其余 API 顶层 ID 是 JSON 整数。目的用于区分首次验证、修订版本、独立工程复现和明确复核。 |
| `GET /export-checks/{check}` | 200。返回 `contract_version:1` 状态快照。只允许同项目同发起者的当前成员代次读取，复用原授权。幂等读也不启动任何工作。 |
| `POST /export-checks/{check}/cancel` | 204。以 `{revision}` 标记取消，随后由原有模型和 Execution 接口处理在途状态。过期的 revision 返回冲突。 |

这组 API 禁止任意命令、远端目标、插件注册和调度策略输入。适配仅消费已验收版本的 `export-field-check@1`。Provider 支持矩阵沿用 B01/I01，包括回环的严格 JSON Schema 和已配置的 OpenAI／DeepSeek JSON Object；输出继续由现有严格验证器处理。B03 无新增模型结果版本和自动模型路由。既有 Flash 原始字段拒收继续按原记录解释。

## A03 读侧

`plan`、`goal_label`、`deadline`、`current_snapshot_id`、`revision` 是本轮工作视图的权威输入。 `actions[]` 记录已接纳的行动的 Invocation、序号、接纳 revision、固定能力／版本和输入、简短依据、假设／条件及引用，以及 WorkUnit、绑定运行、Execution、Observation 和精确输出引用。 `invocations[]` 保存每轮独立状态和已验证草稿中的判断、建议、出处与缺口，并提供实际 Provider、模型、请求摘要和可选的供应商回执。回执缺失仍表示未知计量。完整请求、有效消息和用量仍从既有 Invocation 账本读取。

业务状态为 `pending_model`、`awaiting_model`、`pending_work`、`awaiting_work`、`awaiting_workflow`、`awaiting_execution`、`cancelling` 和相应终态。 `finished` 表示模型在当前范围内结束验证；进程是否成功、观察及覆盖范围、Finding 和 Acceptance 分别由各自对象记录。 `needs_evidence`、`blocked`、`unknown`、`budget_exhausted` 和 `cancelled` 保留原因。已接纳的行动与尚未接纳的建议分开呈现。

## 恢复与授权

现有 Workflow 调度器每次推进一个有限检查点。WorkUnit 校验目标资料摘要，Workflow 固定输入，Execution 记录真实尝试和原始输出。行动先登记，再用稳定的内部请求键接纳各对象。同一控制重复建议不新增 WorkUnit。显式新 run 可记录复核理由、版本或独立工程复现。Observation、精确证据范围与下一轮快照在同一事务登记，成功的旧执行可从原 ID 恢复。外部结果未知沿用 Provider/Execution 的保守状态；查询已存在标识不能触发新执行。

长效规则包括当前授权代次、目标和输入绑定、预算、去重、未知保护，以及独立 Finding／Acceptance。固定标签、导出器样例、有限轮数和当前部署是 B03 这条受控切片的作用范围。扩展至其他用途需要其自身输入、权限和验收证据。

[工程验收](../VERIFICATION-B03-EXPORT-CHECK.md) · [状态 JSON Schema](schemas/export-check-state.v1.schema.json) · [A03 夹具](fixtures/export-check-state.v1.fixture.json)
