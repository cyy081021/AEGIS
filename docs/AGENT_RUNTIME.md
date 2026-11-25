# v0.4.0 档案会话契约

应用保留 v1 项目、任务、双图、制品、执行和复核接口。新的路径相对 `/v1/projects/{project}`。所有请求使用已有 bearer 身份；同一 actor 在不同项目的权限各自生效。

## 从资料到草稿

1. 选择同项目的一个现有 job 作为工作单元，并指定材料、证据、制品版本、图节点版本或 Finding revision。一个 job 可以关联多次明确发起的会话。
2. 选择一个固定 profile 版本。内置 `material-analysis`、`document-review`、`evidence-review`、`report` 的起始版本为 1。自定义设置与历史版本见 [工厂与上下文](AGENT_CONFIG.md)。
3. 项目 owner 分别向提交者授予 `model.invoke@1` 和 profile 选用的能力，例如 `words@1`。执行时提交者仍需 editor 或 owner 角色。能力说明、权限路由、Skill 与 MCP 的输入输出见[能力契约](AGENT_CAPABILITIES.md)。
4. 提交一次会话并读取其记录。服务会校验来源与授权、保存快照、运行固定材料工具，将可信的纯计算结果与来源文本发送给选定模型。产出为带来源序号的草稿。

```http
POST /v1/projects/7/agent-sessions
Content-Type: application/json
Authorization: Bearer <token>

{"request_key":"manual-review-1","work_unit_id":23,"profile":{"profile":"evidence-review","version":1},"refs":[{"kind":"material","id":11},{"kind":"artifact","id":12,"version":2}],"timeout_ms":10000}
```

成功接纳返回 202 与 `{"id":…}`。相同主体、项目和键重放相同请求会返回原 ID；键相同而请求参数改变会收到 409。单次可指定 1–16 个来源、1–120000 毫秒执行时限；每进程同时最多两次会话。配置与引用无效返回 400，权限不足 403，容量已满 429，选择的模型未配置 503。worker 的时限包含资料处理和模型调用，用户可用 `GET /agent-sessions/{id}` 查询状态，viewer 可读取本项目会话。

返回内容包括 `work_unit_state`、会话状态与 revision、`snapshot`、`tool_execution`、`invocation` 及 `draft`。invocation 保存模型标识、有效消息、消息摘要和调用起止时间。draft 为 `{"summary":"…","citations":[1,2]}`，必须有至少一条有效引用。序号从 1 开始，对应快照中的有序来源。客户端可检查来源是否支持草稿，随后使用原有具名复核流程。材料工具一次最多接收 32768 字节，超出时在接纳会话前返回 400。

## 取消、失败与恢复

`POST /agent-sessions/{id}/cancel` 接受 `{"revision":1}`。提交者或 owner 使用当前 revision 请求取消，过期版本返回 409。服务端在调用前、执行期间与终态事务中检查授权代次；撤回再授权也会使进行中的旧会话失效。

| Session 终态 | 解释 |
|---|---|
| succeeded | 所选材料工具成功，模型返回符合草稿 schema 的结果 |
| model_error / invalid_output | 模型服务失败，或回复不符合结构/来源约束 |
| refused | 供应商显式给出拒绝或内容过滤结果，此调用到此结束 |
| tool_error | 材料处理、协议握手或校验失败；尚未调用的模型记作 skipped |
| timed_out / cancelled / revoked | 超时、用户取消或授权失效；不发布草稿 |
| interrupted | 持有者失联或终态写入不能确认。中断调用保留原记录，可用原键查询 |

## 部署模型

默认可选 `mock-v1` 和 `mock-v2`。部署者可设置 `AEGIS_MODEL_ENDPOINT=http://127.0.0.1:PORT/v1/chat/completions` 及 `AEGIS_MODEL_ID`，由 profile 选择 `local`。HTTP 适配器使用固定的数字 loopback 地址，关闭重定向，发送有界、无工具调用的 chat messages，校验返回 JSON。拒绝由 provider 协议的 refusal / content_filter 信号识别；缺少该标志的非结构化文本按 invalid_output 处理。测试环境可显式设置 `AEGIS_AGENT_FIXTURES=1` 启用拒绝、服务故障、无效输出和等待四类确定性替身。

本地模型测试使用自制普通软件文档，模型权重及推理程序置于 Git 工作树之外。当前内核验收覆盖接口、授权、可追溯性和恢复语义。模型草稿的专业质量由研究人员复核。
