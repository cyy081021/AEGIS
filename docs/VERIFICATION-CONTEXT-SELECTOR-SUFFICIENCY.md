# Context Selector 充分性与研究推进语义

工作起点为 `dev/context-llm-selector` 的 `341d01e8ea77afa507198c8a1e11844b07557c77`，开始时工作树干净。历史独立取舍 40 题继续保留原始请求、回执、评分器和冻结分母。主组覆盖仍为 30/30，G8 为 20/30。整批充分且完整发布仍为 **31/36（86.1%）**，两个预设超窗仍按原规则计分。该批只验证选材及发布。[历史原始验收](VERIFICATION-CONTEXT-SELECTOR-TRADEOFF-LIVE.md) · [封存评分器](../integration/context_selection_tradeoff_score.py) · [历史逐题数据](verification/context-selector/tradeoff/live-score/per-case.json)

## 充分性以当前所问为范围

`selected[].covers` 指明每条所选材料支持哪个必答部分。整题 `covered` 汇总已有支持，`missing` 只记录一个实际被问到的部分或它确实需要的前提，`conflicts` 描述同一适用范围内的相反证据。补充研究建议可以单独记录为草稿或续轮任务。来源覆盖、充分性判断、真实快照发布、Finding 和 Acceptance 仍是独立事实。

| 条件 | 判定与记录 |
| --- | --- |
| 只问当前两条规则是否一致，双方相反条款均已读 | 依据足以判断不一致。记录双方所支持的内容和冲突，优先级无须作为该题缺口。 |
| 要确定实际采用哪条，双方规则相反且缺少适用优先级 | 若已有一部分所问信息得到支持，保留 `partial`，在 `missing` 记适用优先级。若尚无法可靠覆盖所问，使用原有不足或不确定语义。 |
| 同时问一致性和具体操作 | 记录已知冲突，并单列尚未解决的操作问题及前提。 |
| 新增明确、有效的优先级证据 | 引用该固定依据，更新操作判断。冲突及被替代的证据仍可追溯。 |
| 只看过需要比较的一方 | 给出已读条款及待补另一方材料，保留未验证冲突的边界。 |
| 记录来自不同版次 | 比较适用条件及各版事实。普通版本变化不构成同条件矛盾。 |

有证据支持的否定判断或「当期材料相互矛盾」可以是充分结果。可合法回答「当前无法确定」时，实际操作或研究判断的必要前提仍可处于未决状态。

历史 `trade-en-12` 和 `trade-zh-03` 用作范围扩张的反例。两题已取得足以判断一致性的相反条款，回答这一点无需再裁定优先级。`trade-zh-07` 同时询问能否执行和资料是否一致，已知冲突与未决操作可以同时成立，历史 `partial` 可解释。原始模型标签不变，程序不按题号、关键词或金标转换状态。[英文回执](verification/context-selector/tradeoff/live/remote/trade-en-12.receipt.json) · [中文一致性回执](verification/context-selector/tradeoff/live/remote/trade-zh-03.receipt.json) · [中文复合问题回执](verification/context-selector/tradeoff/live/remote/trade-zh-07.receipt.json)

## 生效版本和公共政策来源

实际三份上游请求的系统首段都与 `public-policy@3` 逐字一致，SHA-256 为 `888d525ea6d43501e14e4163282385c46a055726df05bb039d9e2c6dedb96a79`。宽泛的人工复核表述来自 Core-B v2 公共装配，和业务 Profile、用户角色、资料及评测桥分别生效。三份回执没有建立该措辞与 `partial` 之间的因果关系。

新 v2 Manifest 使用 `public-policy@4`。非可信来源、仅引用实际来源位置、保持出处以及区分观察和判断的原文继续保留。公共政策把选材、记录观察、修订假设及拟定下一步列为授权流程内的日常工作。计划本身不授权实际执行，具体动作仍受程序的权限、范围、环境、预算及已配置人工门约束。最终确认 Finding 和目标 Acceptance 使用指定复核。既有程序门禁逻辑没有修改。[公共政策与合约装配](../internal/coreb/contract.go#L17) · [派发检查](../internal/coreb/dispatch_contract.go#L27)

显式 JSON Object Selector 新增六类通用对照，使用 `context-selection-sufficiency@2`、Profile 锁定版本 3。严格 Schema 路径的 Selector 业务提示仍为原模板（Profile 锁定版本 1）。新 v2 严格路径也使用公共政策 v4。现有生产策略默认值继续适用。保留 `context-selection@1` 业务 Schema、传输模式、固定候选、单轮、`read_requests=[]`、片段和码点上限。本轮澄清业务语义和提示，不需要存储迁移。[新版指导](../internal/coreb/context_selection_profile.go) · [原业务 Schema](../internal/agentruntime/context_selection_v1.schema.json)

存量 Manifest 按所锁定的政策版本重建，重新比对策略、Profile、Schema、Provider 及系统提示原文。v3 旧严格 Profile 1 和旧显式 Profile 2 都保留，未知版本拒绝。同一项目配置版本与结果类型已有明确锁定值时继续返回原 Manifest，重新发布新配置版本才取得新版。旧记录、Invoke 和快照保持兼容。复算封存评分仍使用原始回执。重建封存请求可使用其原有二进制或旧锁定值，新的默认 v2 Manifest 会生成不同的请求摘要。[锁定读回与绑定](../internal/coreb/bindings.go#L57)

## 实际 partial 消费

Selector 先校验结构和允许的引用。发布事务把完整 `plan` 及 `covered/missing/conflicts` 保存在发布回执；固定快照保存通过权限、版本、内容和目标容量检查的选中片段。发布逻辑不使用覆盖状态决定是否保留合法来源，也不直接派发另一个 Invocation。[发布代码](../internal/coreb/context_selection.go#L293)

下一次真实 Conversation 可由相同授权操作者经 `context_snapshot_id` 绑定固定来源。普通会话自动收到该快照的实际片段，合法 `partial` 中选出的两条相反证据仍然可用。结构化覆盖说明留在原 Selector 回执。调用方可显式将其作为来源可追溯的非可信续轮说明随新任务提供。现有实现没有把 Selector 回执自动送到 WorkUnit 或研究执行器，也没有旧自动消费环节丢失说明后重复派发的问题。故保留消费协议，新增实库回归同时检查固定来源、显式带入说明、研究状态的独立性。摘要和说明不能代替真实片段。[固定来源绑定](../internal/coreb/bindings.go#L38) · [有效消息装配](../internal/coreb/input.go#L14) · [实库回归记录](verification/context-selector/sufficiency/partial-consumer.json)

实际程序中的 `human.review_gate@1` 才进入 `waiting_review`。写入门的判断验证所有者、成员代次、步骤、修订及具名复核依据。Finding Review 的权限、证据和修订检查与 Acceptance 记录各自执行。Acceptance 要求相同修订的已确认 Finding 及 Review。程序保存认证账号和理由，独立自然人签收仍需另行证明。回归中普通推进、材料发布及续轮不修改候选 Finding，也不生成 Review 或 Acceptance。[工作流门](../internal/workflow/core_runner.go#L468) · [门禁决定](../internal/workflow/core_commands.go#L249) · [人工复核与验收](../internal/research/store.go#L248)

## 离线验证

| 验证 | 实际结果 |
| --- | --- |
| 历史清单与新请求 | 以 `341d01e8` 构建旧二进制，在真实 PostgreSQL 建立清单和回执。新版读回旧 Manifest、Invoke 和选集回执，重用旧元组再次派发，旧提示和有效请求逐字一致。新 v4／Profile 3 装配实测进入新请求。关闭外部生成的回环回复共三次。[版本复用与实际线载荷](verification/context-selector/sufficiency/policy-versions.json) |
| 容量与候选完整性 | 在已披露的原 40 题只做确定性预检。最终版本的 Selector 真实本地模板输入每题增加 181 Token，峰值 3,299，低于部署可用输入 3,332。目标 Profile 的固定探针每题增加 48 Token。所有 72 个必要来源和 72 项事实范围仍在实际 Selector 消息中，30／4／2／4 分组不变，两道硬超窗仍拒绝发布。Flash 本机预估的最大含余量输入为 3,412，低于 3,648。这些读数单独归档。[容量逐题数据](verification/context-selector/sufficiency/capacity-per-case.json) · [计量计划](verification/context-selector/sufficiency/capacity-request-plan.json) |
| 合法 partial 和下一轮 | 确定性回环返回 `partial`。两条相反证据真实发布并成功绑定下一轮，实际接收字节逐条核对。快照首轮 362 Token；显式附上缺口、冲突说明并保留原片段的追加轮 530 Token。候选 Finding、Review 和 Acceptance 保持原状态，编辑者确认和未确认目标验收均被拒绝。[消费链路证据](verification/context-selector/sufficiency/partial-consumer.json) |
| 既有授权和门禁 | 原 17 项 Selector PostgreSQL 守卫回归通过，包括撤权、取消、未知结果、容量拒绝、引用及审计回滚。工作流具名复核、过期成员和修订拒绝、审计回滚、恢复及独立研究状态通过。多证据和具名复核原用例通过，日志中的不可变记录拒绝是预期负例。[Selector 守卫](verification/context-selector/sufficiency/guard-regression.json) · [具名人工门](verification/context-selector/sufficiency/human-gate.log) · [独立 Finding 和 Acceptance](verification/context-selector/sufficiency/finding-review.log) |
| 历史分数与短回归 | 冻结评分器基于原始 40 题实收回执复算，逐题与汇总逐字节一致。静态检查及全仓竞态短回归通过。[历史复算](verification/context-selector/sufficiency/historical-replay.log) · [go vet](verification/context-selector/sufficiency/go-vet.log) · [Go 竞态与单元回归](verification/context-selector/sufficiency/go-race.log) |

本阶段的应用级测试运行在 WSL／PostgreSQL，使用既有真实本地 tokenizer 和确定性回环回复。调用数为本地测试装配数，**真实外部生成 0 次，US$0**。不以这些回复推断新版模型充分性准确率。可直接复跑的入口如下，容量模型、历史二进制和输出目录需要指向本机相应文件。

```sh
go vet ./...
go test -race -count=1 ./...
python3 integration/context_selection_policy_versions.py --historical "$OLD_AEGIS" --server "$LLAMA_SERVER" --model "$LLAMA_MODEL" --out /tmp/aegis-policy-versions.json
python3 integration/context_selection_partial_consumer.py --server "$LLAMA_SERVER" --model "$LLAMA_MODEL" --out /tmp/aegis-partial-consumer.json
python3 integration/context_selection.py --server "$LLAMA_SERVER" --model "$LLAMA_MODEL" --out /tmp/aegis-guards.json
python3 integration/core_a_acceptance.py
python3 integration/multireview_v030.py
python3 integration/fixtures/controlled_feedback_pair/verify.py
```

[实测回执与散列](verification/context-selector/sufficiency/SHA256SUMS) · [容量预检命令](core/CONTEXT_SELECTOR_TRADEOFF_PROTOCOL.md#执行)

## 受控反馈与后续验证

固定本地导出夹具已有两种模拟观察、缺观察对照、四个恢复检查点和十个负例。只核对真正可追溯的 Execution、stdout 固定范围、Observation、下一次实际请求的对应关系。两臂分别表示当前合成样本受到支持或有反证，保持其他样本未知，建议供人工参考。没有新增自动执行路径、外部目标或新工具授权。当前组合夹具通过静态核对，实际组合运行和模型转向仍是待实测项。[接口核查、缺口与夹具](core/CONTROLLED_FEEDBACK_INTERFACE_REVIEW.md#充分性修订阶段的离线回执)

真正评测新版时可采用以下有限边界对照。本轮没有调用外部模型。额度和判定不沿用已经完成的 40 次批次。

1. 将上述已披露三题仅作为开发对照。新留出另行编制六类问题，每类中文、英文各一题，共 12 道，使用新合成资料族。冻结实际问题、必要前提、适用版次、优先级、证据范围和预期状态，留出答案不进入提示。冻结前用真实模板检查两臂都送达相同必要候选，固定同一可行的最终预算。
2. 两臂比较原锁定 Manifest（公共政策 3、显式 Selector Profile 2）与本轮新锁定组合（公共政策 4、Profile 3）。保持供应商、输入材料、Scope、输出上限及生成参数一致。主要测一致性题的非必要缺口是否减少、操作题能否保持真实缺口、复合题能否保留局部判断及新优先级能否据实更新。该对照评价整组提示变更，不能把差异单独归因于公共政策句子。
3. 预拟 DeepSeek Flash，温度 0、非思考、显式 JSON Object，每题每臂一次。两臂共有 30 次生成上限。每次最多 3,648 输入 Token（含预留）和 700 输出 Token。按峰时未缓存单价，估算最坏 US$0.058032，拟批准上限 US$0.06。配对结果分别记录开发和留出分母。状态、缺口是否对应所问、引用完整性、真实发布及拒绝分别评分。候选丢失、封存漂移、未知、异常回执、越权或用量越界时停止新调用。发布超窗单列，单题不重发。实际支付前需本轮专门的预算授权、密钥和新留出协议封存。[官方计价](https://api-docs.deepseek.com/quick_start/pricing/)

本轮未新增付费、未改写历史验收。Core-C 综合质量仍未通过，Core-D 正式准入继续暂缓，独立自然人签收及延期长稳仍开放。
