# B07 公共内核差距矩阵

审阅树为 A08 与 B06 联合提交 `6d0ee2d6568ff07db930d9d4cfdf36edae1bd537` 及 B07 工程提交。冻结判据见 [Core 验收规范](core/CORE_ACCEPTANCE_SPEC.md)，历史判定见 [B06 矩阵](B06_PUBLIC_CORE_MATRIX.md)。

| 编号 | 本次判定 | 源码与工程证据 | 仍开放的条款 |
| --- | --- | --- | --- |
| C01 Workflow | 部分 | 固定文档任务、人工门与恢复已有 Core-A/Core-C.0 验收。组合组件时仍复用 `internal/workflow/`。 | 条件步骤、通用多输入类型和跨工作流异常恢复。 |
| C02 Runtime | 部分 | `internal/coreb/bindings.go` 和 `invoke.go` 使用固定装配，保留调用与授权账本。B07 三角色实验使用确定性本地 Provider。 | 长稳及一般工作单元覆盖。第二种任务正式 Runtime 中的自主反馈仍须独立验证。 |
| C03 Factory | 属于 MF-01 的装配切片通过 | `internal/componentgraph/`、`internal/agentconfig/assembly.go`、`internal/coreb/assembly.go`。通过必选与可选依赖、区间与显式版本、环、冲突、三个角色共享固定依赖、旧版本重建和独立授权的定向验证。 | 完整跨 Provider 兼容矩阵、独立装配器跨版本大规模测量、完整 UI-01 人工签收。 |
| C04 Context | 部分。纳入 A08 实测 | `internal/coreb/history_catalog.go`、`history_handoff.go`、`history_sources.go`。A08 按授权前缀分页，保留选择原件范围及原账本。本轮复测 8 条记录、13 个负例。见 [A08 验收](VERIFICATION-CONTEXT-A08.md)。 | 保留自动选材综合质量门槛、跨部署与长期使用验收。A09 渐进读取独立推进。 |
| C05 Capability | 属于 CAP-01 的项目版本治理切片通过 | `internal/agentcap/releases.go`、`registry.go`、`internal/server/capability_releases.go`。版本、依赖与冲突、停用撤回、旧 grant 失效以及审计回滚有实库证据。 | 通用发行和信任链、跨适配器兼容、健康过期组合及规模化 CAP-01 性能矩阵。 |
| C06 Skills | 属于 SK-01 的非执行文档切片通过 | `internal/agentcap/skill_trust.go`、`internal/server/skill_releases.go`、`010b_skill_trust.sql`。项目受信密钥、两个资料版本、签名与 Blob 校验、轮换、撤回、保留历史及配对恢复有实库证据。 | 自动同步、外部发行链、跨项目分发和完整 SK-01 生命周期矩阵。Skill 执行能力及新增工具权限另行评审。 |
| C07 MCP | 部分 | B02 固定只读适配器及内置 Digest 仍可访问，项目授权和回收按既有 `internal/agentcap/` 处理。 | MCP-01 多适配器互操作、超时、断线和资源矩阵。 |
| C08 Provider | 部分 | `internal/coreb/contract.go`、`dispatch_contract.go` 和 `assembly.go` 沿用版本、部署预算与结果契约。本轮 B01 本地 TLS 夹具覆盖回执和故障。 | 按 MP-01 完成生产多供应商互操作和独立测量。本轮无外部供应商新回执。 |
| C09 工作台 | 部分。B07 增量通过 | 能力中心能修改版本状态并区分独立授权。历史技能显示来源、固定版本和信任状态。Agent Console 展示可重建、当前阻塞的清单。 | 17 页完整验收、独立安全与无障碍审阅、正式部署环境和长稳。 |

B07 工程验收覆盖普通文档、合成资料及受限只读能力。Core-C 综合质量维持未通过，Core-D 正式准入维持暂缓。独立专家签收和 2 小时、4 小时长稳分别待完成。没有关闭 C01–C09 中任一整体条目。
