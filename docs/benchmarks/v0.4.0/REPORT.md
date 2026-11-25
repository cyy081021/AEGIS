# v0.4.0 单机档案运行时测量

工程提交 `5eef98911a885143bf33cf1254a51073d45fc3e8`。WSL2 Linux 6.18.58.1、Intel Core i9-14900HX、32 个逻辑 CPU、Go 1.26.8、Python 3.14.4、PostgreSQL 18.6，测试数据库位于 tmpfs。三轮开始前两项长稳均已停止。

执行 `python3 integration/agent_benchmark.py --rounds 3 --samples 10`。每轮为每项操作采集 10 个样本。下表列出三个单轮统计值的最小值与最大值。P95 与 P99 按 nearest rank 计算，10 个样本时二者均落在当轮最慢样本。[逐样本秒数、逐轮分位数与吞吐](benchmark.json)

| 路径 | P50（ms） | P95 / P99（ms） | 串行速率（次/秒） |
|---|---:|---:|---:|
| 初始化会话运行时与恢复扫描 | 0.390–0.426 | 1.080–1.230 | 1933–2225 |
| 授权、读材料、编译上下文快照并提交读事务 | 1.070–1.112 | 1.952–2.002 | 827–862 |
| 已解析来源的纯提示词编译 | 0.011–0.016 | 0.029–0.040 | 59838–70837 |
| 在空目录内事务登记四项内置能力 | 3.900–4.024 | 4.609–5.831 | 244–252 |
| 会话提交至 HTTP 持久化确认 | 12.483–13.122 | 13.573–54.986 | 59.8–76.7 |
| 提交至客户端观察到终态 | 76.601–78.611 | 79.682–120.054 | 12.3–12.8 |

每次首次登记均使用独立且已迁移的空库副本，读取连接外的创建副本耗时排除在计时之外。纯编译的输出摘要与实库构建路径逐次比对。30 份会话均成功完成，引用正确，关联 WorkUnit 仍为 queued。端到端时间含轮询间隔。表中的速率为样本数除以该项目样本的耗时总和，未测生产并发容量。第三轮提交出现约 55 ms 的单个最慢样本，三轮数据不足以判定趋势。

## 本地模型样例

同一工程提交通过档案 API 将一份自制软件手册交给 Qwen2.5-0.5B-Instruct Q4_K_M。模型返回 “Widget manual v1: Supported format: plain text.”，引用来源 1，与原文一致。该次从提交到读取终态用时约 1.45 秒。模型与服务可执行文件的 SHA-256、有效消息、时间戳及草稿一并保存。[调用原件](local-model.json)

在较早的真实集成试跑中，模型达到 240 个生成 token 的上限，协议返回 `finish_reason=length`，平台将本次回复记为 invalid_output。调整摘要长度、明确引用序号并增加非空引用校验后，用同一模型重新验证了普通手册中的事实。该样例不涵盖一般研究质量。[截断时的真实返回](initial-truncation.json)

服务使用 llama.cpp b12681 的本机 CPU 实现。该 MCP 材料适配器涉及初始化、stdio 和只读工具调用。实现范围及复测入口见[能力契约](../../AGENT_CAPABILITIES.md)、[MCP 生命周期](https://modelcontextprotocol.io/specification/2025-06-18/basic/lifecycle)、[工具协议](https://modelcontextprotocol.io/specification/2025-06-18/server/tools)以及 [llama.cpp 服务文档](https://github.com/ggml-org/llama.cpp/blob/master/tools/server/README.md)。
