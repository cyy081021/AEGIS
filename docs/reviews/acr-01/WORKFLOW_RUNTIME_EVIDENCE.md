# 调度、会话与模型调用的源码核查

对象为 `39e492d`。以下运行证据均来自该提交的历史归档。本次重新执行的测试另见[复算记录](REVIEW_CHECKS.md)。

## 从定义到人工门

| 编号与判断 | 调用链及可观察行为 | 已有验收和缺口 |
|---|---|---|
| W1 已解决（已交付切片） | [Scheduler](../../../internal/workflow/scheduler.go#L13) 限制本机并发，[队列](../../../internal/workflow/queue.go#L63)按数据库时间领取并递增 attempt。[步骤推进](../../../internal/workflow/core_runner.go#L174)对账绑定的 checksum Job，过期纯步骤用新 generation 隔离迟到提交；结果未知会阻塞。 | [错误、租约与未知结果](../../verification/core-c0/workflow-cases.log#L2)。保留这条已有调度和恢复路径。未来每种新增步骤都须单独声明重试和对账规则。 |
| W2 公共契约缺陷 | [启动签名](../../../internal/workflow/core_commands.go#L14)接收单个 material；[冻结报文](../../core/contracts/core-a.v1.schema.json#L215)强制 material_id 并拒绝额外字段。[发布校验](../../../internal/workflow/core.go#L55)以五种档案步骤及其具名端口决定定义是否合法；[分派](../../../internal/workflow/core_runner.go#L396)直接处理摘录与证据提案。普通“双版制品 + 对照数据”须伪装成一份材料，无法让每个输入独立固定。 | [已验收的文档切片](../../verification/core-c0/core-a-workflow.log)；[本轮正反例](REVIEW_CHECKS.md)。五种步骤的限制在 Core-A 合理；需要修订的是其作为后续所有 Profile 共享入口的效力。 |
| W3 已解决（流程与研究状态分离） | [流程门](../../../internal/workflow/core_commands.go#L216)以当前代次、run revision、具名决定和审计推进流程。研究 [Review 与 Acceptance](../../../internal/research/store.go#L248)有另外的事务、外键和判据。 | [工作流端到端](../../verification/core-c0/core-a-workflow.log)及[研究状态和并发回归](../../verification/core-c0/integrated-short.log#L41)。未来切片要分别断言工具成功、门通过及 Finding 状态。 |

## 两条会话路径与 Factory

| 编号与判断 | 调用链及可观察行为 | 已有验收和缺口 |
|---|---|---|
| R1 已解决（固定来源的持续会话） | 旧 [Archive Runtime](../../../internal/agentruntime/run.go#L124)运行预先配置的档案能力，再构造消息并调用模型。Core-B 已另有[不可变实例清单](../../../internal/coreb/store.go#L176)、[创建](../../../internal/coreb/store.go#L292)、[追加消息](../../../internal/coreb/store.go#L503)、[调用及重启处理](../../../internal/coreb/invoke.go#L38)。清单固定配置；每轮有自己的输入、状态和模型调用 ID。 | [真实多轮/清单原始结果](../../verification/core-c0/core-b-final.json)、[在途撤权](../../verification/core-c0/inflight-b.log)、[两轮接收端原报文](../../verification/core-c0/joint-wire.json)。保留已有 Conversation、Manifest 和调用账本。 |
| R2 阶段性限制 | [组件解析](../../../internal/agentconfig/agentconfig.go#L113)、[编译](../../../internal/agentconfig/agentconfig.go#L214)和[接纳围栏](../../../internal/coreb/store.go#L357)分工不同。角色指令、模型、模板标签、研究目标、上下文和能力描述进入配置；其中部分成为文本或记录元数据。会话接纳会查成员、模型及所配能力的授权代次。这并不证明 Core-B 每轮运行了该工具。 | [归档配置与授权验收](../../verification/core-c0/integrated-short.log#L102)、[每轮模型账本](../../verification/core-c0/core-b-final.json)。新版描述逐项给出实际消费方及触发事件。已有接口继续按原代次校验。 |
| P1 公共契约缺陷 | [公共政策常量](../../../internal/agentconfig/agentconfig.go#L63)将不可信材料、独立判断与“一句事实、从 1 起计的引用”写进同一字符串；[编译器](../../../internal/agentconfig/agentconfig.go#L214)将它纳入有效快照。所有使用这条路径的角色继承档案写作格式。 | [真实请求](../../verification/core-c0/local-model.json)可读到同一指令。新政策版本保留共同安全约束，把长度、引用表示与答题格式移到具名 Profile。保留原版逐字节回放。 |
| P2 公共契约缺陷 | [Provider 接口](../../../internal/agentruntime/provider.go#L24)的返回类型固定为 Summary/Citations；[本地适配器](../../../internal/agentruntime/provider.go#L102)构建名为 archive_draft 的 JSON Schema，[解码器](../../../internal/agentruntime/provider.go#L157)校验引用位置。两条路径共享这个提供方边界。 | [本地模型及恢复](../../verification/core-c0/model-final.log)、[拒绝等历史短回归](../../verification/core-c0/integrated-short.log#L104)。现有正常草稿和错误分态可用；另一种结果 Schema 的独立往返尚未验收。设计加版本化结果类型与有界验证，沿用拒绝、取消和 unknown 的原语义。 |
