# Core-C.2 接口与运维

## 在普通文档会话中使用摘要

以下路径均相对 /v1/projects/{project}。操作沿用当前身份、项目、会话所有者及成员代次。选择摘要或授权属于显式操作。旧版交互可以继续沿用原请求。

| 方法与路径 | 请求及结果 |
| --- | --- |
| POST /conversations/{id}/history-summaries | 提交 request_key、through_seq。through_seq 是成功用户与助手消息对的末尾偶数序号。返回版本、方法、原始及压缩大小、内容摘要、完整字典、按次序的角色和父引用。相同键与同一前缀可重放，改动前缀会产生冲突。 |
| GET /conversations/{id}/history-summaries/{version} | 重新校验成员代次、已使用的历史授权、父消息、实际固定来源区间和摘要后读取。 |
| POST /conversations/{dest}/history-grants | 提交 request_key、source_conversation_id、summary_version、summary_sha256。两个会话属于同一项目、同一所有者及有效代次。 |
| GET 或 DELETE /conversations/{dest}/history-grants/{grant} | GET 返回经过校验的版本。DELETE 撤销指定授权，新授权分配新 ID。 |
| POST /conversations/{id}/messages | 既有请求可选择 history_summary_version 和 history_grant_id。当前固定资料仍按 C.1 契约提交。 |
| GET /invocations/{id} | history_compression 保留同一当前选集下两种输入的字节数、SHA 和原生计数。history_grants 区分本次选入与传递依赖。output_receipt 标记字节接收、存储及模型结束状况。 |
| GET /invocations/{id}/output 或 /artifacts/{id}/versions/{version}/range | offset 默认 0，limit 默认 4096、最大 65536。返回半开区间、整件及片段 SHA-256、内容字节的 Base64 和表示类型。读取实验产物时可返回已登记的执行父项。 |

在现有固定来源接口中显式选择 fact 或 review 时，必须给出版本和出处。fact 固定图节点版次，review 固定复核 ID 与当时的 finding revision，并保留作者、判断、证据集合及支持或反驳关系。普通用户记录、模型草稿、登记事实及具名复核各自保留原身份。[版本化来源补充契约](contracts/core-c2.fixed-projection.schema.json)

每个摘要的 entries 保存唯一字节串，turns 从 1 开始引用字典，同一句话在不同轮次各保留一个位置。助手的条目保留模型草稿身份。过去某轮明确导入的其他会话资料用授权、来源版本、当次线上消息摘要和省略说明表示。新一轮可显式选择仍然有效的授权重新发送全文。缺少可核查的完整成对前缀会拒绝准备。单次处理上限为 128 个已完成轮次和 2 MiB；一次请求内校验的传递依赖也受限额约束。

选择一段私有历史后，后续回复、摘要和调用记录都继承相应的读取前提。撤权后仍可按页读取导入前的消息。曾依赖旧授权的派生记录保留旧 ID。重新授权须显式选择新 ID，受旧授权约束的整段会话不会重新开放。带授权的读取仅在事务内复用已核查结果。服务端保留既有审计和原始消息。

## 输出及存储

已完整接收的 64 KiB 以内响应沿用数据库内联记录。更大的原始响应进入同一个 Blob Store，在调用结果事务中登记私有清单。去重、项目配额、整件校验、备份及对象清理共用已有存储。公开材料清单不会列出私有输出。新记录的范围读取使用已登记整件摘要，历史 C.1 回执的 integrity_basis 明确标为读取时重算。当前 Provider 的 JSON 解析保护上限为 4 MiB，实际接收边界还受所配置的单件限额影响。内联兼容窗口为 64 KiB。超过边界或连接中断时记录已观察字节数及原因。完整接收后写盘或配额失败时记录可核查的整件长度和散列，原始响应正文可能无法恢复。旧有材料、已登记输出和原始对话继续保存。

## 数据库升级与恢复

基础 schema 9，fixed_context_schema 从 2 升至 3。停掉该库的服务及其他客户端，使用随 C.2 交付的 ops/blob_backup.py 对 PostgreSQL 和匹配的 Blob 目录成对备份，保留旧程序与文件。使用当前 aegis migrate 安装事务性迁移，再启动服务。C.1 二进制拒绝向新组件版本写入。离线升级要求数据库在切换期间持续隔离其他客户端。

恢复时使用 C.2 的配对恢复工具，在独立空库及独立 Blob 目录先验证清单、整件散列和历史接口。发布后新增的私有对象依赖新版清单；C.1 备份程序只认识早期清单。返回旧软件版本需要恢复升级前配对备份。C.2 未交付原地降级。旧调用保留原有输入摘要和数据格式，已有结果不会被回填推断的历史摘要或授权。
