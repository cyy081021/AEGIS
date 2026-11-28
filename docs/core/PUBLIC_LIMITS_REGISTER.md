# 公共限制登记

B09 按 AUD-002 登记当前限制。作用域、证据和负责人决定可据此作出的验收判断。

| 编号与名称 | 位置与作用域 | 原因与类型 | 对目标架构的影响 | 验收依据与后续责任 |
| --- | --- | --- | --- | --- |
| LIM-01 固定步骤 | `internal/workflow/context_runs.go` 的 v3 | 固定快照接入和具名确认的阶段切片 | 多步、有分支或不同类型步骤仍待通用化 | Track-C01 运行及恢复。Track-C02 负责 WF-01 后续 |
| LIM-02 内容形状 | `loadContext` 的 v3 快照 | 以有正文的 material/artifact 验证已准备输入，阶段限制 | 当前 v3 拒绝纯元数据、未解析来源和其他内容类型 | 拒绝及混合输入，后续按版本增加类型。Track-C02 与 A 线 |
| LIM-03 完成态草稿 | `internal/coreb/workflow_draft.go`、`store.go` 的 linked draft | 验证固定来源、访问代次、同一已完成 run 和首个 archive-draft，阶段限制 | 现入口只有一次独立关联，流水线模型步骤和下游消费待实现及验收 | Track-C01 同键只发一次、unknown 保留。Track-C02 负责 RT-01 独立证据 |
| LIM-04 装配规模 | `internal/componentgraph/graph.go`，每次装配 64 项 | 限制有限版本图的资源消耗，当前实现边界 | 有限图可复建，较大图及高并发部署单独测量 | B08 1/8/32/64 项和第 65 项拒绝。B 线 Factory |
| LIM-05 描述和授权 | `internal/agentcap/registry.go`、`releases.go` | 成员与 grant 代次独立校验，长期不变量 | 设备可见、签名、兼容、启用或探活均不能替代实际授权判定 | B08、B09 的发布、停用及撤权负例。B 线 Capability |
| LIM-06 签名资源 | `internal/agentcap/skill_trust.go`、`internal/server/skill_releases.go` | 项目本地信任锚、1 MiB 非执行型资料，当前实施边界 | 固定版本及历史可验证。外部分发、同步和发行链继续开放 | B07 双版本、轮换、撤回与 B08/B09 过期。B 线 Skills |
| LIM-07 只读 MCP | `internal/agentcap/run.go`、`mcp.go` | 同二进制本机固定适配器，32 KiB 输入和接收限制，阶段兼容范围 | 已验证固定目录、协议和生命周期，新增传输/适配器另验 | MCP-01 的 B08 错误帧、握手、回收及 B09 授权。B 线 MCP |
| LIM-08 Provider 白名单 | `internal/agentruntime/cloud.go`、`internal/coreb/contract.go` | 保护当前部署及已验证结果形状，阶段兼容范围 | `document-feedback` 当前本地接入。扩大支持须审查协议、结果、预算及历史 | B09 两家云协议拒绝与 A09.1 本地链路。B 线 Provider |
| LIM-09 计量与回执 | `internal/coreb/dispatch_contract.go`、`provider_ledger.go` | 固定摘要、独立授权、计量与原始回执，长期不变量 | 不同 Token 和 byte 计量由部署定义，缺量保留空值，unknown 留待对账 | MP-01 B08/B09、本地和云端计量及配对恢复。B 线与 Track-C |
| LIM-10 旧写者围栏 | `internal/bootstrap/schema.go`、`internal/bootstrap/migrations/011_workflow_context.sql` | 停写升级并防止旧写者误读新增关联，当前迁移约束 | 旧 HTTP 历史继续读，退回部署时使用对应版本的独立配对快照 | B09 v10→v11、故障回滚、旧实例拒绝、独立恢复。联合发布责任方 |
| LIM-11 工作台权限 | `internal/coreb/workflow_draft.go` 的 linked draft 私有读取 | 保留同一发起人和成员代次，长期不变量 | 公共工作流状态与私有调用记录有不同可见性。浏览器使用已有权威投影 | UI-01、Track-C01 旧代次 404、B09 工作台验证。工作台与 Track-C |
| LIM-12 Context 冻结 | `docs/VERIFICATION-CONTEXT-A09.1-B07-JOINT.md` 与 AUD-002 | 避免无实际需求的持续扩建，阶段约束 | 可复现缺陷、公共契约缺口及实际任务的容量或生命周期问题可由专项进入 | 每项须有复现、影响、兼容及验收依据。A 线与 Track-C |
| LIM-13 浏览器测试传输 | `integration/browser_preview_host.py` | Windows 与 WSL 的本地预览需要可控传输，测试环境约束 | 私有 IPv4 选项和临时浏览器回环转发仅用于隔离夹具，生产网关继续执行本机源检查 | B09 A09.1、B07、UI-01 浏览器运行。工作台测试责任方 |
| LIM-14 专业任务准入 | `docs/ARCHITECTURE_TARGET.md`、ADR 0013 | 普通资料只用于工程验收，专业研究须独立评审，长期职责 | 专业判断、实际执行权限范围和独立签收各有证据 | 具名领域责任方、授权审查及专项验收 |
| LIM-15 工作台识别 v3 | `frontend/src/CoreA.tsx` 固定版本表单，定义读取见 `internal/server/core_workflow.go` | 当前读接口返回步骤，预览按两个已登记的 v3 步骤识别，阶段兼容限制 | 新版本若复用相同步骤，须提供显式定义契约字段。当前启动始终由服务端校验 | 工作台 v3 夹具和历史短回归。工作台与 Track-C |

C01–C09 保持开放。新增约束在实施时登记，解除约束须引用兼容和验收证据。
