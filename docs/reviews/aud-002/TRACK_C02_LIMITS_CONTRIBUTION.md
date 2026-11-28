# Track-C02 限制登记提交

本表是对 B09 统一登记 `docs/core/PUBLIC_LIMITS_REGISTER.md` 的 Track-C02 条目提交。B09 已在该入口登记 LIM-01、LIM-02、LIM-08 等相关约束。共同验收封存后核对重合项、编号与责任方，再合入统一入口。Track-C02 草案条目标为拟议，既有合同引用原记录。[公共追踪矩阵](../../REQUIREMENTS_TRACEABILITY.md) · [历史受控切片限制](../../VERIFICATION-CONTROLLED-EXPORT-FEEDBACK.md#限制清单)

| 编号与名称 | 位置 | 作用域及原因 | 分类 | 对目标架构的影响 | 验收依据与复核者 |
| --- | --- | --- | --- | --- | --- |
| TC02-I01 独立权限 | `platform.Authorize`、`platform.MemberEpoch`、Core-B grant 复核 | 项目及主体、成员及能力代次、实际输入、容量、审计在真实边界独立检查 | 长期不变量，既有 | 新接口沿用原有隔离和授权语义 | WF-01、RT-01、CX-01。Track-C 与 B09 |
| TC02-I02 未知结果和历史 | `coreb/invoke.go:Resume`、`workflow/core_runner.go:markOutcomeUnknown` | 在途调用可能已到达接收者。恢复要读已有绑定和终态 | 长期不变量，既有 | 保护账本和恢复，避免同一调用重复发生 | Track-C01 的 accepted、unknown 实库证据及本轮 AUD002-RT-07。Track-C |
| TC02-I03 权威状态分离 | `workflow_runs`、`coreb_invocations`、Research Store | 程序状态、版本化结果、人工门与研究验收分别持久化 | 长期不变量，既有 | 保留证据出处与独立判断，允许多个领域采用同一基础流程 | WF-01、RT-01，[领域模型](../../DOMAIN_MODEL.md)。Track-C 与独立评审者 |
| TC02-L01 Track-C01 两步和单草稿 | `validateContextSteps`、`lockWorkflowDraft`、`workflow_invocation_links` | v3 只接受普通资料固定快照及具名确认。流程完成后显式请求一次档案草稿，用于验证接缝 | 阶段性验证 Profile，已存在 | 保留可维护的历史读取。v4 可按步骤绑定独立调用 | [Track-C01 验收](../../VERIFICATION-TRACK-C01.md)。Track-C |
| TC02-L02 候选图资源范围 | `core/contracts/track-c02.workflow-draft.schema.json` 的步骤、端口和 parser 资源上限。首批编译支持范围见契约草案 | 草案最多 32 节点、每节点 8 入及 8 出端口。首批验收使用一个平面二选一组，便于逐分支证明可达性 | 阶段性资源及编译支持限制，拟议 | 报文可描述多个选择组。嵌套和多组的编译准入须独立验收。分支只消费已登记的结构化值 | WF-02-cycle、WF-02-incomplete-choice、WF-02-crossed-join。Track-C |
| TC02-L03 非执行型参考 Profile | `integration/fixtures/track_c02/acceptance.json` 中的库存处理器及资料 | 普通库存、文档和合成数据用于判断普通计算、确定性选路和语义输入交接 | 阶段性验证 Profile，拟议 | 处理器名称、字段及计数规则留在 Profile，图合同可复用 | WF-02-match、WF-02-differs。Track-C 与架构复审者 |
| TC02-L04 显式首批分析激活 | `core/TRACK_C02_TYPED_WORKFLOW.md` 的流程内分析段 | 首批一个 `explicit` 分析步骤，经具名门放行，使用既有 v2 Manifest 和 archive-draft 结果合同。后续纯步骤仅消费已校验结果 | 阶段性 Profile，拟议 | 保留公共步骤绑定接口及其他已批准 Profile 的演进空间。模型调用仍需独立授权及预算 | AUD002-RT-01 至 RT-08。Track-C 与 B09 |
| TC02-L05 Context 冻结 | `contextmanager.LoadFixed` 与 Core-B 的实际输入账本 | 以明确来源和需求使用既有能力。复现缺陷、实际任务的完整性/预算问题或经评审的公共缺口才启动专项 | 当前开发分工，生效 | 可版本化演进，保留历史摘要、范围和权限。统一 Context 保持单一实现 | 可复现输入、影响范围、兼容与验收需求。原 A 线与 Track-C |
| TC02-L06 验收证据适用范围 | `integration/core_b_local_model.py`、Track-C02 准备报告 | 既有普通文档实跑检验本地模型可用性。确定性接收用来验证故障和准确的账本关系 | 阶段性验收，工程与模型独立判定 | 流程内 Runtime、专业判断和产品准入分别保留未验状态 | AUD-002 §2、§7。Track-C、B09 及独立评审者 |
