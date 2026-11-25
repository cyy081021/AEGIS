# AEGIS 方案 C

## v0.4.1 公共读取层

前端通过已认证的 `/v1` 读取身份、系统状态、功能和工作流目录，并从当前成员可见的项目列表进入项目。列表只返回导航字段。材料正文、会话上下文、草稿导出和具名复核在各自的详情入口读取。每次项目请求均重新校验权限。

当前 Agent Runtime 是**档案分析会话运行时**。调用者显式选择资料与预设，由服务执行一次固定材料处理及一次选定模型调用。当前 Workflow Engine 是**持久化工作单元调度基础**，负责入队、领取、租约、状态转移和审计。多步骤工作流及通用运行循环留在路线图中。展示目录、能力注册和项目授权分别维护。[ADR 0006](adr/0006-platform-contracts.md)

## v0.4.0 档案会话

HTTP 服务在同一进程组合三个 Go 包。agentconfig 从本项目固定版本及所选资料生成可重放的输入快照。agentcap 提供可信能力目录、独立授权以及只读材料工具。agentruntime 管理接纳、会话所有权、工具执行、模型调用和终态事务。模型接口可以由确定性替身或显式配置的本机推理服务实现。

服务先固化 actor、授权代次、配置和有序来源，再执行已选材料工具。每项能力使用独立授权，模型返回的结构仅含草稿文本及来源序号。会话可以关联同一项目已有工作单元。研究图、Finding 与目标验收继续由现有 API 独立维护。进程退出后，数据库会话锁释放，新进程把未完成调用收敛为 interrupted；其他仍在服务的进程继续持有自己的调用。[架构决策](adr/0005-archive-agent-runtime.md)

v0.3.0 继续使用单机 Go 模块化单体与 PostgreSQL。下列三个边界在 schema v4 中连接同一项目的输入、运行与人工判断。

| 模块 | 责任与持久化边界 |
|---|---|
| artifact | ArtifactStore 管项目、材料、不可变版本、配额和清单；BlobStore 流式写入与校验文件。旧 BYTEA 与原版本 ID 可继续读取。DB 和私有目录用同一存储身份配对 |
| execution / checktool | Execution Manager 单独审查项目执行授权，接纳固定工具和制品版本，记录环境、进程结果和资源。Executor 在数据校验后启动本机工具。原 workflow 按既有租约独立调度 |
| research | Finding 关联证据集合版本。支持与反驳证据可并存。具名复核及目标验收保留历史，更换集合使旧验收失效 |

schema v3→v4 的文件登记、执行授权及联合复核三段 SQL 在一个迁移事务中提交。文件落盘和数据库提交之间允许出现可回收的孤立文件，运维通过 `aegis blob-check` 对账。详细边界与故障语义见 [ADR 0004](adr/0004-local-runtime.md)、[本机执行](EXECUTION-v0.3.0.md)与[备份恢复](MIGRATIONS.md)。

## v0.2.0 基线架构

AEGIS v0.2.0 是单机安全研究档案与复核服务：Go HTTP API 在 loopback 上运行，PostgreSQL 保存项目数据和所有版本化研究状态。项目成员角色是用户授权边界；每项写入在同一事务中校验角色、保存业务对象并写入审计。数据库连接由服务进程持有，HTTP bearer token 映射为稳定 actor。

v0.2.0 在 v0.1.1 的材料目录与持久化模拟工作流上建立来源档案、双图和发现复核流程。研究图数据是描述性记录，不会触发执行器、命令或网络操作。任务仍只计算材料正文的 SHA-256；成功任务、节点类别或边关系均不会自动推导安全结论。

## 运行入口与模块

单个 `cmd/aegis` 程序提供 `version`、`init`、`migrate`、`serve` 四个入口。初始化和迁移以事务方式应用编号 SQL；服务启动只检查 schema，不自动升级。API 默认绑定 `127.0.0.1:8701`，只接受数字形式 loopback 地址。服务内可选单机派发器受 `AEGIS_WORKERS` 控制，调度 actor 仍受项目成员授权约束。

| 模块 | 当前职责 | 主要边界 |
| --- | --- | --- |
| `cmd/aegis`、`bootstrap` | 环境配置、进程装配、schema v1→v3 迁移及启动检查 | 组合模块；服务不隐式迁移 |
| `server` | bearer 认证、严格 JSON 解码、项目 API 路由和 HTTP 错误映射 | 向存储事务传递请求 actor，图路由在本包内处理节点与边的约束 |
| `catalog` | 项目、成员、材料、证据注记、项目一致性快照 | 旧材料和证据维持原语义 |
| `artifact` | 每个材料下的制品身份、BYTEA 原始字节、不可变版本与 SHA-256 | 每版本上限 1 MiB；文件名仅作显示元数据 |
| `server` 图路由 | Asset / Exploration 节点版本、固定版本边和逻辑归档 | 节点版本引用具体制品版本；图内容不执行 |
| `research` | ObservationEvidence、Finding、owner 复核、目标验收与读取分页 | 审核状态显式保存，不从任务或图自动推导 |
| `workflow` | 排队、租约、attempt、操作员状态变更、重试、模拟完成和可选派发 | 执行器仅生成材料正文摘要 |
| `platform` | 项目角色授权、事务审计和审计游标读取 | 业务写事务通过统一的 `Authorize`、`Audit` 协作 |

API 契约见 [INTERFACE_CONTRACTS.md](INTERFACE_CONTRACTS.md)，制品与双图细节见 [ARTIFACTS.md](ARTIFACTS.md) 和 [GRAPHS.md](GRAPHS.md)。研究状态模型的取舍与约束见 [ADR 0003](adr/0003-research-state.md)。

## v0.2.0 研究档案路径

1. editor 在项目下登记 Material，并将其作为 Evidence 的来源。
2. editor 为该 Material 保存一个或多个 Artifact 版本。内容按原始字节放进 PostgreSQL `BYTEA`，计算并保存 SHA-256；读取时重新校验。数据库备份同时包含原始制品与引用它的研究记录。
3. editor 在 `asset` 或 `exploration` 命名空间创建节点。每个节点版本固定引用一个制品版本；边也固定源节点、目标节点各自的版本。
4. editor 可把一份原 Evidence 与一个 observation 版本关联为 ObservationEvidence，二者必须归属于同一项目和同一 Material。
5. editor 建立 Finding，并固定其 goal 与 conclusion 版本。owner 提交具名 review，确认或反驳时一并保存将观察版本连到结论版本的有向关系。owner 可对已确认结果通过 GoalAcceptance 显式验收。新复核使旧验收成为历史，但不抹除它。

Finding 的领域状态是 candidate、confirmed、refuted 或 insufficient；后面三种只能经 owner review 建立。结论与验收都保留引用版本和理由，读取接口展示历史，逻辑归档不物理删除节点或 Finding。人工专业人员仍须判断证据相关性、研究目标范围和结论是否成立。系统身份校验和引用完整性本身不等于专业签收。

## 跨模块不变量

- **项目边界**：业务表通过复合键和外键约束项目归属；事务授权后才读写项目数据。跨项目材料、制品、节点或证据引用由 API 校验和数据库约束共同拒绝。
- **可追溯版本**：ArtifactVersion、图节点版本、边、证据链接、复核和验收都保留明确 ID / revision 引用；更新追加历史或使用 CAS，不覆盖旧研究版本。
- **审计原子性**：业务写入与 `platform.Audit` 在同一 SQL 事务提交，审计失败会回滚对应业务变化。
- **安全执行边界**：节点、边、文件名和制品字节作为数据保存，不作为文件系统路径或执行指令。唯一后台执行仍是原有 mock 工作流。
- **迁移一致性**：schema v3 将 003a、003b、003c 三份 SQL 作为同一事务步骤执行，最后推进版本；任一片段失败整次升级回滚。v2 升级与旧备份恢复流程见 [MIGRATIONS.md](MIGRATIONS.md)。

## 明确取舍与后续设计

制品放在数据库减少文件系统路径和备份协调复杂度，代价是数据库随二进制版本增长；每版本 1 MiB 的限制仅适合本阶段的小型材料。图对象采用固定版本引用、唯一图命名空间与游标分页，避免当前阶段引入通用图查询语言。复核和目标验收刻意由具名 owner 显式完成，而不是由任务状态或模型输出隐式触发。

当前进度和人工验收状态见 [路线图](ROADMAP.md) 与 [v0.2.0 验证记录](VERIFICATION-v0.2.0.md)；基准的测试负载及适用边界见 [BENCHMARK_SPEC.md](BENCHMARK_SPEC.md)。版本化研究状态是工程能力，不代表已发布专业安全能力。v0.3.0 的设计准入仅决定是否进入该版本的设计工作，不代表实现、验收或发布获批。
