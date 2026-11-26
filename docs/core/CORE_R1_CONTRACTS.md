# Core-R.1 公共契约与共享接口差异

基线为 ACR-01 a1666ba、Core-C.0 39e492d。本地已登记的五个工作树均干净，未发现实际 C.1 分支。由独立分支 dev/core-r1-research-contracts 实施；C.1 组合升级必须等其真实提交出现后验证。

## 先决兼容问题

C.0 的 bootstrap.Check 与 Core-B 的 CheckSchema 对基础 v8 有严格等值检查。仅增加独立组件标记无法阻止旧写进程启动；直接把基础版本改为 9 会导致新版程序也被旧版 Core-B 等值检查拒绝。本轮保留 Core-B v1 结构与完整性检查，显式纳入已协调的 v9。旧程序在升级前须停止，配对备份后迁移；已连接的旧进程不会定期重查版本。新旧写者不允许热混跑。C.1 如果改变基础版本或同一个固定快照接口，须先比较双方真实提交。C.0 的五条路径按旧程序实测并以 C.0 为中间站，再验证升 R.1。

C.0 的 fixed_context_snapshots.search_id 必填，来源是已选材料的 UTF-8 摘录。直接把 Artifact 的整数 ID 填进该列会混淆对象。C.1/R.1 共用 coreb_invocations 的 effective_messages/input_sha256 和现有 bindTurn 入口。新绑定应有明确命名空间、来源版次与表示，旧调用维持原语义。没有实际模型收据时只报告 prepared 或 dispatch_checkpoint；不会产生第二套会话账本。

## R.1a 冻结的公共边界

| 契约 | v1 保留语义 | 新版本与责任 |
|---|---|---|
| Workflow | 单 material_id、五个文档步骤、原 request fingerprint | 版本化定义声明输入角色/类型/基数；启动保存有序固定绑定。首个受控流程先核对输入，实验执行由具名人员显式授权和提交。工作流的输入核验完成与执行、研究签收分别记录。 |
| Policy / Profile | public-agent-policy@2 和 archive_draft 原字节、序号及摘要 | policy@3 负责不可信输入、独立授权及人工判断；业务 Profile 独立固定任务指令、允许表示与 result_schema_ref。冻结清单，不就地替换既有调用的模板。 |
| Provider / 结果 | 旧 provider 协议及 Summary/Citations 解码器 | 请求关联调用 ID、已编译消息与 Schema 版本；适配器独立验证 Schema 与输出上限。实验草稿只承载描述与可核验引用。拒绝不自动更换供应商，未知调用结果不重放。 |
| 显式固定来源 | v1 材料的固定收据、代次、UTF-8 区间、摘要 | 输入身份为项目内 kind/id/version 或不可变 digest；记录 role、representation、原始 SHA 与范围/摘录摘要，受权读取。制品原始字节、派生表示和 metadata 独立标记；二进制不得伪作文本。接受、固定与派发前分别校验代次。 |
| 执行与来源 | 真实旧 checksum 行继续引用其输入与实际记录的输出 | 人工从部署清单选择已登记摘要的固定适配器。输入、原始输出、解析结果和 Evidence 均为显式关联。旧行没有的成员保持未记录。 |
| 修复与复测 | 旧 Finding、Review、Acceptance 及状态按原版本解释 | 复测固定原版、修订版、协议、两个实际 Execution 和判定。测试账号只能提供工程复算证据。具名人工与工程验证的签收另列。 |

表中的新版描述包含 R.1a 的设计冻结。交付的 HTTP 工作流接受有序固定制品，具体角色组合由固定适配器在接纳时核对。按定义发布任意槽清单、Profile/Provider v2 的模型派发及新版会话来源组装仍待接入。已开放路由、保留的 v1 接口和设计 Schema 见[详细契约](CORE_R1_SHARED_INPUT.md)。

## 事务与发布

执行接纳在短事务中验证成员代次、两类授权、角色化固定输入及幂等指纹，并取得已有 Execution 的所有者锁；提交后运行本地固定工具。结果提交另开事务，复查权限/取消状态后写回原始与派生产物、来源成员和审计。恢复复用已有 Execution Manager 的所有者锁与 interrupted/unknown 语义。仅自制本地夹具可以进入此部署清单。未启用的适配器、新的能力授权、签收和迁移均不能通过模型文本自动创建。
