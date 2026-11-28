# B09 阶段验收与 AUD-002 回执

## 基线和交付

正式合并提交为 `061c096671800a0d4d04e50a3cae66e1646c66b1`。Schema v11 共同验收基线为 `17b2e35a5cd096393ecb3c4b0ed74e07a895a794`，固定在本地 `dev/b09-v11-joint-accepted`，已交接 Track-C02。B09 后续工作台增量和归档在 `dev/b09-joint-core-closeout` 维护，工程提交为 `90c721e5e3a70f43c07ac24f2ee5e6770cb7be31`。[基线与联合迁移证据](VERIFICATION-B09-JOINT.md)

| 交付 | 位置与实际验证 |
| --- | --- |
| 联合迁移与恢复 | v10 历史库停写升级，故障 DDL 回滚，旧写者拒绝，v10 与 v11 独立 DB／Blob 恢复，历史读取通过。各恢复库保留一条 `unknown`，附加 Provider 发送均为 0。[恢复原始结果](verification/b09-joint/joint-migration.json) |
| 可信组件 | 组合、重建、发布与 grant、签名、过期、撤回按实际证据分开。重新执行 MCP 协议竞态检查，验证握手、异常帧、超长、断开、取消、超时和子进程回收。采用 B08 已归档的微基准。[MCP 复跑](verification/b09/mcp-race.log) · [组件支持矩阵](B09_PUBLIC_CORE_MATRIX.md) |
| Provider | 两种本地 HTTPS 适配分别核对结构、实际发送、拒绝、缺量与部署绑定。复跑 13 个生命周期场景，包括迟到结果、撤权和重启。正式云部署拒绝 `document-feedback` 时未发生外呼。供应商质量继续使用独立来源，B09 新增外部调用为 0。[双协议](verification/b09-joint/provider-final.json) · [生命周期](verification/b09/provider-lifecycle.json) |
| 工作台 | [Workflow 页面](../frontend/src/CoreA.tsx)复用已有 run、steps 和 private invocation 读取。输入使用固定快照 ID，检查点展示来源数量和摘要，具名门禁显示服务端状态和决定。已关联 Invocation 跳转至现有 Context Inspector。 |
| 架构与限制 | ACR-01、ADR 0013 和现行实现逐项对照，新增限制及既有限制记录作用域、原因、影响、证据和负责人。[源码审查](reviews/aud-002/B09_ARCHITECTURE_AUDIT.md) · [统一限制登记](core/PUBLIC_LIMITS_REGISTER.md) |

## AUD-002 专项响应

| 要求 | 实际实现与证据 | B09 判定 | 剩余差距和责任 |
| --- | --- | --- | --- |
| I 公共架构防偏移 | 回查 v3 定义、正文要求、完成态草稿、本地反馈协议及 Factory 配置集合。全部限制按当前作用域登记，并保留旧 API 和 Manifest 解释。[源码审查](reviews/aud-002/B09_ARCHITECTURE_AUDIT.md) | B09 审查完成 | Track-C02 验证通用类型化步骤，B 线按需求扩充组件和 Provider 兼容 |
| II 独立 Runtime | Track-C01 的成功运行与既有 Invocation 可关联。固定快照、账本和 `unknown` 恢复有实库证据。[联合 Runtime 记录](verification/b09-joint/track-c01.json) | Track-C02 专项待验，B09 提供基线 | Track-C02 单列 RT-01，验证步骤内模型分析、结果校验、后续步骤实际消费、所有失败阻断和重启。确定性工程与真实本地推理分别记录 |
| III 长期不变量 | 成员代次、具名审批、项目隔离、审计、证据完整性、独立复核和未知禁止盲重放沿用权威对象。[历史短回归](verification/b09-joint/short.log) · [实库恢复](verification/b09-joint/joint-migration.json) | 本轮影响范围通过 | 扩展 Profile、执行适配或部署时保留同一组边界 |
| IV Context 冻结 | A09.1 渐进读取和权限回归通过。可复现缺陷、公共契约缺口和真实任务的容量或生命周期问题可提专项。[A09.1 回归](verification/b09-joint/browser-progressive-a091.json) | B09 确认冻结语义 | A 线与 Track-C 收取含复现、范围、兼容和验收证据的专项申请 |
| V 公共组件真实性 | C03、C05、C06、C07、C08 分开记录描述、装配、签名、协议、实际能力运行、真实模型质量及完整验收。[公共矩阵](B09_PUBLIC_CORE_MATRIX.md) | B09 基础集成收口，冻结条款继续开放 | B 线按各条款负责兼容、部署、规模化及独立质量 |
| VI 新增限制登记 | 登记 v3 定义和调用可见范围、部署能力及测试预览传输边界。[登记表](core/PUBLIC_LIMITS_REGISTER.md) | B09 已登记 | 负责线在接口演进时补充兼容和验收证据 |
| VII 专项回执 | 本表关联实际实现、证据、状态和剩余差距。[追踪矩阵](REQUIREMENTS_TRACEABILITY.md) | B09 回执完成 | Track-C02 在其最终报告独立回执，单列 RT-01 |

## 工作台与剩余验收

真实 Chromium 覆盖 17 个导航页。项目读写、制品原件与历史版本、两类图谱、已有档案会话、独立复核和目标验收、授权拒绝、事件恢复、系统 503 复原以及撤权清理均走实际 Go 服务和 PostgreSQL。窄窗检查使用 390×844 视口。图谱夹具含 10,000 个节点及 9,998 条边，三轮浏览器均呈现 50 条分页结果。开销属于本机导航与渲染样本。[工作台原始日志](verification/b09/workbench.log) · [窄窗截图](verification/b09/mobile-dashboard.png) · [图谱数据](verification/b09/graph-render.json)

前端通过 Lint、14 个 Vitest 测试、2 个网关测试、TypeScript 和生产构建。旧浏览器夹具对“当前项目”匹配两个元素，已精确绑定选择器后通过复跑。测试代理保持本地浏览器 Origin 与 Host，生产 API、网关、身份与权限策略沿用原实现。[构建日志](verification/b09/frontend-build.log) · [首次测试失败日志](verification/b09/workbench-initial.log)

Workflow v3 定向实测通过。浏览器用 Tab/Enter 启动已发布定义和通过具名门禁。服务端保存快照引用、来源数、SHA-256、门禁决定和运行状态。测试通过既有 API 显式发起一条后置档案草稿，使用本地 HTTPS 夹具回执；界面可读取已持久化的关联，重载后可用，并能跳转 Context Inspector。viewer 读取私有关联返回 404，重新连接为发起人后可恢复查看。夹具收到 1 次 Provider 请求，外部云端请求为 0。测试期间保留了快照身份不一致、调度器未开启的失败证据，修正的是夹具身份和既有调度启用配置。[定向日志](verification/b09/workflow.log) · [运行截图](verification/b09/browser/workflow-v3.png) · [Context Inspector 截图](verification/b09/browser/workflow-invocation.png) · [初始队列截图](verification/b09/browser/workflow-initial.png) · [初始私有快照拒绝](verification/b09/browser/workflow-v3-failure.png)

UI-01 在本机范围通过导航、状态、权限、刷新、窄窗和 v3 两处键盘操作的工程验收。跨浏览器、实际部署、无障碍专项与 Track-C02 类型化模型步骤的完整验收继续开放。

## 复验入口

```sh
go test -race -v ./internal/agentcap -run 'TestWithMCP|TestReadResponseFrame|TestListedTool' -count=1
python3 integration/provider_runtime_b01.py offline --out provider-lifecycle.json
(cd frontend && npm run lint && npm test && npm run build)
python3 integration/workbench_browser_v06.py --windows-browser --out b09-workbench
python3 integration/browser_workflow_b09.py --windows-browser --out b09-workflow
(cd docs/verification/b09 && sha256sum -c SHA256SUMS)
```

共同分支可以作为 Track-C02 的工程开发基线。B09 工程集成与组件阶段收口单独记录，C01–C09 保持开放。生产部署身份、完整无障碍、跨浏览器、规模化容量、专业能力及独立人员签收均按原专项和验收条件推进。历史模型分数、Core-C 未通过、Core-D 正式准入暂缓与两项延期长稳保持原记录。本地提交保留两个源分支和 main。
