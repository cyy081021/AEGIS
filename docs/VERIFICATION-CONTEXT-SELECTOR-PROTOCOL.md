# Context Selector 协议归因与最小适配

本轮基线为 `dev/context-llm-selector` 的 `a6aecd0352baa0f87c71293589b2403cc1433eda`。原 120 道历史回归题、40 道独立留出题、160 份正式请求和原验收门槛继续按原版本解释。新增证据来自原始回执的离线归因和本地隔离回放，新增模型调用为 **0 次**，新增模型费用为 **US$0**。[原始正式质量验收](VERIFICATION-CONTEXT-SELECTOR-LIVE.md)

**本轮决定继续建设，保留为显式能力。** 在确实需要取舍的 59 道历史题中，Selector 离线回放完整覆盖 **54/59**，同条件 G8 为 **28/59**。两者逐题比较，27 道仅 Selector 完整、1 道仅 G8 完整。收益出现在真实发布快照中。冻结留出集没有“全量不可装入、必要组合可装入”的题，仍缺少该优势在新任务上的验证。

## 首个阻断点

发布失败、覆盖遗漏和充分性判断分别判定。下表每题只记一个首个阻断点。失败比例的分母为各自列中未完整满足结构、发布、证据和充分性条件的题数。原始正式和离线回放均使用 160 道固定题，修订版本的真实生成未执行。

| 首个阻断点 | 原始正式结果 | 离线适配后真实发布回放 |
| --- | ---: | ---: |
| 输出结构或协议 | 79/84（94.0%） | 8/16（50.0%） |
| 无效引用或漏掉显式必选片段 | 0/84 | 0/16 |
| 最终容量 | 2/84（2.4%） | 2/16（12.5%） |
| 发布后必要证据语义遗漏 | 0/84 | 0/16 |
| 证据已齐但模型仍称 `partial` | 3/84（3.6%） | 6/16（37.5%） |
| 无阻断（占 160 道） | 76/160 | 144/160 |

原始结果有 79 个已发布快照，回放有 150 个。适配恢复了 71 个实际发布。独立检查也解开了被格式遮住的证据选择：160 份原始提案的句柄均属于当次固定片段，108 道充分题的原始句柄组合均覆盖必要来源和事实。被协议拒收的 79 题中，有 5 道选齐证据却仍判 `partial`，属于首个阻断之后的诊断发现。两道预设容量题同样选齐证据，但真实发布拒绝超窗。52 道资料不足题的原始回复均未宣称充分。这里检验的是选集和充分性判断，主 Agent 的最终回答没有参与。

历史集事实依据使用必要文档全文作为保守代理，留出集使用冻结 UTF-8 事实范围。下表采用认可等价来源的完整覆盖判定。只有资料充分题进入该列分母，全部 160 道仍留在各自正式指标分母。

| 容量分层 | 样本数（资料充分） | 直接提供完整覆盖 | G8 完整覆盖 | 原始 Selector 完整覆盖 | 离线回放 Selector 完整覆盖 |
| --- | ---: | ---: | ---: | ---: | ---: |
| 全部合规候选可装入 | 66（47） | 47/47 | 24/47 | 32/47 | 45/47 |
| 全量装不下，离线必要组合可装入 | 59（59） | 0/59 | 28/59 | 24/59 | **54/59** |
| 离线必要组合也装不下 | 2（2） | 0/2 | 0/2 | 0/2 | 0/2 |
| 资料不足且全量装不下 | 33（0） | 无此分母 | 无此分母 | 无此分母 | 无此分母 |

取舍层中，离线回放 48/59 道同时判断充分并完整发布依据。另有 6 道发布证据完整，充分性判断仍为 `partial`。剩余 5 道均卡在结构校验。全量可装入的留出题中，直接提供覆盖 **26/26** 道充分题，适配后 Selector 为 **24/26**。

原始留出的正式成绩保持不变。用于归因的离线留出结果中，必要来源遗漏 **9/51（17.6%）**，事实遗漏 **9/49（18.4%）**，英文 4/25 个来源、4/24 项事实，中文 5/26 个来源、5/25 项事实。遗漏均仍超 10% 门槛。结构可处理 38/40 达到 95%，其中两道发布时超容量。充分判断正确且覆盖证据 **24/28（85.7%）** 仍低于 90%。历史回放必要来源遗漏 7/110，事实遗漏 9/125，完整且判充分为 69/80。留出和历史均沿用原分母和判据。

[逐题归因](verification/context-selector/protocol-attribution/per-case.json) · [阶段、语言和容量汇总](verification/context-selector/protocol-attribution/summary.json)

## 协议差异与根因

1. `context-selection@1` 要求根对象恰有 `contract`、`selected`、`coverage`、`read_requests` 和 `decision`。有效系统提示列出这五个字段，无 JSON Object 传输字段或对象示例。160 条实际生效提示、1,213 条用户 JSON 消息均没有提供顶层 `type` 或 `json_object` 字面值。语义描述要求简短，Schema 和 Go 解码器另有精确的 160 Unicode 码点上限。[Profile](../internal/coreb/context_selection_v1.prompt.txt) · [Schema](../internal/agentruntime/context_selection_v1.schema.json) · [解码器](../internal/agentruntime/context_selection.go#L52)
2. 平台侧本机 `local-chat-json@2` 产生 `response_format.type=json_schema` 和严格 Schema。本次评测桥把同一组实际消息发送到 `https://api.deepseek.com/chat/completions`，上行配置是 `response_format={"type":"json_object"}`，严格业务 Schema 到此处退出线路。本次正式回执只证明这个端点和协议组合。上行没有单独的 API 版本头，适配入口的版本号由 AEGIS 管理。官方 Chat Completions 文档承诺 JSON 语法，展示的严格 Schema 配置针对工具调用。独立 Responses 端点另有 `text.format` Schema 模式，仍需单独迁移和验证。相同模型 Chat Completions 的历史校准里，Schema 参数得到 400，JSON Object 得到 200。[本机装配](../internal/agentruntime/contract.go#L75) · [隔离桥](../integration/context_selection_eval.py#L95) · [历史校准](verification/core-c3-flash/calibration-json_schema.json) · [Chat Completions 官方契约](https://api-docs.deepseek.com/api/create-chat-completion/) · [Responses 官方契约](https://api-docs.deepseek.com/api/create-response/)
3. 160 个官方 HTTP 响应信封均没有顶层 `type`。77 个标记位于内层 `choices[0].message.content` 业务 JSON 的第一个根属性，也没有嵌套 `type`。74 个值为 `json_object`（历史 65，留出 9），有独立且正确的 `contract`。3 个值为 `context-selection@1`（历史 2，留出 1），缺少真正的 `contract`。前一种值和上行协议枚举相同，证据支持发生了协议标记混入内容。供应商内部为什么生成该字段仍无法核实。原桥只在回传本机时转换模型标签和用量外壳，内容和原始官方回执可逐题对应。[官方请求及回执核对](verification/context-selector/LIVE_WIRE_AUDIT.json)

## 范围限定的修法

增加仅由显式调用方选择的适配入口 `AdaptSelectionJSONObject`。它要求可信路由给出 `deepseek-chat-completions-json-object@1`，并确认固定的 Selector 结果契约。只转换根对象恰有五个业务字段和准确的 `type:"json_object"`、且 `contract` 值仍准确的情况。重复键、错误版本、未知字段、冲突值和缺少契约继续失败。变更记录包括规则 `context-selection-json-object-type@1`、JSON Pointer `/type`、移除值和转换前后助手内容 SHA-256。原始助手内容和外层回执保存在原归档中。适配只移除该字段并重新序列化 JSON，键顺序、空白和转义可变化。句柄、选集顺序、业务字段值、充分性判断和资料原文保持一致。转换后继续经过严格结构与发布校验。[最小适配代码](../internal/agentruntime/selection_json_object.go) · [转换及拒绝测试](../internal/agentruntime/selection_json_object_test.go)

74 份带允许标记的回复中，71 份通过结构，另 3 份仍有业务长度限制问题。结构层最终拒收 8 份，包括 3 份用 `type:"context-selection@1"` 替代必填契约和 5 份覆盖或冲突条目超过 160 码点。后者是 `history-en25`、`history-en58`、`history-zh18`、`history-zh34`、`holdout-selector-en03`。本轮未修改 Prompt 或长度上限，记录这个独立差异供后续评估。

不变更生产 `Exchange`、Provider 配置、Schema、提示词或默认策略。适配器在隔离回放使用已归档的明确协议，生产尚无经过验收的 JSON Object 路由。后续接入前应继续分开保存官方原始回执、转换依据和进入业务路径的实际内容。

## 针对性回归与复算

在 WSL Ubuntu、PostgreSQL 18.6 和冻结的本地 llama.cpp 模板中执行隔离回放。160 道题的有效消息、候选输入、Go 请求字节以及两个静态对照的快照内容与原归档逐项核对。仅把归档响应经适配器送入本机测试桥，不进行生成。隔离数据库通过实际权限、固定版本、范围、内容散列、精确容量及发布时间的原代码检查，重建得到 150 个快照。生产环境当前权限和实时模型表现属于待验证项。

- `go vet ./...` 和 `go test -race -count=1 ./...` 通过。[静态检查](verification/context-selector/protocol-attribution/go-vet.log) · [竞态及单测](verification/context-selector/protocol-attribution/go-race.log)
- 既有 `integration/context_selection.py` 实库套件的 17 项通过，覆盖异项目句柄、显式必选遗漏、内容损坏、撤权、超窗、拒绝、取消、重启和审计回滚。[实库回归证据](verification/context-selector/protocol-attribution/guard-regression.json)
- 原两份证据清单共 1,074 份文件复核通过。原始请求、封存材料、评分器、Schema、提示词和正式结论保持原字节。[归档核对](verification/context-selector/protocol-attribution/archive-integrity.log)

复算时，在仓库根目录指向封存使用的本地 llama.cpp 和模型文件，输出路径须为新目录。脚本使用临时测试数据库和只重放归档的回执桥。 完整复算后，逐题与汇总 JSON 均逐字节一致。[复算日志](verification/context-selector/protocol-attribution/replay.log)

```sh
d=docs/verification/context-selector
python3 integration/context_selection_attribution.py --raw "$d/live" --formal "$d/live-score" --server "$LLAMA_SERVER" --model "$LLAMA_MODEL" --out /tmp/aegis-protocol-replay
cmp /tmp/aegis-protocol-replay/per-case.json "$d/protocol-attribution/per-case.json"
cmp /tmp/aegis-protocol-replay/summary.json "$d/protocol-attribution/summary.json"
```

下一次有限验收需要冻结带可取舍任务的独立留出对照，并分别检查生产适配链路、结构和取舍覆盖。当前证据足以决定保留显式 Selector 和继续开发该方向，本轮不新增真实调用清单。选择覆盖与充分性失配仍分别追踪，不增加补读或生成修复循环。

## 完整直供与阶段边界

现有 HTTP v2 固定来源快照可绑定项目、成员授权代次、版本、范围和摘要，随后通过 Core-B 的 `context_snapshot_id` 创建或继续会话。接纳前按目标的真实模板渲染生效历史和来源并核算容量，派发前再检查绑定。评测中的全量直供显式将每个合规候选放入这个路径。当前生产入口没有自动在全量直供、G8 和 Selector 之间切换。[固定快照 API](../internal/server/fixed_context.go#L30) · [固定来源解析](../internal/contextmanager/fixed_v2.go#L229) · [实际输入接纳](../internal/coreb/admission.go#L142) · [派发前复验](../internal/coreb/dispatch_contract.go#L26)

后续路由可复用相同预检，使用实际模型、模板、研究状态、历史、工具 Schema、输出预留、显式指定来源和候选长度。全量不能装入时记录容量或计数失败。依赖金标的“必要组合可装入”只用于评价回放。720 和 216 Token 只来自本次试验配置。固定候选、一次选材、数据只读及普通文档也是本切片条件。直供、选材、资料充分性、实验成败和研究结论分别核查。[实施映射](ROADMAP.md#context-selector-与后续上下文工程)

Core-C 综合质量仍未通过，Core-D 正式准入继续暂缓。下一条受控本地切片可依据自己的明确输入、权限、实际工具反馈和证据复核契约评审。它可复用固定来源与现有运行账本，独立判断新观察能否改变下一项行动。C01–C09 开放项和独立人工签收保留。
