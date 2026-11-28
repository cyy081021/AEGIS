# AEGIS A06 Context 生命周期与跨会话资料交接验收

基线为 A05.1 验收 `d8c2165f4877e3fe8becc5992e5699251e8903d0`，工程提交为 `370ddb3dc12ef18c8a187eba501cc13115f9512f`，分支为 `dev/context-lifecycle-a06`。本轮为限定工程验收，模型接收端返回确定性夹具。调用外部供应商 0 次，未使用云端凭据。

## 工程结果

| 验收项 | 证据与结论 |
| --- | --- |
| 生命周期与职责 | 核对 C.2、A01–A05、固定来源和原件读取。复用既有存储、HistoryGrant 和 Invocation。添加 `context-history-handoff@1` 查询契约。 |
| 跨会话资料交接 | 普通文档会话按授权读取已完成前缀。历史轮各自的 #1 恢复制品 v1 或 v2，分别核对字节和两个摘要。另读取一条历史原始消息并复算摘要。源和目标固定 Manifest 分别为 v1 和 v2，目标原文均保留。 |
| 历史观察、反证、未决项 | 正常计数与反例均完成正式产品调用。正常输出 blue=2，反例 blue=1，输入均要求蓝色重复项计 2。交接保留源轮的已登记观察、执行、版本、内容和未决项。测量记录沿用原有 `unclassified`。显式 `refutes` 的保留另用定向夹具验证。 |
| Unknown 和权限 | 确定性接收端触发一次真实产品派发后的模拟传输失联，原账本为 `unknown`。交接只呈现该状态及定位。越界读取该轮原问题返回 404。两种试验均验证读操作前后目标会话不变，未产生附加派发。 |
| 访问控制 | 跨项目、其他会话所有者、成员代次变化后重授均 404。撤销授权后原文、来源及摘要均 403。项目外身份直接读 Blob 也为 403。 |
| 原件缺失、损坏及恢复 | 对真实外置 Blob 独立注入缺失与字节修改，两种均返回 500 且无正文。恢复正确原件后，与故障前读取结果一致。正常计数的 PostgreSQL/Blob 配对备份从另一数据库恢复 2 条执行和 3 条 Invocation，未新增调用或执行。 |
| stderr | 实际执行中，B05.2 同一固定计数器夹具的 52 字节捕获经正式路径送达。计数后结构读取同时验证 0 字节的 `empty_verified`。截断、仅定位和未采集通过定向呈现测试。 |

[生命周期职责、接口与范围](core/CONTEXT_LIFECYCLE_A06.md) · [正常控制原始记录](verification/context-lifecycle-a06/normal.json) · [反例原始记录](verification/context-lifecycle-a06/counterexample.json)

## 正式有效消息与 stderr

原 B05.2 收据由 `47ec5a293406bc1a3cd2fddb3ca6443e452619d0` 提供。A06 在隔离项目中重建同一诊断文本和输入，保存新 Execution 与其输出。非空捕获的 SHA-256 为 `15db01a9242d5e8edaad537974432a100a57fae2c88ba9d4dce3c5c63b5ecd98`，范围为 `[0,52)`。程序从新执行回执验证成员身份，从 Artifact API 读取原件，并检查 Provider 原始 HTTP 请求与 Invocation 的有效消息逐项相同。`stderr/0` 当前引用与固定版本、实际执行 ID、原始摘要和片段摘要一致。空捕获保留原件和零长度，有效消息没有正文引用。

显式开启的 `context_stderr` 仅在选用 `experiment-evidence@1` 时有效。真实 52 字节与真实空原件在相同正常运行中验证。定向单测验证截断标志、仅原件定位和未采集的区别，实际截断进程未进入此次产品链路。该轮没有验证模型对 stderr 的语义使用。

| 测试部署 | 有效输入 Token，逐轮 | 结果 |
| --- | --- | --- |
| 正常控制 16,384 窗口 | 2,085／5,195／7,953 | 3 次研究调用，2 条真实执行 |
| 反例 16,384 窗口 | 2,084／5,214 | 2 次研究调用，1 条真实执行 |
| 正常控制首次 8,192 窗口 | 第三轮输入被拒，2 次调用到达接收端 | 可用输入为 7,428 Token，第三轮无供应商回执 |

容量数据由固定 Qwen GGUF 的本地 Tokenizer 与 Chat Template 测量。16K 用于独立的 A06 请求，正常第三轮可用输入 15,620 Token，保留 700 输出 Token 和 64 余量。A06 的历史夹具和来源发生变化，第三轮增长不能单独归因于 stderr。[首次 8K 拒绝](verification/context-lifecycle-a06/initial-8192-rejection.json)

## 复验

```sh
go vet ./...
go test -race -count=1 ./...
sh integration/verify_v041.sh
python3 integration/counter_research_b04.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" \
  --a06 --compact-context --context-window 16384 --out /tmp/a06-normal.json
python3 integration/counter_research_b04.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" \
  --a06 --compact-context --variant --context-window 16384 --out /tmp/a06-counterexample.json
```

两组 A06 联合测试、`go vet ./...`、`go test -race -count=1 ./...` 和 `sh integration/verify_v041.sh` 均通过。定向测试复验 A05 原 8K 封存重建、授权 Fence、截断与未采集、历史反证。实测在 Windows 11 的 WSL 中使用 Go 1.26、PostgreSQL 18 和本机 llama.cpp `b12681-d141011c2`。试验使用独立 PostgreSQL、Blob 和已有本地确定性接收端。A06 对源轮进行只读交接，继续复用 C.2 成功前缀授权。历史视图按需返回正文，服务侧沿用有界前缀完整复验。

[定向测试](verification/context-lifecycle-a06/focused.log) · [竞态测试](verification/context-lifecycle-a06/go-race.log) · [历版短回归](verification/context-lifecycle-a06/short.log) · [证据校验清单](verification/context-lifecycle-a06/SHA256SUMS)

## 本轮边界

`research-view-compact@1` 和既有 A05.1 封存质量记录沿用原结论。交接无需迁移。无成功前缀的会话、跨会话 unknown 动作恢复、读取视图自动进入新轮和生产模型质量均未验收。真实模型费用为零，延期长稳与独立人工签收仍开放，Core-C 综合质量和 Core-D 准入沿用原结论。
