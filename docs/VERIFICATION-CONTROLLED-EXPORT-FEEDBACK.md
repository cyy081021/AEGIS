# 公共契约定向修复与固定导出反馈验收

开发分支为 `dev/context-llm-selector`，基线 `14516cc`。验证开始时工作树干净。工程提交为 `a72692bd78d491fd90b5ab37fb342c86b4ad8a2f` 和补齐备份兼容的 `1aeba8af036bae36fd009d9ec6ee3577ee071b3e`。保留当前 Scheduler、Core-B Conversation 和 Invocation、C.1 固定来源／计数、C.2 历史、R.1 执行与出处、Artifact、Observation、Evidence 和具名复核。新增的是已有 Manifest 可选择的结果契约、原有桥接协议的失败信号、固定双样本的验收驱动和工作台展示。

## 公共契约

| 项目 | 实现与核验证据 |
| --- | --- |
| A1 · Selector 说明长度 | 显式结果键 `context-selection-v2` 绑定 `context-selection@2`。Schema、提示词和解码器只把每条 `coverage.conflicts` 的上限从 160 提到 240 个 Unicode 码点。其他单项上限仍为 160，结果总体仍限 20,000 UTF-8 字节。原档 SEC-08 以 v1 解码仍拒绝，将版本号换成 `@2` 的诊断副本由 v2 接受。保留原回执及历史 v1 pin；来源身份、页内范围、成员代次和发送前容量校验沿用。 |
| A2 · 传播失败状态 | 工作进程在上游传输边界前发出独立标记。可确认的启动／本地校验问题以 400 加配对标记登记 `input_rejected`；跨越边界后缺失上游回执，以 502 加配对标记登记 `unknown`。Runtime 存储两类出处，保留结构错误 `invalid_output`、供应商拒绝 `refused`、实际超时与会话取消。PostgreSQL 用同一请求键复读时保持 Invocation ID，不产生新派发。历史 SEC-05 首发记录及其授权补派保持原样。 |
| A4 · 证据交付 | SEC-11 原 Selector 知道两次观察的结论边界，却没选择正式关联条款 F06-S01。显式 `direct_full@1` 使用已有固定快照，合法全候选正文均进入实际模型请求，包括该条款。报告此结果时使用直供策略分组。真实答复给出了同次运行、确切产物的判据，未明示版本核验并未引用关联条款。SEC-16 原提问和 r4 目标本已送入，空引文时旧 `document-review` 只接受固定不足句式。新 Profile 在空快照下真实返回了缺 r4、sample-08、lab-F08 的结果记录和补证建议。 |
| A5 · 研究草稿 | 新的 `export-field-check@1` 在同一 Runtime 表达假设、带当前引用的观察、条件、未决事项和短建议。空快照只允许不足判断和无来源的补证／结束建议。动作限定为两个已登记的导出检查和请求证据／结束。已有 `document-review` 的 500 码点限制按原契约解释。控制台显示研究草稿、出处引用和既有执行 ID、产物版本。 |

[接口契约](INTERFACE_CONTRACTS.md) · [运行产物](verification/context-selector/first-export-feedback/SHA256SUMS)

### 容量与计量（A3）

| 层 | 限额与校验 | 记录口径 |
| --- | --- | --- |
| Flash 选材评测桥 | 512 是 Flash 模板估算的输入余量；700 是应用计数契约输出预留和实际远端 `max_tokens`。 | 估算输入、事先预留与上游 usage 分开保存。它们与 64 Token 本地模型安全余量独立。 |
| 既有 Sol 复测桥 | 应用按 4,096 窗口、700 输出预留和 64 安全余量核对本地请求。OpenAI 端单独限定 `max_completion_tokens=8192`，包含推理与可见输出。 | 本地计数精确对应固定 llama.cpp/Qwen 模板，云端 usage 是服务回执；两者没有可互换的 Token 标尺。 |
| 本次最终导出切片 | 固定并核验实际 llama.cpp 8,192 窗口，按 700 本地输出预留和 64 余量做派发前检查。应用的实际消息逐字段对照远端意图。OpenAI 端仍限制 8,192 个生成 Token，评测桥派发前检查消息 JSON 字节上限，收到回执后检查该端 12,000 Token 输入计量上界及输出计量。 | 该桥使用宿主 HTTPS 和 OpenAI Chat Completions JSON Object，接收后交给应用做原业务校验。应用校验及本地计数不依赖外部 usage。未对 OpenAI 端套用本地精确 Tokenizer。 |

早期离线第三轮因重复固定资料，在 4,096 部署上以 `budget_exceeded` 拒绝，未派发。首次真实第 2 轮在输出中给退出状态写了无引用观察，应用按契约拒收。修订版固定登记的 Observation 与 stdout 一并引用，切片部署的本地窗口改为经过原生运行时核验的 8,192；拒收的原始回执保留。按原样对照报告，路径实际使用过的 4K、8K 部署分开标记。

## 真实反馈时间线

目标限定在两个固定输入和同一 `a-export-v2` 版本。程序、协议与输入均经过 `source.bind@2` 固定，执行使用现有工具双重授权。模型收到用户任务和候选控制，未收到离线评分器。驱动只接受它当轮实际返回的已批准枚举动作，拒绝重复。

| 事件 | 实际记录 |
| --- | --- |
| Invocation 1 | 提出待验证判断，选择 `normal_input`。依据是两项要求尚未有执行证据。 |
| Execution 1 | 真实执行正常输入，退出码 0，stdout 为 `[{"public_id":"paper","count":7}]`。精确到 stdout[0]、Artifact 6 版本 1、字节范围及 Observation/Evidence 关联。 |
| 重启及 Invocation 2 | 服务重启后复读原 Execution，未执行第二遍。后续实际模型收到 stdout 和登记观察，分别作为引用 1、2。模型明确正常样本的结果只支持正常控制，并据此选择了尚未检查的 `missing_public_id_input`。 |
| Execution 3 | 真实执行负对照，退出码仍为 0，stdout 为 `[{"public_id":"","count":7}]`。精确到 stdout[0]、Artifact 9 版本 1 和登记 Observation。工程检查判此输入违反“缺 ID 必须显式拒绝”的要求。固定注册的执行 ID 是该本机执行唯一的接纳与尝试标识，幂等键始终复用该 ID；独立复现有自己的记录。 |
| Invocation 3 | 出站有效消息确认两次 stdout、两条 Observation 均按原字节及来源次序装入，位置为 1–4，固定目标规则仍在系统消息中。上游 TLS 返回 `SSLEOFError`，应用存为 `unknown`。此轮没有可核验的云端实收或最终草稿，继续保留第一次结果，未自动重放。 |

[真实时间线与出处](verification/context-selector/first-export-feedback/live/timeline.json) · [独立工程复现](verification/context-selector/first-export-feedback/live/independent-engineering-reproduction.json) · [离线四种调用状态](verification/context-selector/first-export-feedback/offline/transport-controls.json)

可核验的行动变化发生在 Invocation 2。模型先收到固定正常样本的结果，再在回复中逐项引用两条来源，指明该样本无法说明缺失 ID 行为，于是下一次提交了负对照。不存在最终研究结论被自动确认的步骤。**Finding 始终为 candidate，Review 与 Acceptance 均为零。** 干净 PostgreSQL、本地服务和文件目录下独立执行了两项检查，复核输入摘要、stdout 字节和退出码相同。该记录为工程复现，独立自然人签收仍待完成。

两轮真实批次共 7 次评测派发意图，6 次获得带 usage HTTP 200，1 次未知。可核验用量为输入 6,060、生成 2,874 Token，其中 1,209 为推理。按 OpenAI 标准公开价及回执计入 3,340 个缓存写入 Token，估算约 US$0.04253，实际账单未核查。上游 `max_completion_tokens=8192`，实际仅发送已登记合成数据，无原生工具调用。[OpenAI 模型及计价规格](https://developers.openai.com/api/docs/models/gpt-6.2-sol)

## 验证范围

固定上下文 v7→v8 的实库升级使用 `14516cc` 生成旧资料、Invocation 和文件 Blob。旧服务连接时拒绝迁移，注入末段 DDL 故障回滚全部约束及版本，重复升级成功，旧二进制拒绝启动。原对象和三份历史 Invocation 保持原值；新区分项目的 v2 Selector 成功发布带 172 码点冲突说明的计划。v7 与 v8 均验证了独立配对恢复。[迁移结果](verification/context-selector/first-export-feedback/migration-v7-v8.json)

- Go vet、全量 race 测试、Python 传输单测、Selector 旧版完整短回归及 R.1 本地故障用例。R.1 覆盖取消、撤权再授权、超时、审计失败回滚、在途重启后保持 interrupted 和相同请求键不产生新产物。Selector 回归覆盖来源拒绝、预算、调用取消与迟到结果。新的真实反馈链路还核对工具撤权和已完成结果跨服务重启。
- `integration/verify_v041.sh` 所列短回归分段完成。WSL Linux Git 不能直接读取 Windows 关联工作树的历史归档，复用 Windows Git 输出 tar 后继续。备份及恢复工具补齐 v8 识别后，旧版本到当前版本的迁移与后续公共查询回归通过。原报错和复测日志均留档。
- React 类型和生产构建、Lint、组件／网关测试通过。本轮未执行新浏览器验收。
- 实际执行桥仅验证固定合成导出器的两项属性，后续扩大使用须有独立授权、输入和效果边界、失效与恢复验证。本轮完整机制复用现有服务，新的受限调度只在验收驱动显式使用。云端为评测桥接，生产直连 Provider 仍待独立核验。
- 原取舍评测 31/36、Flash／Sol 主批次及配对诊断保留原记录。Core-C 综合质量未通过，Core-D 正式准入暂缓，延期长稳及人工签收状态沿用。

## 限制清单

| 所在层 | 本轮状态和后续条件 |
| --- | --- |
| Selector 修订 | v2 按 240 码点接受单条冲突说明。固定候选、只读选择、单轮和现有片段数量仍是该 Profile 的作用范围。继续扩大候选或读取范围需独立验证容量、授权、出处和恢复。 |
| 进程与回执 | 明确的派发前拒绝可以修正输入后新建尝试。在途未知由可定位账本对账；经用户授权的新尝试要保留原记录。 |
| 研究反馈 | 已实测正常观察引起一次后续验证选择。负对照的本地事实与出站输入已核验，终轮云端回执仍未知。工程复现和独立自然人签收各自记录。 |
| 平台适用范围 | 固定两个合成输入，由独立授权驱动同一已编译本地适配器。加入其他本地能力前应冻结其输入/输出和授权契约、资源边界和恢复判据。该切片的结果不作其他领域的能力评分。 |
