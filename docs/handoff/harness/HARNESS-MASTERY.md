# Harness 掌握文档：AEGIS 真实实现地图

**用途**：Harness 接手的内部技术底稿。它描述"代码现在是什么样"，不是"设计当初想做什么"。所有条目带 `文件:行` 证据；与历史报告冲突时以本文件的代码行号和当前 HEAD 为准，并单独登记差异。

**核验基线**：分支 `harness/continuation` @ `59ab37e`，父提交 `21e0090`；`git diff aa0a092..HEAD -- cmd internal frontend integration ops go.mod go.sum` 为空（受测应用 `aa0a092` 的源码即当前源码）；工作树干净。

**本轮实跑**（2026-11-29，WSL Ubuntu / Go 1.26.8 / Node 24.21.0）：

```
go build ./...                     退出 0；二进制 `aegis version` → 0.4.1-core-a
go vet ./...                       退出 0
go test -race -count=1 ./...       13 包 ok，退出 0（checktool 27.2s / r1fixture 11.8s / agentcap 10.7s）
cd frontend && npm ci && npm run typecheck && npm run lint && npm test && npm run build
                                   typecheck/lint 无输出；vitest 23/23；node --test 6/6；vite 1709 模块产出 dist
go test ./internal/exportcheck ./internal/execution ./internal/platform \
        ./internal/catalog ./internal/research ./internal/bootstrap
                                   全部 `[no test files]`
```

**证据分级**：`[自验]` 表示本轮由 Harness 直接跑出或直接读到；其余为只读调查产出的 `文件:行` 结论，关键断言已抽样复核（`verify_v041.sh` 调用链、`SignedReferenceFixture` 构建标签、6 个零测试包、`docs/reviews/` 实际内容、路由注册点计数）。

---

## 0. 一句话判断

AEGIS 是**单事务、单机、纯 PostgreSQL 时钟的模块化单体**：权限、审计、状态推进全部下沉到存储层并与业务写同事务；真正决定"能否发布结果"的锚点是**数据库约束与触发器**，不是 Go 逻辑。

工程骨架比交接文档描述的更完整（T1/T2 两阶段、双围栏、私有/公开投影都有 DB 级背书）；产品面比文档描述的更薄（后端 155 个路由注册点，前端只覆盖约 40 个写路由；研究运行创建、成员授权、能力发布、签名资料导入全部没有 UI）。

最尖锐的事实：**`internal/exportcheck`、`internal/execution`、`internal/platform`、`internal/catalog`、`internal/research`、`internal/bootstrap` 六个包零 Go 单测**，其中三个承载研究运行、执行授权与整个授权模型；而覆盖它们的集成脚本不在 `verify_v041.sh` 链里。`[自验]`

---

## 1. 分层地图

| 层 | 职责 | 入口 | 关键类型 | 零测试 |
|---|---|---|---|---|
| 平台/授权 | 项目、成员、材料、证据；`Authorize`/`MemberEpoch`/`Audit` | `internal/platform/access.go:24`、`epoch.go:10` | `ErrForbidden/ErrInvalid/ErrConflict`、`reasonError` | 是 |
| 存储访问 | `catalog`（项目/材料）、`artifact`（内容寻址版本+Blob）、`research`（Finding/Review/Acceptance） | `catalog/store.go:73`、`artifact/store.go:78`、`research/store.go:52` | `Snapshot`、`ArtifactVersion`、`EvidenceSet` | catalog/research 是 |
| HTTP | 29 个 registrar + 12 条内联路由；`decode` 禁未知字段；`fail` 映射错误码 | `internal/server/server.go:51`、`api_errors.go:13` | `routeAdder`、`endpoint` | 2 个测试文件 |
| 工作流 | 定义/版本/Run/Step/Attempt/Checkpoint/门禁；拉取式协调器 | `internal/workflow/core.go:225`、`core_runner.go:60`、`typed_runner.go:15` | `Lease`、`TypedDefinition`、`checkpoint` | 5 个测试文件 |
| 研究运行 | 固定研究运行的状态机、围栏、结算、工作台读取 | `internal/exportcheck/store.go:226`、`advance.go:100`、`workbench.go:36` | `Plan`、`fixtureFence`、`ReviewDraft` | **是** |
| 运行时 | Invocation 生命周期、单轮唯一、恢复不重放 | `internal/coreb/invoke.go:84`、`state.go:11` | `RecoverState` | 14 个测试文件 |
| 结果结算 | T1 回执保全 / T2 本地结算与发布判定 | `coreb/result_use_capture.go:88`、`result_use_settle.go:98` | `published`/`not_published`/`completed`/`unknown` | 有单测+集成 |
| Context | 检索快照、固定来源 v1/v2、装配、容量、历史、渐进读取 | `internal/contextmanager/context.go:163`、`fixed.go:164`、`fixed_v2.go:313` | `FixedSnapshot`、`ResolvedFixedSource` | 9 个测试文件 |
| B 线组件 | 组件图、配置装配、Manifest、Capability、Skills、MCP、Provider | `componentgraph/graph.go:78`、`coreb/contract.go:196`、`agentcap/registry.go:335` | `Contracts`、`ContractPin`、`GrantEpoch` | agentcap 4 / agentruntime 9 |
| 前端 | 18 页 hash 路由；`useRead` + Gateway | `frontend/src/main.tsx`、`shared.tsx:41`、`gateway.mjs:10` | `ApiClient`、`privateReadEpoch` | 23 vitest + 6 node |

---

## 2. 七条主链路

### 2.1 授权与失效（所有链路的地基）

1. `platform.Authorize(ctx, tx, project, minRole)`：`SELECT role FROM members ... FOR SHARE`，缺失或等级不足一律 `ErrForbidden` → 403（`platform/access.go:24-38`）。**必须是事务内第一条语句**。
2. `platform.MemberEpoch(ctx, tx, project, actor, minRole)`：先鉴权，再读 `project_member_epochs ... AND present FOR SHARE`（`epoch.go:10-20`）。显式传 actor，因此可替"发起人"而非"当前操作者"校验（调度器代发起场景）。
3. 代次由触发器维护（`006a_members.sql:11-31`）：角色实际变化 +1；删除写 `present=false` 墓碑并 +1；改项目/actor 抛异常；角色不变**不涨代次**。
4. 失效点在每个写事务内重查：workflow claim 比 `actor_generation`（`workflow/queue.go:88-94`）、受管 job 比 `managed_generation`（`:174`）、Invocation 结算比 model/capability/成员三代次（`coreb/invoke.go:345`）、执行 40ms 巡检比 grant 与成员角色（`execution/run.go:24-55`）。
5. 审计同事务写，并 `pg_advisory_xact_lock(project)` 保证项目内提交序（`platform/access.go:44-49`）。

### 2.2 组件装配 → Manifest

1. `componentgraph.Resolve`：拓扑序、精确版本、环/冲突/版本不兼容拒绝，`MaxComponents=64`（`graph.go:13/79/106`），超出 → 409 `component_limit`。
2. `agentconfig.BuildPinned` 编译 prompt 与 digest；有 `assembly_rules` 的组件必须走 `assembly_version:1`（`agentconfig.go:142`）。
3. `coreb.createManifest`（`contract.go:196-380`）：owner 授权 → 两把 advisory lock → 幂等指纹 → 同 (profile,version) 去重并拒协议/提示版本漂移 → 算 `Contracts` 与 v2 system → `digest{Snapshot,Contracts,Capacity}` → 入库+审计。
4. Manifest 钉住：profile+版本、policy 版本、prompt 摘要（覆盖 instruction+config+result pin）、结果 schema pin、Provider 协议 pin、部署容量摘要、组件闭包。**不钉 grant 代次**。
5. 复查：`InspectManifestAssembly` 用原闭包 pins 重解析并逐字节比对（`coreb/assembly.go:20`），不等 → `manifest_assembly_mismatch`。

### 2.3 会话 → 装配 → 容量 → 派发 → 结算

1. `Store.create`（`coreb/store.go:245`）：editor → 读 pinned manifest → **两次 `GrantEpoch`**（`model.invoke@1` + manifest 指定能力）→ 并发闸（全局 4 / 单项目 2，`store.go:199-203`）。
2. `bindTurn`：`CheckAssembly` → `BuildPinned` 与 manifest snapshot 全等 → `LoadFixed` → v2 重算 pins/system 比对 → 签名成对校验（`bindings.go:43-123`）。
3. `prepareTurn`：`selectFixed` → 来源数 ≤16 → `RenderResearchState` → 清空 ledger 正文（正文只留 `effective_messages`，`admission.go:198-203`）→ `prepareMessages` → 字节上限 → `modelcapacity.Check`。
4. `preflight`（`dispatch_contract.go:31`）：部署摘要、provider identity、结果 contract pin、六个摘要/计数**逐字段**复算；任一变化 → `input_rejected` + 审计，调用不发出。
5. 派发前先提交检查点：`state='running'` + `Audit('coreb.invocation.dispatch')` + `wire_request_sha256`（`invoke.go:248-270`）。**先落盘再发 HTTP**。
6. 调用后在新事务复核：会话未关闭、三代次未变、assembly 未变、历史访问未撤、workflow step 围栏仍 active；任一变化 → `revoked`；会话关闭 → `unknown`。
7. 终态分级（`invoke.go:423-443`）：`transport_unknown → unknown`（**永不自动重放**）、`provider_input_rejected → input_rejected`、metered 超时 → `timed_out`、`refused`、服务错 → `provider_error`、格式错 → `invalid_output`，默认 `unknown`。

### 2.4 签名结果 T1/T2

1. T1 `captureSignedResponse`（`result_use_capture.go:88-180`）：形状级物理校验（`BytesSeen≥BodyBytes`、`BodyBytes==len(Body)`、`http_status_only` 必须 `not_read` 且 `status≠200`）→ **要求已存在 dispatch 审计与 wire sha** → 幂等或冲突审计 → 三态存储 inline/file/unavailable → 审计。**它不能写模型结果。**
2. T2 `settleSignedResultTx`（`result_use_settle.go:98-233`）：锁定会话+调用 → 无回执 → `unknown` → 请求身份矛盾 → `provider_error` → 还原并重验回执 → 分类 → `RevalidateSignedResponse` → provider identity/capacity 复核 → **二次授权**（epochs/history/assembly/签名 grant）→ 时间裁决 → 写 `coreb_signed_result_publications` 与 assistant 消息或仅 `not_published`。
3. 四态分工由 DB 强制：`published` 只能配 `succeeded`；`completed` 只能配签名契约且必须 `not_published`（deferred constraint trigger，`signed_result_use_v1.sql:152-168`）。
4. 发行版里这条链**不可达**：`SignedReferenceFixture=false`（`agentcap/signed_reference_closed.go:3-6`，`//go:build !aegis_b12_fixture`）。`[自验]`

### 2.5 工作流启动 → 推进 → 门禁

1. `Core.start`（`workflow/core_commands.go:31-178`）：拒绝调度器身份与空 actor → editor + epoch → 定义须 active → 按 contract(1/2/3/4) 装载输入 → 指纹（v4 含绑定成员）→ `INSERT ... ON CONFLICT DO NOTHING` → 重放比对代次（403）与指纹（409）→ 建步。
2. `RunOnce`/`advanceRun`（`core_runner.go:60-293`）：单 tick 只推进一步；终态短路；`cancelling` 收敛；成员代次变 → block；`waiting_review` 直接返回（**协调器从不替人做决定**）；v4 分岔 `advanceTyped`。
3. `advanceTyped`：`loadTypedState` 读定义+bindings+有效 attempt 的 checkpoint → 选路决定（`workflow_choice_decisions`）→ 按 order 放行 → **model handler 永不自动派发**（`typed_runner.go:104-106`）→ 全部完成则校验每个 export 有 checkpoint。
4. 门禁 `DecideGate`：owner + epoch + 幂等信封 + 原发起人代次 → run/step `FOR UPDATE` CAS → `review_id` 必须解析到同 revision 的 finding review（`document_evidence.go:55-74`）→ 写 `workflow_gate_decisions` → 回填前驱 checkpoint 摘要（`core_commands.go:388-393`）。
5. 租约：job 60s（`workflow/workflow.go:16`）、workflow step 120s（`core_runner.go:224`）、研究运行由自身 `wall_seconds`；一律 `clock_timestamp()`，禁用 `now()`。

### 2.6 研究运行（exportcheck）

1. `Start`（`exportcheck/store.go:226-328`）：`validatePlan`（预算 1-4 / 1-2、20-300s、`request_key`、purpose ≤240）→ manifest 结果键必须等于 `p.resultProfile()` → 程序 SHA 必须等于执行围栏部署摘要 → 双围栏（计数模式）→ 调度器身份必须能在项目里 editor → goal 必须是最新版本 → 定义 active 且 contract 2 → 快照 contract 2 / search 0 / 1..4 个 `material+explicit+original_excerpt`。
2. 幂等：`INSERT ... ON CONFLICT(project_id,actor,request_key)`；冲突时 `plan=$4::jsonb` 相等 → 返回原 view；不等 → 409 `idempotency_conflict`；**成员代次不等 → 无行 → 404**。
3. `Reconcile` → `advance`：`fence()` 每 tick 重算 fixture 围栏 + model/capability epoch + scheduler editor + goal 版本，失败 → `cancelling`；超时 → `cancelling/wall_budget`；13 个状态里 7 个活跃（`store.go:491-498`）。
4. `observe`：`RecordFixedExecutionObservationTx` 写中性 observation 节点 → pins → `FreezeV2` → 同事务提交。**没有任何函数把执行成功提升为属性结论。**
5. 工作台：`List` 按 `actor+member_generation` 过滤（他人得空列表）；`Read` 他人/旧代次 → 404，角色不足 → 403；`ReadReviewBrief` 仅 `finished+bounded_model_stop+最后 invocation succeeded 且等于当前快照`给出 draft，否则 409 `review_draft_mismatch`；`draft:null` 是"非 finished"的函数。

### 2.7 前端与 Gateway

1. 18 页 hash 路由（`navigation.ts`，测试钉死数量为 18）；`useRead(path, privacy)` 是唯一读路径，`private` 时以 `[actor,project,role,privateReadEpoch]` 为可见性键，epoch 变化**立即隐藏旧响应**（`shared.tsx:41-88`）。
2. `ApiClient` 只发 `X-AEGIS-Workbench: 1`，不带幂等头、不带超时；`revision`/`request_key` 放 body。
3. Gateway（`gateway.mjs`）：只代理 `/v1/*` 与 `/workbench/session`；loopback + 同源 + `Sec-Fetch-Site` 校验；写请求必须有工作台头；**私有读先读完整个 body 再重验会话，失败即丢弃缓冲并 401**（`:120-137`）；浏览器 `Authorization` 被丢弃，替换成会话 Bearer。

---

## 3. 状态机与不变量（含违反后果）

| # | 不变量 | 代码 | 违反后果 |
|---|---|---|---|
| I1 | 每步有效 checkpoint 唯一：写前 `state='running' AND current_attempt=attempt AND generation=gen` 且 RowsAffected=1 | `core_runner.go:571`、`typed_state.go:50` | 同一 attempt 两份输出 |
| I2 | attempt 行必须与递增 attempt 同事务插入 | `core_runner.go:224`、`typed_runner.go:163` | 对账判 `outcome_unknown`，运行被误 block |
| I3 | 租约时钟只用 `clock_timestamp()` | `queue.go:13/110`、`core_runner.go:224` | 长事务内租约冻结 → 双认领 |
| I4 | 受管 job 的 `(managed_actor_generation, managed_generation)` 必须等于当时值 | `queue.go:92/105`、`core_runner.go:309` | 撤权后旧代次仍产出结果 |
| I5 | 锁序：成员 → run → step → 绑定 | `core_runner.go:167→178→196→248` | 反序死锁 |
| I6 | 协调器持 run 锁时不得等同会话/调用锁 | `core_runner.go:246`、`stop.go:41` | 交叉持锁死锁 |
| I7 | 成员代次每写事务 `FOR SHARE` 重查 | `platform/access.go:26`、`epoch.go:15` | 撤权后迟到写落库 |
| I8 | 幂等指纹覆盖一切语义，且规范化 | `core.go:170`、`core_commands.go:102` | 同键异参被当重放 |
| I9 | 公共 v4 步骤视图只出 `attempt/schema_version/created_at` | `server/core_workflow.go:355-358` | 经公共页反查私有 invocation |
| I10 | 审计投影把私有 invocation/签名对象 `object_id` 归零 | `platform/access.go:63-84` | 审计游标泄露私有 ID |
| I11 | T1 不写模型结果；T2 只读 T1 与固定契约 | `result_use_capture.go:86-88` | 迟到回执覆盖已定终态 |
| I12 | `result_use_contract` 接纳时钉死不可改；发布证据禁 UPDATE/DELETE | `signed_result_use_v1.sql:9-17/107-110` | 出现第二判定源 |
| I13 | 签名终态与发布决定必须匹配（deferred trigger） | 同上 `:152-168` | `succeeded` 无 `published` |
| I14 | 每个研究运行同时只有一个推进者（会话 advisory lock + revision CAS） | `exportcheck/store.go:460-489` | 双 WorkUnit / 双 Execution |
| I15 | 观测+pins+Freeze+checkpoint 必须同事务 | `exportcheck/advance.go:430-510` | 快照引用未提交观测 → 永久 block |
| I16 | fixture 授权必须重算而非信任请求体 | `execution/fixtures.go:220-230`；`FixtureRequest.Expected` 是 `json:"-"` | 自造围栏绕过授权 |
| I17 | 恢复只重派 `accepted`；`running` 一律 `unknown` | `coreb/state.go:11-20`、`invoke.go:108` | 重复计费/副作用 |
| I18 | 快照 digest 覆盖可选性与正文；任何事后降级都 409 | `fixed_v2.go:237`、`fixed.go:76` | 静默改写来源语义 |

**恢复路径总表**

| 场景 | 机制 |
|---|---|
| 协调器已提交 attempt、未提交 checkpoint | 下个 tick 见租约过期 → 围栏旧 attempt → 新 attempt 重算 |
| job 已终态、协调器未对账 | 下个 tick `reconcileJob` 分类（含 `integrity_mismatch`） |
| 纯步骤算完但终态事务失败 | `interrupted`，保留不确定 |
| `cancelling` 卡住 | 每 tick 重试 `stop()`，pending 未清则保持 |
| Invocation `accepted` | `Resume` 重派（有"从未派发"的持久证据） |
| Invocation `running` | 转 `unknown`，零重派 |
| 签名 `running` + 已有 T1 | 2 分钟窗口内本地结算 |
| v4 step 卡 `running` 且无 invocation | `failTyped('outcome_unknown')` → block |

---

## 4. 授权与错误码

| 状态 | `code` | 触发 |
|---|---|---|
| 400 | `invalid_request` | `ErrInvalid`、`decode` 未知字段/尾随 JSON、pg `23503/23514/22021` |
| 401 | `unauthenticated` | token 缺失/不匹配；网关会话缺失 |
| 403 | `forbidden` | 非成员、角色不足、`present=false`、管理员名单未命中、resume 代次不符 |
| 404 | `not_found` | `sql.ErrNoRows`、未注册路由（含 `AEGIS_EXPORT_CHECK` 关闭时） |
| 405 | `method_not_allowed` | mux 方法不匹配（被 `unmatchedRouteWriter` 转成 JSON） |
| 409 | `conflict` | `ErrConflict`、CAS revision、幂等异参、受管 job 冲突、`23505/40001/40P01` |
| 429 | `capacity_exceeded` | `ErrBusy`（执行 2 槽 / 模型 2 槽） |
| 500 | `internal_error` | 其它；**永不输出 reason** |
| 503 | `unavailable` | `ErrUnavailable`、`errSystemUnavailable` |

`platform.Reason(base, "snake_case")` 只对 4xx 暴露 `reason`（`server.go:287-291`）。现存静态 reason 约 198 处、去重 164 个字符串。

**403 与 404 的分工**：成员身份问题用 403；对象存在性/归属用 404。同一"我不是这个代次"的事实，在快照读上表现为 404（`fixed.go:175` 的 join 无行），在授权重算上表现为 403（`history.go:70`）——这是既有行为，改动前必须同时改前端解释。

---

## 5. 测试版图（真实数字）

| 范围 | 数量 | 覆盖 |
|---|---|---|
| Go 测试文件 | 49 | coreb 14、contextmanager 9、agentruntime 9、workflow 5、agentcap 4、server 2，其余各 1 |
| **零测试包** | **6** | `exportcheck`、`execution`、`platform`、`catalog`、`research`、`bootstrap` `[自验]` |
| 前端 vitest | 23/23 | codec、事件去重、页面 id、abort、渐进读取、研究工作台路径、复核草稿、会话渲染 |
| Gateway node:test | 6/6 | origin 白名单、4 条私有缓冲重验、综合会话/CSRF/轮换 |
| 短回归入口 | `verify_v041.sh` → `verify_v040.sh` → `verify_v030.sh` | 仅 6 个套件：`public_lists_v041`、`context_contract_v041`、`platform_contracts_v041`、`agent_config_v040`、`agent_v040`、`migration_v5` |
| 链外脚本 | 200+ | Track-C / B07-B12 / Context / Provider 验收脚本**只能手工跑** `[自验]` |

**优先级最高的补测对象**（纯函数，零依赖，可直接表驱动）：

- `exportcheck.validatePlan` / `Plan.validateControls` / `Plan.controls` / `Plan.resultProfile` / `run.contractVersion` / `active` / `run.key`（键格式错就破坏幂等）
- `exportcheck.citedReviewSources` / `roundMessage`（后者是"exit 0 ≠ 结论"的唯一代码级保障）
- `platform.Authorize` 的角色序与无行分支

---

## 6. 文档与代码的出入（按影响排序）

| # | 文档说法 | 代码实际 | 性质 |
|---|---|---|---|
| 1 | 能力发布状态机 `draft→verified→active→deprecated→revoked`（`CAPABILITY_SYSTEM_DESIGN.md:35`） | 只有 `published/enabled/disabled/withdrawn`；`published→disabled` 非法、`withdrawn` 不可逆（`agentcap/releases.go:239-250`） | 两套枚举并存 |
| 2 | 云端支持 4 个结果 profile（`PROVIDER_RUNTIME_B01_CONTRACT.md:36`） | 5 个，含 `counter-comparison`（`agentruntime/cloud.go:42-48`） | 文档过时 |
| 3 | 四份"设计稿尚未实现"（AGENT_FACTORY / CAPABILITY_SYSTEM / MODEL_PROVIDER / PROMPT_SYSTEM 状态行） | 主体已在 `coreb`+`agentcap`+`agentruntime` 实现 | 状态行未回写 |
| 4 | `SIGNED_RESULT_USE_AUD015.md:3` "无生产状态、存储、API 或迁移实现" | `result_use_capture.go`+`result_use_settle.go`+`014` 迁移已落地 | 文档过时 |
| 5 | `WORKFLOW_ENGINE_DESIGN.md:53` "WorkUnit 接缝抽出可复用事务内插入逻辑" | 未实现：`enqueueWork` 走公开 `EnqueueKey`，自开会话自提交，与 run 更新不同事务（`exportcheck/advance.go:316`） | 设计声明未落地 |
| 6 | `WORKFLOW_ENGINE_DESIGN.md:48` "outcome_unknown 经对账后可重试" | 硬拒绝：`cause=="outcome_unknown"` 一律 409（`core_commands.go:263-265`） | 语义冲突 |
| 7 | `LIM-17` "首批限一个显式分析步骤" | 编译期不限制；只有恢复投影返回 `multiple_analysis_steps`（`typed_recovery.go:127`） | 约束层级偏低 |
| 8 | `CONTEXT_MANAGER_DESIGN.md` 的 `context_source_versions`/`context_chunks`/`context_summaries` 三表与 `failed/cancelled/revoked` 状态 | 表不存在；`context_snapshots.state` 只写 `ready` | 代码落后设计 |
| 9 | `CONTEXT_PROGRESSIVE_READ_A09.md:7` "每个目录范围最多 8192 字节" | 无该上限；单片段上限 32 KiB | 文档过时 |
| 10 | `TRACK_C_RESEARCH_WORKBENCH.md:5` "其他发起者用原 404" | 列表接口返回**空列表**，不是 404（`workbench.go:50`） | 文档不完整 |
| 11 | `LIM-18` 提到"4/5 个原始来源直入 v4 负例" | 仓内只有一行文字，无原始文件 | 证据缺件 |
| 12 | `AGENTS.md` 写"本次 v0.4.1 使用既有 schema 5" | `CurrentVersion()=len(steps)=14`（`bootstrap/schema.go:17-26`） | 严重过期 |
| 13 | `docs/MIGRATIONS.md:11` 支持 4–13 | `ops/blob_backup.py:16` 是 `range(4,15)` | 口径不一 |
| 14 | Provider 五级证据（配置/协议/契约/实测/质量） | ④⑤两级**没有任何代码标记**，只能人判 | 文档多于代码 |
| 15 | `CORE_R1_CONTRACTS.md:22` "按定义发布任意槽清单仍待接入" | 已接入 `StartTypedRun`+`bindTypedSlots` | 文档过时 |

---

## 7. 交接材料的可核验性（必须知道的三件事）

1. **`docs/reviews/` 里没有 AUD-016…AUD-022**：该目录只有 `AUD005_B12_BASELINE.md`、`acr-01/`、`aud-002/`。`[自验]` AUD-021/022 只在归档提交 `dev/track-c-aud012-runtime-cutover` 的 `docs/reviews/` 下；AUD-016/017 的正文散在 `docs/core/B12_AUD016_PERSISTENCE_REVIEW.md`、`docs/VERIFICATION-AUD0{16,17}*.md`。
2. **`EVIDENCE.md` 声称的三个清单不在 HEAD**：`track-c-aud017/SHA256SUMS`(63)、`b12/aud017-p12-signoff-71da758/SHA256SUMS`(13)、`track-c-aud019/comparison/attempt-02/SHA256SUMS`(3) 只在 bundle 归档里——"已复算 63/63、13/13、3/3"在当前仓库无法复现。
3. **`a-supplement-checks.json` 43 项里 15 项在 HEAD 缺失，且有 1 项摘要值与该文件实际字节不符**（`docs/VERIFICATION-AUD017-P12-CONTEXT.md`）。引用这份清单前必须重算。

**结论**：交接文档可以当索引，不能当证据。任何"已核验 N/N"都要区分"在归档提交里可查"与"在当前工作区可复算"。

---

## 8. 我不确定的地方（不许含糊）

1. **`ClaimNext` 的 `FOR SHARE OF m SKIP LOCKED` 锁的是 members 行而非 jobs 行**（`workflow/queue.go:204-207`）。同 actor 多 worker 会互 skip 而返回零行，`workers=8` 实际上可能是"每 actor 串行"。`scheduler_test.go` 用 fake store，绕过这条 SQL。是设计还是吞吐缺陷，未实测。
2. **`Cancel` 里嵌套 `Read` 用第二条连接**（`exportcheck/store.go:461` 持会话锁 + `:381` 新事务）。连接池上限未在 `main.go` 找到设置，无法排除自锁。
3. **`export_check_runs.member_generation` 没有指向 `project_member_epochs.generation` 的外键**，代次完整性靠应用层。
4. **`advanceTyped` 对卡在 `running` 的非 model handler 没有修复路径**（`typed_runner.go:67-75` 只对 model handler reconcile）。当前纯 handler 同步，理论不会卡；若未来引入异步纯 handler 会成为静默死锁点。
5. **`semantic_materials` 的生产填充路径**：仓内只有 owner 手动的 `POST /semantic-index`。若无外部定时索引，G8 在真实部署会直接 `insufficient_sources`。
6. **`AgentSession` 创建没有显式 `platform.Authorize`**，门槛来自 `GrantEpoch` + `agentconfig.Build` 的 viewer。是否漏了角色门，需产品确认。
7. **能力 release 与 skill key 的权限模型不同**：前者只需 owner，后者还要部署管理员名单（`AEGIS_SKILL_TRUST_ADMINS`）。文档一句话概括了两者。
8. **我没有复算任何历史审计分母**（Quartz 34 项、AUD-017 63 项、A 线 39 项）。只核对了"文件是否存在、SHA 能否重算"这一层。

---

## 9. 接管动作的优先级（基于以上事实）

**P0 立即**：把 `verify_v041.sh` 的覆盖面扩到研究运行主链（至少 `track_c_research_review_brief.py` + `counter_research_b04.py`），并给 `exportcheck`/`platform` 补纯函数单测。理由：现有研究运行与授权模型**没有任何自动回归门**。

**P1 产品**：给工作台补"创建研究运行"入口（后端 `POST /research-checks` 已完整可用，缺的只是可发现的选择器 + 显式确认 + 结果导航）。同一动作顺带解决 `PUT members`、`research-tool-grants` 等授权类写入口缺失。

**P2 收口**：把第 6 节前三条（发布状态机双枚举、云端 profile 计数、四份设计稿状态行）在文档里改对。这三条会持续误导后续实现。

**P3 观察**：第 8 节第 1、2、4 条要么补测试证伪，要么写进 `PUBLIC_LIMITS_REGISTER.md`。不能留在口口相传阶段。

---

## 10. 维护约定

- 本文件随代码走。改共享契约、授权语义、状态机或迁移时，**同一提交内**更新对应小节并写明新证据。
- 新增 `LIM-` 编号前先读 `docs/core/PUBLIC_LIMITS_REGISTER.md`，不得占用既有编号。
- 任何"已验证/已关闭"表述必须带：受测提交、命令、原始输出位置、未覆盖项。没有这四项的，写成"报告记载"。
