# AEGIS 阶段 0—1 缺陷修复与重新交付报告

**日期：2026-12-09（第三次修订，回应第二版复核意见）｜仓库：独立副本 `AEGIS-Architecture-Refactor`｜分支：`dev/architecture-refactor`｜基线 HEAD：`44df8f8f966e5b10f9af9002ffb622f09fde2d15`**

- 本批只修复独立审查与两次复核已发现的阶段 0—1 工程缺陷并补充验收；未重新进行全仓架构审查，未制定新总体架构，未进入阶段 2—4。
- 未提交、未推送；未连接用户业务数据库；未调用真实或付费模型；未对外目标测试。
- 证据目录：[work/verification-20261209](<../../work/verification-20261209/>)（隔离 PostgreSQL、确定性 Provider、真实 Chrome、命令原始日志与退出码）。

## 一、逐项对应独立审查问题

### P1-01 数据库参数类型错误使新入口全部失败 — **已修复**

- **实际修改**：`readDatabaseCeilings` 改为常量 `IN (...)` 列表；授权前置到所有业务判断之前。
- **验证证据**：预设 200 且 `ready=true`、四项容量 `recognized=true, enforced=true`（[presets-editor.json](<../../work/verification-20261209/presets-editor.json>)）；创建 202；viewer/outside 的预设与创建均为 403。
- **仍存在限制**：用户业务数据库未核实；旧库升级路径未修复（本批不迁移）。

### P1-02 多附件材料静默遗漏 — **已修复**

- **实际修改**：研究输入改为显式选择（`materials[].inputs[]`，每项为 `body` 或 `artifact_id + version`）；服务端校验附件归属、拒绝未给输入的材料、拒绝同一附件的两个版本；删除跨附件比较版本号的查询；新增只读材料选择接口。
- **验证证据**：[create-pinned.json](<../../work/verification-20261209/create-pinned.json>)、[create-missing-inputs.json](<../../work/verification-20261209/create-missing-inputs.json>)、[create-input-mismatch.json](<../../work/verification-20261209/create-input-mismatch.json>)；浏览器 `submitted_inputs_match_selection`。

### P2-01 材料选择停在首 100 项 — **已修复**

- **实际修改**：分页 + 名称子串搜索 + 加载更多；选择状态与查询结果解耦，跨搜索与清除均保留，并披露不在当前结果中的已选数量；默认不预选。
- **验证证据**：分页与搜索原件；浏览器 `selection_kept_across_searches`、`hidden_selection_disclosed`、`selection_kept_after_clearing_search`。

### P2-02 费用预算 — **部分交付（未完成项保留）**

- **实际修改**：按 ADR-016 分层（用户层面为总费用、运行时间、计算资源；调用与执行次数为运行保护与计量）；新增 `Plan.cost_budget`（仅记录不强制）与 `GET /research-commissions/{run}/budget`。
- **验证证据**：[budget-first.json](<../../work/verification-20261209/budget-first.json>)、[budget-after-run.json](<../../work/verification-20261209/budget-after-run.json>)。
- **仍存在限制**：估算费用、确认费用与金额级强制**未实现**；未确认消耗按“无回执或传输结果未知”的调用数表示。

### P2-03 迁移退出安排与所有权文档不足 — **已修复**

见[数据所有权表](<phase0-data-ownership.md>)与[迁移处置表](<phase0-migration-disposition.md>)。仍存在限制：仓库外调用者无法从仓内核实；文档不能替代旧库与历史读回验证。

### P2-04 研究入口与历史运行页分流 — **已修复**

委托页复用既有 `GET /research-checks` 列表并导向统一详情；浏览器 `history_lists_runs`、`history_opens_unified_detail`。

### P3-01 容量约束解析 — **已修复**

- **实际修改**：结构化严格解析：顶层合取 + 目标表达式的数值比较（上界 `<=`、下界 `>=`/`>`），OR 组内不得含该表达式的上界；`NOT`、顶层 `OR`、OR 组内上界、`=`/`<`、`BETWEEN`、表达式出现在数值比较之外一律判为不可识别（阻断码 `database_capacity_unverified`）。真实 `c31_fixed_sources_shape` 仍读出 256。
- **验证证据**：单元测试含复核给出的两个反例；第二版复核独立提取当前函数复跑确认。

### 基线既有测试失败 — **单独处理**

`TestValidateControlsKeepsThePlanGate` 在基线即失败；只把断言由 `!=` 改为 `errors.Is(err, platform.ErrInvalid)`，未删除测试、未放宽为“任意错误”。

## 二、对复核意见的处置（第一版 R1—R5 与第二版限定）

| 编号 | 意见 | 处置 | 证据 |
|---|---|---|---|
| R1 | 单次运行与合计混用 | 分别列示：主运行 **2 次调用、1 次执行**，输入 3 项但**只读取 1 份材料**；合计见第三节 | [run-terminal.json](<../../work/verification-20261209/run-terminal.json>)、[final-db-counts.json](<../../work/verification-20261209/final-db-counts.json>) |
| R2 | 取消与额度断言过宽 | 断言收紧；新增终态取消拒绝、在途取消、额度耗尽、重启读回 | 见下 |
| R3 | 解析器误读布尔语义 | 严格解析（见 P3-01） | [commission_test.go](<../../internal/exportcheck/commission_test.go>) |
| R4 | 搜索清空已选材料 | 选择与查询解耦并披露隐藏选择 | 浏览器三项相关检查 |
| R5 | 测试声明缺原始日志 | 保存全部命令原始输出与退出码 | `go-vet/go-test-all/go-test-race`、`frontend-*` 日志与 `.command.json` |
| 第二版 | “Provider 请求已发出后取消”证据不足 | 在确定性 Provider 增加**到达同步点**：记录到达时间与请求 SHA-256 并挂起请求；命中到达后再发取消 | [cancel-inflight-timing.json](<../../work/verification-20261209/cancel-inflight-timing.json>)、[provider-arrivals.jsonl](<../../work/verification-20261209/provider-arrivals.jsonl>) |
| 第二版 | 重启结论范围 | 更名为“终态记录重启后可读、观测期内无新增记录”，并把输入比较改为逐项（名称/ID/版本/摘要）；明确**不是**运行中崩溃恢复实验 | [restart-scope.json](<../../work/verification-20261209/restart-scope.json>)、[counts-before-restart.json](<../../work/verification-20261209/counts-before-restart.json>)、[counts-after-restart.json](<../../work/verification-20261209/counts-after-restart.json>) |
| 第二版 | 报告数字与实际不符 | 校正为实际条目数（见第三节） | [api-checks-summary.json](<../../work/verification-20261209/api-checks-summary.json>) |
| 第二版 | 布尔检查失败不应仍退出 0 | 脚本现在在任一检查为 false 时以非零退出；浏览器脚本记录 `checks_failed` 并置非零退出码 | 本轮接口脚本因下述不稳定用例以退出码 1 结束 |

### 取消实验的时序证据（本轮新增）

`cancel-inflight-timing.json` 记录：调用 #5 在取消前状态为 `accepted`；Provider 到达时间 `1796822867.994`，请求 SHA-256 与该调用的 `request_sha256` **一致**；取消请求时间 `1796822868.218`（到达后约 0.22 秒），响应 204；取消后该调用为 `unknown`，运行终态 `cancelled`，无新增行动。

**可确认**：Provider 已收到该请求之后用户才发出取消，取消被受理，运行进入 `cancelled`，在途调用保留为 `unknown`，不再产生行动。
**仍不能确认**：该在途调用在取消后是否产生了供应商侧计费或副作用（本批为本地确定性 Provider，无真实计费）；调用终态 `unknown` 的后续恢复策略未在本批验证。

## 三、实施线程自身验收（实际运行环境）

**检查计数（校正后）**：接口脚本共 **57 项**，其中 **56 项为 true**、**1 项为 false**（`go_test_all_exit`，见下）。浏览器脚本 **24 项全部 true**，`checks_failed` 为空。

| 要求 | 实际执行 | 结果 | 证据 |
|---|---|---|---|
| 实际构建及测试 | `go vet ./...`、`go test -count=1 ./...`、`go test -race -count=1 ./internal/exportcheck ./internal/server ./internal/execution`、前端 `tsc --noEmit`、`vitest run`、`node --test gateway.test.mjs` | vet、race、前端三项退出码 0；**全仓 `go test ./...` 在本轮接口脚本内的一次运行失败**（`internal/r1fixture` 的 `TestAuthzMatrixReportsIdenticalResponses`），随后定向复测 3 次通过、重跑全仓通过 | `go-vet.log`、`go-test-all.log`、`go-test-race.log`、`r1fixture-repeat.log`、`frontend-*.log` |
| 真实 PostgreSQL 接口验证 | 一次性隔离集群 + 当前源码迁移 + 预置 | 56 项 true（含负例 403、缺输入 400、跨材料 400、幂等、在途取消、终态取消拒绝、额度耗尽、重启读回、原始字节核验） | [api-checks.json](<../../work/verification-20261209/api-checks.json>)、[api-checks-summary.json](<../../work/verification-20261209/api-checks-summary.json>) |
| 真实浏览器操作记录 | 真实 Chrome + Vite 预览 + 隔离后端 | 24 项 true，无页面错误 | [browser-results.json](<../../work/verification-20261209/browser-results.json>) 与截图 |
| 受控只读材料分析的完整工程记录 | 确定性 Provider（0 次真实模型调用） | 主运行终态 `finished`（2 调用、1 执行、3 项输入，只读 1 份材料）；阶段报告与草稿可读 | [run-timeline.json](<../../work/verification-20261209/run-timeline.json>)、[review-brief.json](<../../work/verification-20261209/review-brief.json>) |
| 预算及控制状态验证 | 预算视图、在途取消（含到达时序）、终态取消拒绝、额度耗尽、重启读回 | 见第二节 | 同上 |
| 项目与角色隔离验证 | viewer/outside 对预设、创建、预算视图 | 全部 403 | [api-checks.json](<../../work/verification-20261209/api-checks.json>) |
| 历史数据与证据追溯 | 幂等重试、Observation 节点与原始字节、浏览器深链 | 同请求重试返回同一 run；字节摘要与执行收据一致；深链使用 `node` 参数 | [observation-bytes.json](<../../work/verification-20261209/observation-bytes.json>) |

### 关于本轮全仓测试的一次失败

- 失败用例：`internal/r1fixture` 的 `TestAuthzMatrixReportsIdenticalResponses`，该包**不在本批修改范围**（本批改动为 `internal/exportcheck`、`internal/server`、`internal/execution` 与前端）。
- 复测：定向运行 3 次全部通过；随后重跑 `go test -count=1 ./...` 全部通过（[r1fixture-repeat.log](<../../work/verification-20261209/r1fixture-repeat.log>)）。
- 结论：按现有证据判断为**不稳定用例**（在接口脚本与浏览器并行负载下出现一次失败），不是本批引入的回归；本报告不把它记为通过，也不据此改动该测试。

## 四、验证过程中的首次失败与修复（保留原件）

| 首次失败 | 原因 | 修复 | 重新验证 |
|---|---|---|---|
| 材料选择接口 500（`column v.byte_length does not exist`） | 误用不存在的列 | 改为 `coalesce(b.byte_length, octet_length(v.content))` 并 JOIN `artifact_blob_versions` | 材料分页、搜索、附件版本通过 |
| 材料搜索返回 400 | 路由用 `pageArgs` 拒绝未白名单的 `q` | 改用 `parseListPage(r, "q")` | 搜索过滤通过 |
| viewer/outside 创建返回 400 而非 403 | 负例探针不完整且校验先于授权 | 授权前置；探针改为完整请求体 | 两角色创建均 403 |
| 浏览器提交按钮禁用 | 脚本未填目标与授权范围 | 脚本补填（缺必填项禁用提交是正确行为） | 提交成功并进入统一详情 |
| “清除搜索后保留选择”断言失败 | 断言错误：清除后该材料重新可见 | 改为跨两次搜索 + 清除的计数与勾选数断言 | 三项相关检查通过 |
| 前端构建失败（`index.html` 无法解析） | 构建未在前端目录执行 | 在 `frontend` 目录重跑 | 构建成功 |
| 取消/额度旧断言过宽 | 第一版复核 R2 | 断言收紧并新增案例 | 全部通过 |
| “Provider 已收到请求后取消”缺时序证据 | 第二版复核 | Provider 增加到达记录与挂起，命中后再取消 | `cancel_provider_received_before_cancel` 等通过 |

以上失败均为本轮验证自身发现并修复，未修改历史失败原件，未通过放宽断言换取通过。

## 五、未完成项（不降低验收标准）

1. **金额级预算**：估算费用、确认费用与金额强制未实现（无供应商价格数据；规范中精确计量与结算仍属待定）。
2. **暂停**：未实现。当前实现方案需要新增运行状态并放宽 `export_check_runs.state` 约束（该约束确实枚举状态），但这是本批的工程判断，**不是已证明的唯一方案**；是否实施由用户决定。终止已实现并验证。
3. **追加资料**：未实现，界面禁用并标注。
4. **用户业务数据库**：约束实际值、旧库升级路径与历史证据读回仍未核实。
5. **真实模型研究行为与专业质量**：未评价（0 次真实模型调用）。
6. **覆盖边界**：在途取消已证明“Provider 收到请求后取消”的时序，但未验证取消后供应商侧副作用与计费；墙钟超时与执行次数边界未逐项覆盖；重启验证限于终态记录读回与观测期内无新增记录，**不是**运行中崩溃恢复实验。
7. **旧库容量迁移**：未做（本批不迁移），仅提供只读核对脚本与派发前预检。

## 六、阶段结论

- 阶段 0：两份清单已补正（新增写入路径、真实调用者与可核验退出条件、容量验证范围、十八项 ADR 引用、受测版本哈希）。
- 阶段 1：受控只读场景的“创建—执行—观察—结束—读回”已在隔离 PostgreSQL + 真实浏览器 + 确定性 Provider 下跑通；预算按 ADR-016 分层交付；金额级预算与暂停仍未完成。
- 本批停止在阶段 1，等待新一轮独立验收；阶段 2—4 未获批准。
