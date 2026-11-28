# AEGIS A03 研究状态 Context 验证

| 基线 | 提交 |
| --- | --- |
| A02 验收 | `2ad8499928ac34947226fd1dec7045ef00fda8ef` |
| B02 验收 | `91055623cfaecc74019a80fa6576b49dbb21015d` |
| A02／B02 共同祖先 | `33ebc0cc78724d8339e17f4c612969467d8c48e7` |
| B 线整合的共同提交 | `835da5e3f20a5d7b827a8c91e2ee888b90e13d66` |
| A03 投影与历史校验 | `f5913b49fd69f7d3b0e9c2ea3f1f0a853bd96d7c` |
| A03 用例与正式调用准备 | `ae9d367b8dfcf67a678c7fdf6ce81f2220a6e9a1` |
| B03 运行时工程 | `738e588fe97086d1e366cdb4173c8d21618da35f` |
| A03 与 B03 联合父提交 | `dbc7a41a790d484956089decb0ee49963ec67e0f` |
| 首次真实反馈工程 | `0f902b8985d1182e961a80f99a9505933c9981ba` |
| 补齐真实输入后的工程提交 | `536dc8990babddde3b89ba542e3daa41ca917029` |

独立分支 `dev/context-research-state-a03`，工作树 `outputs/AEGIS-Context-A03`。B 线拥有研究状态、执行接纳与迁移。A 线以已授权、已提交且带固定修订的记录生成 `research-working-state@1`。研究状态位于当前证据前，原问题和证据条目保持直接可读。其摘要独立于引用顺序，整份出站消息仍按既有完整消息口径计量。没有新数据库或对外 DTO。具体字段、未知语义和 B 线接线点见[工作视图契约](core/RESEARCH_WORKING_STATE_A03.md)。

## 可复算的工程证据

| 验收 | 结果 |
| --- | --- |
| 多轮引用、目标和当前版本 | 单测验证历史第 1、3 条用户消息各自的 `#1` 分别映射到当前 `#3` 和 `#2`。正文相同的另一执行或版本保留原身份。中文目标、条件、未决前提和草稿保持原字节。A02 的 UTF-8 尾段仍可复原，新的研究状态模式直接保留目标文字。 |
| 状态及证据 | 单测验证当前修订、已完成与未知、待处理、反证及精确字节绑定并存。缺失、可选、歧义、错误版本、错误执行、错误区间、损坏正文及外项目均拒绝。没有记录的预算或能力显式为 `null`。 |
| 读取与重启 | 真实 Go、PostgreSQL 和本地 TLS 夹具，重启前后历史读回一致。取走旧证据 Blob 后再次提交仅有新资料的当前轮，返回 409 `history_source_unavailable`，历史及派发数保持原值。恢复文件后续接成功；旧引用 `#1`→当前 `#3` 可从真实 Invocation 派发账本复算原对象及摘要。 |
| 撤权 | 上述实库用例降级之后对历史会话返回 403。再次授权仍返回 403，旧固定快照返回 404。单测核验派发状态过期、授权拒绝以及跨项目投影在 Fence 前被拦截。 |
| 历史与容量 | `go vet ./...`、`go test -race -count=1 ./...` 及历版短回归通过。I01 同一 TLS 夹具重跑，8,192 字节拒绝、旧 Manifest 漂移拒绝、16,384 字节配置下实际受理均通过。固定合成控制的有效消息 13,634 字节，完整正文 13,794 字节。 |

[原始权限及映射账本](verification/context-state-a03/history-parent.json) · [I01 联合 TLS](verification/context-state-a03/i01-tls.json) · [定向 Go 回归](verification/context-state-a03/focused.log) · [完整短回归](verification/context-state-a03/short.log)

## 真实反馈验证

真实验证固定在已有自制导出器的两项合成资料控制上。Cloud 测试使用独立部署和 Manifest，含最多三次 Sol High 生成、最多两次现有本地执行、120 秒业务停止条件。Provider 继续启用已支持的 `export-field-check@1`。模型实际接收的状态修订、固定来源、观察、完整请求和收据应同账核验。结果与故障按平台送达、模型使用及动作接纳分别归因。

首次完整运行通过正式 Go 服务、B03 运行、现有 Scheduler／Workflow／Execution 及已配置的 OpenAI Provider。三次真实 HTTP 200 分别绑定状态修订 1、7、13，输入 7,776／16,031／25,384 字节。第一次选择正常控制。第二次读到已提交的正常 stdout 和进程观察，选择尚未完成的缺标识控制。第三次收到负对照原始输出，指出空标识记录违背明确拒绝要求，提出结束。正常和缺标识两次退出 0 各引用自己的进程观察。历史第 3 条的 `#1` 在最后一轮正确映射到 `#3`，第 1 条历史 `#1` 指向当前 `#5`。Finding 与目标验收独立，Finding 仍为 `candidate`。终态和既有记录在应用重启后逐项一致。

模型在第二、第三轮指出正常输入只有 Artifact 版本与摘要，保留原值的比较缺少正文。这是平台材料交付缺口。模型正确保留了未知项。第三轮对缺标识的判断与正常 stdout 的字段排除判断按各自可用证据评分。早期正式测试的 HTTP 400 来自测试请求的顶层 Workflow ID 类型，修正为整数后才接入运行。另有一次已入账的 `before_send` 失败，无供应商回执，在确认原 HTTPS 路径可用后另立新运行。失败日志及原始状态都单独保存。

首次完整运行总计供应商输入 11,559 Token，输出 2,263 Token，其中推理 900。按公开的 Standard 短上下文及 30 分钟写入价估算 US$0.051523，账单未查。三次缓存命中均为 0，推理已经包含在生成总量中。[OpenAI 价目](https://developers.openai.com/api/docs/pricing)

[首次真实运行与 Provider 回执](verification/context-state-a03/first-live-run.json) · [状态、实际输入与收据逐轮对照](verification/context-state-a03/first-live-result.json)

修复后，已完成控制的输入正文与 stdout 同轮直供。读取路径核对实际 `execution_input_members` 和接纳时的输入版本、摘要及字节范围。当前输入超过原有固定引用限制时显式阻塞，避免用摘要或任意其他文档补位。回环联合用例三轮实际固定来源数 1／4／7，输入引用由无记录变为 `#4`，最后为 `#6/#7`。本轮保留首次模型答案，修复后仅再运行一个独立任务用于核查输入与输出能否用于比较。

| 修复后实际轮次 | 状态修订 | 有效消息字节 | 送达的本轮实验输入、输出 | 实际模型判断与建议 |
| --- | ---: | ---: | --- | --- |
| 1 | 1 | 7,776 | 目标条件 `#1`，已完成控制为空 | `pending`，选择缺标识控制 |
| 2 | 7 | 16,891 | 负对照输入 `#4`、stdout `#1`、退出观察 `#2` | `observed_nonconformance`，选择还未完成的正常控制 |
| 3 | 13 | 26,798 | 正常输入／stdout `#7/#1`，缺标识输入／stdout `#6/#3`，退出观察 `#2/#4` | 正常留存原标识及计数且排除了内部字段，缺标识输出违反拒绝条件，`finish` |

三次均为实际 HTTP 200 和通过结果校验的 `succeeded`。同一历史序号下的重映射保留各自固定身份。实际出站正文与现有 Invocation 账本逐字节一致。最后一轮逐项复算了模型引用的来源身份、摘要和范围，模型明确限定到两项合成输入、PIN 的构建及 `r1@1 linux/amd64` 环境。运行读取重启后一致、两次执行均走原 Scheduler/Workflow/Execution，Finding 保留 `candidate`。两次正式运行选择了不同的起始控制，后续建议依据已记录状态，终态均保留真实运行输出。

修复后供应商输入 12,534，输出 1,835（含推理 520），缓存命中 0，写入 12,525，未缓存输入 9 Token，运行约 29.95 秒。按同一价目估算 US$0.0496805，两次有供应商回执的运行合计估算 US$0.1012035。回执未报告的首次连接失败独立保留，无可计量输入。各次计量受实际生成与缓存变化影响，不能用两次总量判断长期费用趋势。[OpenAI 价目](https://developers.openai.com/api/docs/pricing)

[修复后完整运行与三份正式回执](verification/context-state-a03/final-live-run.json) · [状态、有效消息与固定输入核对](verification/context-state-a03/final-live-result.json)

## 目标修订与异常连续性

- 正式 Go 服务和本地 Provider 夹具模拟在状态提交前改目标。旧运行在派发动作前因目标版本变化被阻断，新增执行为零。新授权运行读取提交后的中文目标 v2。旧标签 v1 仍可固定读取。B03 的当前接口通过新运行承接修订后的目标，同一个进行中运行仍使用其原任务边界。
- 恢复用例停在真实执行完成、观察事务未提交的位置，重启后从同一 Execution 回执补登记观察，继续使用原对象。传输 unknown 按原状态持久化，已有正常观察保留。执行中断按原语义成为 unknown 终态，未形成下一次调用。已完成、unknown、待处理信息同时进入投影的表达在 A03 单测通过。跨新会话复用历史 unknown 并继续多步推进仍待 B 线提供具名授权读入口。
- 本地故障夹具覆盖预算、重复控制建议、模型 unknown、拒绝、无效结构、执行恢复、执行 unknown、撤权、取消和目标修订。重复建议在正常观察已送达后由夹具生成，程序阻断新执行；它反映拒绝语义，真实 Sol 运行的模型是否重复另据实评阅。

[联合本地运行账本](verification/context-state-a03/offline-inputs.json) · [故障与目标修订](verification/context-state-a03/joint-faults.json)

## 验证命令及适用范围

- `sh integration/verify_v041.sh`，以及 `go test -race -count=1 -run 'TestResearchState|Test.*WorkingHistory|TestSharedTaskEnding' ./internal/contextmanager ./internal/coreb`。
- `python3 integration/context_history_parent_a03.py --out <JSON>` 和 `python3 integration/provider_projection_i01.py --out <JSON>`，真实 PostgreSQL 及本地 TLS。
- `python3 integration/export_check_faults_b03.py --server <llama-server> --model <GGUF> --out <JSON>` 与 `python3 integration/export_check_b03.py --server <llama-server> --model <GGUF> --out <目录>`，实际固定工具与确定性模型夹具。
- `python3 integration/context_state_live_a03.py --server <llama-server> --model <GGUF> --out <目录>`，真实正式 Provider。凭据从用户授权的本机运行环境读取，两个正式成功运行及前置失败各自留档。

该证据适用于 B03 明确登记的两项固定本地导出控制。通用 Profile 推广、同一活跃运行内接纳目标修改后续跑、以及未知实验的跨会话受权续接仍需独立验证。现阶段继续使用本地精确 Token、云端有效字节和供应商回执三种计量。历史轮及其 unknown、既有 31/36、生产默认和正式准入均按原记录解释。

[最终整合后端短回归](verification/context-state-a03/joint-short.log) · [证据 SHA-256](verification/context-state-a03/SHA256SUMS)
