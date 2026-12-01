# 自主研究阶段交付：已实现与未完成

后续交接入口：[项目初衷、完整要求与验收原则](../PROJECT_PURPOSE.md)；[2026-12-02 引用提示修复与交接](CITATION_GUIDANCE_FIX_2026-12-02.md)。下文为历史阶段记录，其中的分支、能力缺口与调用统计不应自动视为最新总量。本轮交付以新报告、对应提交与原始证据为准，不改写旧实验结论。

2026-12-01 只读交付增量已完成阶段记录导出，适用于尚无最终草稿的运行。实现、离线验证和待验范围见 [阶段记录导出](READONLY_STAGE_REPORT.md)。本次真实模型调用、研究工具执行及云端扫描均为 0。下文保留上一批研究交付的历史状态。

日期：2026-12-01。最新工程：`e60e5bd9d0e0c35d285b9cb157af4badbb152eba`。最新真实受测 HEAD：`79bae7482e63ad90ff52612104435bfe359a0a63`；容量工程 `0b22690`。后续 v3 视图工程不倒填真实成绩。
分支：`codex/autonomous-research`。这是独立于 Harness 的开发分支；本次按用户授权推送该分支，不合并 main，不变更生产部署。

## 目标及本次结论

用户给出研究对象、材料、目标和授权边界后，AI 默认自主提出问题，选配专业 Worker 实际分析、测试，以原始证据和反证决定后续研究，形成可复核的判断、报告和有依据的 Finding。人工可介入，独立 Review/Acceptance 继续单列。目标是全面、深入、正确的研究，不要求每个对象都找到漏洞。

本次已证明这一链路中的具体研究行为，但完整目标尚未通过。上一真实运行已看到 Worker 识别反证后选择另一输入补证，随后被 32 KiB 容量挡住。本次最小工程允许显式更大部署，保留全部证据和默认值；独立 48 KiB 真实运行再次完成材料提问、委派、匹配输入和单个反例分析，但在模型向已关闭问题提交检查时停止。该运行没有走到超出旧上限的位置，不能宣称真实回报与收尾已通过。无 Finding 本身不否定研究进展，已有有限反例也不证明全面研究已经完成。

## 当前能力与证据

| 能力 | 实际实现与验证 | 尚缺部分 |
|---|---|---|
| 对象/目标到任务启动 | 正式研究 API 接受固定 Plan，部署、已发布配置及材料可复用；不要求产品每次新建测试数据库 | 调用方仍须准备 Goal、Manifest、Workflow、快照、候选专业角色及工具输入；没有完成“只交对象和笼统目标→自动形成适合 Plan”的产品准备过程，现有工作台主要读取已有运行 |
| 材料驱动提问 | `fixed-source-questions@1` 允许以真正送达的固定材料起问；有真实模型记录 | 样例材料及三个输入均为披露过的开发对象，不证明对未知多域目标的广泛发现能力 |
| Factory/Manifest 专业委派 | 复用现有配置、独立 Conversation、Runtime、Workflow、Scheduler、Execution；真实主/Worker 调用和工具执行已有证据 | 当前仅一个 data_transform 专业档案、单层顺序委派；没有多专业选择质量或并行工作验收 |
| 固定实验输入 | `fixed-control-inputs@1` 让模型看到工具对应的固定 Artifact 身份、版本和摘要 | 普通工具非空 arguments 仍受限，尚无根据新观察自动生成一般测试输入的路径 |
| 角色工具子集 | 可选 `coordinator_controls`，程序准入和实际展示保持一致；旧 Plan 省略该字段保持原义 | 本次主 Agent 不能直接用普通实验工具，因此不能以本次委派证明模型独立判断了是否需要委派 |
| 观察改变下一步 | 最新 Worker 读到第一项真实输出后，选择另一条记录及不同 note 值作补证；未由脚本预定该选择 | 第二项输出后的模型解释与父 Agent 收尾未发送；两种输入反例不能替代同条件独立复现或生产影响验证 |
| 问题及成果证据 | 版本化状态视图展示原始命题来源、已完成检查和 Observation；Finding v2 区分命题被推翻与漏洞判断 | 最新真实运行尚无持久化 Finding；既有信息级确定性成果测试不等于漏洞专业质量通过 |
| 结论修订/撤回 | `research-revision@1`、`reopen_question`、`revise_finding` 已实现；64 KiB 确定性服务流程已有九轮、两次工具、撤回、审计回滚与重启复用的部分实库证据 | 末尾夹具读 stdout helper 错误，完整脚本尚未 PASS；真实模型修订未验收，不能把确定性响应计为自主撤回 |
| 报告和工作台 | 既有研究/Findings 页及 Markdown 报告能呈现来源和修订关系；组件、Gateway、类型检查通过 | 此增量未完成真实浏览器验收；没有完整自主研究成果报告的真实模型验收 |
| 专业工具/方法 | 独立设计已交付并纳入本分支：ARTEX 调用链、七领域能力矩阵、2 个角色/7 个领域/4 个方法提示模块，以及 API 与源码两条优先接入路线 | 内容包尚未导入档案，适配器尚未安装/接入；API/身份、源码、二进制、协议、云/主机等专业能力尚未在本分支完成实际研究验收 |

## 真实调用的准确统计

| 独立运行 | DeepSeek 实际发送 | 本地实际工具 | 主要结果 |
|---|---:|---:|---|
| deepseek-live-002 | 1 | 0 | 提问引用未送达的 obs:1，被原契约拒绝 |
| deepseek-material-001 | 4 | 2 | 观察驱动改选并见反例；非法 outcome 枚举拒收 |
| deepseek-contract-repair-001 | 7 | 1 | 真实委派与 Worker；输入映射误解，随后识别证据不足；摘要长度拒收 |
| deepseek-input-binding-001 | 4 | 1 | 正确选择含内部字段输入并解释反证；Finding 缺 Observation 引用，被严格拒收 |
| deepseek-role-evidence-001 | 5 | 2 | 主 2 次、Worker 3 次真实调用；Worker 两次实际实验；另 2 条 Invocation 容量拒绝、未发送 |
| deepseek-capacity-001 | 5 | 1 | 主 2 次、Worker 3 次；单个反例后向关闭问题提交检查，被拒绝；未补跑 |
| 合计 | **26** | **7** | 不包含确定性接收端、无发送准备失败及之前单独的 Qwen 失败 |

供应商实报累计输入 141,649 Token、输出 5,203 Token。按各批归档的费率估计合计 ¥0.27825832，非供应商账单；不能把 Invocation 条数代替实际调用数。最新批次 27,119 输入、985 输出，估计 ¥0.04857048。各批均未自动补满调用额度，失败保留原状。

## 当前直接阻塞与后续顺序

1. **多轮输入容量的限定解除。** 旧 Worker 38,380、父 Agent 33,445 字节原样复算；现有 Context 已精简来源，历史仍保留。`0b22690` 允许显式最高 64 KiB，原配置和摘要原义不变；新批次固定 48 KiB / 8 调用，规划 ¥0.933888。该值计本地 JSON 字节，不是模型 Token 窗口。新实际运行提前停于别的原因，未来消息仍可能超限，长期增长未解决；不能静默改旧部署或删反证。
2. **完成真实回报与收尾。** 最新模型正式动作向已 refuted 问题写 check；说明却说 finish。原请求展示未完成检查但底层只允许 open 问题写检查。已增加可选 `research_state_version=3`：open 保留可执行 `pending_checks`，非 open 显示 `unperformed_checks`；保留原证据指引和 0/1/2 旧表示。仅工程检查通过，尚无 v3 真实模型成绩。保留失败，不自动替换原动作，不为追求 Finding 继续补跑本批。
3. **专业方法和动态实验输入。** 独立设计以 API 状态/身份和源码线索到动态验证作为候选路线，接入前仍须确定实际适配器、输入输出和已有权限。它们应增加实际研究行为，不扩建平行框架。
4. **结论修订的实际验收。** 已有确定性服务原件覆盖“已形成结论→新反证→撤回→历史可读”的大部分路径，但完整脚本末尾尚有未完成项，真实模型修订尚未验证。保留夹具失败和局部通过的区别，避免反复整链测试替代研究能力推进。
5. **任务入口。** 通过既有配置和能力目录把对象、材料和目标转换为可运行 Plan；当前选用的是已固定的专业 Manifest，不能称为已经完成任意对象的动态专业组装。该入口应服务于实际研究路线，而非新建第二套 Factory 或 Runtime。

这些缺口属于当前实现和证据范围，不是 AEGIS 的长期能力上限。本次交付不关闭总体自主研究目标，也不改变 Core-C/Core-D、专业签收或历史质量结论。

## 交付导航

- [完整验证与历史失败](../VERIFICATION-CODEX-AUTONOMOUS-RESEARCH.md)
- [最新真实主/Worker 轨迹](../verification/codex-specialist/deepseek-role-evidence-001/ASSESSMENT.md)
- [显式容量批次与关闭问题拒绝](../verification/codex-specialist/deepseek-capacity-001/ASSESSMENT.md)
- [容量配置及修订流程工程原件](../verification/codex-specialist/capacity-engineering-001/README.md)
- [输入绑定验证](../verification/codex-specialist/deepseek-input-binding-001/ASSESSMENT.md)
- [初次真实 Worker 轨迹](../verification/codex-specialist/deepseek-contract-repair-001/ASSESSMENT.md)
- [结论修订契约](RESEARCH_REVISION_CONTRACT.md)
- [修订工程通过项与未通过项](../verification/codex-specialist/revision-engineering-001/README.md)
- [工作台离线检查](../verification/codex-specialist/finding-revision-ui-001/README.md)
- [专业能力与提示设计包：设计完成，尚未接入](professional-capabilities-v1/00-README.md)

原始工作目录 `work/`、临时数据库、服务配置和凭据不随本次提交推送。归档仅加入明确选择的报告与试验原件；原始失败与修复后独立运行分开索引。

## 2026-12-01 响应派生动作引用修补

已封存的 HTTP 身份案例第三轮选择了观察与对象位置，但漏填 `citations`。本轮完成动作级 guidance v2、明确示例和三类拒绝原因，并用原回执及诊断副本离线验证；通用 `research-step@1` 和历史成绩保持原义。见 [引用契约修补与验证](RESPONSE_INPUT_CITATIONS.md)。阶段记录工程功能可按已有证据收口，浏览器下载继续待验，不作为研究推进的新前置条件。本轮无新增真实模型调用或工具执行。
