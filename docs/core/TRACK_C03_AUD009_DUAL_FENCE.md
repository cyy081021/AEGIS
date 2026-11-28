# AUD-009 Track-C 双层兼容围栏审查与交接

共同起点 `d7c7727b7449bb8e860c7133ea5a8710d6bc7340`，原被测联合工程 `ca63e4a6259eb72845ecab2997ee82ad95c283c3`。本线以 B12 固定来源提交 `1e3409b0b42efd1e435e6a224bf945057de5b18b` 为依赖，Workflow 工程为 `9218cf5ab046b52071a88c411429724f2bc6553f`。数据库运行 v12，未修改正式迁移。

## V04 部署级保护

1. 精确旧 `serve` 在 Provider、Runtime 恢复和监听前执行基础 Schema 精确版本检查及已有组件结构检查。旧期望值为 12。Registry 初始化只遍历旧二进制自己的默认能力，未知能力行没有成为强制启动检查。Registry-only 未通过为已裁定事实。[旧启动](../../cmd/aegis/main.go#L85) · [恢复入口](../../cmd/aegis/main.go#L204) · [基础检查](../../internal/bootstrap/schema.go#L143) · [Registry 初始化](../../internal/agentcap/registry.go#L159)
2. 旧服务仅在启动时进行版本检查。已运行的请求、调度和后台工作不会在每笔业务事务前复查 Schema 版本。单独提高版本可以拒绝新的旧进程启动。已通过检查的进程、现有连接和已提交的动作须另行处理。新增只在新二进制执行的版本标记无法约束正在运行的旧二进制。
3. 既有迁移事务在升级时串行并检查其他 PostgreSQL 客户端是否已断开。此检查可发现仍连接的服务，还需防止检查后重连。已经离开数据库事务的 HTTP 有单独的中断和对账边界。[迁移事务](../../internal/bootstrap/schema.go#L37) · [离线检查](../../internal/bootstrap/schema.go#L74)

### 候选停写与恢复顺序

| 顺序 | 候选控制及需保留的证据 |
| --- | --- |
| 1 停接纳和排空 | 停止向旧实例引入请求，禁止旧服务及恢复 worker 自动重启。允许当前已派发请求在约定时限内完成并保存实收。到期按原中断语义保存 `unknown`。区分未接纳、已接纳未派发、越过检查点且未确定送达、实际已送达及已提交结果。以进程和接收端记录核对各状态。 |
| 2 旧写者退出 | 确认旧 HTTP／Worker 进程排空或受控退出。旧服务登录与迁移账号、未来新服务登录分开。切断旧登录重新连接的能力，确认没有继承或替代登录路径，并清理该旧角色的现有会话。禁止新连接与清理既有连接分别验证。只终止数据库会话不足以取消已有出站调用。 |
| 3 配对备份 | 在停写后使用既有 DB／Blob 配对备份，核对清单、内容摘要和存储身份，再恢复到独立空库和 Blob 目录验证。备份保留当时的 accepted、running／unknown 和已提交账本。恢复后依原版本语义复读。[备份工具](../../ops/blob_backup.py) · [迁移说明](../MIGRATIONS.md) |
| 4 兼容切换 | 若监察批准 v13，使用独立迁移账号执行真实历史升级及故障回滚，确认旧程序经过强制版本检查退出。验收保留旧进程、监听、恢复、写入和出站计数。若仍能从旧写者进入，签名写路径保持关闭。 |
| 5 启用与失败 | 先验证新服务启动、合法单写者、版本、原数据与 Blob 可读。签名写路径另按完整审批决定。失败保持停写，原数据库和 Blob 的配对旧环境经独立恢复验收后才切回。切换程序版本不改变已更新数据库。 |

当前源码中未找到可在 v12 内加法表达且能被精确旧版强制识别的启动标记。建议 B12 提交 **精确 Schema 检查加已运行旧写者隔离退场** 作为共同候选。隔离库标记试验只验证对应检查和在途边界。V04-A 查冷启动和普通 accepted 的恢复增量。V04-B 查旧写者停写前后、连接不可重进及出站。正式历史升级、失败保护和配对恢复须经迁移审批后另验。

## V05 与 F01–F07 单 Invocation 围栏

| 条件 | Runtime 依据及所需实证 |
| --- | --- |
| F01 本地契约与线路 | `local-chat-json-signed-reference@1` 属于服务端派发兼容性。新服务仍走已有 loopback Provider 和实际 JSON Schema 请求格式，Profile 和结果 Schema 保持。分开记录本地针脚及实际 HTTP 的端点、格式、Schema 和内容摘要。 |
| F02 持久绑定 | 持久化 Invocation 经固定 Conversation、Manifest ID／版本、合同及输入摘要定位针脚。Manifest 有保留触发器，Conversation 有版本外键。从真实 accepted 停止进程并复读 DB，核对 Invocation、Manifest、固定身份、原能力、新 grant 代次和有效消息。[数据库关联](../../internal/coreb/schema.go#L58) |
| F03 精确旧拒绝 | `Resume` 读取持久的 `accepted`／`running`。旧有计量的 v2 本地 `preflight` 会拒绝既非既有严格本地协议又非已支持 Selector 的针脚。用精确 `d7c7727` 和可用本机 Provider 实测，记录实际拒绝原因及终态。[恢复](../../internal/coreb/invoke.go#L39) · [派发](../../internal/coreb/dispatch_contract.go#L71) |
| F04 零实际发送 | 旧 `preflight` 先于 `running`／派发审计事务和 Provider HTTP。须保留调用前后状态、审计和独立接收端零增量。旧进程若被部署围栏阻断，登记内部路径未执行。[检查点与交换](../../internal/coreb/invoke.go#L193) |
| F05 原与新增授权 | 继续检查 `model.invoke@1`、原 Manifest capability、主体及成员代次。签名消费 grant 额外保留在同一 Invocation 权威账本，提供撤权、再授权及普通来源对照。Manifest 能力固定无法证明 grant 持续有效。[原代次](../../internal/coreb/store.go#L169) |
| F06 新版恢复 | 用独立 accepted 对照重验签名关系、原件、信任、真实到期及当前授权，再核对合法派发。另测等待接纳和等待派发跨过有效期。旧试验若已提交 `input_rejected`，保持该终态。已派发未明继续依 `unknown` 零重派。 |
| F07 普通兼容 | 保存普通调用原合同、请求格式、有效消息、摘要、结果 Schema 和旧恢复行为。Workflow 本线已有实库普通正例及 LIM-22 回归。B12 最终共同实现的普通直接会话仍须定向验证。 |

V05 与 V04 使用可区分的隔离布置。早期 V04 Registry-only 试验没有签名 accepted。B12 新的可信接纳及恢复证据须另行核对。

## 回执、锁序及 Workflow

- 接纳事务固定身份和独立 grant。派发先在事务内锁定 Conversation、Invocation 和授权，必要时持有 Run／Step 围栏，最后复核签名有效时间。签名发布、密钥和授权采用一致顺序，容量或锁等待后按实际时间复查。提交 `running` 和派发账本后才做 HTTP，PG 事务与信任行锁不跨推理。
- `signed-result-use@1` 延续 Track-C 审查 `38b74020192cc9a629679299f6a8dbe50310adf2`。已有完成早退可在 `recordResponse` 前退出。签名场景须实测原回执、结构校验和扣留在适当事务中留存。若沿用旧 `input_rejected` 落库投影，私有账本提供版本化 `withheld`、封闭原因码和实际回执，保留 `capacity_status` 的真实含义。扣留不得发布 assistant 或有效结果。公共事件遮蔽签名直接会话各事件的 Invocation／Conversation 标识及细分原因。合法历史读取与当前结果复用分开核验。[完成](../../internal/coreb/invoke.go#L245) · [私有账本](../../internal/server/core_b_ledger.go#L179) · [公开投影](../../internal/platform/access.go#L60)
- `9218cf5` 使 Workflow v3 与 v4 在共享快照加载时明确拒绝 `signed_reference`，理由 `workflow_signed_reference_unsupported`，在写入 Run 前返回。v4 接纳也检查已有输入绑定中的签名身份。真实签名快照和同一制品的显式普通快照已完成正反例。两次拒绝均为 HTTP 400，业务表和审计无写，接收端零发送。普通 v3 完成，普通 v4 完成并消费一份确定性结果。该拒绝属于当前阶段兼容范围。[测试](../../integration/track_c03_signed_workflow.py)

B12 持有签名发布、模型消费和 Provider，A 线专项复核固定来源，Track-C 持有 Workflow、Invocation 生命周期和有效结果边界。B12 已提供实际 DTO，A 线专项意见已交接。LIM-22、RT-09 的历史限定裁决保留。正式签名写路径保持关闭。
