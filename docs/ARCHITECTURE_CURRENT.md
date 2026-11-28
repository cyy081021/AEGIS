# 当前架构 · Core-A

## Core-A 实际运行路径

项目内的文档工作流和准备快照运行在同一个 Go 服务上。HTTP 服务校验请求，Workflow Core 管理定义与运行状态，既有 WorkUnit 调度器只处理绑定的校验 Job。材料导入、校验和带引用摘录完成后，汇合步骤逐条核对已有证据与观察的关联，生成可追溯的草稿。具名决定可引用该草稿固定的研究复核。项目 owner 对指定门步骤作决定，研究 Finding、Review 和 Acceptance 仍按研究档案 API 管理。后台处理复用 `AEGIS_WORKERS`，项目另需授予 `@aegis.scheduler` 编辑角色。前台仍使用原 17 个页面。[运行协调器](../internal/workflow/core_runner.go) · [工作台接入](../frontend/src/CoreA.tsx)

Context Manager 从固定来源、材料标题、双语文本块及固定版本的描述性邻居建立候选。快照记录最终交付的字节区间、内容摘要、遗漏原因和 fixture 预算。正文、转换文本、摘要与元数据各有独立表示。浏览器显示 `prepared`，实际模型调用从会话记录查询。Schema v6 在同一迁移事务内回填材料索引与成员代次。[来源准备器](../internal/contextmanager/context.go) · [ADR 0008](adr/0008-core-a-document-slice.md) · [阶段验收](VERIFICATION-CORE-A.md)

下文保留 v0.6 Preview 工作台的实现基线。


浏览器使用 React 与 TypeScript。Vite 从同一回环地址提供页面与会话入口。登录时网关用用户提交的 AEGIS 令牌向 Go 服务读取 identity，验证成功后在进程内持有令牌，给浏览器一个 HttpOnly、SameSite=Strict 会话 cookie。会话随网关重启失效，最长八小时。网关固定转发至单一本机 Go 源站，丢弃客户端传入的鉴权头。写请求校验来源和工作台请求头。模型凭据、PG 连接串及执行器启动设置由后端管理。

工作台通过 API Client 读取公共 API v1。URL 保存页面、项目及固定记录版本。项目上下文按身份和项目隔离；事件水位按此二者保存到浏览器会话存储。每次项目读取仍由 Go 在数据库事务内授权。切换项目或失去成员资格时，前端卸载原项目页面。网关和开发服务器面向本机单用户操作系统会话；多用户托管、SSO 和公网发布需要新的部署与身份契约。

Go 模块化单体继续使用 PostgreSQL schema 5。WorkUnit 使用持久化队列和租约；档案 Session 运行一次固定材料处理及一次模型调用。Capability Registry 登记本机受信处理器，真实文件校验由独立的 Execution Manager 管理。会话输出是草稿。研究判断来自用户在 Review Center 显式提交的具名复核。历史基准以随构建发布的测量数据展示。

| 入口 | 代码 |
|---|---|
| 回环网关、静态配置 | [gateway.mjs](../frontend/gateway.mjs)、[vite.config.mjs](../frontend/vite.config.mjs) |
| 身份、项目、事件与导航 | [main.tsx](../frontend/src/main.tsx)、[events.ts](../frontend/src/events.ts)、[API Client](../frontend/src/api.ts) |
| 材料、双图、证据和复核 | [研究页面](../frontend/src/research/index.tsx) |
| 会话、配置、能力、执行和目录 | [运行页面](../frontend/src/archive/index.tsx) |
| 可信运行与持久化架构 | [v0.4.1 架构](ARCHITECTURE.md)、[接口覆盖矩阵](WORKBENCH_API.md) |

## Core-A.1 检索读侧

Schema 7 增加项目内材料正文摘要索引，快照项可固定同文出处列表。`internal/contextmanager/grouped.go` 实现策略 2、3，`internal/server/core_retrieval.go` 对快照准备人的当前成员代次授权后分页读取。版本化的图、证据与复核仍由各自模块管理。工作台的新快照使用策略 3，旧快照仍按创建时的策略展示。

## Core-A.2

Schema 8 为普通材料增加项目内分块检索特征。快照可显式选择自然问句或汉字增强的词法策略。工作台仍使用 G2。多语言向量比较器在独立评估进程内运行；生产服务的模型调用边界与研究结论状态沿用既有契约。[架构决策](adr/0010-core-a2-retrieval.md)

## 双线阶段进展

C04 的新增可运行入口为项目级语义索引与固定查询快照。Context Inspector 显示选入、版次和预算原因。G7/G8 的留出成绩、剩余误选与适用范围见[本分支验收](VERIFICATION-CORE-A3.md)。

C02/C03 已有独立的固定来源多轮会话和不可变清单。Agent Console 可恢复历史并查看每轮实际输入。真实模型、确定性模型、归档兼容及剩余边界见[本分支验收](VERIFICATION-CORE-B.md)。

## Core-C.0 固定来源联调

Context Inspector 从本人的准备记录中显式固定摘录。Context Manager 保存原始范围、材料与摘录摘要、登记时的版次、编码器和检索策略。Agent Runtime 在每轮接纳事务内复验绑定，并将调用 ID、有效消息与快照关联。基础库、语义检索、会话和摘录绑定共用一次迁移事务。实际链路与兼容入口见[接口契约](core/CORE_C0_FIXED_CONTEXT.md)和[验收报告](VERIFICATION-CORE-C0.md)。

## Core-R.1 固定本地实验

现有工作流 v2 将有序制品身份、版次、摘要与长度固定到项目内。已授权操作者另行接纳执行，终态事务统一记录原始输出、解析制品和直接父项。复测和精确证据关联进入 Research Store。自制 ELF 结构读取与计数共用一个已核实程序，分别使用受限子进程的两个固定入口。现有会话、模型实际输入账本及其 v1 回执继续沿用。[六组契约与实测](VERIFICATION-CORE-R1.md)

## Core-C.1 新版固定来源与容量

Context Manager 在同一快照身份和成员代次上接纳 Material、Artifact、Execution 输出及 Observation 的固定版本。Core-B 保管每轮最后的消息、部署与结果绑定、预算计划和模型回执。Context Inspector 可以按 Invocation 编号核对准备、派发及回执，对照原生计数与供应商报告。普通档案和实验记录草稿经同一 Conversation 派发。[接口说明](core/CORE_C1_FIXED_CONVERSATION.md)

## Core-C.2 会话资料生命周期

普通文档会话可选择有原始父消息及固定版本出处的抽取式历史摘要。跨会话使用绑定来源所有者、目的会话及成员代次，派发与结果提交分别复查。私有的大响应进入已有 Blob Store；调用账本保留完整接收状态及读取权限。[生命周期接口](core/CORE_C2_API.md)

## B06 公共内核产品集成

Agent Console 使用同一浏览器会话建立 C.2 历史授权，在 A06 交接中查看原文，并用 A07 显式选择固定版本及字节范围。Context Inspector 使用既有 Invocation 投影区分历史和当前正文、正式结果、原始行动、容量及供应商回执。Execution Center 连接固定研究运行、Invocation、R.1 输出及 Observation，Capability Center 保留独立健康与授权。人工门禁继续使用 Workflow 的具名决定入口。 [产品验收](VERIFICATION-B06.md) · [公共内核差距](B06_PUBLIC_CORE_MATRIX.md)
