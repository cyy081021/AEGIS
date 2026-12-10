# 阶段 0 与阶段 1 交付报告

**日期：2026-12-09｜仓库：独立副本 `AEGIS-Architecture-Refactor`｜分支：`dev/architecture-refactor`**

- 基线：`44df8f8f966e5b10f9af9002ffb622f09fde2d15`，保留原有 3 处未提交改动。
- 本批未提交、未推送；未运行模型、未发起付费调用、未对外测试、未迁移数据库。
- 阶段 0 两份短清单：[数据所有权表](<phase0-data-ownership.md>)、[迁移处置表](<phase0-migration-disposition.md>)。

## 1. 实际改动

| 文件 | 改动 | 用户行为收益 | 状态 |
|---|---|---|---|
| [commission.go](<../../internal/exportcheck/commission.go>) | 新增研究委托入口 `StartCommission`、只读预设 `CommissionPresets`、数据库容量预检、输入校验与计划组装 | 用户只给目标、材料、授权范围和预算即可发起；服务端固定 Manifest、定义、工具、目标与初始快照 | 已实现；纯函数与计划契约已测；数据库路径未实跑 |
| [commission_test.go](<../../internal/exportcheck/commission_test.go>) | 控制名、说明文本、预算解析、请求校验、计划契约、容量判定测试 | 防止入口绕过既有计划契约 | 已实现并通过 |
| [research_commissions.go](<../../internal/server/research_commissions.go>)、[server.go](<../../internal/server/server.go>) | 新增 `GET /v1/projects/{p}/research-commissions/presets` 与 `POST /v1/projects/{p}/research-commissions` | 界面可先看项目能否发起，再提交 | 已实现；`internal/server` 测试通过 |
| [fixtures.go](<../../internal/execution/fixtures.go>) | 新增导出方法 `FixtureProtocolSHA256` | 委托入口可把部署实际使用的协议文档绑定为固定构件 | 已实现；`internal/execution` 测试通过 |
| [ResearchCommission.tsx](<../../frontend/src/ResearchCommission.tsx>) | 新增“新建研究委托”表单与统一详情页（总览、过程、研究认识、成果、管理） | 一处入口完成发起、追踪、终止与成果查看；未实现能力如实禁用 | 已实现；类型检查与单测通过；未做浏览器实跑 |
| [navigation.ts](<../../frontend/src/navigation.ts>)、[main.tsx](<../../frontend/src/main.tsx>)、[core.test.ts](<../../frontend/src/core.test.ts>) | 新增“研究委托”路由，目的地从 18 增至 19 | 主导航可直接进入委托 | 已实现；路由断言已同步 |
| [ResearchRunDiagnostics.tsx](<../../frontend/src/ResearchRunDiagnostics.tsx>)、[InvocationCapacity.tsx](<../../frontend/src/InvocationCapacity.tsx>) | Observation 深链参数由 `id` 改为图谱页读取的 `node` | 收据与调用详情可直接跳到正确观察版本 | 已实现；未做点击实跑 |
| [check_coreb_constraints.py](<../../ops/check_coreb_constraints.py>) | 新增只读核对脚本，比较数据库实际约束与源码常量 | 持凭证者可一条命令核实存量库容量 | 已实现；期望值推导已验证；未连库执行 |

接口与结构：只新增 2 条加法 API 与 1 个导出方法；未改既有 API 语义、未改数据库结构、未迁移数据。

## 2. 测试结果

**环境**：WSL Ubuntu；Go 1.26.8（`/usr/lib/go-1.26/bin`）；Node v24.21.0 与 pnpm 11.28.5（依赖本次安装到 `frontend/node_modules`，未改动 `package.json` 与锁文件）。

| 命令 | 结果 |
|---|---|
| `go vet ./...` | 通过 |
| `go test -count=1 ./...` | 除下述一项外全部通过 |
| `go test -count=1 ./internal/exportcheck/ ./internal/server/ ./internal/execution/` | `server`、`execution` 通过；`exportcheck` 仅下述失败 |
| `node node_modules/typescript/bin/tsc --noEmit` | 通过 |
| `node node_modules/vitest/vitest.mjs run` | 10 个文件、43 个测试通过 |
| `node --test gateway.test.mjs` | 6 个测试通过 |

**唯一失败项（预先存在，未修改）**：`internal/exportcheck` 的 `TestValidateControlsKeepsThePlanGate`。在 HEAD 导出副本（不含本批任何改动）上同样失败，原因是测试用 `!=` 比较 `platform.ErrInvalid`，而 `validatePlan` 现在返回带 reason 的包装错误。

**未运行**：真实数据库集成（无连接凭证）、`-race`、浏览器 e2e、真实只读分析验收（需模型凭证与预算授权）。

**覆盖对照**：

| 验收面 | 本批状态 |
|---|---|
| 创建委托 | 计划组装与输入校验有单测；端到端建库未跑 |
| 状态 | 详情页读取后端权威状态；未做浏览器实跑 |
| 预算 | 额度解析与超限拒绝有单测；费用估算未实现 |
| 控制 | 终止走既有 cancel；暂停与追加资料未实现并已禁用 |
| 来源 | 深链参数已修正；未做点击实跑 |
| 权限 | 入口只解析 owner 预置对象并沿用既有授权校验；跨项目与撤权实跑未做 |

## 3. 未解决问题

| 现象 | 影响 | 证据 | 是否阻塞首批验收 | 界面标注 |
|---|---|---|---|---|
| 目标数据库实际约束未核实 | 旧库容量低于源码常量时运行会中途失败 | 无连接凭证；源码升级路径只校验对象与约束名 | 阻塞真实运行 | 预设页显示 `database_capacity_below_source`，入口拒绝派发 |
| 真实只读分析验收未执行 | 阶段 1 结束条件未达成 | 缺模型凭证与预算授权 | 阻塞 | 报告中列为未完成 |
| 项目预置依赖 | 未发布 research-step Manifest、缺少规范定义、工具未授权或缺构件时无法发起 | 入口只解析既有对象，不代建 | 阻塞真实运行 | 预设页逐条列出阻断码 |
| 无委派时材料来源提问与研究状态 v2/v3 不可用 | 首批运行必须先执行再提问 | 契约要求委派 | 不阻塞 | 计划中不启用 |
| 费用估算与已确认消耗未实现 | 无法显示金额 | 后端无此数据 | 不阻塞 | 页面明确不显示金额 |
| 暂停、追加资料未实现 | 用户无法暂停或补料 | 后端无对应行为 | 不阻塞 | 按钮禁用并标注“未实现” |
| Start 之前失败会留下说明材料、目标节点与快照 | 产生无运行的记录 | 分步事务 | 不阻塞 | 可审计；同一 request_key 复用 |
| 预先存在的测试失败 | 掩盖预算门禁回归 | HEAD 导出副本同样失败 | 不阻塞 | 待用户决定改测试还是改代码 |
| 十八项架构决策与七层架构材料缺失 | 无法逐条核对本批是否符合 | 仓库与目录内未找到 | 不阻塞 | 已在迁移处置表登记 |

## 4. 临时兼容机制

| 机制 | 使用方 | 保留理由 | 唯一权威路径 | 退出条件 | 验证方式 | 计划删除批次 |
|---|---|---|---|---|---|---|
| 保留 `POST /research-checks` | 20 余个 integration 回归脚本 | 回归资产仍在使用 | 与新入口共用 `exportcheck.Start`，无平行运行库、无双写 | 脚本迁移到新入口或归档 | 新旧入口共用同一套计划校验与幂等 | 阶段 1 交付后评估 |

除此之外没有新增兼容层。

## 5. 数据保护

- 未执行任何数据库迁移；未改写历史记录、失败原件与验收文件；未删除数据。
- 权限：委托入口不提升权限，只解析 owner 已预置对象；每次写入仍经 `platform.Authorize`（editor）与 `platform.Audit`；工具与模型授权沿用既有 grant 校验。
- 未验证：跨项目隔离、撤权再授、成员代次变化的实跑（需要数据库）。
- 备份与恢复：本批无迁移，不适用。

## 6. 后续建议

1. **先补两项前置再验收**：由持凭证者运行[约束核对脚本](<../../ops/check_coreb_constraints.py>)，必要时做版本化容量迁移；由项目所有者完成预置（research-step Manifest、规范定义、material-read 授权与构件）并提供模型凭证。
2. **执行首条只读分析验收**，按阶段 1 结束条件核对：网页创建、真实状态、来源追溯、阶段记录、全程不手填底层编号。
3. **阶段 2—4 未获批准**；本批结果只支持先做“预置与验收”，再评估研究业务层拆分。
4. 预先存在的测试失败与 reason 包装的取舍，请用户决定改测试还是改代码。
