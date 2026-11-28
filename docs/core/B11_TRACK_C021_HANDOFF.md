# B11 与 Track-C02.1 的 LIM-22 接缝

共同起点为 `56adcb444a08ad2351430f0f98972a6aea84a65c`。B10 的工程 `e2a4c18`、独立验收 `94950a3`、Track-C02 独立验收 `c72c88e`、Schema v12 配对备份增量 `b81e648` 均经 Git 祖先检查确认入树。Track-C02 原 30 项验收保留 27 个完整、3 个部分的历史记录。

| 接缝 | 已协调合同 |
| --- | --- |
| 权威私有读取 | `GET /v1/projects/{project}/workflow-runs/{run}/fixed-inputs`。返回显式 v4、Run／快照 ID、快照摘要、当前 Run revision、具名槽和有序固定成员、分析阶段及受保护状态。ID 使用字符串，revision、序号和版本使用 JSON 整数。 |
| 有序成员 | 保留所属槽、角色、类型引用、成员序号、来源类型／ID／版本、表示、原件摘要、半开字节区间及摘录摘要。 |
| 原件校验 | `original_integrity: not_rechecked` 表示本次读取只投影登记元数据。浏览器据实展示。实际激活继续通过 Runtime 的原件、权限及容量校验。 |
| 激活 | 服务端阶段为 `awaiting_activation` 且分析步骤 ready，发起者可提交现有步骤 Invocation POST 并提供当前 revision、Manifest 与问题。POST 可省略快照 ID，由服务端选用原绑定，客户端无需重输或保存快照 ID。具名确认和独立调用授权仍由服务端判断。 |
| 调用及结果 | `awaiting_confirmation`、`awaiting_activation`、`invocation_pending`、`invocation_unknown`、`result_committed`、`unavailable` 由服务端决定。只有既有私有 Invocation GET 能提供受保护的调用 ID、已提交结果和实际后继出处。 |
| 权限轴 | 项目公开 Run／Step／Checkpoint 最小视图按项目成员权限。绑定读取要求合法发起人和原成员代次。独立 grant 失效可保留绑定读取，私有调用状态及结果按原 Invocation 授权规则。其他现有成员读私有绑定为 404，无项目成员权限为 403。登记不一致为 409，错误无私有标识。 |
| 缓存及竞态 | Go 私有投影使用 `no-store`，Gateway 使用 `private, no-store`。Gateway 丢弃登录会话更新后的旧上游固定输入响应。前端使用路径、主体、项目、角色和权限事件代次隔离只读结果，离开或失去授权时取消旧请求。 |
| 公共事件 | Track-C 负责公开 Run、Step、Checkpoint、事件与错误最小投影。项目事件流及旧 audit 读取保留事件动作和游标，受保护对象 ID 按服务端规则屏蔽，数据库原始审计另行保留。B11 用 viewer 的真实请求检查两个路由。 |
| 分工及持久化 | Track-C 管理权威工作流、事务、Core-B 围栏与服务端权限响应。B11 管理 Gateway、TypedWorkflow、浏览器工程、限制登记及共同验收。B11 的接入复用 Schema v12。 |

只读恢复不创建 Invocation 或 Execution，不派发模型，不变更运行 revision。显式激活使用已有程序围栏。两条验收线分别保留回执。LIM-22 由独立监察依共同验证证据裁定。
