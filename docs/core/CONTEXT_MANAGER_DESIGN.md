# C04 · Context Manager（P0）

**冻结目标**为项目内普通资料的检索、版本选择、按需读取和模型输入来源披露。检索候选、选入来源和实际调用分开保存。Core-A 先建立一次用户查询的可验证纵向切片；动态会话历史及跨会话检索仍属最终目标。

## 1　源码调用链与限制

现有会话通过 [Manager.Start](../../internal/agentruntime/manager.go) → [agentconfig.Build、readRef、Compile](../../internal/agentconfig/agentconfig.go) → [Manager.invoke](../../internal/agentruntime/run.go) → Provider。Build 接显式 refs，校验项目、配置及组件，预览最多 100 个来源；会话入口最多 16 个。默认 16,000、最大 64,000 的 budget 约束序列化字节。单项可因预算省略，最终整体超限仍可能失败。artifact 必须固定版本；旧内联内容可读，外部 Blob 历史快照通常只有元数据。finding 读取请求的当前 revision，已保存的旧会话不能通过重查当前 Finding 来重建。

[StreamTo](../../internal/artifact/stream.go)按项目和固定版本验证原件，兼容 inline、pg_chunks 和 file_sha256。[双图](../../internal/server/graph.go)引用固定版本的两个端点，按节点 ID 得到的邻边可属于不同历史版本。[上下文投影](../../internal/server/context_contract.go)从历史 snapshot 与有效消息推导内容形式、遗漏和 call_recorded，输出受限。当前没有项目全文索引、按调用的 token 预算、历史摘要库或独立检索评估。

## 2　来源层、身份与数据关系

| 层 | 输入与信任边界 | 固定引用 |
|---|---|---|
| 项目档案 | 材料原文、Artifact、双图、Evidence、Finding 及具名复核。模型草稿只作为带作者类型的材料。 | Material/Evidence 的 ID + 捕获字节摘要；Artifact/图节点 ID+version；边 ID+两个端点版本；Finding revision+证据集合版本及具名判断 |
| 任务 | 显式工作目标、资料导入记录、已提交步骤的输出。依赖顺序不改变资料可信度。 | run/step/attempt/checkpoint 或历史 Job ID 和选定结果摘要 |
| 会话 | 本轮用户问题、其明确选取的历史消息及已有归档。重开会话时按新身份重新过滤。 | conversation/message 序号或既有 archive_session 来源投影及捕获摘要 |
| 专业知识 | 人员批准入库的说明文档和术语表，按普通材料索引，保留适用版本、作者与来源。 | project + Artifact version + 章节/字节范围 + 领域分类版本 |
| 执行观察 | 来源为受信只读文件校验、环境及原产物。exit 状态与观察内容分开。 | execution ID、环境/工具版本、不可变产物版本、原始摘要 |

新增 context_source_versions 保存项目内源签名、分类、表示、更新时间及阅读所需权限。通过各类型关联表用复合外键约束来源，通用字符串 ID 不能单独作为权限依据。无版本号的材料/证据冻结时持有捕获字节与 digest；变更后的内容创建新捕获。context_chunks 以 (project,source_version,chunk_no,transform_version) 唯一，存原始半开字节范围、派生文本摘要、索引词、来源等级；产物有独立存储配额。context_snapshots 保存一次选择的 query_digest、索引水位、policy/tokenizer 版本、限额、结果摘要与状态；context_snapshot_items 保留排序、命中和遗漏原因、摘要来源和投影。涉及私有聊天时加主体/会话约束；独立用户的消息不会因同属一个项目被混入查询。

context_summaries 的每个版本必须引用父条目/范围、生成者、方法及文本摘要，失去任一父来源权限则不再提供摘要。汇总证据时并列支持和反驳项；事实层只导入带来源的存档记录，输出标出候选、观察、已复核或失效。新证据使旧验收失效时，历史输入仍可解释，新的查询采用现时有效性并列出依据。

## 3　检索与按需读取

1. 解析请求与当前成员身份。允许显式固定引用、普通文本和编译期的描述性关系过滤。未授权项目在取得候选（含计数、排名、摘要）前拒绝。取一次索引水位；输出记录正在索引、被省略和不可读三种情况的可披露投影。
2. 精确通道用 (project,kind,id,version) 或固定键加 B-tree。全文通道在已授权、适合文本处理的块上使用 PostgreSQL tsvector/GIN 与参数化 plainto_tsquery；索引配置与转换版本绑定。英文词级和中文确定性分词／双字切分各留固定测试例，查询与索引用同版本。关系通道按项目、图种、关系白名单和两个端点版本只读查询，最多一跳、每种策略限定候选数，遇重复边或循环按版本引用去重。报告包含过滤后的可披露命中原因。
3. 固定优先级为显式引用、精确匹配，然后合并全文与关系排名。初始实验各通道取前 20，按固定权重的倒数排名融合（默认均为 1，分母 60+通道名次，名次从 1 起），并以 source_kind、source_id、version、offset 稳定拆平。对相同源版本和重叠区间合并，内容相同但来自不同记录时保留全部可引用出处。同一 ID 的新旧版本以及相反证据不能互相覆盖。
4. 大制品先取元数据、长度、媒体类型及 digest。已建立且已验真的分块索引可按范围取得块并核对块摘要。初次建索引时用 StreamTo 流式送有界缓冲的转换器，等**整件校验成功**后才发布块清单；损坏、撤权、配额或截止时间触发丢弃暂存。现有流接口没有随机范围证明；没有验证过的块清单时，只允许受配额的完整校验扫描或退回 metadata_only，不能声称读取了原文。路径留在 Artifact Store。二进制、未知格式或无受信转换器只给元数据，解析器不得执行文档内容。
5. 选取内容只通过预算器。产出 `raw_content`、`transformed_text`、`summary`、`metadata_only`；兼容旧数据保留 `unknown`。转换记录编码、原字节区间与算法；语义摘要存父引用和生成方式；预算省略作为 omission_reason 单独记录。在同项目跨会话读取已保存的事实和证据时重新核验权限、复核有效性和来源，拒绝可逆推出已撤权资料的计数或摘要。

Core-0 的[真实 PostgreSQL 小样](experiments/README.md)已分别测量排名与预算后的选集。固定实验中组合检索找齐两份资料，打包却漏掉主说明。对于需成对的已声明来源（例如勘误及原文），先按组分配最小可引用片段，再填充剩余内容。任一必需项无法放入时返回 budget_exceeded；可选命中发生省略时单列到 Inspector，禁止显示为完整覆盖。

Core-A 实施精确引用、材料文本的 PG 全文检索、固定版本一跳查询与最小抽取式摘要。大制品首段试验是一次受限的流式读取，超限仍可披露元数据。向量索引属于对比实验选项：先在同一金标上比较精确、全文、全文+关系，记录收益与成本，再决定是否引入；后续检索计划变化必须产生新版本。

## 4　真实输入、预算与生命周期

请求绑定模型身份、窗口 W、tokenizer 名称/版本/指纹、消息封装方式、输出保留 R 和安全余量 M。令 `T = tokens(供应商实际消息封装+系统提示词+用户问题+历史+选入来源+结构化输出描述)`。仅当 `T + R + M <= W` 才能发送。先计不可省略的基础消息，再按优先级装入证据块；截断在有效文本边界并登记原始区间，每次变更后重算所有消息，最后由调用入口复算。全部显式必需项放不下时返回 409 / budget_exceeded；可省略项登记原因。仅有字节数或未知模型分词器时允许做标明估算的预览，实际发送须有已固定且支持其封装的计数器。Mock 配独立、版本化的确定性 tokenizer；其数字不能当作真实供应商 token 数。

准备阶段 ready 表示快照已冻结，失败/取消／失权分别记 failed、cancelled、revoked。一次用户请求键最多对应一个准备结果。一次**实际调用**以 invocation ID 绑定一份不可变输入快照（context_snapshot_id）；重复使用选集时仍建立调用自己的输入记录。写入 effective_messages 的精确序列化字节、输入 hash、source 列表、预算和幂等记录后才调用 provider。对敏感内容使用受控存储、独立读取授权和保留期限。输入 ledger 的 recorded、真实回执、调用终态分字段；网络断开保留 outcome_unknown。已失权主体读不到历史文本。允许的审计投影仅保留时间、对象和原因；如保留期限要求清除正文，登记清除凭据并标明仅可核对摘要，禁止悄悄以当前内容补写历史。

## 5　接口、权限与一致性

| 拟议接口 | 冻结契约 |
|---|---|
| POST P/context-snapshots | editor 请求保存。字段 contract_version=1、request_key、query、source_refs、purpose、retrieval_policy_version、model_profile_ref。返回 201 {id,state,index_watermark,tokenizer_ref,budget,selected_count}。同键同指纹读回，同键不同参数 409。用户不可设置 actor、权限或信任级别。 |
| GET P/context-snapshots/{id}，GET …/{id}/items?after=&limit= | viewer 仅看其授权范围内的来源投影与理由，列表稳定游标；源 ID、排名或 omitted 数也受权限过滤。会话私有标志需匹配 actor/读授权。 |
| Inspector、调用回执 | 条目含 source_ref、original_sha256、representation、range、derived_sha256、omission_reason；调用上另有 context_snapshot_id、effective_messages_sha256、input_tokens、delivery_state。没有调用时显示 prepared，不能展示成已发送。旧档案继续走原 /agent-sessions/{id}/context。 |

Core-A 请求／响应分别按 [prepareSnapshot、snapshotReceipt](contracts/core-a.v1.schema.json) 校验。传入 material 或 evidence 的显式引用带捕获字节 sha256，Artifact/图节点/Finding 传 id 和固定 version（Finding 对应 revision）。请求以服务端认证项目为范围。条目准备状态 ready 与 Inspector 的 delivery=prepared 分属两轴。快照失败可记录 reason；接口失败返回公开错误，不伪造 ready 收据。

取候选和发布快照分别开短事务。发布前复核同一项目、版本摘要、成员代次、资料分类及父来源；失效则拒绝整次提交、不返回局部正文。耗时转换在两次检查之间用有界暂存，异常清理。成员代次跨删除重加单调变化，后台主体与资料所有者分别鉴权。实际调用入口再次核验源权限；已发送的字节无法收回，撤权后停止后续送达，迟到结果不得写回为有效产物。审计、snapshot 与条目同事务提交。索引落后时精确 pinned 读取仍可用；全文检索报告水位，不能把尚未入索引解释成“没有证据”。缓存按项目、身份及代次、固定版本和策略隔离。

## 6　迁移、交付次序及验收

v6 拟增加来源映射、版本化块、受限快照和对应索引，旧 snapshot/JSONB 及哈希原样保留。大体量索引分批按主键推进，在水位记录事务内发布进度，重复构建同一块不产生重复项。DDL 与版本号沿用现有迁移事务，单个大索引回填在迁移提交后单独恢复。备份 PG、Blob 与转换/分词器版本清单；验证独立恢复的旧服务能读 v5，升级服务能读回旧档案和新索引。索引可重建，历史实际输入不可通过重分词或检索重建。[共用验收门槛](CORE_ACCEPTANCE_SPEC.md)

实施顺序为固定来源规范、成员代次、授权读取、流式验证、索引/水位、确定性排名、预算计数器、快照和 Inspector 投影，再接会话调用。跨会话私有消息、模型生成历史摘要、供应商实分词及多模型效果在对应阶段逐项验收。

| 层级 | CX-01 验收 |
|---|---|
| 单元 | 中英混排、长 UTF-8、完全相同内容异源、相反证据、不同版本、摘要父引用、窗口恰好可容／多 1 token、输出预留、未知 tokenizer、超限和无权来源。任何硬约束不符则拒绝。 |
| PostgreSQL / Blob | 真实多项目同名材料、支持/反驳证据、两版节点、跨会话旧资料、索引延迟、在构建与调用之间撤权、16 MiB 文本和损坏块。验证跨项目泄漏数、来源错配及无效调用均为零；崩溃后的暂存可回收。 |
| 浏览器 | Inspector 区分正文／转换／摘要／元数据／未知、预算省略和实际输入。撤权清除原文与派生缓存；旧会话与新快照刷新和深链可各自恢复。 |
| Benchmark | 用盲测金标分别计 Recall@k、Precision@k、来源/版本正确率、必要证据遗漏率、预算违规数、P50/P95/P99、CPU/峰值驻留内存、PG/Blob 读取量；分大小、并发、冷热运行，方案门槛和分母见[验收规范](CORE_ACCEPTANCE_SPEC.md)。 |

C04 的 P0 表示与引擎并行设计和实施。只有记录了真实输入、权限和检索质量的相应切片可标记工程验证，完整 C04 保留跨会话、敏感保留与真实 tokenizer 门槛。
