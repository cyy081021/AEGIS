# B10 与 Track-C02 接口确认

AUD-003 `d6ca7c56-1ece-470f-aa79-4c20174df263`。共同开发起点 `01dfe655550bfb564074b6b1d1ced361442a1fe4`，涵盖 Schema v11 联合验收 `17b2e35a5cd096393ecb3c4b0ed74e07a895a794`、双亲合并 `061c096` 和 B09 工作台。Track-C02 准备提交 `c3406c6` 的共同祖先为 `868ec30`，其准备证据单独保留。此文件是 B 线对 Track-C 接口提议的确认，实测以 Track-C 正式提交为据。

| 事项 | B10 确认及约束 |
| --- | --- |
| 版本发现 | 定义和运行声明显式 `contract_version: 4`，现有 v1–v3 的路由及字段语义继续适用。定义提供版本化 profile、输入槽、步骤与端口类型、选择组及出口。B10 消费 v4 明示版本和字段。 |
| 启动和权威状态 | 启动固定 definition、version、snapshot、request key 及槽名到有序来源成员号的绑定。Run、Step、有效 Attempt、选路、跳过、阻断及 Checkpoint 由 Track-C 提供。前端按服务端投影展示。 |
| 分析接缝 | 支持在现有 Workflow 路由命名空间下按步骤 GET／POST invocation。POST 使用现有 Core-B 请求约束及 run／step revision，并经具名确认后由发起者显式激活。结果以 schema、Invocation、有效 attempt、检查点及后续消费引用交叉核对。 |
| 可见性 | 项目级状态对合法项目成员开放。私有 Invocation ID、正文及授权账本通过独立授权端点读取。项目级 Checkpoint 引用须保持最小投影，任何可定位或还原私有调用正文的引用按私有范围处理；公开证据与受授权 Artifact 按原接口核验。 |
| 权限及错误 | 按资源、成员代次、私有归属、独立 grant、业务状态和 revision 在服务端判断。记录撤权、容量、结构拒绝、取消、过期引用及 unknown，保留旧路由回执语义。浏览器测试覆盖可读公共状态、拒读私有关联、viewer 写拒绝及刷新。 |
| 分工 | Track-C 持有 `internal/workflow`、`internal/server/core_workflow*.go`、`internal/coreb/workflow_step*.go`，及 Core-B store/admission/dispatch/invoke 必要的流程围栏。B10 持有 Factory、Provider、Capability、Skills、`internal/server/skill_releases.go`、`internal/server/skill_use.go` 与工作台消费层。Gateway 有新增需求时逐项核对访问边界。 |
| Schema 与恢复 | B10 签名资料分析复用 Schema v11 的签名记录、Blob、grant 与审计，无 DDL。确认 Track-C 可使用 `012_workflow_typed.sql` 及其迁移注册；具体 Schema 版本以实际后端提交审查为准。联合后 B10 牵头真实 v11 升级、失败回滚、旧读边界和配对恢复，并核对有效 attempt、Checkpoint 与零附加发送。 |

当前工作台准备采用显式版本、服务端状态、私有读取和现有浏览器验收入口。Track-C 正式 DTO 的路径、字段、状态和权限由实际接口复核后接入。独立组件验收和 Track-C 编译可并行。

## 工作台与联合测试准备

| 检查 | 实测门槛 |
| --- | --- |
| 版本和历史兼容 | 新客户端按响应 `contract_version` 选择表单和运行视图。既有 v1/v2/v3 固定版本详情、创建及操作语义继续有效。当前 v3 旧定义响应未声明版本，兼容分支按 LIM-15 登记。新服务提供显式版本后优先使用服务端字段。 |
| 读写与刷新 | 通过真实旧版本和 v4 Run deep link 登录及刷新。viewer 可读合法项目的运行状态和公开来源，实际 POST 写入拒绝。跨项目或已撤权主体无法从工作台重用缓存取得数据。 |
| 固定输入 | 对比定义的版本化输入槽和运行已固定成员，核对槽名、输入顺序、来源版本与可读出处。非法成员号或失效输入由服务端拒绝。 |
| 状态、门禁与分析 | 通过真实运行呈现实际选路、未选步骤的 skipped 与失败或 blocked 的差异。具名门与显式分析激活持有当前 revision。以 API 验证越权或 stale 操作拒绝。 |
| 私有 Invocation | 按步骤从私有接口读取调用引用，由已有 Context Inspector 展示详情。viewer 只读项目范围，不能由公开步骤、Checkpoint 标识或输入引用恢复私有身份、正文及授权账本。 |
| 结果消费 | 以结果 Schema、有效 Attempt、同一 Invocation、Checkpoint 和后继实际消费为证。成功、结构失败、容量拒绝、撤权及 unknown 各保留权威状态。 |
| 配对升级 | 在实际共同提交上从精确 v11 程序写入旧 Workflow、Manifest、Skill、Provider 回执、验证后的 Checkpoint 和 unknown。分别验证在线围栏、注入 DDL 冲突、旧行复读、重启、独立 DB／Blob 恢复及零额外发送。 |

旧 v3 权限对照由 `integration/browser_workflow_b09.py` 复用真实 Gateway 和浏览器。联合验收时在相同项目角色模型下扩展 v4 浏览器，按正式字段绑定步骤输入以及结果消费。新增 DDL 的具体冲突表及前序关系由实际迁移内容确定。

### v4 实物消歧

已收到 Track-C 的 `WORKFLOW_V4_API.md`。当前 v4 Run 公共详情有选路和固定定义，但尚无实际已绑定槽成员。私有 Step Invocation 在分析接纳前也无记录，启动者刷新后须自行再次提供快照 ID，服务端继续检查它是同一次运行的原快照。建议 Track-C 对发起者补充私有固定输入投影，包含 snapshot ID、具名槽及每个成员固定类型／ID／版本／区间／摘要，且适用项目、发起人和代次条件。viewers 继续读取公共运行及步骤；所有人的公开响应都避免泄露私有快照引用或调用正文。B10 继续用当前已交付字段接入，独立标明原件投影及实际格式待联合验证。

联合树未修改 `ops/blob_backup.py`。Schema v12 的备份与恢复版本白名单由 Track-C 维护，收到增量 SHA 后在共同树复测真实 v11 升级、DDL 回滚、有效尝试和零重派。
