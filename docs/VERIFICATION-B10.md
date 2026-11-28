# B10 组件实用验收、联合接缝与监察回执

本报告封存 B10 独立组件验收。后续 Schema v12、流程内 Runtime 及工作台联合结果见 [B10 与 Track-C02 联合验收](VERIFICATION-B10-JOINT.md)。

## 当前交付

B10 的独立公共组件工程已完成验收。Workflow v4 正式接入、实际联合运行及升级验收以 Track-C02 正式接口交付和共同提交为前提。AEGIS 的长期定位为独立、红队导向、AI Agent 驱动、目标驱动的多领域授权安全研究平台。

| 项目 | 本地证据 |
| --- | --- |
| 正式共同起点 | `01dfe655550bfb564074b6b1d1ced361442a1fe4`，B09 最终验收 |
| Schema v11 正式联合验收锚点 | `17b2e35a5cd096393ecb3c4b0ed74e07a895a794`，为共同起点祖先 |
| Track-C02 准备 | `c3406c6f139ceef4c8f34860aa746dca98b3aae2` 的共同祖先为 `868ec3038e3105ee2d3641c480a8b43d0d0509c6`。Track-C 已将准备工作移植到共同起点上的 `1f82a59` |
| B10 接口确认 | `e95ba0542499d0197254e11a6d6cf927334938`，[分工、v4 契约与迁移编号](core/TRACK_C02_B10_HANDOFF.md) |
| B10 组件工程 | `e2a4c18dbf82ab02dbff768cd2da9c52fe00847b`，[消费契约](core/COMPONENT_USE_B10.md) |
| 开发环境 | `dev/b10-component-use` 独立工作树，测试使用 WSL Ubuntu、真实 PostgreSQL 18、各自独立 Blob 目录及 Windows Chromium |

## 实际验收

| 种类 | 本轮结果及可复核证据 |
| --- | --- |
| 签名资料实际消费 | Markdown v1 与声明式 JSON v2 的实际 Artifact 原件经本机 MCP 得到 6 行和 7 行。保留签名声明、公开验证材料、原件 UTF-8 字节、SHA-256、具体版本、成员和 grant 代次、实际回执及审计事件 ID。14 个负例覆盖 stale revision、无 grant、撤权、降权、原代次失效、跨项目、撤回、密钥撤销及过期、容量与审计回滚。另一个真实 v11 数据库及 Blob 目录恢复两份历史，零附加分析事件。[原始记录](verification/b10/skills-restored.json) |
| Factory 兼容 | 多个版本的角色/领域组件登记。三个固定组合完成历史 Manifest 复建及实际调用。可登记的第三领域版本因其依赖区间被明确拒绝。无 grant 或撤回后的调用被服务端拒绝。[原始记录](verification/b10/factory.json) |
| Provider 五级证据 | 新组合中两次云协议通过隔离 HTTPS 夹具验证，真实供应商外呼为 0。一次本地 Qwen 推理经 `archive-draft@1` 校验，正确报告 12／9 并引用两份真实投递资料。核对固定契约、精确 Token 计量及实际回执。单一普通库存样本的内容表现按原文保留。[五级矩阵](B10_PUBLIC_CORE_MATRIX.md) |
| 旧版工作台权限 | Chromium 在真实 API 和 PostgreSQL 上覆盖 17 页、事件恢复、隔离和撤权清理。v3 具名门和后置 Invocation 刷新后可复读。viewer 的项目公共 Workflow 读取 200，私有 Invocation 404，实际启动写入 403。[工作台日志](verification/b10/workbench.log) · [权限日志](verification/b10/workflow-permissions.log) · [运行图](verification/b10/browser/workflow-v3.png) |
| B07 与 A09.1 | B07 能力状态、签名版本、装配阻断及 viewer 只读回归通过。A09.1 的项目授权、两次确认读取、浏览器恢复、取消、撤权及容量拒绝复跑通过。[B07](verification/b10/b07-browser.log) · [A09.1](verification/b10/a091-browser.log) |
| Schema v11 旧数据读回 | 用精确 B09 服务写入 v11 Workflow、组装 Manifest、Skill 及实际回执。含完成 v3、有效 Checkpoint 和关联已验证的档案草稿，另保留一条 `unknown`。B10 服务和独立 DB／Blob 恢复逐项复读，附加发送 0。本阶段 B10 独立代码无 DDL。[v11 读回](verification/b10/v11-readback.json) |
| 后端与前端 | 继承 Go vet、全量 Go 竞态和历版短回归入口。完整短回归在开发检查点通过，最终签名分析版另跑 server/agentcap 竞态、隔离 API、DB／Blob 及实际浏览器复验。前端通过 Lint、14 项单测、2 项网关测试、TypeScript 与生产构建。[短回归](verification/b10/short.log) · [最终受影响包](verification/b10/go-final.log) · [前端](verification/b10/frontend-build.log) |

## AUD-003 逐项回执

| 编号 | 观察及判定 | 仍待验证 |
| --- | --- | --- |
| B10-R01 继承范围 | B07–B09 固定 Digest、签名治理和既有 MCP 正负例按历史范围继承。B10 增加 `lines@1` 实际原件消费、组件组合和历史回归。通过本轮证据范围。 | 通用 CAP-01、SK-01、MCP-01 各自开放 |
| B10-R02 实际使用 | 两个固定 Artifact 版本均验证签名、当前信任、独立授权、原始内容、实际结果、可对账审计，以及失效后的拒绝。通过 | 分析结果由回执保存，数据库记录发布／原件和使用事件。其他消费契约须逐条验证 |
| B10-R03 Skills 缺口 | 1 MiB 非执行型发行与内置能力关联分别登记。B10 只读消费通过，统一 Skills 体系按原规范开放。 | 发行更新、外部信任链、跨项目、不同适配器与传输的后续验收 |
| B10-R04 Provider 证据 | 兼容矩阵五层分别登记。历史真实云回执按历史部署解释，本地 Qwen 和本机合成 HTTPS 分别统计。明确拒绝云端 `document-feedback`。通过本轮工程证据 | 正式生产云互操作与实际任务质量 |
| B10-R05 工作台权限 | v3 实测同一 viewer 的公共 200、私有 404、写入 403；已授权主体刷新可复读。独立组件跨项目和撤权 API 负例通过。 | 正式 v4 接缝的公开/私有视图、显式分析和结果消费待联合浏览器实测 |
| B10-R06 未完成条款 | C01–C09 保留开放。矩阵逐项记录尚缺功能、证据、责任方、启动条件与完成标准，并区分公共内核、生产、规模及后续专业范围。 | 原验收门槛适用于后续交付，重大公共契约问题进入独立架构复审 |

## AUD-002 逐项回执

| 项目 | B10 响应 |
| --- | --- |
| I 架构防偏移 | 固定普通资料验证对象、首批结果和显式激活按版本登记。B10 复用组件、权限和只读能力，Profile 与长期公共能力分别维护 |
| II Runtime 专项 | 保留由 Track-C02 负责的 RT-01。B10 本地模型通过既有会话的普通资料分析。流程内步骤和后继实际消费须在共同代码上独立验收 |
| III 长期不变量 | 权限、隔离、审计、出处及人工独立复核沿用原服务端决策。B10 增加签名原件、实际 grant 和回执对应实测 |
| IV Context 冻结 | 固定来源和现有 A09.1 渐进读取通过复跑。专项改造依实际需求、公共契约、明确复现和兼容依据进入 |
| V 组件真实性 | 发行、描述、装配、独立授权、实际运行、协议、真实模型质量及完整验收均在差距矩阵分列 |
| VI 限制登记 | 原 LIM-01–15 继续保存。B10 合入 Track-C02 准备及 AUD-001／002／003 的语义映射，新增 LIM-16–21 |
| VII 证据回执 | 本报告和分级矩阵记录独立通过项、历史证据、待验依赖及责任。Track-C02 的正式 Runtime 证据另行登记 |

## 原始日志与复验

```sh
sh integration/verify_v041.sh
go test -race -count=1 ./internal/server ./internal/agentcap
python3 integration/component_use_b10.py --out skills-restored.json
python3 integration/factory_compatibility_b10.py --server "$llama_server" --model "$gguf" --out factory.json
python3 integration/joint_migration_b10.py --baseline "$aegis_v11" --target-schema 11 --out v11-readback.json
(cd frontend && npm run lint && npm test && npm run build)
python3 integration/workbench_browser_v06.py --windows-browser --out workbench
python3 integration/browser_workflow_b09.py --windows-browser --out workflow-permissions
python3 integration/browser_b07.py --windows-browser --out b07-browser
python3 integration/browser_progressive_a091.py --server "$llama_server" --model "$gguf" --windows-browser --out a091-browser
(cd docs/verification/b10 && sha256sum -c SHA256SUMS)
```

浏览器使用既有 WSL 测试专用本地转发。初始测试夹具曾因 Markdown 格式、事件路由及十进制 ID 形状被拒绝，修正后复跑。历史短回归需要完整 Git 对象，归档树首次缺失 Git 历史，改在隔离的本地 clone 中重跑。[原始证据与校验](verification/b10/SHA256SUMS)

v4 相关工程以 [联合接口](core/TRACK_C02_B10_HANDOFF.md) 为依据。需用正式后端及实际共同提交验证类型化流程、v4 工作台、迁移与恢复、新有效 Attempt 和 Checkpoint。Core-C 综合质量维持未通过，Core-D 正式准入维持暂缓。独立专业签收、真实第二种 Runtime 反馈和延期长稳按原记录追踪。
