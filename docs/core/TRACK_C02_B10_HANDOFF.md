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
