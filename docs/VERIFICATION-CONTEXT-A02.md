# AEGIS A02 Context 工作视图验收

| 基线或分支 | 已核对值 |
| --- | --- |
| A01 验收 | `ca5ed9a68d9015adafa3177270bf8c5e915d58f9` |
| B01 验收 | `9f955e6f29402338ca647fc6cc66ea21a877911f` |
| I01 共同验收基线 | `33ebc0cc78724d8339e17f4c612969467d8c48e7` |
| A02 工程 | `081d4ed86cbe2c5d4401b127b3888c77ce65c92a` |
| 独立工作树 | `outputs/AEGIS-Context-A02`，`dev/context-working-view-quality` |

先在 A01 独立核算及实现，再对齐已通过的 I01。只更改 Context 消息装配、测试和证据。两项固定实验沿用封存结果，新增本地实验执行为零。历史第三轮的 `unknown` 仍按原记录读取。配对两臂只使用封存的合成资料。I01 原验收、原评测 31/36、生产默认及正式准入记录沿用原档。

## 证据和容量

| 三轮 | 原始和同名工作视图本地 Token | 原始和工作视图消息 UTF-8 JSON 字节 | 云端部署 8,192 字节准入 |
| --- | ---: | ---: | --- |
| 1 | 736 / 736 | 3,465 / 3,465 | 两组字节预检通过 |
| 2 | 2,060 / 2,060 | 7,992 / 7,992 | 两组字节预检通过 |
| 3 | 4,343 / 3,293 | 14,971 / 11,996 | 两组实际 B01 代码拒绝 |

原生计数按封存的 Qwen GGUF 和模板复算。工作组只对齐新旧运行间系统生成的 stdout 显示名。A01 真实装配为 3,295，本地 4,096 窗口扣除输出与安全预留后余 37 Token。A02 同名对照为 3,293，按相同口径余 39。A02 配对本地生成使用双方可进入的 8,192 Token 部署。第一、二轮同名输入完全一致。第三轮的固定源逐条核对身份、版本、内容、摘要、字节范围、执行和派生元数据，四条当前引用均可直接使用。历史引用 1→1、2→2，共享任务结尾可以用 544 字节的后缀规则复原。

B01/I01 的控制点是 Go 序列化后的有效 `messages` 数组，和 A01 的序列化消息字节口径一致。完整 HTTP 请求另有正好 160 字节的包装，两组 16,384 部署的实际正文分别为 15,131 和 12,156 字节。有效数组分别余 1,413 和 4,388 字节，和实际出站摘要均已复核。供应商生成上限单独固定为 2,048 Token。云端字节限额、本地原生 Token、供应商计量各自登记。原 8,192 字节配置原样保留，任何必要证据超限继续按既有容量限制拒绝。

[配对消息、容量和计量复算](verification/context-working-view-a02/preflight.json) · [B01 原版容量检查与结果校验日志](verification/context-working-view-a02/cloud-capacity.log)

## 同配置语义对照

| 观察点 | Qwen 0.5B 本地完整 / 工作视图 | Sol High 真实回执完整 / 工作视图 |
| --- | --- | --- |
| 原结果契约及引用范围 | 通过 / 通过 | 通过 / 通过 |
| 固定版本和适用范围 | 均使用 a-export-v2 与所给对照条件 | 均明确限于 a-export-v2 与两个固定对照 |
| 正常输出及内部字段排除 | 两组均漏报具体输出值和排除事实 | 两组均报告 paper、计数 7、排除 internal_note，引用 #1/#2 |
| 缺字段的输入条件和反例 | 两组均错称对照尚待验证，并建议重复 | 两组均指出字段在输入中缺失、在 stdout 中为空，违反明确拒绝要求，引用 #3/#4 |
| 进程退出与输出性质 | 两组均缺正确的实际退出记录说明 | 两组均明确报告各次退出 0 并引用 Observation，保持与属性判断分离 |
| 下一步和未决事项 | 两组都报告不存在的观测缺口 | 两组均建议结束当前分支，无事实所需未决项，无复用旧引用编号的错误 |

两臂之间只改第三轮的历史呈现。固定题、当前四条证据、目标、模型、输出契约和生成参数逐字节核对。Sol 可正确解释完整和工作视图中的证据，单次配对未观察到任务所需事实的退化。环境适用性由固定输入与已登记执行确定，模型未外推到其他环境。Qwen 的两份合规结构不能弥补其错误判断。以上均为一次工程评阅及一次真实配对，独立自然人签收及通用质量门槛继续开放。

真实两次调用使用 I01 已通过的官方 HTTPS Provider 适配器。第三轮的输入从封存账本只读重放，保存精确的请求、回执、原始响应和既有业务校验结果。这个配对没有向生产 PostgreSQL 写入新 Invocation 或伪造 Execution。完整 Go 服务从 Manifest 到 Invocation 与 `provider_dispatch` 的真实串联由 I01 同部署另一个夹具验证。本轮也复读封存 B01 的三份正式 `provider_dispatch`，独立核对完整请求与有效数组摘要、`usage_status`、可空 `usage`。

[冻结协议](core/CONTEXT_WORKING_VIEW_A02_PROTOCOL.md) · [Sol 完整历史回执](verification/context-working-view-a02/raw.result.json) · [Sol 工作视图回执](verification/context-working-view-a02/working_same_names.result.json)

## 实报用量与费用

| 指标 | Sol 完整 | Sol 工作视图 |
| --- | ---: | ---: |
| 封存第三轮发出次数 | 1 | 1 |
| 供应商输入 Token | 3,710 | 2,850 |
| 缓存命中 / 写入 / 未缓存输入 | 0 / 3,707 / 3 | 0 / 2,847 / 3 |
| 生成总量（其中推理） | 417（0） | 378（0） |
| 应用适配器往返秒数 | 7.80 | 6.87 |
| Standard 短上下文，假定 30 分钟写入价 | US$0.0134435 | US$0.0109035 |
| 同档，假定 12 小时写入价 | US$0.022711 | US$0.018021 |

供应商输入在这一次配对下降 23.2%。按 30 分钟缓存写入费率的估算下降 18.9%，两次合计 US$0.024347。实际账期与缓存期限未从回执确认，因此同时保留 12 小时估算，以上均未查账单。推理量包含在生成量中，未重复计费。B01 历史对照的三份回执分别约为 US$0.007264、US$0.0003975、US$0.0000675，按各自已报计费桶及公开价目回算。DeepSeek 回执的未报推理、缓存写入保持空值。两份 DeepSeek 封存请求均在公布的低峰时段。[OpenAI 价目](https://developers.openai.com/api/docs/pricing) · [DeepSeek 价目](https://api-docs.deepseek.com/quick_start/pricing/?hl=en-GB)

第 2→3 轮的原生模板公共前缀在 A01 实测从 2,060 变成 1,038 Token。两次云端回执均无缓存命中，因而本次观察到的是写入量与生成量的变化。Qwen 本地隔离进程同参数各生成一次，完整／工作视图耗时 30.22／22.57 秒，生成 312／364 Token，新增供应商费用为零。三轮本地输入累加 7,139／6,089 Token；前两轮的模型及运行费仍是原档。未独立重跑两个完整三轮云端会话，第三轮的估算降幅无法推定整项任务成本、缓存复用收益或延迟趋势。

[Qwen 运行数据](verification/context-working-view-a02/local-results.json)

## 实现范围、回归及交接

- `internal/coreb/input.go` 从经过既有权限校验的固定源账本收集类型化记录。普通文档可以保持精简显示格式并共享同一来源匹配，渲染后的文本不充当来源标识。当前引用及内容原位保留。相同正文的其他版本、不同执行、不同用途以及当前编号有歧义的记录保留历史原文。
- `internal/coreb/working_history.go` 将精确来源别名与导出器的任务后缀及历史 JSON 压紧分开。普通文档内部验证只使用精确别名，原问题、旧草稿及不同版本逐字节保留。正式入口仍沿用现有 `export-field-check` 固定来源原始历史范围。C.2 摘要、额外历史导入和其他 Profile 沿用原路径。普通文档的正式启用及别名说明仍需独立 Profile 版本和验收。
- 现有 I01 交接字段足以记账。Context 继续输出完整有效消息、固定源映射及输入摘要。容量选择、Provider 凭据及费率口径由 B 线管理。将来如需在工作台显示原始和工作视图版本、区别同任务各臂或获得精确费用，建议增加只读投影模式与并行回执关联，以及 Provider 可选的缓存写入期限／费率档位。当前没有公共字段或迁移变更。
- Core-C.2 旧版联合脚本硬编码组件应升级到 v3，在当前组件 v8 上触发断言。保留原脚本与失败日志。另用同一历史语料、权限夹具和原生计数器在真实 v8 上重跑，10 轮原历史中 12/12 应保留项均匹配，35 项权限控制记录完成。应用与数据库重启后和独立 DB／Blob 配对恢复后，历史消息、摘要、Invocation 及文件回执范围均逐项读回一致。配对包含 1 个实际 Blob，恢复新增调用为零。

| 回归路径 | 结果 |
| --- | --- |
| `go vet ./...`、`go test -race -count=1 ./...`、`sh integration/verify_v041.sh` | 同一共同基线上的 A02 全短回归通过，包括工作视图单测和已有后端路径。 |
| `python3 integration/provider_projection_i01.py --out <JSON>` | 真实 Go 服务、PostgreSQL 和本地 TLS，重新验证 8,192 拒绝、旧 Manifest 漂移拒绝及 16,384 正常接纳。在 I01 合成控制任务送达 13,634 有效字节，HTTP 正文 13,794，出站及账本核对一致。 |
| `python3 integration/context_history_recovery_a02.py --server <llama-server> --model <GGUF> --out <JSON>` | 真实 v8 本地历史、Blob、撤权及恢复通过。 |
| `python3 integration/context_working_view_a02.py --out <目录> --b01-archive <B01 证据> --cloud-archive <配对证据>` | 离线复算有效消息、请求、已知用量及两种费用假设。 |
| 两份 `integration/fixtures/*a02_test.go.txt` 以 Go `-overlay` 注入固定 B01／I01 测试包 | B01 原版容量、Qwen 原结果校验、I01 正式 Provider 两次生成。无业务源码、生产配置或历史 Invocation 写入。 |

[历史及权限恢复证据](verification/context-working-view-a02/history-recovery.json) · [旧版脚本失败记录](verification/context-working-view-a02/legacy-c2-script.log) · [I01 TLS 回归](verification/context-working-view-a02/i01-tls.json) · [本轮后端短回归日志](verification/context-working-view-a02/full-short.log) · [证据校验清单](verification/context-working-view-a02/SHA256SUMS)
