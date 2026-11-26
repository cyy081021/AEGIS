# 多语言检索 HTTP 与迁移契约

项目根路径为 `/v1/projects/{project}`。部署端安装 Python、NumPy、tokenizers、ONNX Runtime 和 [A.2 固定的本地文件](CORE_A2_PROTOCOL.md)，运行 `python ops/semantic_encoder.py --model-dir DIR --port 18871`，Go 进程设置 `AEGIS_EMBEDDING_URL=http://127.0.0.1:18871/encode`。使用权重和分词器前检查两个 SHA-256。端点固定为数字回环地址，禁用重定向，HTTP 客户端不读取环境代理。未配置时语义编码返回 503。浏览器仅连接 AEGIS 自己的 API。

| API | 身份与语义 |
|---|---|
| POST /semantic-index | owner 提交 material_id、手册族 family、语言 language、edition 和 current。原材料不可变。新材料先编码再事务登记；已索引的相同摘要复用向量。标记新当前版时，相同项目、模型、手册族和语言的其他版次归入历史。 |
| POST /semantic-searches | editor 提交 query、可选 strategy（g7 或 g8）、edition、historical 和 budget。默认仅看当前版；指定 edition 时允许新旧资料。budget 为预备文本的 Unicode 字符数，包含查询与分隔符。返回 201 和可恢复的查询 ID。 |
| GET /semantic-searches/{id} | 仅创建者在原成员代次仍有效时可读。每项含固定材料 ID、原文摘要、版次、语义/词法分值、综合分、入选或遗漏原因；选入内容有 UTF-8 半开字节范围。 |

每个模型版本的索引按项目、材料、编码器标识存放于 PostgreSQL。搜索先按版次判断适用性，再分别从两路取前 20，合并来源 ID。语义余弦保留原量纲，词法覆盖只加有限分。准备状态为 prepared、insufficient_sources 或 index_incomplete；返回未索引材料数。查询快照保存当时的正文和解释，后续重标版次不会改变历史。查询本身不调用问答模型。

默认 G7，G8 加入同手册族同版资料的双语段落互证。只在已有合格来源时，对异语言、互为唯一最近邻、段落余弦至少 0.70 且查询余弦至少 0.48 的候选放宽相对门槛。快照记录支持材料 ID 与段落相似度。Context Inspector 可选择策略并查看每条记录。检索未覆盖所有资料时，响应给出未索引数量。

新索引限单个非空 UTF-8 正文 32 KiB。更大材料通过已有 Artifact 管理并保留原接口。当前单机实现按项目扫描已登记向量，筛选后按需读取原文。索引全部来源的后台编排、跨模型自动回填及更大规模服务容量仍待评审。

## 迁移和恢复

`aegis migrate` 在基础 schema 8 的迁移事务和全局迁移锁内添加 semantic_schema v1、semantic_materials、semantic_searches、外键与快照保护触发器。旧材料不被自动指定版次或语言；登记由项目 owner 执行。重复迁移校验结构。用既有配对备份工具恢复到空库和独立 Blob 根目录。数据库备份包括向量及不可变查询快照，编码器权重在部署端按固定摘要另行配置。在旧服务上继续使用旧 API 不能撤销数据库中的扩展迁移。
