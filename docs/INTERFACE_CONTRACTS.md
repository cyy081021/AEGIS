# AEGIS 接口契约

本文描述当前 `internal/server` JSON API。服务默认监听 `127.0.0.1:8701`；`AEGIS_ADDR` 只接受数字形式的 loopback 地址。所有路由要求认证。请求与响应使用 JSON（无内容响应除外），成功响应不缓存。请求体最大 2 MiB，JSON 拒绝未知字段和尾随 JSON 值；请求处理超时为 15 秒。

## 身份与访问

请求头格式为 `Authorization: Bearer <token>`。启动配置 `AEGIS_IDENTITIES` 指向 JSON 对象，键为稳定 actor ID，值为随机 bearer token 的 SHA-256 十六进制摘要。配置中的 actor ID 仅允许 1–64 个 ASCII 字母、数字、下划线、点或连字符；摘要必须是 32 字节，不能重复。服务只保存摘要，不从数据库连接身份推断请求 actor。项目角色和最低权限见 [领域模型](DOMAIN_MODEL.md#授权与责任)。

错误响应为 `{"error":"<HTTP status text>"}`。无效输入返回 400，未认证返回 401，已认证但无项目权限返回 403，项目成员查询或完成不存在的任务返回 404，领取不存在或不可领取的任务返回 409，冲突返回 409；未分类的内部错误返回 500。认证失败附带 `WWW-Authenticate: Bearer`。路径中的项目和任务 ID 必须是正整数。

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

服务启动要求 schema v2。aegis migrate 和兼容入口 aegis init 共用迁移逻辑；aegis serve 只读检查版本。aegis version 打印应用版本。
