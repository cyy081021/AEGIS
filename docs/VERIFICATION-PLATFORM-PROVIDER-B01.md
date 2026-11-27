# AEGIS B01 Provider 正式接入与运行生命周期验收

| 基线 | 实际值 |
| --- | --- |
| 来源验收 | `720412e303d6c402583bbec8f44e8fdba2bbde16` |
| 分支 | `dev/platform-provider-runtime` |
| 工作树 | `outputs/AEGIS-Platform-B01` |
| 工程提交 | `02f359fcee1ac5bb10d9525685a1eb198c092b71` |
| 测试环境 | Windows 工作树，WSL Ubuntu，Go 1.26.8，PostgreSQL 18.6 |
| 配置生效范围 | 显式配置的独立 `aegis serve` 实例。常驻启动入口走供应商 HTTPS，原部署默认配置沿用。 |

## 交付及 A 线接口

- `internal/agentruntime` 复用 Provider 和 HTTP 交换接口，新增两个按部署显式启用的版本化适配。项目配置选择已登记的模型，v2 Manifest 固定 Provider 协议和部署设置摘要。严格的结果和引用校验留在应用端。当前云端协议只发送已支持的四个结果 Profile，无模型原生工具调用。[部署与交接契约](core/PROVIDER_RUNTIME_B01_CONTRACT.md)
- `internal/coreb` 在原 Invocation 的派发事务登记精确请求体、SHA-256 和部署参数。回执元数据与原始响应、结果和终态共同提交。由原授权代次和调用归属控制读取；重启、取消或撤权之后不能用迟到结果覆盖终态。A 线继续拥有检索、历史投影和输入装配。
- `internal/server` 在既有 Invocation 查询增加可选 `provider_dispatch`，在既有只读能力健康查询增加可选 `deployment_providers`。配置状态可区分待配置凭据与已配置。查健康不执行生成，也不授予能力。能力版本、工具配置、本地检查及独立授权继续复用已有实现。
- 工作台沿用 Agent Console、Context Inspector 和 Execution Center，增加 Provider 协议、请求摘要及折叠正文、供应商回执阶段和可空的实际用量；已完成实验及证据沿用现有出处视图。请求正文仍受既有 API 授权约束，应用及浏览器响应不携带部署凭据。

## A01 联调依赖

对照 A01 验收提交 `ca5ed9a68d9015adafa3177270bf8c5e915d58f9` 与本分支工程提交，从共同基线比较时，两条线唯一共同修改的文件为 `internal/coreb/admission.go`。A01 在该处为固定导出 Profile 启用工作历史投影，B01 在同处选择容量校验方式。联调需同时保留两者，并用投影后的最终有效消息核对字节范围、入账摘要和实际请求。云端回执用量继续独立，不能填入本地历史投影的精确 Token 字段。该 A01 提交不修改数据库迁移，B01 的 v1 派发表独立。有 A01 投影与云端正式调用的组合未做联合验证。

## 生产服务调用实测

测试均通过同一个 AEGIS Go 服务启动入口发出，使用已登记的合成资料和独立临时数据库。OpenAI 经现有 HTTPS CONNECT 传输代理建立到供应商的 TLS，DeepSeek 经 WSL 网络连接。没有评测桥参与请求翻译或响应处理。三个请求均有 HTTP 200、供应商请求 ID、已归档的精确出站 JSON、原始响应和应用终态。

| 发出配置与任务 | 应用终态及内容 | 输入 | 生成 | 推理 | 缓存命中 | 缓存写入 | 未缓存输入 |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| GPT‑6.2 Sol High · 归档导出正反例 · `max_completion_tokens=2048` | `succeeded`。在固定合成记录中识别空标识对照不符合要求，保留出处引用并建议结束。 | 797 | 567 | 186 | 0 | 0 | 797 |
| DeepSeek Flash · 同一导出资料 · `max_tokens=700`，关闭思考 | `invalid_output`。供应商返回 `brief_rationale`，既有结果契约要求 `recommendation.rationale`。原始回复留档。 | 850 | 450 | 未报告 | 0 | 未报告 | 850 |
| DeepSeek Flash · 固定普通文档 · `max_tokens=700`，关闭思考 | `succeeded`，返回资料所述颜色并引用来源。 | 354 | 24 | 未报告 | 0 | 未报告 | 354 |

[OpenAI 导出复核回执](verification/platform-provider-b01/live-openai-export.json) · [DeepSeek 导出回执](verification/platform-provider-b01/live-deepseek-export.json) · [DeepSeek 普通文档回执](verification/platform-provider-b01/live-deepseek-document.json)

以上为 3 次真实调用，实际发票未核查。推理是供应商生成用量的一部分。OpenAI 在三项输入字段齐备时推算未缓存输入；DeepSeek 直接记录其缓存未命中字段。真实零值保留为零，未提供的指标保持空值。云端消息采用 UTF-8 字节准入，本批部署上限为 8192 字节。供应商生成上限单独发送；云端 Chat Template 和 Tokenizer 未在本地执行。真实归档原样保留早期容量 DTO 的占位零值，定稿省略不适用的本地 Token 字段，出站参数未改变。JSON Object 与严格业务 Schema 分开处理。[OpenAI 接口](https://developers.openai.com/api/reference/resources/chat/subresources/completions/methods/create) · [DeepSeek 接口](https://api-docs.deepseek.com/api/create-chat-completion/)

## 调用状态、恢复与迁移

| 验证 | 实际结果 |
| --- | --- |
| 本地 TLS 故障注入和 PostgreSQL | 12 个状态用例、9 个夹具实际 HTTP 请求。成功、缺用量的成功、`invalid_output`、`refused`、HTTP 429 `provider_error`、派发后断线 `unknown`、`timed_out`、派发前取消、在途取消、在途重启、本地超预算和未连接的派发前失败均命中相应状态。取消和重启后的迟到响应未形成草稿、未改写未知状态。相同请求键不会增加请求数。 |
| 请求证据和授权 | 正常测试中账本请求摘要与接收端计算一致；其他项目及同项目非调用操作者无法读取。配置未填凭据的 Provider 返回失效状态，查看能力目录没有产生生成请求。模拟供应商反射凭据时记录脱敏标记，归档中找不到测试凭据。 |
| 历史终态 | 原导出切片第三次 Invocation 继续为 `unknown`，其原始出站证据和历史归档保留。实库独立重启夹具核对两项已完成 Execution 的 ID、stdout 字节、摘要和 Observation/Evidence 关联一致；恢复未新增执行与派发，Finding 为 `candidate`，Review 与 Acceptance 均为零。 |
| 单独验证最终判断 | 真实 Sol 调用读取归档的正常及负对照字节。它是独立 Invocation，未补派原未知调用，未执行工具，未写入最终研究确认。 |
| 数据库 | 用 `720412e` 构建旧服务创建历史 Conversation/Invocation，再测试新旧二进制读回同样的 API 数据。增量 DDL 故障回滚，新迁移重复执行通过，固定上下文组件保持 v8、基础 schema 保持 9、历史请求未回填。旧二进制读取已迁移旧记录的检查通过；新账本的写入由 B01 处理，未验证旧二进制与启用云端的 B01 实例同库并行运行。 |

[故障注入记录](verification/platform-provider-b01/provider-fault-injection.json) · [历史原始反馈报告](VERIFICATION-CONTROLLED-EXPORT-FEEDBACK.md) · [重启原始记录](verification/platform-provider-b01/export-recovery.json) · [迁移原始记录](verification/platform-provider-b01/migration.json)

独立重启夹具在自己的临时环境中完成两次固定本地实验以准备对照，恢复阶段没有重复执行。真实判断读取原报告保存的固定合成记录并核对摘要，两者各自保留单独的证据链。

## 回归命令及结果

| 命令 | 状态 |
| --- | --- |
| `go vet ./...`、`go test -race -count=1 ./...`、`sh integration/verify_v041.sh` | 通过。短回归包含审计回滚、项目隔离、撤权、执行与 Blob、历版迁移、配对恢复、能力授权和公共接口。WSL 使用 Windows Git 归档旧提交。固定生成请求体为不可回卷后，重新通过全量 Go 检查和 B01 TLS 故障注入。 |
| `python3 integration/provider_runtime_b01.py offline --out <path>` | 通过。真实 Go 服务与 PostgreSQL，使用本地确定性 TLS 夹具。 |
| `python3 integration/provider_runtime_b01.py migration --out <path>` | 通过。真实历史数据、DDL 回滚及接口相等性。 |
| `python3 integration/export_field_feedback_recovery.py --server <llama-server> --model <GGUF> --out <dir>` | 通过。使用固定材料、隔离数据库和本地模型传输夹具。 |
| `python3 integration/provider_runtime_b01.py openai --out <path>`、`… deepseek --out <path>`、`… deepseek --document-control --out <path>` | 三次均取得真实回执，其中两次通过业务校验，一次拒收。 |
| `npm run build`、`npm run lint`、`npm test` | 通过。React/TypeScript 检查与生产构建完成，Vitest 7/7，网关 2/2。新组件用例核对真实零值、缺失量和折叠请求体。 |

[前端回归日志](verification/platform-provider-b01/frontend.log) · [浏览器日志](verification/platform-provider-b01/browser.log) · [预算截图](verification/platform-provider-b01/browser-local-capacity.png)

[定稿 Go 检查](verification/platform-provider-b01/go-final.log) · [后端短回归日志](verification/platform-provider-b01/historical-short.log) · [证据校验清单](verification/platform-provider-b01/SHA256SUMS)

浏览器命令为 `python3 integration/browser_core_c1.py --windows-browser --server <llama-server> --model <GGUF> --out <dir>`。首次 Windows Node 无法读取 WSL 依赖链接，改用同一锁定版本的 Windows 依赖连接后通过。

## 结论与余项

- **工程通过。** 显式启用的正式 Provider 入口、部署固定、独立调用账本、既有能力目录和生命周期故障处理。当前配置探测只反映本机配置；跨网络部署质量和远端可用性仍需各环境验证。
- **限定任务实测。** Sol 的归档合成资料判断和 Flash 的普通文档任务通过。Flash 的导出 Profile 保留一次结构拒收。供应商真正收到原第三轮请求或完成其结果依然无法确认。
- **未覆盖。** 云端精确 Tokenizer 与持续可用性、B01 新派发记录专门的配对备份恢复、独立自然人签收及延期的长稳测试。既有配对恢复属于后端短回归；B01 新表另有迁移和服务重启测试。真实 Chrome 验证覆盖既有本地模型调用的精确预算、固定来源、摘要和刷新。云端新增展示完成组件与 API 验证，未经浏览器发起真实云端调用。
- 原 Core-C 综合质量维持未通过，Core-D 正式准入暂缓。B01 可进入 A/B 接口联调，两条分支的联合部署和迁移尚未验收。
