# 自主研究阶段交付：已实现与未完成

日期：2026-12-01。工程 HEAD：`9b12c2bec0eff463b8e4eb8b16855fecf783d5d1`。
分支：`codex/autonomous-research`。这是独立于 Harness 的开发分支；本次按用户授权推送该分支，不合并 main，不变更生产部署。

## 目标及本次结论

用户给出研究对象、材料、目标和授权边界后，AI 默认自主提出问题，选配专业 Worker 实际分析、测试，以原始证据和反证决定后续研究，形成可复核的判断、报告和有依据的 Finding。人工可介入，独立 Review/Acceptance 继续单列。目标是全面、深入、正确的研究，不要求每个对象都找到漏洞。

本次已证明这一链路中的具体研究行为，但完整目标尚未通过。最新真实运行中，主 Agent 从材料提问并委派；Worker 选择含内部字段的固定输入，实际执行并识别反证，再选择另一份输入补证。第二项实验后的 Worker 和父 Agent 请求被当前部署容量拒绝，未完成回报、收尾和成果提交。不能把未发送请求当模型失败，也不能把无 Finding 自动视为没有研究进展。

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
| 结论修订/撤回 | `research-revision@1`、`reopen_question`、`revise_finding` 已实现；保留历史、当前 disposition、CAS 和独立结论版本；Go、账本及界面检查有证据 | 完整服务序列在容量处阻断，尚未验收真实模型修订、修订事务故障恢复和重新启动后的整条链路 |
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
| 合计 | **21** | **6** | 不包含确定性接收端、无发送准备失败及之前单独的 Qwen 失败 |

供应商实报累计输入 114,530 Token、输出 4,218 Token。按各批归档的费率估计合计 ¥0.22968784，非供应商账单；不能把 Invocation 条数代替实际调用数。最新批次 27,024 输入、855 输出，估计 ¥0.0508528。各批均未自动补满调用额度，失败保留原状。

## 当前直接阻塞与后续顺序

1. **多轮实际输入容量。** 最新 Worker 第 6 条 Invocation 为 38,380 字节，父 Agent 第 7 条为 33,445 字节，均超过 32,768。`cloud_message_bytes@1` 衡量本地有效消息 JSON 的 UTF-8 字节，既不是云端实报 Token，也不是 DeepSeek 的模型上下文窗口。`internal/agentruntime/cloud.go` 当前还限制部署配置不得超过 32 KiB。此前 65,536 字节的隔离测试配置启动被拒的原件继续保留。下一步应结合实际输入和现有 Context 投影解决，不能静默提高部署预算、删除关键反证或另建 Context 系统。
2. **完成真实回报与收尾。** 容量问题解除后，独立冻结一次必要验证，证明第二观察进入 Worker 和父 Agent，形成有依据的阶段结论；不为追求 Finding 数量循环重测同一材料。
3. **专业方法和动态实验输入。** 独立设计以 API 状态/身份和源码线索到动态验证作为候选路线，接入前仍须确定实际适配器、输入输出和已有权限。它们应增加实际研究行为，不扩建平行框架。
4. **结论修订的实际验收。** 已实现入口不等于已经通过“已形成结论→新反证→修订/撤回→历史可读”的完整验收。按真实研究需要验证这条链路，保留现有失败。
5. **任务入口。** 通过既有配置和能力目录把对象、材料和目标转换为可运行 Plan；当前选用的是已固定的专业 Manifest，不能称为已经完成任意对象的动态专业组装。该入口应服务于实际研究路线，而非新建第二套 Factory 或 Runtime。

这些缺口属于当前实现和证据范围，不是 AEGIS 的长期能力上限。本次交付不关闭总体自主研究目标，也不改变 Core-C/Core-D、专业签收或历史质量结论。

## 交付导航

- [完整验证与历史失败](../VERIFICATION-CODEX-AUTONOMOUS-RESEARCH.md)
- [最新真实主/Worker 轨迹](../verification/codex-specialist/deepseek-role-evidence-001/ASSESSMENT.md)
- [输入绑定验证](../verification/codex-specialist/deepseek-input-binding-001/ASSESSMENT.md)
- [初次真实 Worker 轨迹](../verification/codex-specialist/deepseek-contract-repair-001/ASSESSMENT.md)
- [结论修订契约](RESEARCH_REVISION_CONTRACT.md)
- [修订工程通过项与未通过项](../verification/codex-specialist/revision-engineering-001/README.md)
- [工作台离线检查](../verification/codex-specialist/finding-revision-ui-001/README.md)
- [专业能力与提示设计包：设计完成，尚未接入](professional-capabilities-v1/00-README.md)

原始工作目录 `work/`、临时数据库、服务配置和凭据不随本次提交推送。归档仅加入明确选择的报告与试验原件；原始失败与修复后独立运行分开索引。
