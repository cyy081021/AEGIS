# Core-C0 联合固定上下文验收

## 运行方法

在 `outputs/AEGIS-Core-C0` 下使用项目提供的双环境配置运行：

```sh
bash ../../work/dual-env.sh python3 integration/core_c0_joint.py
```

脚本用临时目录初始化真实 PostgreSQL，启动项目本地 G8 HTTP 编码器与可控 loopback Chat Completions 服务；不调用外网模型、不使用用户材料。脚本结束时清理临时数据库和服务。

## 联合路径覆盖

- G8 检索后只把请求中明确选择的候选和子范围固化到固定快照；快照读取回读摘要和摘录摘要。
- 错误材料 SHA-256、超出材料长度的范围、跨项目来源、跨身份读取以及未选候选都不能进入固定上下文。
- 真实 PostgreSQL 故障注入拒绝 `context.freeze` 与 `coreb.conversation.create` 审计插入；故障请求前后比对快照、绑定、会话、消息、调用及审计行数，并确认可控模型收到请求数没有增长。
- 对同一选集并发提交五次固化，所有响应返回同一快照 ID，数据库只增加一条快照和一条 `context.freeze` 审计，没有会话、消息、调用或 provider 请求副作用。
- conversation 首轮与追加轮次只绑定 `context_snapshot_id`，不传旧 `refs`。输入层 user JSON 的 `ref`、摘录、`sha256`、`byte_length` 与 `provenance` 对照 HTTP provider 实收 payload 和 invocation ledger。
- 首轮与追加轮次混传 `refs` 和 `context_snapshot_id` 均被拒绝，数据库计数和 provider 收件数不变。
- 保留模型调用前后 ledger 的 UTF-8 内容、input SHA-256、HTTP 请求原文和 provider `messages`：见 [`joint-wire.json`](joint-wire.json)。脚本验证 provider `messages` 与 ledger `effective_messages` 完全相等，并验证 ledger 原文字节 SHA-256。
- 重标并重新索引材料后，原快照和历史轮次的摘录、edition、模型输入保持不变。
- 覆盖模型调用进行中取消、runtime grant 撤回后恢复仍拒绝写入，以及主服务重启后把已发送调用恢复为 `unknown`；同一固定快照可从重启后的服务读取。
- 主服务重启前后比较 loopback provider 收到的请求总数；恢复 `running` 调用时没有重新外发。
- 检查调用阶段 `input_evidence`：provider 已收到请求但响应未记录时为 `dispatch_checkpoint`；成功回复写入后为 `response_recorded`。
- 成员撤权再授权（ABA）后，旧搜索和快照均不能被读取或用于创建新快照。

## 原始结果

本目录的 [`joint.json`](joint.json) 是通过后的短结果摘要，包含 PostgreSQL 版本、测试检查项、故障注入计数、并发固化结果、重启前后 provider 请求总数和快照摘要。`joint-wire.json` 保留了两个成功调用的原始 HTTP 请求正文、HTTP `messages`、invocation `effective_messages_utf8` 和 `input_sha256`，供逐字段与逐摘要复核；`joint-run.log` 保留命令输出。脚本在结束前确认两个故障注入约束都已清理。

本报告仅覆盖 Core-C0 固定上下文到会话调用的联合路径；旧 Core-B 取消及服务重启回归由统一最终验收另行执行。
