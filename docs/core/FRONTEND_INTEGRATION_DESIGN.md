# 浏览器工作台集成设计（Core-0）

状态：设计而非实现/发布签收。基线 `dev/core-completion-design` / `f4ac069a1745450845d84966323ec14bf8282b07`。依据 [WORKBENCH_API 17 页](../WORKBENCH_API.md)、[前端 v0.4.1](../FRONTEND_API-v0.4.1.md)、[当前架构](../ARCHITECTURE_CURRENT.md)、[目标架构](../ARCHITECTURE_TARGET.md)、[差距](../ARCHITECTURE_GAP_ANALYSIS.md)、[计划](../CORE_COMPLETION_PLAN.md)、[需求追踪](../REQUIREMENTS_TRACEABILITY.md)。Core-A 拟 v6 仅 Workflow/Context 薄片及成员代次；其他模块后续。Workflow Studio 是 Workflow Catalog 的未来可选组件，不替代现有页面。

## 源码与现状调用链

[`frontend/src/main.tsx`](../../frontend/src/main.tsx) 装配 identity/project/pages；[`navigation.ts`](../../frontend/src/navigation.ts) 维护导航；[`api.ts`](../../frontend/src/api.ts) 负责 `/v1` 请求与错误；游标及分页控件由页面和共享层维护；[`events.ts`](../../frontend/src/events.ts) 负责事件续读/退避；[`codec.ts`](../../frontend/src/codec.ts)、[`shared.tsx`](../../frontend/src/shared.tsx) 提供共用层；[`research/index.tsx`](../../frontend/src/research/index.tsx) 实现材料、双图、发现与复核页面；[`archive/index.tsx`](../../frontend/src/archive/index.tsx) 实现档案会话、任务、提示词、上下文、能力、执行和目录组件；[`overview.tsx`](../../frontend/src/overview.tsx) 提供 Dashboard、Workspace、Timeline、System、Benchmarks；[`ArtifactTransfer.tsx`](../../frontend/src/ArtifactTransfer.tsx) 处理制品字节流；[`core.test.ts`](../../frontend/src/core.test.ts) 为客户端测试入口。浏览器经同源 `/workbench/session` 网关代理到固定本机 Go server；server 在每次 project route 事务中重新 `platform.Authorize`。前端角色只控制 UX，不是安全边界。

## API 兼容和未来资源

所有新增响应 `contract_version: 1`；错误保留现有 `error`/`code`，领域细因用可选 `reason`。新字段 additive，旧 `/v1` path、默认、状态和 request shape 不变；旧 `/agent-sessions` 继续工作、不可由新资源替换或转换。功能发现确认新接口未部署时降级至 v1。对指定资源的 403/404 不经其他身份、缓存或旧接口重取正文。

统一 `P=/v1/projects/{project}`：

- `P/workflow-definitions`, `/{id}/versions/{version}`：声明、版本、steps/schema/digest；owner 发布 append-only revision，内容不可注入代码。
- `P/workflow-runs`, `/{id}`, `/{id}/steps`：run 固定 definition version、work unit、context snapshot，创建带 request_key 幂等；状态操作 CAS revision。editor/owner 依定义授权启动/取消/恢复。
- `P/conversations`, `/{id}`, `/{id}/messages`, `/{id}/invocations`：持久消息、分页、显式拒绝/撤权/取消。旧 session 与新 conversation 并存。
- `P/agent-manifests`, `/{id}/versions/{version}`：固定装配和依赖锁，owner 变更，版本不可变；不扩大 grants。
- `P/context-snapshots`, `/{id}`, `/{id}/items`：固定 source refs/versions/digests/omissions；viewer 可读，敏感来源不泄漏存在性。

所有项目 route 同事务授权，列表只给导航字段；写入校验角色、revision、幂等键及授权 generation 并记审计；Core-A 只沿用既有 `P/events`。后续全局 release 的只读元数据接口见能力设计。

## 17 页映射与降级

| 页面 | 源码/现有 API | 目标及兼容/降级 |
|---|---|---|
| Dashboard | [`overview.tsx`](../../frontend/src/overview.tsx): `Dashboard` `/projects`, P/materials/jobs/sessions/findings/events | 新 run/conversation 卡片 feature-gated；缺接口隐藏，加载错误不是 0 |
| Project Workspace | `overview.tsx:Workspace` `/projects` | 保持可见项目/角色/建项目；新入口需 feature flag |
| Asset Graph | [`research/index.tsx`](../../frontend/src/research/index.tsx) P/graphs/asset/nodes、固定版本详情及 edges | 固定版本/页边；离线显示 stale，不混项目缓存 |
| Exploration Graph | [`research/index.tsx`](../../frontend/src/research/index.tsx) P/graphs/exploration/... | 保留观察/假设/结论来源，候选不自动成为结论 |
| Material / Artifact Center | [`research/index.tsx`](../../frontend/src/research/index.tsx), [`ArtifactTransfer.tsx`](../../frontend/src/ArtifactTransfer.tsx) P/materials/artifacts/streams | 原字节 digest/版本不变；失败续传前先对账，避免重复追加 |
| Finding / Evidence Center | [`research/index.tsx`](../../frontend/src/research/index.tsx) findings/evidence/links/evidence-sets | run 草稿与候选分开；不得自动接受 |
| Review Center | [`research/index.tsx`](../../frontend/src/research/index.tsx) finding reviews/acceptances | owner 具名复核、历史 current；workflow gate 不替代人工 acceptance |
| Task Center | [`archive/index.tsx`](../../frontend/src/archive/index.tsx) jobs 与状态操作 | Job 独立存在，run 可关联不能替换；409 刷新后再决策 |
| Agent Console | [`archive/index.tsx`](../../frontend/src/archive/index.tsx) agent-sessions/S/context/report | 单次旧 session 原样访问；conversation 独立入口 |
| Prompt Studio | [`archive/index.tsx`](../../frontend/src/archive/index.tsx) agent-configs/history/diff/contract | 配置历史不变；manifest 只读解析，不能保存时扩大 grant |
| Context Inspector | [`archive/index.tsx`](../../frontend/src/archive/index.tsx) S/context、materials/artifact versions | 展示 prepared/recorded/omitted/metadata_only/unknown；扩展 snapshots。未公布新接口时回退旧视图；已公布接口的 403/404 按权限或记录缺失处理，unknown 不推断 delivered |
| Capability Center | [`archive/index.tsx`](../../frontend/src/archive/index.tsx) agent-capabilities/health/grants | 描述来源、health、compatibility、actor grant 分列；健康不改授权 |
| Execution Center | [`archive/index.tsx`](../../frontend/src/archive/index.tsx) executions/environment | 独立于模型与 capability grant；服务端提交时权限拒绝仍明确呈现 |
| Workflow Catalog | [`archive/index.tsx`](../../frontend/src/archive/index.tsx) `/workflow-catalog` + versions | 现有已实现 preset/展示条目区别保持；未来可选 Workflow Studio 只在支持时显示，draft/不兼容禁止运行 |
| Event Timeline | [`overview.tsx`](../../frontend/src/overview.tsx): `Timeline`, P/events/head/events | 只冻结现有 `P/events/head`、`P/events`；保持身份/项目水位、去重、退避、撤权清除；gap 重同步，不伪造终态。run/conversation 专属 events 投影属于后续评审，Core-A 不新增 |
| Benchmark Center | `overview.tsx:Benchmarks` 本地归档 | 打开页面不运行压测；数据缺失标 unavailable/deferred |
| System Center | `overview.tsx:System` identity/system/status/feature-status | 追加功能状态；离线显示读取时间，缓存不得授权写入 |

## Context Inspector、状态与权限恢复

每条 source 显示固定 ref/version、digest/length/provenance、delivery label、omission reason、snapshot/call 关联。prepared snapshot 不等于 provider 收到；`call_recorded` 只表示历史本地消息匹配，不证明远端收到。撤权/归档时可保留历史标识但不绕过当前授权回源；返回 `unknown` 时维持 unknown。

项目/身份切换、401/403、membership generation 更新或 session expiry 时，取消旧读取并清理 query cache、水位、订阅和未提交敏感草稿。重登录先重新读 identity/project role，再载入 events/head 与页面。角色恢复不会恢复 capability grant：generation 已变且旧 grant 关闭，owner 必须重新显式授权；客户端显示新 generation，服务端在执行前/后继续检查。离线只允许导航壳与此前获准的非敏感静态信息，不提交写或声称成功。

统一页面态 `loading|ready|empty|stale|offline|forbidden|unavailable|error`。409 不自动覆盖；429 若有 Retry-After 则按服务器建议等待；5xx 仅在确有公开关联编号时展示；仅相同幂等键请求可重试。读取卸载可取消，持久 run 不因页面卸载而隐式 cancel。事件 gap 重新读取资源。键盘/焦点、aria-live 错误、窄屏可访问导航及局部表格滚动均为验收内容。

## 迁移、恢复、实施

Core-A（v6）先 additive migration/API，实现 Workflow/Context 薄片和成员代次，再接旧 Catalog/Inspector 的 gated projection；不改旧 API/session。保存 app SHA、DB schema/head、flag、配置、event head、v1 样本。后续再扩 conversations/manifests/registry 与可选 Studio。回退配对恢复应用、DB、配置和信任根；若数据库已出现更高 grant generation、run/session 终态或 audit，不可旧备份覆盖，需隔离恢复、保留新库并事件对账。关 flag 可隐藏入口但不能删除 append-only 历史，撤回的授权/密钥/版本不复活。

## UI-01（C09）验收及延期

- 单测：旧/新 codec、稳定错误码、分页、cache 隔离、event 去重/gap、generation/grant 展示、Context 状态保真和 flag off。
- 实库集成：临时 PostgreSQL + 真实 HTTP，双项目 viewer/editor/owner、撤权/角色恢复但无 grant 恢复、revision conflict、request key、旧 session 读回、snapshot 历史和 events 水位；验证新增字段不破坏旧 v1 客户端。
- 浏览器：真实 server/DB/gateway 逐页 17 页 smoke；登录、项目切换/刷新/退出、材料字节读回、撤权恢复；Studio flag off 无入口，on 时未实现项只有描述且不可运行；1440×1000/390×844、键盘焦点/ARIA/无水平溢出。存截图、浏览器版本和逐页请求记录。
- Benchmark：页面聚合/分页/事件恢复按并发、记录数、深度测 p50/p95/p99、HTTP 数、浏览器内存、Go/DB CPU；Inspector 固定 16 sources 测渲染；打开 UI 不得触发模型/MCP/执行器。存原始结果和 SHA。

四类证据分开记录，不相互替代。Core-A 不运行长稳或声称专业签收；跨浏览器完整无障碍、容量、长稳和正式用户验收维持 deferred，需各自原始证据和人工签收。
## C09 最终关闭条件

Core-A 的本机工作台继续使用既有回环网关。后续部署身份适配层需要明确认证主体到平台 actor 的映射、服务端会话的续期/失效、跨站写保护、登出和紧急撤权；同一浏览器切换身份必须清空当前项目和游标，用户不应在页面中接触模型凭据。正式托管或 SSO 接入前提供部署边界和恢复演练，单机 Preview 的本地 cookie 不能充当该项证据。正式浏览器矩阵至少分别记录 Chromium、Firefox、WebKit 的版本和结果，核对键盘操作、焦点恢复、屏幕阅读器下错误和状态播报、文本缩放。容量和长稳另按资源档位记录，失败保留实际复现路径。
