# R.1a 固定来源、Policy 和 Provider 的详细契约

**交付级别。** 已实现的多输入工作流通过 Context Manager 核对同项目制品的角色、版本和实际登记的内容摘要。工作流只保存不可变来源参考，未发生模型调用。以下会话 v2 的组装、预算及发送协议属于本轮冻结设计。Core-B 正式服务继续按 v1 运行。C.1 的实现须在现有绑定入口接续，此处不新增 Conversation 或模型调用账本。

## 对象及版本

| 名称 | 生产者与读取时点 | 单独固定的内容 |
|---|---|---|
| 公共 policy_ref | 平台发布、Factory 发布 Manifest 时解析 | 只包括数据不可信、权限独立、来源可追溯和人工判断。低优先级材料与 Profile 不能撤销这些规则。保存版本、原文、UTF-8 SHA。 |
| 业务 profile_ref | 用户选择已发布的项目 Profile | 角色、问题、业务指令、输入槽和 result_schema_ref。档案 v1 继续规定短句和基于 1 的位置引用；实验草稿 v1 输出 observations 与 limitations。Profile 不是执行授权。 |
| provider_protocol_ref | 已登记的本机部署适配器 | 消息编码、结构化结果协商、拒绝和错误映射、容量能力。部署不支持所选 Schema 时，在派发前返回 unsupported_result_contract；未发送不得伪造收件。 |
| result_schema_ref | 审阅过的本地 Schema 目录 | 把 Schema 版本及文档摘要固定进清单。模型返回的草稿先限长，再按类型、字段、引用边界验证。拒绝、不合规 JSON、超时、取消、服务错误和在途未知分别入账。 |
| 固定来源快照及 Invocation | Context Manager 和现有 Core-B bindTurn、prepareMessages 与 dispatch | 快照固定来源命名空间、actor、generation、项目、顺序、版本/摘要、表示和出处。Invocation 单独保存 effective_messages_utf8 及 SHA、实际发送状态与响应。旧表中的整数 IDs 仅在其已有命名空间内解析。 |

## 同一轮从输入到模型回执

1. 在同一项目事务内检查身份、成员代次、显式来源可见范围和历史版本。显式选择可直接使用，检索来源须有本人当前代次的选集回执。区间采用 UTF-8 字节半开范围。对二进制只允许 metadata；工具转换结果先以不可变 Artifact/version 归档，引用它及完整父来源。结构化的证据方向、对照结果或确切输出仍存在研究/执行账中。
2. 制品内容读取沿用 ArtifactStore。解析数据库固定版本，流式核对原始摘要，再从受限范围构建文本。派生摘要记录父消息与来源，未实现的压缩标为后续。预算不足、授权撤销、版本不符、越界、坏 UTF-8 和损坏制品分别拒绝。仅创建工作流检查点不会生成任何实际模型输入记录。
3. 使用快照和不可变 Manifest 组装公共 policy、Profile 指令、历史消息及本轮有来源的内容。公共层先入，来源以数据块编码。C.1 以真实模型模板和 tokenizer 计算容量，在派发前复核预算与授权。固定调用 ID、快照身份及摘要、字节精确的 effective_messages_utf8；SHA-256 对存储的 UTF-8 字节计算，不能通过 JSON 反序列化重排字段后代替原输入。
4. 既有账本单独区分 prepared、dispatch_checkpoint、外部接收证据和终态。仅由接收端报文支持“实收”；取消与代次变化围住迟到结果，重启后无法确定是否收件则不重发。文档 v1 的指纹、原始提示与原消息保持可重放，不添加虚构的 v2 配置。
5. 保存原始输出及解析出的草稿。每条实验观察只引用该轮固定选集中存在的下标并可回到源对象和范围。运行成功不触发 Review；人工决定通过原 Research Store 独立写入。

## 接线与拒绝标准

| 场景 | 可检查条件 |
|---|---|
| 不同 Profile 使用同一固定输入 | 实验/档案模板产生不同结果 Schema；共同政策、同一会话系统与独立授权均保留。v1 仍从原字节复算。 |
| 接入固定 Artifact 与观察 | 项目隔离、材料与 Artifact 整数同名、摘要相同但角色不同、版本变化、权限撤销后重加分别核验。证据元数据或程序字节不会标记成模型已读正文。 |
| 结果协议 | 实际采用的响应 Schema 随独立请求固定；拒绝、超长、越界引用和有冲突证据的草稿不改变任何研究状态。 |
| C.1 组合 | 先比较迁移、固定快照命名空间、权限围栏、摘要算法和 ledger 列，再运行同一服务、数据库、Blob 及真实模型的往返测试。当前无 C.1 组合结果。 |

[冻结 Schema](contracts/core-r1.v2.schema.json)区分可用的 startRun、fixtureExecution 与设计项 manifest、fixedSource、invocationBinding、experimentDraft。实施会话 v2 之前，须在既有 Core-B 接口上验证这些正反例、预算边界和真实模型输入。

## 已开放的工具端接口

两条切片使用相同的工作流 v2 开始接口。定义实现的纯步骤为 `source.bind@2`，支持 1–16 个有序 Artifact 版本、每角色一次。工作流成功后，持双重授权的原操作者另发执行请求。部署清单固定工具和协议，工具接纳时校验所需角色。通用定义级槽清单 `versionedWorkflowProfile` 与 `providerOutcome` 是可校验的设计 Schema；后续接入时分别实现定义发布与模型派发的业务校验。

各地址前缀为 `/v1/projects/{project}`。项目 owner 通过 `PUT /research-tool-grants` 将工具、执行人、部署摘要和成员代次关联。操作者还需要已有的项目执行授权。`POST /research-executions` 接纳已完成绑定的 run、具名工具、请求键和超时。`GET /research-executions/{id}` 返回固定成员、输出、直接父项、配方版本、环境编号、工程凭据及终态。既有 `/executions/{id}` 提供执行环境和运行统计。撤权、取消、终态事务失败和重启恢复使用既有 Execution Manager。

`POST /research-executions/{id}/output-evidence` 指定输出的 role、ordinal、既有 Evidence/Observation 链及可选半开字节区间。配对复测写入 `POST /research/findings/{id}/retests`。两者均有同路径 GET，使用原身份和项目授权。原始转录随执行固定全部实验输入；进程输出解析引用该次 stdout；ELF 结构解析直接引用固定文件与协议。配对复测不更新 Finding 或 Acceptance。

Provider v2 的传输回执允许不同 Profile 使用不同业务结果。处理成功回执时必须再按清单中固定的 key、版本和 SHA 选择受信 Schema，检查负载及该轮来源编号。公共工作流设计可引用多种具名步骤、来源种类和恢复类别；部署可用项由登记与授权决定。设计测试覆盖档案和实验两种结果互换时的拒绝，以及描述人工门禁的普通流程。真实会话派发仍使用 v1。

B1 的 `r1@2` 结构适配器与计数工具固定到同一份部署程序。子进程从已核实的只读文件描述符启动，施加资源限制后解析自身。结构记录同时引用原始 stdout、程序和协议。旧版的 `r1@1` 凭据与派生行沿用其原始记录。

运行示例和完整 HTTP 请求见[切片驱动](../../integration/core_r1_slices.py)，设计 Schema 的独立正反例见[契约验证](../../integration/core_r1_contracts.py)。
