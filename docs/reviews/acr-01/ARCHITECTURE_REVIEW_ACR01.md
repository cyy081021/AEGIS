# AEGIS 公共架构契约复审 ACR-01

**复审结论：部分公共契约已固化文档处理假设。建议保留当前内核，通过新版本接口修正这些边界。** 最直接的实证是同一份冻结契约接受单材料任务，拒绝两版制品的输入清单；同一条真实模型历史报文既含通用安全政策，也要求用一句话和位置引用作答。另一处影响证据可信度的问题是，同材料归属检查无法唯一定位哪次实验的哪份输出支撑了一项观察。[本轮复算](REVIEW_CHECKS.md) · [缺陷和修改清单](PUBLIC_CONTRACT_GAP_MATRIX.md)

## 源码基线及历史

| 核查对象 | 本地实际记录 |
|---|---|
| 工程与验收 | Core-A.3 `22f576f193c7613bc81f97c2dc2c35715131e5db` 和 Core-B `e4c1da0c442e2830912f16984b1b8e5c997178db` 汇入 `fbd4f9ffd8a30d0c224d3c34c7850f4c5eb1293d`；Core-C.0 工程 `7be93af66950ccc70f04f0acd48e5431a5cb3c88` 为验收 `39e492dfdaba4f2132880aa32613166e118f85b2` 的直接父提交。[原始集成基线](../../verification/core-c0/baseline.json) |
| 分支与工作区 | 复审开始时逐一检查已登记工作树。dev/core-a2-multilingual-retrieval、dev/core-a3-retrieval、dev/core-b-fixed-conversations、dev/core-c0-fixed-integration 均无已修改或未跟踪文件。本地可见 refs 和工作树中未发现后续 Core-C.1 开发分支；未获取远端更新。两线共同父提交为 `66d1f49c43fb706676fa4c20cdbfa2976b8c4cf1`，main 为 `dcb09c431448db5de4b6d18de8ade5804df2d987`。 |
| 本次改动落点 | 在 C.0 验收提交上新建独立工作树及本地分支 `review/acr-01`。改动限于评审文档、其导航和只读复算脚本。无生产代码、迁移或历史证据修改。 |

## 对冻结规范的判断

原 [领域模型](../../DOMAIN_MODEL.md#L41)明确保留目标驱动、跨领域、经授权的安全研究定位。原 [目标架构](../../ARCHITECTURE_TARGET.md#L3)、[ADR 0007](../../adr/0007-core-completion-contracts.md) 与 [Core-0 验收规范](../../core/CORE_ACCEPTANCE_SPEC.md)分别规定对象职责、事务、项目授权和独立研究判断。随后 [Core-A 文档切片](../../adr/0008-core-a-document-slice.md)、[双线决策](../../adr/0011-independent-document-tracks.md) 和 [C.0 固定来源联调](../../adr/0012-fixed-context-integration.md)有效验证了其中一部分。在继续使用这些已冻结的接口前，应明确哪些约束只对文档 Profile 有效。

1. **可复用且已有运行凭据。** WorkUnit 租约和 attempt 围栏、工作流检查点、Core-B 的不可变清单和多轮会话、固定输入账本、同项目来源、版本化支持与反驳证据集、具名复核与验收失效均已有依据。保留 Scheduler、Context Manager、Conversation 和研究档案 API。[工作流与会话](WORKFLOW_RUNTIME_EVIDENCE.md) · [双图及研究数据](RESEARCH_DATA_EVIDENCE.md)
2. **影响公共调用者的契约缺陷。** 单材料启动入口和五种硬编码端口不能表达带角色的多输入实验。公共提示词和 Provider 限定档案输出。具备多种来源的 Context 准备器与只接受材料摘录的会话固化路径并不对齐。实验执行及证据链接对输入成员和确切输出的表达不足。[逐项源码、行为、验收与兼容修改](PUBLIC_CONTRACT_GAP_MATRIX.md)
3. **已有切片的边界。** Registry 独立授权、Skill 资源校验及可信 MCP 工具确实存在。协议互操作、任意额外工具的资源上限及两个新切片的人员独立签收均无充分证据；新版的修复声明与复测关系尚未实现。公共 API 应让使用者能区分能力登记、实际授权、实测运行、研究判断及适用版本。[真实工具边界](PUBLIC_CONTRACT_GAP_MATRIX.md) · [研究目标追踪](RESEARCH_OBJECTIVE_TRACEABILITY.md)

## 提交独立架构师决定

建议先审议 [ADR 0013 草案](../../adr/0013-research-profile-boundaries.md)中的六组修改及兼容迁移条件。把一个最小本地工具接入和实验结果登记放到 Core-C.1 并行验证，分别用自制应用的字段保护复测、闭源自制程序的结构与有限行为复核检查公共边界。[两个切片的输入、反例、原始结果与人员要求](CONTROLLED_RESEARCH_SLICES.md) · [路线与 SDK 候选](REVISED_CORE_ROADMAP.md)

**准入判断。** 原 Core-C.1 显式固定来源准入继续有效。新工具与实验出处部分可进入独立设计签批，两条切片在取得实测数据及独立复核前均为未验收。C01–C09 保持开放，包括真实 Tokenizer、动态预算、压缩、跨会话读取、自动选材、回答质量、迁移与可靠性。延期长稳及人工专业签收继续独立登记。本轮证据足以支持上述接口调整提案，不能据此认定完整授权研究能力已经通过。
