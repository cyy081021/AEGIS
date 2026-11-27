# Context Manager 的版本化语义选材

策略 `llm_semantic_v1` 通过 Core-B 里独立的 `context-selection@1` 结果契约运行。候选来自同一排名和固定版本范围，或由调用方显式绑定到固定候选快照。每次调用使用已登记模型、授权、现有派发队列和固定来源账本。新策略由调用方显式采用，旧 G8 接口和快照继续按原版本解释。

## 接口与权限

1. 用 `POST /v2/projects/{project}/semantic-searches` 建立保存了问题和明确版本范围的 `g8` 搜索回执。新策略接收排序候选，读取每条候选实际原文范围。原 G8 的 `selected`、整题相关性和字面支持拒选均不会触发新策略的语义否决。
2. 发布两个 v2 Manifest。选材 Manifest 的结果类型为 `context-selection`，目标 Manifest 为固定部署的 `document-review`。按已有项目角色和独立能力授权正常接入。
3. 导入候选后调用 `POST /v2/projects/{project}/context-selections`。请求键幂等。搜索回执必须由同一项目成员在有效成员代次下建立，问题保持原文。可显式限定文档族或提供同代次的 `required_snapshot_id`。第一版允许排序范围内的固定材料必要片段，错误材料版本或不在授权和排序范围内的必要来源返回明确错误。

```json
{
  "request_key": "select-layout",
  "manifest": {"id": 12, "version": 1},
  "message": "Compare the February and September layouts.",
  "context_selection": {
    "search_id": 37,
    "target_manifest_id": 13,
    "final_input_tokens": 720
  }
}
```

`GET /v2/projects/{project}/context-selections/{conversation}` 返回 Invocation 和快照状态、固定候选集合摘要及未读句柄。调用通过原有 `GET /v1/projects/{project}/invocations/{invocation}` 复读实际发送消息、容量、响应或状态。每条候选消息包含真实正文、稳定句柄、来源 ID、固定版本、范围和两个内容摘要。`g8-ranked-passages@2` 以真实模板容量核算普通候选，超限时从低排端整条移入未读名单，固定必要片段保留。最后一条消息包含原问题、显式范围、依赖的目标和必要句柄、未读名单以及最终输入上限。


调用方也可在同一请求的 `context_selection` 中提交 `candidate_snapshot_id`，用于上游已确定候选顺序的场景。此时省略 `search_id`、`required_snapshot_id` 和 `family`。候选快照须属于同项目、同操作者及当前成员代次，使用 v2 显式固定来源，不绑定搜索回执。第一版接受最多 12 条材料 v1 的原文摘录，按 `span-1`、`span-2` 等顺序固定，合计最多 4,096 个 UTF-8 字节；显式无来源快照也可使用。超限返回 `fixed_selection_candidate_limit`，派发由原容量准入独立校验。发布继续验证同一个候选集合及已选片段。模型可以省略固定候选中的条目，片段被完整提供给 Selector 并不使它成为必须选中的资料。投影为 `fixed-explicit-passages@1`，范围为 `{"mode":"fixed_snapshot"}`。调用方仍须对其候选资料的版本适用性负责。

模型返回选材计划，包含 `selected`、`coverage`、`read_requests` 和决定状态。每个选中片段携带优先级、组合、用途及角色。当前 `read_requests` 为 []，一次模型调用后结束；新增补读和自动修订需要后续版本。覆盖充分和研究结论是独立信号。模型生成的作用和反证标签记录在选集收据，不写入研究图。

## 发布与失败

`POST /v2/projects/{project}/context-selections/{conversation}/publish` 验证成功 Invocation、成员及能力代次、候选真实内容、可解析句柄、固定必要片段和目标版本。选集按优先级稳定排序，所有同组选入片段一起保留。超预算按整组失败记录，原计划不会因容量掉片。程序集按目标文档 Profile 的系统提示、问题和选择内容生成首轮消息，经现有真实 Tokenizer 独立核算，容量报告包括系统模板开销和输出预留。此预检对应空历史目标，之后每次真实派发仍由既有 Runtime 对有效消息执行容量准入。

| 状态 | 含义 |
| --- | --- |
| `accepted` / `running` | 已登记或派发中 |
| `selection_ready` | 已记录合规的模型结构，等待业务校验及发布 |
| `published` | 已持久化真实快照。使用原 v2 固定来源接口复读 |
| `invalid_output` / `invalid_reference` | 模型格式或句柄语义无效，已归档相应阶段 |
| `mandatory_source_omitted` / `source_unavailable` | 缺必要片段或来源损坏／不可用 |
| `input_rejected` / `budget_exceeded` | Selector 本身无法准入，或最终选集无法完整装入目标上下文 |
| `deployment_changed` / `final_counter_unavailable` | 目标配置发生漂移或容量核验不可用 |
| `refused` / `provider_error` / `timed_out` | 继承原调用生命周期状态 |
| `cancelled` / `unknown` | 已取消或实际派发结果未知。未知回执不自动重放 |

越权和撤权时拒绝访问或发布。发布、保留链接和审计在同一事务。模型请求在事务外按现有 Invocation 机制进行，调用前再次验证当前固定来源和实际消息对应。缺失、拒绝和失败状态各自保留。通过 `GET /v2/projects/{project}/fixed-context-snapshots/{id}` 可重读外层状态、快照摘要与完整选材字节。 [结果 Schema](../../internal/agentruntime/context_selection_v1.schema.json) · [版本化提示词](../../internal/coreb/context_selection_v1.prompt.txt) · [迁移记录](../CONTEXT_SELECTOR_SCHEMA_MIGRATION.md)

## 显式 JSON Object Provider

现有调用继续使用严格 Schema。部署者可开启独立的 Selector JSON Object 协议，再由项目所有者通过 v2 Manifest 选择，创建时锁定协议及新 Profile 版本。接入配置、原始请求和转换回执的读取方式，以及旧数据升级记录见[显式 Provider 检查点](../VERIFICATION-CONTEXT-SELECTOR-EXPLICIT-PROVIDER.md)。

## 充分性与版本化指导

新 v2 清单使用公共政策 v4。显式 JSON Object Selector 使用 Profile 锁定版本 3 和充分性指导 v2，原 `context-selection@1` 仍适用。旧清单按原锁定值重建。合法 `partial` 的固定片段可继续绑定普通会话，覆盖说明可从原回执显式带入。详见[充分性语义及应用证据](../VERIFICATION-CONTEXT-SELECTOR-SUFFICIENCY.md)。
