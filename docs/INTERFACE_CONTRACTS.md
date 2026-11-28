# AEGIS 接口契约

v0.4.1 的前端入口、返回形状、分页、事件恢复及草稿导出见[前端接入与覆盖矩阵](FRONTEND_API-v0.4.1.md)。[列表接口](PUBLIC_LISTS.md)列出每个集合的字段及过滤器。[来源披露](AGENT_CONFIG.md)说明模型使用的内容、元数据与来源摘要。新接口使用原有 `/v1` 主版本。

v0.4.0 新增项目档案会话、固定版本预设、来源快照与独立能力授权。创建、重放、取消及状态定义见[运行时 HTTP 契约](AGENT_RUNTIME.md)。[配置契约](AGENT_CONFIG.md)和[能力及本地 MCP 契约](AGENT_CAPABILITIES.md)分别列出读写权限、版本、材料边界和故障返回。

v0.3.0 延续下文 JSON 接口，新增[流式制品](BLOBS-v0.3.0.md)、[执行授权、环境与运行结果](EXECUTION-v0.3.0.md)和[证据集合及复核](MULTI_REVIEW-v0.3.0.md)。原始字节路由仍校验项目权限，传输单独使用最长 10 分钟的期限和存储配额。JSON 小制品上限继续兼容 v0.2.0。

## 既有 JSON 接口

本文描述当前 `internal/server` JSON API。服务默认监听 `127.0.0.1:8701`；`AEGIS_ADDR` 只接受数字形式的 loopback 地址。所有路由要求认证。请求与响应使用 JSON（无内容响应除外），成功响应不缓存。请求体最大 2 MiB，JSON 拒绝未知字段和尾随 JSON 值；请求处理超时为 15 秒。

## 身份与访问

请求头格式为 `Authorization: Bearer <token>`。启动配置 `AEGIS_IDENTITIES` 指向 JSON 对象，键为稳定 actor ID，值为随机 bearer token 的 SHA-256 十六进制摘要。配置中的 actor ID 仅允许 1–64 个 ASCII 字母、数字、下划线、点或连字符；摘要必须是 32 字节，不能重复。服务只保存摘要，不从数据库连接身份推断请求 actor。项目角色和最低权限见 [领域模型](DOMAIN_MODEL.md#授权与责任)。

错误响应保留 `error` 状态文本，并增加机器可读的 `code`。无效输入返回 400，无身份返回 401，缺少项目权限返回 403，范围内无此记录返回 404，方法不支持返回 405，状态或版本冲突返回 409。认证失败附带 `WWW-Authenticate: Bearer`。路径中的项目和任务 ID 必须是正整数。完整映射见[公共契约](FRONTEND_API-v0.4.1.md)。

## 路由

| 方法与路径 | 请求 JSON | 成功响应 | 权限 / 说明 |
| --- | --- | --- | --- |
| `POST /v1/projects` | `{"name":"项目名"}` | 201 `{"id":1}` | 创建者成为 owner；项目名在存储层限制为非空且最多 200 字节。 |
| `GET /v1/projects/{project}` | 无 | 200 `Snapshot` | viewer；项目、材料正文、每份材料下的证据。 |
| `PUT /v1/projects/{project}/members` | `{"member":"actor","role":"editor"}` | 204 | owner；role 仅允许 `editor` 或 `viewer`，actor 由 HTTP 层限制为最多 64 个允许字符。 |
| `POST /v1/projects/{project}/materials` | `{"name":"材料名","body":"..."}` | 201 `{"id":2}` | editor；正文最多 1,000,000 字节。 |
| `POST /v1/projects/{project}/evidence` | `{"material_id":2,"note":"..."}` | 201 `{"id":3}` | editor；材料必须属于同一项目。 |
| `POST /v1/projects/{project}/jobs` | `{"material_id":2}` | 201 `{"id":4}` | editor；为项目内材料排入模拟任务。 |
| `GET /v1/projects/{project}/jobs/{job}` | 无 | 200 `Job` | viewer；按项目及任务 ID 查询。 |
| `POST /v1/projects/{project}/jobs/{job}/claim` | 空请求体 | 200 `Lease` | editor；领取排队任务或过期租约。 |
| `POST /v1/projects/{project}/jobs/{job}/complete` | `{"attempt":1}` | 204 | editor；使用当前、未过期租约完成。API 当前注入确定性 Mock 执行器。 |
| `GET /v1/projects/{project}/audit?after=0` | 无 | 200 `Event[]` | viewer；`after` 是非负审计事件 ID，最多 100 条。 |

请求示例与响应统一使用小写字段名。证据注记去除首尾空白后限 4,000 字节。

## 状态与事务语义

项目创建、授权、材料/证据写入和工作流变更在单个数据库事务中执行；相应审计事件与状态变更原子提交。任务领取增加 attempt，并返回 `lease_until`。已有有效租约时再次领取、领取终态任务、用过期或旧 attempt 完成均返回 409。过期租约允许重新领取。相同成功 attempt 可重放完成请求并返回 204，审计只记录一次；完成后任务结果为 `sha256:<hex>`。数据库外部副作用和真实执行器不属于 v0.1 契约。

## v0.1.1 兼容扩展

任务创建支持可选的 Idempotency-Key 请求头。任务对象多出 revision 字段。任务路径下新增 POST /cancel、/block、/resume、/retry，均要求当前 revision 和 editor 权限；POST /fail 要求当前 attempt 和 editor 权限。成功返回 204。按 ID 领取、完成与查询的原路径保留。成员接口额外接受保留的服务身份 @aegis.scheduler。[完整状态表与重放语义](WORKFLOW_SPEC.md)

v0.1.1 服务要求 schema v2。aegis migrate 和兼容入口 aegis init 共用迁移逻辑；aegis serve 只读检查版本。aegis version 打印应用版本。

## v0.2.0 研究状态 API

服务要求 schema v3。路径前缀 `P=/v1/projects/{project}`，身份认证和项目角色沿用 v0.1.1。下表的 `F=P/findings/{finding}`。材料快照新字段 sha256 是正文 UTF-8 的小写十六进制摘要。[制品接口与大小限制](ARTIFACTS.md) · [双图、CRUD、关系与游标](GRAPHS.md)

| 方法与路径 | 请求或返回 | 最低角色 |
| --- | --- | --- |
| POST P/evidence-links | evidence_id、observation_id、observation_version，返回 201 和 id | editor |
| GET P/evidence-links；GET P/evidence-links/{id} | 分页或详情，保留引用的观察版本 | viewer |
| POST P/findings | goal_id、goal_version、conclusion_id、conclusion_version，创建 candidate，revision=1，返回 201 和 id | editor |
| GET P/findings；GET F | 活动记录分页或单项详情。单项详情也可读取已归档记录 | viewer |
| POST F/reviews | revision、status、rationale、可选 link_id，返回 201 和复核 id，Finding revision 加一 | owner |
| GET F/reviews | 含复核人、状态、理由、证据链接、关系 edge_id、时间和生效 revision 的只增历史 | viewer |
| POST F/acceptances | revision、review_id、rationale，需匹配当前 confirmed 复核，返回 201 和验收 id | owner |
| GET F/acceptances | 历史验收及固定 goal_id、goal_version，current 表示该 Finding 的复核仍有效 | viewer |
| DELETE F | JSON 请求体含 revision，归档成功返回 204 | owner |

Finding 的状态为 candidate、confirmed、refuted、insufficient。后面三种状态只能由复核写入。confirmed 和 refuted 都要求非空 link_id，且该链接与 Finding 位于同项目。链接所指的观察版本必须通过有向边连接到该 Finding 固定的结论版本。confirmed 要求 supports，refuted 要求 contradicts。服务将所用 edge_id 与判断一起保存。建立链接时观察必须属于 exploration、类型为 observation，且该观察版本所引制品的原始材料必须等于证据所属材料。理由非空且不超过 4,000 字节。每次复核都可保留此前相反的判断。goal acceptance 只对指定 goal 版本和 Finding 的该次复核生效，其他目标及任务状态独立计算。

上述列表使用 after（排他 ID，默认 0）和 limit（1–100，默认 50），返回 items 和 next_after。分页为按页读取当前状态，持续并发写入时需要审计记录或重读来核对完整档案。无效引用、类型或缺证据返回 400，重名/重复绑定、过期 revision 或验收当前性冲突返回 409，角色不足返回 403，项目内按 ID 查无单项返回 404。修改、历史和审计同事务提交。

## Core-C.0 会话固定来源

项目下增加 `POST /fixed-context-snapshots` 和 `GET /fixed-context-snapshots/{id}`。Core-B 首轮和后续轮次支持显式传入 `context_snapshot_id`；原有 `refs` 请求及请求键重放兼容。调用详情增加 `input_evidence`，有显式绑定时还返回快照 ID 与摘要。[权限、请求示例和状态语义](core/CORE_C0_FIXED_CONTEXT.md)

## 普通文档反馈实验

`POST /v1/projects/{project}/conversations` 可为显式登记的 `document-feedback@1` Manifest 提交 `document_feedback`，包含 `catalog_snapshot_id`、`mode`（`single`、`feedback` 或 `feedback-hints`），以及可选 `work_unit_id`。现有 `context_snapshot_id` 指定初始读集。批准目录与读集均需本项目、本操作者和当前代次的 v2 快照。目录只含正常文本及固定范围。WorkUnit 状态及 revision 只读投影。模式不作会话中途切换。

`POST /v1/projects/{project}/conversations/{conversation}/document-feedback/advance` 接收 `request_key`、`revision` 和可选 `history_summary_version`。客户端持当前 revision，服务器消费最新成功 Invocation 中的模型动作。有效搜索为短题目或标题词组。读取接受最多两个目录句柄。客户端无需在推进中交付下一工具、目标材料或结果。允许的动作随剩余步数及停止条件变化，供应商输出在结果校验时也受当前动作集合约束。每个工具结果含对应调用 ID、请求、状态、命中的句柄或实际读入的句柄。正文按新固定快照进入下一次 Invocation 的本次编号来源；详情仍从原会话及调用账本读取。拒权或无可推进记录沿用 403/404 或有理由的 409；已接纳的操作可用相同请求键幂等读回。

`finish` 带嵌套的原文档结果。结果中的业务状态与 Invocation 的技术状态分别读取。旧客户端继续用原契约。初始目录的候选身份不计为实际发送的事实或引用。补读版本变更通过新句柄和固定摘录表达。压缩结果仍遵循 C.2 逐条保留模型动作、服务端结果和原文指针。普通消息路径对反馈会话关闭，以免客户端伪造工具结果。[ADR 0014](adr/0014-bounded-document-feedback.md)

文档结果的 `summary` 上限为 500 个 Unicode 码点，计入空格和标点。模型生成 Token 上限按部署容量契约计算。超长结果由服务端标记为无效，原始回执继续归档。前端展示已接纳摘要的全文与实际引用，反馈动作记录保留原表示。[结果契约复审](core/DOCUMENT_RESULT_CONTRACT_REVIEW.md)

## 固定导出字段的研究反馈

`POST /v1/projects/{project}/agent-manifests` 可为 v2 清单选择 `export-field-check`，其独立结果契约为 v1。会话依旧通过现有固定快照和 Invocation 接口运行。草稿带待验证假设、按当前来源序号引用的观察、适用条件、未决事项，以及受限下一步建议。适用于固定导出器和预先批准的两个合成输入。建议可枚举为 `normal_input`、`missing_public_id_input`、`request_evidence` 或 `finish`，无自由命令或目标参数。失败或无来源的草稿仍能明确说明缺失的记录。实际执行沿用 R.1 项目和工具授权，草稿只供流程消费与复核。Finding 和 Acceptance 沿用具名入口。

`GET /v1/projects/{project}/invocations/{invocation}` 可返回只读的 `action_review`。对于按固定研究结果 Schema 接纳、原始标签为 `request_evidence` 的草稿，该对象提供 `status=pending`、`model_action`、`rationale` 和按原序保存的 `source_indices`。字段沿用原调用的身份访问边界，其他回执可省略。复核人据此区分说明中的现有实验、需补充的外部资料及当前无法继续的条件。研究流程按结构化标签停在 `needs_evidence`，操作确认和具名复核使用既有入口。Invocation 的 `succeeded` 只记录草稿接纳。[B05.3 联合核查](VERIFICATION-B05.3-JOINT.md)

新版 Selector 使用独立结果键 `context-selection-v2` 及结果值 `context-selection@2`。旧清单继续使用 `context-selection@1`。新版仅将每条 `coverage.conflicts` 提高到 240 个 Unicode 码点。原先字段、来源和容量约束仍由服务端校验。组件迁移自固定上下文 v7 到 v8，基础 schema 仍为 9。

配置的 loopback Provider 可以用配对的 HTTP 状态和保留标记报告本地派发前失败或外部结果未知。两者分别落库为 `input_rejected` 与 `unknown`；后者不自动重放。完整模型返回的结构／业务拒收、供应商拒绝、超时和会话取消继续读取各自状态。原始模型结果和应用输出收据仍单独归档。[受控反馈验收](VERIFICATION-CONTROLLED-EXPORT-FEEDBACK.md)
