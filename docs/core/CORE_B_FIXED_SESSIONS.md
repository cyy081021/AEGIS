# 固定来源文档会话

Agent Console 的“固定来源文档会话”使用项目下的 `/v1/projects/{project}` API。已有 `/agent-sessions` 和历史深链继续读取原来的档案。工作流、会话完成、模型调用及 Finding 分别记录。

| 请求 | 用途与约束 |
|---|---|
| POST /agent-manifests/preview | 解析 profile 和固定版本，返回有效配置。预览授予的权限数为零。 |
| POST /agent-manifests | 项目 owner 用 request_key 发布 profile 的具体版本。相同版本返回同一清单。先在旧配置 API 上用 revision 发布新的 profile，再发布其新清单。 |
| GET /agent-manifests、GET /agent-manifests/{id}、GET /agent-manifests/{id}/versions | 查看清单、固定配置及同一 profile 的发布时间序列。列表支持 after 和 limit。 |
| POST /conversations | editor 或 owner 提交 request_key、manifest 的 id/version、首条 message 和非空固定 refs。另验 model.invoke 和配置引用能力的授权代次。 |
| GET /conversations、GET /conversations/{id} | 当前成员代次内查看自己的会话。列表支持分页；详情返回会话检查点、消息和调用状态。 |
| POST /conversations/{id}/messages | 提交 request_key、revision、content 和该轮固定来源。接纳后返回 202。每个会话同一时刻最多有一条未完成调用。 |
| GET /conversations/{id}/messages、GET /conversations/{id}/invocations | 以 after、limit 获取序号/调用 ID 升序的分页历史。 |
| GET /invocations/{id} | 返回参与请求的有效消息、UTF-8 序列化正文、输入 SHA-256、固定来源、实际模型以及调用状态。读取受项目、创建者及成员代次约束。 |
| POST /conversations/{id}/actions | stop、expected_revision 和 request_key 关闭会话。已记录的消息及调用可追溯。 |

发布清单固定了应用策略、用户模板、角色、目标、模型别名、能力描述和配置版本。旧配置中的任意 sampling parameters 仅供记录。部署端明确配置的本地聊天适配器使用其支持的参数。问题与不可信材料放在 user 消息中，应用策略和角色指令放在 system 消息中。草稿必须具有摘要及固定引用序号，写入 assistant 消息。平台不会据此变更研究结论。

每轮冻结本轮来源、此前消息及它们当时的来源、使用的模型，以及序列化输入和摘要。接纳与用户消息、审计记录一起提交。并发接纳使用事务锁计数，每项目最多两次、全服务最多四次在途调用，超额返回 429。读取会话头、消息和调用时使用同一数据库快照。外呼前持久化 running。重启时 accepted 可重新领取，running 在确认旧持有者离开后转为 unknown；同一外呼不会自动重发。人工结束已发出的调用时，系统保留未知边界并拒绝晚到的草稿。模型拒绝独立记录。

默认可用确定性模拟模型。真实本地适配器从服务的 `AEGIS_MODEL_ENDPOINT` 和 `AEGIS_MODEL_ID` 读取部署配置。固定清单的模型必须匹配该部署别名。验收所用 GGUF、服务程序和实际三轮输出见阶段报告。输入预算使用整个有效消息数组的 UTF-8 字节计数。供应商 tokenizer 预算、历史压缩和跨会话知识管理在 Core-C 核查。

## 组件迁移

基础 schema 为 8。现有安装先执行 `aegis migrate`，Core-B 的 v1 组件迁移持有数据库迁移锁，在独立事务中添加清单、幂等请求、会话、消息、调用和约束。历史 Archive Session、材料、外部 Blob 和证据不需要回填。为便于独立分支验证，版本保存在 `coreb_schema_marker`。兼容性只读检查在服务启动时运行，接着恢复待处理调用。迁移前备份整库与匹配 Blob 根目录，恢复到独立空库后核对内容 SHA-256。恢复旧程序前应使用升级前配对备份。Core-C 合并两线前仍须验证共同安装、两种迁移顺序及恢复后的接口兼容性。
