# Core-B 固定来源文档会话验收

基线 `66d1f49c43fb706676fa4c20cdbfa2976b8c4cf1`。分支 `dev/core-b-fixed-conversations`。工程提交 `7d0909e22d26a1ffbdd3857a541c4b4f970c50c9`。

**固定来源多轮会话切片通过工程验收，可以进入 Core-C 的接口联调。** 验收覆盖本地模型和确定性模型、真实 PostgreSQL、Chrome 与旧 Archive API。C02、C03、C04、C09 的完整验收和人工专业签收继续开放。

## 接口与实现

| 对象 | 交付 |
|---|---|
| Agent Factory | 按项目发布、预览、列出及回读不可变清单。清单固定 profile、角色、模型、提示词、配置版本和能力描述。引用的能力和调用模型分别授权。 |
| Runtime | 创建、继续、分页读取和关闭同一会话。每条用户消息对应独立 invocation，历史草稿引用保留每一轮当时的固定材料和来源序号。 |
| 检查点 | 接纳事务写入固定输入、摘要、用户消息、审计与幂等键。调用前记为 running。重启可执行已接纳且确认未发送的轮次，已发送且结果未知的轮次进入 unknown。停止可以取消本地请求，晚到结果不得写入消息。 |
| Agent Console | 选择或发布清单、固定材料、三轮对话、模型草稿及引用、实际输入、历史与刷新恢复。 |
| 单机负载 | PostgreSQL 事务控制每项目两次、全服务四次在途调用，保留连接供读取、撤权、停止及审计使用。 |

[API、状态与迁移说明](core/CORE_B_FIXED_SESSIONS.md) · [存储与接纳](../internal/coreb/store.go) · [实际输入](../internal/coreb/input.go) · [调用与恢复](../internal/coreb/invoke.go) · [前端](../frontend/src/DocumentConversation.tsx)

## 验收矩阵

| 检查 | 结果与证据 |
|---|---|
| 固定配置与角色 | 分析、审阅、报告三份清单使用同一运行时。修改自定义 profile 的模型和系统指令后分别发起真实调用，旧清单摘要和实际输入保持固定，新清单使用新配置。预览新增授权数为零。[验收脚本](../integration/core_b_acceptance.py) |
| 接纳、追加及可追溯性 | 三个并发相同首请求仅产生一条调用。重复消息命中原 request_key，过期 revision、跨项目引用及他人会话遭拒。对每轮核验实际消息数组及 SHA-256，历史数组为下一轮输入前缀。分页读取与完整记录一致。[原始结果](verification/core-b/verified.json) |
| 失败、停止与恢复 | 分开验证 refused、invalid_output、provider_error、revoked 和 unknown。强杀主进程前同时制造 accepted 与 running，重启后前者原 ID 执行一次，后者仍只有一条用户消息。关闭会话阻止追加；审计提交失败回滚整轮写入。[实库回归](verification/core-b/recovery-and-capacity.log) |
| 授权代次 | 在真实 HTTP 调用卡住时撤销并重新授予模型权限。记录的请求消息与服务收到的数组一致；返回的草稿被丢弃，外呼共一次。删除并重新加入的同名成员也无法读取原私有会话和输入。[撤权实测](verification/core-b/inflight-grant.log) |
| 并发快照 | 确定性地在读取会话头与读取消息之间关闭会话，旧实现可返回 open 和已终止的 unknown 调用。改用同一可重复读事务后，同步用例只读到完整旧检查点或后继检查点。[修复前反例](verification/core-b/mixed-checkpoint-before.log) · [修复后实测](verification/core-b/recovery-and-capacity.log) |
| 真实本地模型 | 使用历史部署中的 llama.cpp、Qwen2.5-0.5B-Instruct Q4_K_M 和自制 Widget 手册。三轮分别发送 3、6、9 条消息，均返回 plain text 并引用第 1 份材料。观测耗时 1.32、1.08、1.17 秒。限一份手册、一条真实模型链路。[输入摘要、模型/服务 SHA、原始草稿](verification/core-b/local-final.log) |
| 浏览器 | 真实 Chrome 对 Go 和 PostgreSQL 完成三轮、刷新及结束，旧 17 页同时覆盖 10,000 节点图、恢复、跨项目与撤权。[专项](verification/core-b/browser-final.log) · [截图](verification/core-b/browser/restored-conversation.png) · [17 页回归](verification/core-b/browser-history.log) |
| 迁移 | 旧程序生成基础 schema 8 历史材料和 Blob；Core-B 组件 v1 安装、重复执行、DDL 故障回滚、前后配对备份独立恢复和原文哈希比较通过。新增会话数据、不可变清单及消息也在另一个恢复库逐项核对。[历史库](verification/core-b/migration-final.log) · [会话恢复](verification/core-b/verified.json) |
| 历史兼容 | v0.1.1–v0.4.1 短套件、Core-A 工作流、A.1 历史来源、A.2 迁移通过。旧档案测试再次验证角色及权限变化、拒绝和不可信资料隔离。[短回归](verification/core-b/prior-short.log) · [旧档案](verification/core-b/archive-final.log) |
| 工程检查 | Go vet、race 全包、前端类型检查与生产构建、Lint 和单元通过。[Go race](verification/core-b/go-final.log) · [前端构建](verification/core-b/frontend-ledger.log) · [单元](verification/core-b/frontend-unit-final.log) |

## 短批次性能

同机 WSL、Go 服务与 PostgreSQL，按项目鉴权并写入审计。以下是确定性模型的 3 轮 × 8 次测量，按真实 HTTP 操作的耗时取最近秩。客户端观测等待包含轮询间隔。真实模型耗时见单独记录。

| 操作 | P50 | P95 | P99 |
|---|---:|---:|---:|
| 预览装配 | 4.13 ms | 4.91 ms | 5.12 ms |
| 接纳并创建会话 | 10.63 ms | 12.56 ms | 14.28 ms |
| 接纳后续轮次 | 10.15 ms | 14.85 ms | 16.03 ms |
| 客户端观察到第二轮完成 | 44.84 ms | 47.28 ms | 88.67 ms |

[机器环境、逐次测量、恢复记录和统计](verification/core-b/verified.json)

Factory 另以 0、1、4、8 个固定组件做装配实验，每档 3 轮 × 8 次。P95 分别为 5.23、5.90、6.20、6.91 ms。三种角色共用 domain v1，发布 v2 后旧清单和 editor 授权仍逐项一致。[96 个原始样本](verification/core-b/factory-raw.json) · [分位数与固定版本核查](verification/core-b/factory-summary.json)

## 复跑与边界

```sh
go vet ./...
go test -race -count=1 ./...
python3 integration/migration_core_b.py
python3 integration/core_b_acceptance.py --out /tmp/core-b-samples.json
python3 integration/core_b_revocation.py
python3 integration/core_b_factory_benchmark.py
python3 integration/core_b_local_model.py --server "$LLAMA_SERVER" --model "$MODEL_GGUF"
python3 integration/browser_core_b.py --windows-browser
npm --prefix frontend run lint
npm --prefix frontend test
npm --prefix frontend run build
sh integration/verify_v041.sh
```

此切片以材料的稳定 ID 固定普通文档正文，暂不支持按来源类型任意组合及自动检索。输入预算按序列化字节执行。生产 Tokenizer、跨会话事实、动态预算、历史压缩、完整可组合依赖解析、通用 Agent 运行循环和全量功能关闭仍有独立验收项。会话的显式停止与系统重启已验证，外部结果不确定时保留 unknown。工作单元和 Finding 的审批仍走各自的历史接口。Core-C 开始时应按 ADR 0011 对两个迁移顺序、配对恢复及从检索快照到实际输入的授权与来源绑定统一复核。延期长稳和人工签收仍开放。
