# 前端接入清单与页面契约

v0.4.1 供单机研究工作台接入。以下路径以 `/v1` 为根，`P` 代表 `/projects/{project}`，`S` 代表 `P/agent-sessions/{session}`。所有端点使用已有 Bearer 身份。服务仅绑定本机地址。浏览器部署可通过同源应用后端访问服务；本版没有浏览器登录、跨域授权或刷新令牌接口。

## 页面与接口覆盖矩阵

| 页面与动作 | 读取入口 | 数据与交互 |
|---|---|---|
| 应用启动、账号切换 | GET /identity、/system/status | 当前 actor、应用版本、API 主版本、schema 版本、单机部署与数据库可用性。身份不携带全局项目角色。切换身份时清除原身份的页面及游标缓存。 |
| 项目切换 | GET /projects | 只列当前成员可见项目，读 my_role 控制页面入口。角色是读取时的值，操作仍以服务端鉴权为准。 |
| 材料目录与详情 | GET P/materials、P/materials/{material} | 列表提供 ID 与名称，打开详情后才加载正文。制品使用 P/artifacts、不可变版本及流式 content 路由。 |
| 工作单元看板 | GET P/jobs、P/jobs/{job} | 用 material_id 关联材料，展示调度 state、attempt 和 revision。状态操作发送刚读取的 revision，冲突后重读。 |
| 档案会话 | GET P/agent-sessions、S、S/context | 列表可按工作单元和状态筛选。详情分列会话、Model Invocation、Tool Execution；来源披露视图供默认界面使用。详细有效消息和材料内容仅在授权详情页按需读取。 |
| 本机执行记录 | GET P/executions、P/executions/{execution}、P/execution-environment | 通过固定的 artifact_id/version 打开输入，详情可读取退出状态与输出制品。操作授权由 P/execution-grants 单独维护。 |
| 模型配置与工具 | GET /agent-config-contract、P/agent-configs、P/agent-capabilities、P/agent-capability-grants | 区分运行控制、提示词可见的配置、追溯字段及预留字段。历史配置通过 profile/version、history、diff 取回；能力可用性和授权分别显示。 |
| 工作流选择及领域预览 | GET /workflow-catalog、/workflow-catalog/{id}/versions/{version}、/feature-status | 持久引用使用 (id,version)。可用内置预设给出 profile，目录条目自身没有启动入口。预览项 profile 为 null，用于显示输入、输出形状和领域标签。 |
| 资产与研究图 | GET P/graphs/{asset或exploration}/nodes、节点详情与 edges | 选中对应图、节点和固定版本。关系标签保留来源和版本。具体读写路径见[图接口](GRAPHS.md)。 |
| 证据与人工验收 | GET P/findings、P/findings/{finding}、其 evidence-sets、reviews、acceptances，以及 P/evidence-links | 页面分别展示候选状态、证据集合版本、复核人及当前有效的验收。历史验收以 current 区分。[联合复核](MULTI_REVIEW-v0.3.0.md) |
| 报告预览与下载 | GET S/report、/report-schemas/archive-session/versions/1 | 输出可直接保存为 JSON。显示“档案分析草稿”，按来源序号链接材料、制品版本或 Finding revision。 |
| 更新、断线和历史恢复 | GET P/events/head、P/events；原 P/audit 继续可用 | 按项目轮询事件，重读受影响的列表与详情。历史会话来源、复核和有效消息仍从固定版本入口读取。 |

所有新增列表默认按 id 升序，`sort=-id` 逆序。每页默认 50 条，`limit` 范围 1–100，`after` 是指定方向上的排他 ID。返回 `{"items":[...],"next_after":null}`。有更多数据时 next_after 为本页最后一项的 ID；空集合返回空数组。翻页保留项目、过滤条件和方向；改变条件时清除游标。并发写入时不同页可看到不同的提交。旧版图和制品等原有列表沿用各自契约。ID 使用 PostgreSQL bigint；处理超过 JavaScript 安全整数范围的数据时使用保留整数精度的 JSON 解析器。[各表字段与过滤条件](PUBLIC_LISTS.md)

## 功能状态与工作流目录

`GET /feature-status` 与 `GET /workflow-catalog` 接受通用分页，并可按 implementation、verification、mode、availability 精确筛选。工作流另外支持 domain。未知参数、重复参数或无效枚举返回 400。功能清单反映这个二进制及其启动配置，权限及运行中的工具健康分别读取项目的 grants 和 health 接口。

| 字段 | 值 | 页面含义 |
|---|---|---|
| implementation | implemented / preview / unavailable | 有具体实现 / 已有描述性接口 / 只有路线图条目 |
| verification | verified / unverified / deferred | 对应能力的限定工程用例已通过 / 没有对应验收 / 验收已延期。正式版本准入和专业签收单独记录。 |
| mode | mock / local / read_only / descriptor_only / none | 确定性替身 / 本机运行 / 只读投影 / 纯描述 / 无实现。内置预设的 mode 指默认模型。 |
| availability | available / configured / disabled / unavailable | 有公共入口 / 该实例启动时已配置 / 此实例未启用 / 无可运行入口。配置状态不代表调用授权或实时健康。 |
| domain | general-archives / evidence-governance / software-documentation / domain-archives | 目录筛选与陈列使用的描述标签。 |

工作流条目形如 `{id,key,version,title,domain,implementation,verification,mode,availability,profile,input_schema,output_schema}`。实现项用 session 输入 Schema 表达固定版本启动请求，输出 Schema 是成功草稿；同步 HTTP 接纳返回 202 和会话 ID。引用必须属于同一项目并满足权限、版本和预算。预览项携带展示用 Schema。遇到新枚举或未知目录版本时保留可读信息、关闭启动按钮。项目自定义配置继续从 P/agent-configs 读取。

## 增量轮询与恢复

1. 首次进入项目，先读 P/events/head 得到 `last_event_id`。再加载页面数据，从这条水位开始补读；重复事件按 ID 去重。
2. 读取 `P/events?after=水位&sort=id&limit=50`，可选 `action` 精确过滤。事件结构为 `{id,actor,action,object_id,recorded_at}`。一次业务操作可能有多条审计事件，不同行为的 object_id 属于不同对象类型。优先根据 action 刷新对应列表；没有更细映射时刷新项目视图。
3. 一页成功应用后存下最后一条 items 的 id。next_after 非空时马上读下一页，为空时稍后轮询。空页沿用旧水位。断线和服务重启后使用最后已应用的水位继续。切换项目、身份或 action 过滤器需要独立游标。前台可按 1–3 秒轮询，网络错误退避。
4. 403 时停止该项目轮询并清除其已显示的数据。409 时重新取得详情；避免自动重放写操作。历史恢复是读取已持久化的快照、审计与复核，当前状态通过详情重新获取。本版提供轮询，未实现推送、离线写入或任意时间点重建。

## 草稿导出与错误处理

成功会话的报告 kind 固定为 `archive_session_draft`，schema_version 为 1。报告含项目、工作单元、会话 revision、结束时间、预设、模型、快照/提示词 SHA-256、草稿和有序 source_refs。citations 从 1 起指向该数组，摘要可用于比对历史输入。未成功的会话返回 409。使用文本节点展示外部材料和模型草稿；报告不附授权令牌、完整提示词、工具原始日志或制品字节。人工确认、证据充分性和目标是否已经验收均由研究档案读取。[导出 JSON Schema](../internal/server/contracts/session-report.v1.json)

响应头 `X-AEGIS-API-Version: v1` 表明 API 主版本。认证后的客户端可从明细端点看到其被授权的正文，默认清单和报告使用较小的字段集合。错误示例为 `{"error":"Forbidden","code":"forbidden"}`。旧客户端仍可读 error。未知接口、HTTP 方法错误、鉴权失败和应用错误均使用相同 JSON 格式。

| HTTP | code | 前端动作 |
|---:|---|---|
| 400 | invalid_request | 修正路径、游标、筛选或请求值 |
| 401 | unauthenticated | 清除已失效身份，重新认证 |
| 403 | forbidden | 移除失去权限的项目内容 |
| 404 | not_found | 在当前可见范围内刷新或返回列表 |
| 405 | method_not_allowed | 检查方法及 Allow 头 |
| 409 | conflict | 重新读取 revision、状态或草稿 |
| 429 | capacity_exceeded | 告知当前容量已满 |
| 500 / 503 | internal_error / unavailable | 保留已应用游标，退避后重试读取 |

完整前端、通用运行循环、多步骤流程及专业领域执行仍待后续设计。当前工作台页面可按上述端点独立接入。
