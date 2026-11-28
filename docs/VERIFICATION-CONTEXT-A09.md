# AEGIS A09 渐进式资料读取验收

A09 在 `dev/context-progressive-reading-a09` 开发。A08 验收 `1b82471e4302985d918a2118460c5b45db2abdb9` 与 B06 验收 `468173b7ac6b2f04b77e00edf1221cfa144eba8a` 的本地联合提交为 `df9a28a3de9aeab3c839e15c6919a44a0ada8ae2`。工程提交为 `08967e9a4ea21a06ab4056699779022e65abcde2`。

## 交付与真实链路

v2 普通文档反馈新增显式 `confirmed-ranges@1`。模型用原有 `read` 句柄提出只读需求，会话所有者结合目录的固定身份和已覆盖字节范围，确认需要的原文。现有追加事务验证此前 Invocation、会话修订和独立权限，经已有固定来源、容量与派发前 Fence，将精确片段送达下一轮。确认内容纳入请求幂等摘要。旧模式、结果 Schema 与生产默认沿用原契约，无新迁移。[接口与 B06 接入](core/CONTEXT_PROGRESSIVE_READ_A09.md)

实库夹具先提供有限摘录，目录另含定位项。两个补读提议分别经明确确认后送达，第二次在 Go 服务重启后继续。保留了先前有效消息字节、摘要、提议 Invocation 和修订。相同固定来源通过 A05 精确别名跟随当前引用，没有重复发送历史副本。每次 `confirmed_ranges` 都与固定范围、记录摘要、当前引用及接收端真实收到的正文对应。定位项没有正文。区间覆盖状态分别为未交付、部分和覆盖批准范围。只完成装配时记录 `prepared`。

20 项拒绝测试通过，覆盖未确认、过期提议、错误版本或摘要、未经提议的句柄、仅定位、越界、UTF-8 截断、重复或交叠、跨成员和撤权。原件丢失、损坏分别返回 409 `feedback_original_missing` 与 `feedback_source_integrity`，无新增调用。恢复正确原件后可继续。容量负例需 **5,407 Token**，超过 **3,332 Token** 的可用输入预算，Invocation 为 `input_rejected / budget_exceeded`，派发数为零。

用 A08 完整 SHA 构建旧服务，对同一测试数据库的新模式会话尝试无确认推进，返回 409 `feedback_disabled`，派发数为零。普通旧反馈仍可按原入口读取预批准片段。[逐轮请求、回执和拒绝](verification/context-progressive-a09/e2e.json)

## 读取量、装配与容量

Windows 11 WSL2 上的真实 Go／PostgreSQL、外置 Blob、固定本地 Tokenizer 与确定性接收端。窗口 4,096，输出预留 700、安全余量 64。接收端记录 8 次产品请求，真实模型生成 0 次，A09 夹具工具执行 0 次。

| 指标 | 初始预览 | 确认补读 1 | 确认补读 2 |
| --- | ---: | ---: | ---: |
| 新增确认正文 | — | 35 B | 28 B |
| 有效消息字节 | 3,611 B | 6,421 B | 9,239 B |
| HTTP 请求正文 | 5,255 B | 8,065 B | 10,423 B |
| 本地精确输入 Token | 846 | 1,680 | 2,525 |
| 追加到接收端 | — | 106.03 ms | 130.59 ms |
| 工作视图装配 | — | 0.964 ms | 1.896 ms |
| PostgreSQL 调用 | — | 143 | 174 |
| PostgreSQL 逻辑页访问 | — | 5,013,504 B | 9,347,072 B |
| 原件读取调用 | — | 11 | 19 |
| Blob 校验遍／交付遍 | — | 1,421 B／1,421 B | 2,509 B／2,509 B |

计时窗包含追加与派发前重验，到确定性接收端为止。PostgreSQL 调用和逻辑页访问取 `pg_stat_statements` 增量，Blob 和装配取 A08 的临时测量探针。原件仍按已核准的安全边界整件校验，物理读取与实际传给接收端的片段单列。每个确认点仅测一次，延迟不用于性能趋势判断，目录存在也不用于判定上下文是否充分。

## 回归与收尾范围

```sh
go vet ./...
go test -race -count=1 ./...
sh integration/verify_v041.sh
go test -count=1 -v -run 'TestCompact|TestResearchStateDispatch|TestHistory' ./internal/contextmanager ./internal/coreb
python3 integration/context_progressive_a09.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" \
  --legacy-server "$A08_SERVER" --out /tmp/a09-e2e.json
python3 integration/counter_research_b04.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" \
  --a06 --compact-context --context-window 16384 --out /tmp/a09-a06.json
python3 integration/context_history_a07.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" \
  --context-window 4096 --out /tmp/a09-a07.json
python3 integration/context_history_a08_catalog.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" \
  --out /tmp/a09-a08.json
```

A05 原 8K 封存工作视图、A06 交接与真实 stderr、A07 的 22 项负例、A08 目录生命周期与 13 项负例均通过。原 A08 性能样例继续使用已封存数据。[A05](verification/context-progressive-a09/context-tests.log) · [A06](verification/context-progressive-a09/a06-regression.json) · [A07](verification/context-progressive-a09/a07-regression.json) · [A08](verification/context-progressive-a09/a08-catalog-regression.json) · [历版短回归](verification/context-progressive-a09/short.log)

**已达到普通固定文档的渐进读取工程边界。** 公共内核仍需闭合启用该功能时的工作台确认交互和对应显示验收。真实模型能否提出有价值的补读请求、跨 A08 历史目录的直接串接、跨范围编排及长期记忆／多 Agent 保留独立阶段。256 条历史消息、16 项来源、单直接授权和成功前缀原规则继续适用。历史成绩和 Core-C／Core-D 正式判定沿用原记录。[Context 能力矩阵](core/CONTEXT_CAPABILITY_MATRIX_A09.md) · [证据校验清单](verification/context-progressive-a09/SHA256SUMS)
