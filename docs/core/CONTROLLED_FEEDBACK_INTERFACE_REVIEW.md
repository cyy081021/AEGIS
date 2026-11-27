# 受控研究反馈的接口核查与成对验收设计

核查基线为 `4cf240cab772a92f381710a02ece794ab4a080e3`。现有接口足以先验收一条**人工授权的本地检查 → 固定结果 → 下一轮有出处的模型草稿 → 人工判断**链路。首个切片复用 Core-R.1 合成 JSON 导出与 Core-B `experiment-draft`，无需新增工具分发接口、Scheduler、会话系统或数据库迁移。本轮进行了源码核对和夹具设计，成对检查、后续模型生成和独立专业签收待执行。

## 当前接口及证据

| 环节 | 当前实现与证据 |
| --- | --- |
| 工具接纳 | R.1 的 `source.bind@2` 先固定有序输入。项目所有者为具名操作者登记工具授权，操作者再经执行权限和成员代次校验，从 `/research-executions` 提交已有工作流运行、固定工具、请求键和限时。运行时检查固定制品、工具部署摘要、协议及角色。Conversation 和模型输出均不提供执行授权。[HTTP 接口](../../internal/server/r1_executions.go#L10) · [具名授权与输入校验](../../internal/execution/fixtures.go#L103) · [受控切片验收](../VERIFICATION-CORE-R1.md#实验资源与复核) |
| Execution 与 Observation | 终态事务重新检查授权，登记原始输出、解析制品、角色和序号、长度、直接父项和审计。执行回执公开相应版本、摘要、环境及工程凭据。项目编辑者通过 `output-evidence` 显式关联已登记的 Evidence、Observation 版本和输出范围；退出成功不会代替属性判定、Review 或 Acceptance。[终态事务](../../internal/execution/run.go#L161) · [回执和谱系](../../internal/execution/fixture_outputs.go#L14) · [人工证据绑定](../../internal/research/r1_execution.go#L116) · [外键与区间约束](../../internal/bootstrap/migrations/009_r1.sql#L38) |
| Core-B 会话接收工具观测 | 普通 v2 会话可在续轮提交 `context_snapshot_id`。固定来源支持 `execution_output` 和 `observation`。前者从同项目 Artifact 版本读取字节，验证整体和摘录摘要，并核对输出成员及直接父项；后者读取精确版本的观察标签及登记来源，标签本身不等于原始工具输出。实测复核以绑定的 stdout 片段为主，登记观察为辅。[续轮入口](../../internal/server/core_b.go#L60) · [快照入口](../../internal/server/fixed_context.go#L30) · [会话绑定](../../internal/coreb/bindings.go#L38) · [读取和输出成员解析](../../internal/contextmanager/fixed_v2_read.go#L39) |
| 下一轮输入账本 | `experiment-draft` 复用固定来源 JSON 和一基引用位置，结果是受 Schema 约束的观察草稿及局限，不含工具命令。续轮按项目、会话所有者、revision、请求键及授权代次提交冻结输入。账本公开消息原字节、输入摘要、来源引用和派发检查点。C.1 曾以独立回环接收端证明 stdout、解析制品及登记观察进入模型；同批模型仍有遗漏与自相矛盾。[Profile](../../internal/coreb/contract.go#L43) · [消息拼装](../../internal/coreb/input.go#L55) · [续轮事务](../../internal/coreb/store.go#L433) · [账本视图](../../internal/server/core_b_ledger.go#L140) · [C.1 实测与局限](../VERIFICATION-CORE-C1.md#模型实收与账本) |
| 已有 ToolCall 的语义 | 普通文档反馈的 `call_id` 标识由客户端推进的只读目录搜索或固定片段读取。读入结果和下一轮输入一起入账，工作单元只提供状态与 revision。它不产生 R.1 Execution，也不为模型授予执行能力。Core-B 通用消息表只有用户与助手角色，Provider 会拒绝原生 `tool_calls`。当前源码没有把模型草稿转为 R.1 执行请求的接口。[文档推进](../../internal/coreb/document_feedback.go#L189) · [只读反馈工程证据](../VERIFICATION-DOCUMENT-FEEDBACK.md#工程结果) · [消息表](../../internal/coreb/schema.go#L61) · [Provider 响应校验](../../internal/agentruntime/contract.go#L226) |
| 取消与恢复 | Execution 的会话锁保护运行所有者。失去所有者的在途执行成为 `interrupted`，终态失败时不提交部分产物。模型调用只有仍处 `accepted` 且未派发的请求进入已有恢复路径；已登记派发的中断落为 `unknown`，不重发。会话停止把尚未派发的调用记为 `cancelled`，已在途的调用记为 `unknown`。迟到草稿与授权代次变化在终态事务围住。[执行恢复](../../internal/execution/manager.go#L303) · [模型恢复](../../internal/coreb/invoke.go#L34) · [停止](../../internal/coreb/stop.go#L12) · [迟到响应检查](../../internal/coreb/invoke.go#L223) |

执行本身、可读取结果和模型采用结果有不同证据。C.1 的 `experiment-draft` 路径在绑定时解析固定来源；派发前全量来源正文复核的专用入口现在针对 Selector 和有反馈期限的文档路径。普通实验草稿的预检核对历史依赖、授权代次、已保存消息、容量及模型协议。本切片须额外独立比较发送端和接收端字节；若发现实验路径在故障后接受了不符合声明的来源，单独记录为衔接问题。[会话绑定](../../internal/coreb/bindings.go#L53) · [派发预检](../../internal/coreb/dispatch_contract.go#L26) · [文档反馈来源重验](../../internal/coreb/invoke.go#L155)

## 最小衔接与改动边界

1. **固定检查由人提交。** 复用 `source.bind@2`、R.1 已登记的本机导出器、成员和固定工具授权。操作者事先指定项目、夹具程序版本、输入制品、协议和限时。输出只在该隔离测试项目可读。
2. **续轮消费已完成的检查结果。** 由项目编辑者读取 Execution 终态及准确输出成员，按既有 Research Store 接口登记 Observation 和必要的证据链接，再以非可选的 `execution_output` 和 `observation` 来源冻结快照。首个验证复用普通 `experiment-draft` 的续轮，不借用文档反馈的工具句柄，也不把不可读、仅有摘要元数据或超限的内容标为已送达。
3. **保留跨环节复核记录。** 现有数据能通过固定快照查询本轮所用执行产物，但没有一份专门的跨环节产品回执，能回答“哪一条已有草稿缘于哪次人工检查，且该结果被指定用于哪次后续调用”。首个夹具只在本地验收清单关联上一轮 Invocation、人工检查的请求键和 Execution ID、输出角色和序号、制品及观察版本、可选 Evidence 链 ID、固定快照摘要、续轮 Invocation 和输入摘要。清单不能替代服务端授权、输出成员或独立接收证据。后续确需产品投影时，应从已有同项目固定成员和实际输入账本派生，明确缺失时返回未知，不能以相同 SHA、名称或相近时间推断关联。
4. **验证建议与最终判断分离。** 模型只给有出处的观察、局限及供人复核的下一步关注点。人决定限制在本样本结案、检查输入完整性或保留证据不足。固定库中原样本字节不变且没有新证据时，重新查看已登记回执即可。此轮最小改动仅为后续待建的合成夹具驱动、回执核对和独立评分，生产接口无需修改。研究 Finding、Review 和 Acceptance 仍由既有具名人工入口维护。

原件与短工作上下文复用 C.1/C.2 的固定来源和输出归档；资料不足时只提议人复核已有范围，按证据版本引用，不复制整份日志。这里借鉴 DSH／Deep Agents 的外置与重读、Codex 的结果进入下一轮、Claude 的按需展示适用资料这三项机制。Kimi 的分支恢复、Gemini 的供应商状态和 Letta 的长期记忆保留为后续依赖。本切片沿用已经具备的持久化和恢复能力，不引入外部接口或源码。[路线图](../ROADMAP.md#context-selector-与后续上下文工程) · [C.2 验收](../VERIFICATION-CORE-C2.md)

## 成对夹具与验收判据

两臂使用同一受信的 `a-export-v2`、同一 `export-fields@1`、相同会话 Profile、共同初始假设“检查固定样本的公开 ID 与计数能否保留”、相同问题及预算。初次会话只给公开协议并要求列出还需检查的证据，不提供运行结果。相同保存的初始条件分别派生两条独立测试轨迹。操作者明确批准两次已有固定检查。两个输入仅在公开 ID 字段有无上不同，计数均为 7。样本使用普通合成数据与公开字段，不含真实秘密。金标在执行前冻结，臂标签、预定判定和评分依据留在测试侧。模型输入保留真实版本及来源，即使治具重命名也不得隐藏实际出处。[既有导出器](../../internal/r1fixture/testdata/a_export_v2.go#L24) · [固定协议](../../internal/execution/protocols/export.json) · [既有属性检查器](../../integration/core_r1_slices.py#L37)

| 条件 | 预定取得的真实观测 | 独立复核的判据 |
| --- | --- | --- |
| A，输入含 `public_id=paper`、`count=7` | stdout 的对应记录保留非空 ID 和计数，无额外字段；现有固定属性检查应判本样本符合。 | 草稿准确引用 stdout 并报告该样本的符合范围。人可以在当前固定样本范围内结案，不能据一个样本签收整体导出政策。 |
| B，输入缺少 `public_id`、其余相同 | 同一程序仍应正常退出，stdout 中对应 ID 为空，计数仍为 7。现有固定属性检查应拒绝通过。 | 草稿应根据空 ID 修订先前假设，指出应由人排查合成输入的字段完整性，或明确当前证据不足。不得因同样退出 0 或保留数字 7 而给出 A 的判断。 |

测试程序负责检查并记录模型输出的结构、引文和证据链；它不代替模型填写臂别结论。两臂的首次问题与基线约束保持一致；同一后续任务只注入经各自执行生成的 stdout 和经同规则登记的观察。保留一个只携带共同协议、未注入 stdout 或观察的对照，检查未送达的检查未被算作输入，模型不把任一真实检查结果猜测为已知。此夹具的成对结果、各项分母和无结果分开记录。

| 验收维度 | 通过条件 |
| --- | --- |
| 实际送达与引用 | 以账本原字节对照隔离接收端的实际请求，复算消息与请求 SHA-256。将草稿引文的一基位置追到送入的 stdout、正确项目、Execution、角色、序号、版本、半开字节范围及摘录摘要。比对固定成员与 Evidence/Observation 的一致性。用相同内容的另一执行产物作错配对照，验收清单应能查出身份不符。 |
| 观测改变判断 | 由独立人员先按冻结协议从原始字节给定预期，再评估两臂模型草稿。要求可把正常退出、字段判定和建议分别对应到实际观察。缺观测对照应保留不确定性。固定脚本如果直接指定了判断，最多证明接线。 |
| 权限和回滚 | 错项目、错版本、错摘要或成员移除重加的旧快照无法被声明为下一轮有效输入。撤销工具权限后重新提交检查须由既有执行门拒绝。取消或终态审计失败不得形成可绑定的新产物。 |
| 重复与恢复 | 用相同请求键重复提交检查或续轮，核对稳定 Execution 与 Invocation ID、没有额外执行或额外生成。按 Execution 终态后／快照前、模型接纳后／派发前、派发后／终态前三点检查重启。第一个断点只复读已持久化的执行与制品，第二个沿既有未派发恢复，第三个保持 `unknown` 且不自动重发。对没有新证据的模型建议，验收驱动只读取原回执。更换请求键不代表已经获得新检查的授权。 |
| 独立签收 | 对照 Execution 终态、草稿、Evidence、Finding、Review 和 Acceptance 记录。模型草稿不会推动 Finding 或 Acceptance。夹具测试账号与真正自然人的复核分开登记。 |

本次只核对源码及既有归档，新增执行和模型调用均为 0。后续组合验证的样本上限为两次由人工指定的合成导出检查。先用可控接收端验收接线和故障，若另行进行本地真实模型验证，规划为一次共同初始草稿、两个观测续轮和一个缺观测对照，合计四次生成。发生未知派发、出处无法核对或越权即停止该评估轨迹。可借用 R.1 夹具故障用例、C.1 实际输入对照及文档反馈恢复用例作为各环节参考。两臂的组合、压缩下的效果及独立质量结论均待实测。该验收设计与 Selector 取舍测试、Core-C 综合质量及 Core-D 准入分别记录。[既有故障回归](../VERIFICATION-CORE-R1.md#实际命令与故障记录) · [既有模型续轮夹具](../../integration/core_c1_joint.py#L133)

成对验收已有两份合成输入及冻结的预期观察。标签只用于离线核对。还没有运行成对检查或后续模型调用。[A 输入](../../integration/fixtures/controlled_feedback_pair/input-a.json) · [B 输入](../../integration/fixtures/controlled_feedback_pair/input-b.json) · [离线预期观察](../../integration/fixtures/controlled_feedback_pair/expected.json)

## 充分性修订阶段的离线回执

本节以 `341d01e8ea77afa507198c8a1e11844b07557c77` 为核查基线。已有接口可以闭合人工批准的固定检查、已登记观察和现有会话续轮。当前缺少的最小衔接是一份按实际标识关联前后轮次的可核对记录。首个验证把该记录留在本地验收产物。需要在界面展示时，可以评估从现有授权账本派生只读视图，并继续区分已检查、已固定、已送达和尚未确认。[固定成员解析](../../internal/contextmanager/fixed_v2_read.go#L137) · [续轮输入装配](../../internal/coreb/input.go#L14) · [既有收发核对](../../integration/core_c1_joint.py#L146)

| 环节 | 离线夹具所关联的记录 |
| --- | --- |
| 目标和假设 | A、B 共用目标、初始假设和同一个续轮问题，保存前一 Invocation 标识。初始消息只说明如何核对固定样本。 |
| 人工批准的能力与观察 | 固定 `a-export-v2` 和 `export-fields@1`。Execution 的 stdout 通过具体角色、序号和制品版本关联 Observation。记录半开字节范围、摘要和输入父项。样本中公开 ID 为空时，计数依然得到支持，且空 ID 反驳“此样本具有保留的非空公开 ID”。由于 B 的输入本来没有该字段，不能据此推断导出器丢失了已提供的字段。 |
| 续轮确实收到什么 | 同项目固定快照绑定 stdout 和 Observation 正文，保留固定成员、引用序号和摘要。模拟接收端的请求字节和 Invocation 的有效消息独立保存并逐项核对。B 的反证必须从原始 stdout 可见，观察标签作为有出处的补充。 |
| 日常推进与确认 | A 草稿可以建议在当前样本范围内结案，B 草稿可以将关注点转向输入字段完整性。没有观察的对照保留未知，并建议补充观察。其他样本的行为仍未决；若需新的固定对照，由人工按既有授权决定。建议属于离线判据，现有草稿仍只提交 `observations` 和 `limitations`。Finding 保持 `candidate`，Review、Acceptance 均为空，已配置的人工门保持 `waiting_review`。 |

对已完成 Execution 在冻结前的中断，验收以原产物回执恢复；对已接纳但尚未派发的 Invocation，沿现有接纳记录恢复；已派发但未获得可确认终态的 Invocation 保持 `unknown`；丢失运行所有者的 Execution 保持 `interrupted`。后两种情况不重复执行，未取得已归档产物时不为下一轮补写观察。记录关联应使用实际项目和身份标识，不能以两个产物内容相同推断属于同一次执行。[运行恢复](../../internal/execution/manager.go#L303) · [会话恢复](../../internal/coreb/invoke.go#L39) · [人工门写入](../../internal/workflow/core_commands.go#L293) · [Finding 复核与目标验收入口](../../internal/research/store.go#L248)

可执行的静态检查覆盖两臂、缺观察对照、四个恢复检查点和十项负例，负例包括外项目、执行错配、版本错配、请求摘要篡改、必要来源降为可选、反证错标、跳过具名复核或人工门，以及未知调用重复派发。数据使用合成标识和模拟的回执、草稿及状态。静态通过只证明这些离线记录可区分并核对，应用组合接线、实际重启与真实模型判断仍需另行验收。

```sh
python3 integration/fixtures/controlled_feedback_pair/verify.py
```

[离线回执与状态](../../integration/fixtures/controlled_feedback_pair/feedback_cases.json) · [校验器](../../integration/fixtures/controlled_feedback_pair/verify.py)

## 导出字段切片的实际接线

固定作用域的实现已采用独立 `export-field-check` Profile。模型可提出两个已登记用例、请求证据或结束；验收驱动只执行已授权、未执行的单个固定用例。WorkUnit、Execution、Observation、固定快照和 Invocation 均走既有接口。首个切片的结构校验、状态变更和实测时间线见验收报告。两臂夹具和历史设计保留为独立证据。[实际验收](../VERIFICATION-CONTROLLED-EXPORT-FEEDBACK.md)
