# B06 公共内核差距矩阵

审阅基线：`dev/b06-product-integration`，`ef7640da4115ae537ad2cffeced93314597eae8f`。判定以该树源码、既有验收报告与原始凭据为限。状态表示已验证切片的边界，不代表 C01–C09 总体关闭。

## 判定口径

| 状态 | 含义 |
|---|---|
| 完全验证（限界） | 指定行为有实现路径和对应验收证据；不外推至目标模块全覆盖。 |
| 部分 | 已有可运行实现或真实产品路径，但验收未覆盖目标完整契约。 |
| 未实现 | 设计有定义，仓库内缺少对应产品实现。 |
| 依赖阻塞 | 上游质量、契约或准入条件未满足，暂不能据此进入后续阶段。 |
| 专项延期 | 有明确独立验收项，现有证据没有完成该项。 |

## 公共模块与 C01–C09

| 公共模块 / C 编号 | 当前判定 | 实际源码与可核验验收 | 尚缺的公共内核证据 / 下一门 |
|---|---|---|---|
| Workflow / C01 | 部分；固定文档工作流切片完全验证（限界） | `internal/workflow/core.go`、`core_runner.go`、`core_commands.go`、`006b_workflow.sql`、`internal/server/core_workflow.go`。`docs/VERIFICATION-CORE-A.md` 与 `docs/VERIFICATION-CORE-C0.md` 记录固定步骤、人工门、检查点、拒绝/恢复和配对迁移。 | 一般化步骤、条件分支、跨工作流恢复及统一的多输入类型契约未关闭。须按 `docs/core/CORE_ACCEPTANCE_SPEC.md` 的 WF-01 补并发幂等、提交故障窗、撤权和恢复证据。 |
| Runtime / C02 | 部分；固定来源多轮会话切片完全验证（限界） | `internal/agentruntime/manager.go`、`run.go`、`provider.go`、`internal/coreb/store.go`、`invoke.go`、`frontend/src/DocumentConversation.tsx`。`docs/VERIFICATION-CORE-B.md` 有真实本地模型三轮、确定性回放、拒绝/unknown、撤权和重启证据。 | 尚非通用自主生产 Runtime；当前流程、用途、工具及来源受固定切片约束。未有覆盖一般工作单元的持续运行和生产环境独立准入。 |
| Factory / C03 | 部分，固定清单装配已验收（限界） | `internal/agentconfig/agentconfig.go`、`internal/coreb/store.go`、`internal/server/agent_config.go`。Core-B 记录共享运行时的三个角色、不可变清单、配置变更与装配计时。 | 保留已实现的 Manifest 版本解释。通用组件依赖闭包、循环／冲突检查、兼容矩阵与全面可复建证据仍开放。 |
| Context / C04 | 部分，固定来源、A05 精简视图、A06 交接及 A07 显式复用有工程验收 | `internal/contextmanager/`、`internal/coreb/input.go`、`history_handoff.go`、`history_sources.go` 和 `VERIFICATION-CONTEXT-A07.md`。C.1 已验证限定本地部署的真实 Tokenizer、最终输入动态预算及固定来源。A06 真实执行的 stderr 在精简视图中送达本地接收端。 | 自动选材质量受 `CORE_C_FINAL_HOLDOUT_REVIEW.md` 的遗漏及无答案误选门槛阻塞。继续分开评价跨部署计量、长历史容量、自动选材和真实答案质量。C.2 已有显式历史压缩和授权边界，通用持续上下文仍开放。 |
| Capability / C05 | 部分 | `internal/agentcap/registry.go`、`probe.go`、`internal/server/agent_cap.go`、`capability_management.go`。固定能力目录、健康检查与独立 grant 有既有本机验收。 | 依赖解析/冲突、签名发布生命周期、撤回与过时代次的完整实测未关闭。按 `docs/core/CAPABILITY_SYSTEM_DESIGN.md` 的 CAP-01 分开验收注册、健康和授权。 |
| Skills / C06 | 未实现（通用受信分发）；内置固定资源部分可用 | `internal/agentcap/mcp.go` 含内嵌资源及摘要。 | 通用签名信任链、分发、轮换、撤回与双版本来源证据缺失。属于 SK-01 专项，不能由内置摘要等同签名验收。 |
| MCP / C07 | 部分；受控本机只读链路有限验证 | `internal/agentcap/run.go`、`mcp.go`、`probe.go`。固定自带适配器有协议/退出和探测记录。 | 多适配器兼容、畸形/超长响应的有界接收、断线降级、超时与子进程回收矩阵未完成。依 `docs/core/CAPABILITY_SYSTEM_DESIGN.md` 的 MCP-01 以正常合成材料验收。 |
| Provider / C08 | 部分，真云调用与本地确定性回归分别验收 | `internal/agentruntime/cloud.go`、`cloud_receipt.go`、`internal/coreb/provider_ledger.go`。`VERIFICATION-PLATFORM-PROVIDER-B01.md` 记录常驻 Provider 实测边界，`VERIFICATION-A06-SOL-STDERR.md` 记录单个封存样本的真实 Sol 回执，B05.2／B05.3 记录 700／2048 的部署摘要与派发前拒绝。 | MP-01 仍需匹配条件的多供应商互操作、能力协商及生产预算和故障矩阵。已有结果区分拒绝、未知、状态确证与用量缺失。 |
| Execution / 支撑 C01、C02、C05 | 部分，固定制品校验器及两种固定合成任务有真实本机收据 | `internal/execution/`、`internal/server/r1_research.go`、`internal/research/export_observation.go`。`VERIFICATION-v0.3.0.md` 记录隔离和生命周期工程证据，`VERIFICATION-B05.3-OPERATOR.md` 记录人工确认的两次执行、固定输出与观察。 | 保留本机受信适配器的资源、授权、版本及证据判据。通用受信适配器上线、完整恢复和故障观察继续另验，远端执行及专业动作进入独立评审。 |
| Workbench / C09 | 部分；本机工作台与既有页面兼容有记录 | `frontend/src/main.tsx`、`navigation.ts`、`api.ts`、`events.ts`、`archive/index.tsx`、`internal/server/`。`docs/VERIFICATION-v0.6-PREVIEW.md`、`docs/VERIFICATION-CORE-B.md`、`docs/VERIFICATION-CORE-C0.md` 存在页面、刷新、事件、撤权等验收记录。 | 当前基线不足以关闭 17 页全矩阵、生产身份/SSO、浏览器与无障碍、容量、恢复及长稳。C09 按 UI-01 独立交付浏览器版本、逐页记录、截图与原始性能数据。 |
| Policy / Prompt | 部分；固定版本 Policy、Profile、Prompt 和有效消息可追溯 | `internal/coreb/bindings.go`、`context_selection_profile.go`、`internal/coreb/admission.go`、`internal/agentruntime/contract.go`。B05.3 记录 v3 Prompt、`counter-comparison@1`、参数与部署摘要绑定。 | 通用公共 Policy / Profile / 输出 Schema 稳定契约及跨版本独立兼容验收未完成。历史 `docs/reviews/acr-01/PUBLIC_CONTRACT_GAP_MATRIX.md` 的 R2/P2 仍提供差距依据。 |
| Observability / 可观测性 | 部分；Invocation、Execution、Observation、Evidence 与事件各有可追溯记录 | `internal/coreb/provider_ledger.go`、`internal/server/core_b_ledger.go`、`internal/research/r1_execution.go`、`internal/server/` 事件投影。B05.3 operator 报告逐项核对执行、观察、调用及请求正文摘要；A06 有送达摘要与字节区间。 | 缺少跨所有公共对象的一致关联/覆盖指标及公共审计可读性验收。不能把单次账本/收据说成完整生产可观测闭环；补 requirement/case、构建摘要、原始输出和未知状态生命周期的验收索引。 |

## 关键证据边界

- B05.3 operator 验收确有两次经操作者确认的固定本地执行：`a-export-v2` 与 `b-counter` 各一次，均由隔离产品服务执行；后续草稿来自本地确定性 Provider。该记录不证明完整生产自主 Runtime。
- Deterministic Provider 的草稿验证、历史单独的真实 Sol/Qwen 调用和生产 Provider 互操作是不同证据类型。不得将本地 TLS 夹具回执描述为供应商收到请求。
- A06 的受控研究运行验证了 `research-view-compact@1` 向本地 Provider 送达实际 stderr。另有一次生产 Provider 的封存输入 Sol 判断，正确引用诊断行，`request_evidence` 与说明中的 `compare_boundary` 仍待复核。第二种任务在正式 Runtime 的真实自主反馈仍待验。A03 的固定导出器有独立的真实有限闭环证据。
- Core-C 综合质量未通过。Core-D 正式准入暂缓；C01–C09 总体状态开放。独立专家/专业签收仍待完成，2 小时与 4 小时 endurance tests 仍未验收。依据 `docs/CORE_COMPLETION_PLAN.md`、`docs/CORE_C_FINAL_HOLDOUT_REVIEW.md`、`docs/VERIFICATION-B05.3-OPERATOR.md`。

## A08 / 公共下一阶段门槛

先把 A08 作为受限公共产品切片候选进入设计与验收登记，不将其视作 Core-C 或 Core-D 准入。建议门槛：

1. **冻结公共合同**：逐项映射 Factory、Workflow、Runtime、Context、Capability、Provider、Policy、Observability、Workbench 的公开对象、版本、授权主体、错误与审计关联；每项绑定 C 编号、源文件、requirement/case ID 和验收目录。
2. **按依赖验收**：固定来源流程可验证 C01/C02/C03 与 C09 的联动。自动选材部署单独依赖 C04 留出质量与实际输入预算。C05–C08 依各自版本与授权契约继续做受信只读生命周期测试。各切片保留旧契约回放、撤权、重启、unknown 和配对恢复。
3. **封存可审阅证据**：每个切片报告实现 SHA、环境、命令、退出码、原始输出与限制。Mock、确定性 Provider、本地模型和供应商回执分栏记录，不合并结论。
4. **另行取得准入**：Core-C 只有在冻结留出指标达标并有独立复核后再判定；Core-D 另需完整 UI-01、真实部署身份、容量/恢复与无障碍证据。独立专家签收与两项 endurance tests 单独完成后才可声明相应门关闭。

v0.5 和 v0.7 的专业动作、领域适配与专业签收属于独立主线。2 小时和 4 小时长稳另排。本矩阵用于源码及既有证据映射，本轮新增测试见 B06 验收报告。
