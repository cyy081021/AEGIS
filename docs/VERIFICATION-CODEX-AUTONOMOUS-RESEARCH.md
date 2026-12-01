# AEGIS 自主研究接线与首次真实验收

状态：已取得材料生疑、真实 specialist 委派、Worker 工具执行与证据驱动的继续调查轨迹；完整专业研究闭环和 Finding 真实端到端验收仍未完成，目标继续有效。

最新真实受测基线：`79bae7482e63ad90ff52612104435bfe359a0a63`。其中 `0b22690` 仅放开显式云端输入配置至 64 KiB，并纠正研究投影不替代历史的源码注释；既有配置默认值不变。研究修订入口已在 `ba651e4` 实现。真实模型受测源码仍单独固定为下文各运行的提交，不将新工程倒填为已实测。

## 2026-12-01 容量增量与首次新运行

归档 `deepseek-capacity-001` 是独立的首次运行，使用 48 KiB 新部署与新 Manifest，最多 8 次调用 / 2 次工具，Prompt、Context、固定材料和结果 Schema 与前轮角色/证据配置一致。调用预算从 10 减为 8，因此不能描述为纯单变量质量比较。新配置的规划上界 ¥0.933888，符合用户每批低于 ¥1 的授权；真实计费仍依供应商 usage/账单区分。

本批实际 **5 次 DeepSeek / 1 次 Worker 工具**。主 Agent 两轮材料提问、委派；Worker 一轮选择匹配的 `export_beta` 输入、一轮以真实 stdout 正确反证“输出会剔除 internal_note”，随后又对已经 `refuted` 的问题提交 `check attribute`。第五轮说明文字说要结束，正式 JSON 仍是 check；平台按现有 `question_is_closed` 拒绝，保留原动作。没有将说明改写为 finish，也没有自动补跑剩余 3 次调用或 1 次工具。

五轮均收到真实 HTTP 200/stop，输入 **27,119**、输出 **985** Token；缓存命中 6,912、未缓存 20,207，按冻结峰值费率估计 **¥0.04857048**（不是账单）。当前累计 **26 次 DeepSeek / 7 次真实工具**、输入 **141,649** / 输出 **5,203** Token，归档费率估计 **¥0.27825832**。未知、重派为 0。

这次最大消息 29,586 字节，没有走到原 32 KiB 上限，故**不能把本批当成超过旧上限后的真实模型回报验收**。两份旧拒绝消息 38,380 / 33,445 字节原样通过 48 KiB 离线容量预检，配置、摘要及实际请求一致性由工程检查支持。确定性 revision 流程在 64 KiB 独立配置上到达九轮、两次实际工具、同一 Finding 撤回和重启恢复；尾部夹具错误仍按未完整 PASS 归档，不冒充真实模型修订。

本批继续证明固定输入匹配、真实 Worker 执行及对单个反例的理解。单次输出不证明独立复现；没有第二实验，没有父 Agent 回报收尾，没有持久化 Finding。新阻塞涉及已关闭问题仍展示未完成检查以及模型正式动作与结束意图不一致；其因果贡献未隔离。后续只作定向契约处理，不在本批重新生成或追求 Finding 数量。

## 目标与实际边界

用户提供对象、目标、材料及授权边界后，日常研究默认无人参与：AI 自己提出具体问题，复用 Factory/Manifest 选配专业 Agent，委派实际分析与测试，接收原始证据，根据证据与反证继续、转向、缩小或撤回判断，并自动整理 Finding、评级及报告。人可以介入，交付后可独立复现；正式 Review/Acceptance 与普通研究推进分开。

本轮独立工作树为 `outputs/AEGIS-Codex-Autonomous`，分支 `codex/autonomous-research`。Harness 的未提交成果在 `568e8e66ef42a5b68414ff7b977c7a64675cd825` 做了独立快照，来源及 130 项文件摘要见 `docs/development/INHERITED_HARNESS_SNAPSHOT.json`。未修改 Harness 或 Context Manager 的工作树。本次按用户最新授权交付该独立分支到 GitHub，不合并 main，不变更生产部署。

阶段样例使用现有自制本地导出器、固定输入及一个资料转换专业角色。这里验证研究运行与成果接线，不能代替跨专业泛化、任意新对象适应或完整红队能力验收。

## 已接入的工程

| 部分 | 实际实现 | 边界 |
|---|---|---|
| 委派 | `specialist-delegation@1`，主 Agent 用 `research-step@1` 选择已有固定专业 Manifest；Worker 使用独立 Core-B Conversation | 单层、顺序委派，现有能力子集；未实现任意能力安装或新的并行调度器 |
| 回传 | 固定 Invocation、快照、来源版本和字节引用；Worker 原始工具观察进入父 Agent 后续实际请求 | 摘要与实际证据分别保存，不能仅凭摘要认定来源已送达 |
| 问题 | 同一观察可提出不同问题；新一轮固定快照可为同一运行中的问题补证；`fixed-source-questions@1` 及显式提示 Profile v2 允许以实际送达的普通材料正文起问 | 不把材料冒充实验观察；检查仍需本次运行实际观察。初始来源接线的真实模型质量单列，不因单元测试通过而宣布成功 |
| 恢复 | 复用既有 Scheduler/Runtime 围栏；父授权换代后恢复子调用不得派发 | 旧 unknown 不自动重放；已有执行不因模型失败而重做 |
| 成果 | `finding-assessment@1` 是既有 `research-step` 的应用动作；显式 `@2` 增加原命题被支持或推翻的关系，模型仍须填写标题、评级及依据、影响、条件、复现与修复建议 | 当前送达/引用的真实观察必须成立；原命题状态不等于漏洞存在。V2 保留每项检查、依据及未完成项；机器判断质量另评 |
| 持久化 | 既有 Artifact、结论节点、Finding、EvidenceSet 与运行检查点在同一事务写入 | 无新表/迁移；candidate 不自动生成独立 Review/Acceptance，也不阻止后续自主研究 |
| 工作台 | 现有研究页显示问题、专业委派、模型成果及出处，生成 Markdown 报告 | 组件测试与浏览器真实交互分别记录 |

普通工具仍使用固定输入，`arguments` 不支持动态实验参数；委派和成果记录的参数不代表工具输入自由度已放开。该缺口属于完整目标的后续工作，不能被样例通过掩盖，也不是平台永久上限。

`ba651e4` 已实现研究 Agent 的 `reopen_question` 与 `revise_finding` 行动入口，并保留旧 Finding 历史与新证据绑定。当前工程/定向验证不能替代真实模型端到端证明：真实模型尚未完成“已有结论 → 新观察 → 自主重开/修订 → 形成新版本且保留前后关系”的完整闭环；其中服务端 withdrawal 尚未由真实轨迹跑通，仍待实际研究验收。重复另提同一问题仍不能冒充修订。

## 首次原生模型结果

`live-001` 在原生 Provider 组装时发生本地 Go panic，实际生成 0 次。根因是新研究 Profile 被旧实验 Profile 的 Schema 分支处理。`092ef6514efeaaf4d1802648bc25949e04bebf42` 修复该错误，并添加原生请求及引用范围回归。

`live-002` 取得 Qwen2.5-0.5B-Instruct Q4_K_M 的首次真实回执：HTTP 200、正常 stop、输入 3323 Token、生成 380 Token。输出同时包含互斥行动字段，并提出未提供的工具；应用严格拒收 `invalid_output`。工具执行 0、专业委派 0。保留失败，不自动改写输出、不重放。它证明真实调用已发生，未证明自主研究能力成功。

DeepSeek 的独立端到端配置、次数和停止规则见 `docs/verification/codex-specialist/SPECIALIST_DEEPSEEK_FROZEN_PLAN.md`。该轮包含新的成果记录接线，不是与 Qwen 的纯模型单变量比较。

`deepseek-live-001` 停在源码身份采集：WSL Git 读取 Windows 工作树过慢，未创建研究运行。账本确认模型/工具均为 0；原件保留。随后只将身份采集改为显式原生 Git 并加超时，未改变模型配置。

`deepseek-live-002` 在 `d94a281490441e5b11f14120a5d4da866d9d8c7f` 上取得首次 DeepSeek 正式回执。模型从公开字段与内部备注的材料语义提出泄露疑点，但 JSON 选择 propose、引用尚不存在的 `obs:1`，与其文字中“先运行 control”的计划不一致。Core-B 结构通过，研究应用按原契约拒绝 `ledger_citation_not_delivered`。实际模型 1 次，输入 3294、输出 124，工具/委派/Finding 均 0。事实、有限语义判断及非因果归因见该目录 `ASSESSMENT.md`。

该结果同时暴露初始材料缺少正式提问通路。`8b9678a9fd8d5f02d1df449557b6cd0dcd7c3e85` 在既有来源引用和问题账本上补接：新运行明确启用材料来源契约，主/Worker Manifest 必须固定提示 v2，旧 v1 原文和结果 Schema 保持。相同配置版本请求不同提示版本返回明确冲突，不能默用旧 Manifest。没有新表、迁移或 Runtime。原模型回执不会被纠正或重绑。

修复后的独立有限验证 `deepseek-material-001` 已在 `82afcb88b4dd0794cdb92d1e90af49d7a27cb84a` 执行。原上限为 11 次新请求、3 次工具；实际 4 次新 DeepSeek 回执、2 次本地工具，运行在第 4 轮 `invalid_output` 后停止。未耗尽的额度没有自动转为重试。

| 轮次 | 实际行为 | 验收解释 |
|---|---|---|
| 1 | 从手册和固定材料提出“公开导出会排除内部字段”的性质，引用真实材料 1，应用接纳问题 | 初始材料自主起问有限通过 |
| 2 | 主 Agent 直接选择 export_alpha，实际输出仅含公开字段 | 真实工具执行；没有委派 Worker |
| 3 | 模型指出第一次输入根本没有内部字段、不能验证性质，改选 export_beta | 一次实际观察影响后续选择；不是脚本指定动作顺序 |
| 4 | 读到实际 stdout 中的合成 internal_note，指出原性质被反证；JSON 写 `outcome=refutes` | 观察解释有条件依据，但合法枚举应为 `contradicts`；严格拒收，未写正式 check/Finding |

这次模型的四份实际消息中没有完整的 `supports/contradicts/inconclusive` 枚举；云端使用 JSON-object 协议，不能将平台本地持有 Schema 当成已经送达。新显式 Prompt v3 补全原枚举和相对原命题的含义，保留 v1/v2、结果 Schema、验证器与原始失败。未通过增加 `refutes` 别名修饰历史成绩。

本次还暴露成果方向问题：推翻“会排除内部字段”的安全性质，可能是泄露风险的依据，不能因为问题状态为 refuted 就禁止记录。新增 `finding-assessment@2` 由模型明确填写 `question_outcome`；服务端核对其与原问题状态及实际观察一致，保存原命题、检查依据和未完成项。它不把所有 refuted 状态自动当漏洞，也不强制模型改成某种句式；旧 @1 原义保留。这个修复之后尚无真实生成成绩。

原始请求和回执 SHA-256 在本轮独立复算 4/4 一致；4 份回执均为 HTTP 200/stop。输入 21,999 Token、输出 584 Token；累计本阶段 DeepSeek 5 次、输入 25,293、输出 708，供应商实报 usage 对应估计 USD 0.008098812（不是账单）。真实专业委派 0、正式 Finding 0、unknown 0。第二份 stdout 只证明固定合成输入下内部字段被导出，不证明生产数据泄露；单次 beta 也不证明同条件重复性，模型把它称为 reproduce satisfied 的措辞不予升级采信。详见 `deepseek-material-001/INDEPENDENT_ASSESSMENT.md`。

### Contract-repair follow-up: real Worker, wrong fixed input, no security conclusion

原先冻结的 contract-repair follow-up 已在独立的 `deepseek-contract-repair-001` 中实际执行。7 次 DeepSeek HTTP 请求均取得 200/stop 与完整 usage；6 条 research-step 消息被接纳，Worker 第 5 轮因 829 码点摘要超过 800 限制而 `invalid_output`。共 1 次实际本机 Worker 工具执行。主 Agent 自行提出材料问题并选择委派；Worker 最初误将 `export_alpha` 当作处理 staff-note 输入，实收执行收据却固定为 `public_only`，其中没有 `internal_note`。Worker 下一轮识别该证据不足；主 Agent 后续使用实际观察和 `invalid_output` 状态保留未知并未记录 Finding。最终 Run 为 `finished/model_finished`，问题仍为 `open`，结果与质量均为 `NOT_ASSESSED`。这证明了一条不完整的真实 Worker 轨迹及其证据校正，不证明导出器有无字段过滤漏洞。[独立评分](verification/codex-specialist/deepseek-contract-repair-001/ASSESSMENT.md) · [逐轮原始回执与指标](verification/codex-specialist/deepseek-contract-repair-001/TRIAL_REPAIR_METRICS.json)

本轮共 37,464 输入 Token（5,888 cache-hit，31,576 uncached）、1,679 输出 Token，皆来自供应商实报；按本轮所给官方 CNY 费率估算约 ¥0.07681952（非账单），所有输入按最高未缓存费率估算上界 ¥0.08836。累计保留原来的 **5 次 DeepSeek／2 次工具** 和早期无派发失败，再加本轮 **7 次／1 次**：当前这组修复后真实轨迹合计 **12 次 DeepSeek／3 次实际工具执行**。本轮使用的应用源码身份为 `e974bab` 加冻结的 52,041 字节 tracked diff（SHA-256 `13dfde8c…bf2580`），另有 369 项 source-hash 清单；不将应用描述为仅在 `e974bab` 上运行。

### Input-binding follow-up: matched synthetic field emitted

独立运行 `deepseek-input-binding-001` 基于冻结源码 `ba651e48219c71f81d852622e0d52debd5c2836d`（tracked diff 0 字节）。4 次 DeepSeek 请求均为 HTTP 200/stop，计划上限 10 次，实际只使用 4 次；未补满剩余额度。主 Agent 从手册和合成资料提出 `internal_note` 不应进入发布输出的问题，选择固定 `export_beta`，其执行收据将 `staff_note_alpha` 的 test-input artifact 5 v1（SHA-256 `0ee9703b…cdd8`）与程序、协议绑定。真实执行 exit 0，stdout 83 字节（SHA-256 `9fc8e54f…af8`）含与输入相同的 `SYNTHETIC-STAFF-NOTE-ALPHA`，不是仅从自然语言或工具名推断输入。

模型正确解释实际输出与原安全性质矛盾，并尝试记录候选 Finding。但记录动作引用 `[1,3,7]`（stdout、手册、输入），遗漏了已送达的 Observation 来源 `obs:2`，平台以 `finding_evidence_not_delivered_or_cited` 拒绝。它不是缺 stdout：stdout 来源 1 已引用。最终运行 `blocked/finding_admission`，持久化 Finding、正式 Review、Acceptance 均为 0。`NOT_ASSESSED` 是原 driver 因未持久化 Finding 自动生成的状态字段，不是对本批语义解释的独立否定；独立评分确认模型正确理解了这次有限合成观察与原命题之间的矛盾。尝试文本中的 severity 不构成已接受评级；也不把“会排除内部字段”被反证自动等同为正式漏洞。无 specialist delegation，只有主 Agent 的一次真实固定工具执行。该结果证明本次合成输入在本地固定执行中被输出，不证明生产数据暴露或实际生产影响。[独立评分](verification/codex-specialist/deepseek-input-binding-001/ASSESSMENT.md) · [逐轮请求、回执、用量和执行指标](verification/codex-specialist/deepseek-input-binding-001/TRIAL_REPAIR_METRICS.json)

本批供应商实报 24,749 输入 Token（4,736 cache-hit、20,013 uncached）及 976 输出 Token；按已归档官方峰值人民币费率估算 ¥0.04802344，非账单。与上一 `deepseek-contract-repair-001` 批相比，Prompt v4、控制与固定输入映射、可用执行数（2 对 1）、模型调用上限（10 对 7）均变化；上一批实际使用 7 次调用／1 次工具，本批实际使用 4 次／1 次，不能将结果差异归因于单一变量。保留上一阶段 12 次 DeepSeek／3 次工具与本批 4 次／1 次后，当前累计 **16 次 DeepSeek／4 次实际工具执行**；两批估算合计 ¥0.12484296（非账单）。本批原件与新增独立索引保存在独立目录；未改写先前归档索引或原始回执。
### Role-evidence follow-up: delegated Worker executes, then capacity blocks return

独立运行 `deepseek-role-evidence-001` 的冻结记录为提交 `9b12c2bec0eff463b8e4eb8b16855fecf783d5d1` 加 9,419 字节 tracked diff（SHA-256 `1fb2b460…de72c`）；其中 375 项应用源码逐件与该提交一致，差异属于报告说明，不改变受测应用源码。按真实 Invocation 所属 Conversation 与 delegation ID 计数，父 Agent 实际派发 2 次、Worker `data_transform` 实际派发 3 次，共 5 次 DeepSeek HTTP 200/stop；Worker 在 Manifest 2 v2、Conversation 2 中实际运行 `export_beta` 与 `export_gamma` 两个固定控制。两份成功执行回执的 stdout 分别从匹配的 `staff_note_alpha` 与 `staff_note_beta` 合成输入中输出 `internal_note`，两种不同值各出现一次。Worker 对第一观察作出正确的 `contradicts` 判断，并自行选择第二合成记录检验是否只是 alpha 特例；第二执行确实发生，但之后没有模型回合解读它。

阻断原因是两个准确的派发前容量拒绝：Worker Invocation 6 的序列化输入为 38,380 字节，父 Agent Invocation 7 为 33,445 字节，均超过该 DeepSeek 配置固定的 32,768 字节 `cloud_message_bytes@1` 限额。二者 `capacity_status=budget_exceeded`、没有 provider 回执、没有网络派发；不可计作模型调用。故本轮是 **5 次真实派发 + 2 次容量拒绝**，不是 7 次模型调用。预算上限 10 次调用／2 次工具，实际 5／2，未重试。虽问题已有第一项 `reproduce=contradicts` 结论，`attribute` 与 `exclude` 仍待检查；Worker 没能返回第二观察后的总结，父 Agent 也没有接续分析。无持久化 Finding、独立 Review 或 Acceptance。`NOT_ASSESSED` 是 driver 在无已保存 Finding 时的自动状态；独立证据判断仍确认本轮实现了有效的主 Agent 委派、真实 Worker 执行及有依据的首轮反证解释。本轮两份样本级输出证据不证明生产数据暴露或真实环境影响。[独立评分](verification/codex-specialist/deepseek-role-evidence-001/ASSESSMENT.md) · [Invocation 角色、派发、拒绝与执行指标](verification/codex-specialist/deepseek-role-evidence-001/TRIAL_REPAIR_METRICS.json)

本批供应商实报 27,024 输入 Token（5,120 cache-hit、21,904 uncached）与 855 输出 Token；按归档官方峰值人民币费率估算 ¥0.0508528，非账单。与此前累计 16 次 DeepSeek／4 次工具合并后，当前累计 **21 次 DeepSeek／6 次实际工具执行**，累计实报用量为 **114,530 输入／4,218 输出 Token**，峰值费率估算合计 ¥0.22968784（非账单）。第二次工具执行后的两次容量拒绝没有发送或产生 usage。原始 29 个文件及独立索引保存在独立目录，未改任何 `work/` 原件。

## 工程与质量证据分开

- `run-011`：确定性 Provider 驱动两个真实本地执行，Worker 回传实际反证，父 Agent 下一次请求取得该证据，脚本化判断缩小范围。7 个确定性响应，真实模型 0。证明接线，不能证明模型自主调整。
- `unknown-001`、`cancel-001`：确定性故障验证已有工具执行及请求恢复不重复；不能合并为模型质量成绩。
- `recovery-001` 保留发现的真实恢复缺陷：父能力撤回再授后，旧子 accepted 曾被恢复派发。修复后的 `recovery-003` 将该调用拒绝在派发前，新增派发 0。原失败不删除。
- `finding-006`：8 次确定性响应、2 次实际本地执行，自动写入 1 份候选 Finding。审计故障使 Artifact、结论节点、Finding 及运行检查点整体回滚；使用同一已成功模型回执恢复本地写入，不新增模型发送。重启后记录不重复，新增发送 0，Review/Acceptance 均为 0。当前夹具是信息级的字段保持判断，仅证明成果接线、权限与事务行为，不证明模型发现了漏洞。对应工程为 `c08a70f38ae39396857d89371a87277275848fd9`；试验在该提交前的同一源码上执行，最后差异是重复指导语减量。
- `finding-004` 保留最后一轮 32,850 字节超过 32,768 字节准入限制的拒绝，未发生该轮派发；后续减少已在同一会话保留的重复指导语，未提高部署上限。`finding-005` 是夹具误读 `findings` 而非 `recorded_findings` 导致重复记录建议，程序正确拒绝 `finding_already_recorded`；修正夹具后的独立结果是 `finding-006`。早期 `finding-001` 至 `finding-003` 也保留，不回写为通过。
- `initial-source-005`：材料来源接线、主 Agent 委派、Worker 实际工具、回传与重启保护通过；真实模型 0。
- `initial-source-finding-002`：在上一接线上继续由主 Agent 保存候选 Finding，固定材料仅为背景，证据集链接实际 Observation。8 次确定性响应、1 次真实 Worker 执行；Finding 审计失败原子回滚，随后复用同一回执本地提交，重启新增派发/执行 0，Review/Acceptance 0。第一份夹具因局部 import 错误在末尾读取 Artifact 时失败，原件保留。该测试是工程信息级观察，不是漏洞质量验收。
- `initial-source-refuted-004`：显式 Finding v2 在实库中保存反证方向、原命题、检查证据及未做的 exclude；仍为信息级合成观察，不是漏洞质量成绩。8 次确定性响应、1 次实际 Worker 执行，审计回滚/同回执恢复/重启不重复通过。`001`–`003` 是末尾断言措辞或 Markdown 转义不匹配的夹具失败，原始运行保存。`initial-source-v1-regression-001` 验证默认 v1 仍是原有 answered/supports 关系，没有新字段回填。
- 修复后的真实 DeepSeek 原始轨迹和独立质量意见已经保存；真实 Worker 路径及完整成果仍未通过，不能用上述脚本化成功替代。

材料提问接线完成后的 Go 19 个测试包 `go test -race -count=1 ./...` 通过，`go vet ./...` 通过；增加 Manifest 版本重用拒绝后，Core-B/exportcheck 定向测试再通过。此处记录工程检查，未执行新的迁移、长稳或正式生产部署。

Prompt v3 与 Finding v2 的定向 `go test -race -count=1 ./internal/coreb ./internal/exportcheck ./internal/research ./internal/agentruntime` 通过。前端在独立副本按当前锁文件离线安装后，typecheck、Vitest 27/27、Gateway 6/6 通过；真实浏览器未运行，不将组件渲染测试算作浏览器验收。

初次环境/夹具故障、模型失败、修复后工程复测的目录分别保留。调用数量按独立实际发送统计，同一原件被多个报告引用不重复计数。缺失供应商 usage 不记为零费用。

`docs/verification/codex-specialist/ARCHIVE_INDEX.json` 与 `SHA256SUMS` 索引 521 份现存文件（41 个目录，23,150,129 字节）；索引不等于独立试验或通过数量。521/521 在当前工作树及 Git 暂存 Blob 中逐件复算一致。对同批文件进行本地精确凭据泄露扫描，没有发现所用临时凭据；没有记录凭据值或其摘要。没有单独留存源码/二进制身份的早期确定性夹具，在索引中保持缺失，不补造身份。模型运行的冻结文件则保存其实际源码与二进制摘要。

本节所述 bounded contract-repair 计划已实际执行；原冻结计划文件保持不变，完整原始请求、回执、工具收据、报告及 source-identity 补充均归档在 `verification/codex-specialist/deepseek-contract-repair-001/`，另以本轮独立 `TRIAL_REPAIR_INDEX.json` 与 `TRIAL_REPAIR_SHA256SUMS` 建立增量完整性索引。此运行仍是修复后组合验证，不是单变量模型比较。任何后续独立试验须单独记数，不倒填或改写本次计划与之前结果。

## 审查意见处理

监察建议由构建方依据源码和证据独立判断。已采纳固定样例/泛化区分、初始来源接线缺口、工具动态参数缺口和真实漏洞语义单独验证要求。没有据此暂停当前获授权验收、增加日常统一人工门或启动新的基础设施专项。

当前目标仍是默认自主研究。签名资料和正式生产部署不作为普通已授权研究的统一前置条件。历史 Core-C/Core-D、独立签收与长稳结论未更改。

## 本次交付检查点

在最终应用 `9b12c2b` 上重新执行 `go test -race -count=1 ./...`，19 个测试包通过；最终 `go vet ./...` 退出 0。这不包含需要单独实库环境开关的未运行测试。原始 race 日志、结果说明和源码对照在 `verification/codex-specialist/final-engineering-checks-001/`。历史短回归、PostgreSQL 问题账本检查及前端检查仍保留各自的受测源码范围，不倒填为本次完整专业验收。

当前已实现、实际证明和未完成的能力汇总见 [自主研究阶段状态](development/AUTONOMOUS_RESEARCH_STATUS.md)。最新容量阻断尚未修复；本次没有为凑齐成果追加第四批真实生成。

按用户要求另开的专业能力设计对话已完成只读核查及官方资料研究，交付包归入 `development/professional-capabilities-v1/`，6 项摘要逐件复算一致。包含 ARTEX 实际调用链、七领域能力矩阵、专业提示模块及两条受控接入路线；这些内容未导入运行档案，未安装工具，未新增模型调用。它属于可实施设计，不是专业能力实际验收。
