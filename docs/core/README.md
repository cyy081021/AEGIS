# Core-0 设计评审记录

2026-11-25。工作区最初干净，`dev/v0.6-research-workbench` 位于验收提交 f4ac069，其直接父提交为前端工程 d0f4b9b。Core-0 独立分支为 `dev/core-completion-design`。前端、Go、SQL 迁移及 v0.1 至 v0.6 Preview 的验收/性能归档均作为只读基线。本轮的交付是设计冻结和小范围可复查实验，下一阶段实现范围见[Core-A 开发清单](../CORE_COMPLETION_PLAN.md)。

| 评审对象 | 冻结内容 |
|---|---|
| [Workflow](WORKFLOW_ENGINE_DESIGN.md) | 版本化定义、确定性步骤依赖、登记 Job 的事务接缝、幂等围栏、人工门禁 |
| [Runtime](AGENT_RUNTIME_DESIGN.md)、[Factory](AGENT_FACTORY_DESIGN.md) | 独立 conversation/message/invocation、逐轮检查点、显式请求、不可变清单及与旧档案的兼容 |
| [Context](CONTEXT_MANAGER_DESIGN.md) | 项目内五层来源、PG 检索、Blob 读取、预算、跨会话读取与按调用冻结输入 |
| [Prompt](PROMPT_SYSTEM_DESIGN.md)、[Provider](MODEL_PROVIDER_DESIGN.md) | 生效与记录参数、用户模板历史、编译字节、结构化输出和拒绝／未知的处置 |
| [Capability、Skills、MCP](CAPABILITY_SYSTEM_DESIGN.md) | 来源、签名、版本、权限、资源、健康、撤回及只读验证 |
| [前端](FRONTEND_INTEGRATION_DESIGN.md) | 17 页影响矩阵、版本探测、独立组件和旧 API 降级；Workflow Studio 保留为可选组件 |
| [统一验收](CORE_ACCEPTANCE_SPEC.md) | 十组判据、真实历史库迁移与配对恢复、故障注入、检索金标及持续验收 |

[ADR 0007](../adr/0007-core-completion-contracts.md)确定边界。[C01–C09 源码复核](../ARCHITECTURE_GAP_ANALYSIS.md)和[追踪矩阵](../REQUIREMENTS_TRACEABILITY.md)将每项需求映射到实际源码、专项规范和验收 ID。

## 实际检查与证据

| 本轮检查 | 结果 |
|---|---|
| `git status --short --branch`、`git log -4 --oneline --decorate`、`git rev-parse f4ac069^ d0f4b9b main` | 验收提交直接继承工程提交；main 为 dcb09c4。未在原分支上修改文件。 |
| `python3 docs/core/contracts/check_examples.py --schema` | WSL、jsonschema 4.19.2。验证 Draft 2020-12 Schema 和 15 组按操作区分的正反例。资料核对样例得到四层相同拓扑顺序，6 个无效定义被拒绝；上下文为 53 个 fixture token，预算恰好可用／少一单位、来源隔离和遗漏反例符合预期。[数据契约](contracts/core-a.v1.schema.json) · [检查器](contracts/check_examples.py) |
| `PGBIN=/usr/lib/postgresql/18/bin python3 docs/core/experiments/retrieval_probe.py --out docs/core/experiments/pg-core0.json` | PostgreSQL 18.6 的隔离临时集群完成 45 次读取。三种排名策略的原始样本、预算后遗漏和重跑方法见[实验报告](experiments/README.md)。 |
| 结构与范围核对 | 对照 v0.6 矩阵逐行核查 17 页；C01–C09 对应九份规范、十组验收判据。检查仓库相对链接目标、实验语料 SHA 与结果样本数，确认工作分支相对基线的改动仅在 docs 下。 |

**准入判断**：设计可交付评审，Core-A 的实现入口、第一条可运行资料流程与失败判据已具体到文件和接口。PG 小样说明排名命中和最终上下文覆盖须分开计量。Core-A 的 v6 迁移、运行服务、授权竞争和浏览器新功能均未实现、未验收。此次未重跑 Go/浏览器业务回归。C01–C09 保持开放，v0.4.0 的 2 小时／4 小时长稳继续延期，人工专业签收待完成。
