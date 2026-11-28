# A07 跨会话资料复用与按需上下文装配

| 路径 | 用途 |
| --- | --- |
| C.2 `history_grant_id` | 在一轮中显式引用已授权的整份历史摘要。 |
| A06 `context-history-handoff@1` | 按历史轮查看原始消息、来源和状态。请求只读取交接信息。 |
| A07 `history-source-selection@1` | 在新会话的一轮分析中指定哪些已授权原文进入有效消息，保留该轮的新引用编号和原出处。 |

## 接口契约

先使用现有 Conversation API 建立目标会话，再为该会话创建已有类型的 HistoryGrant。授权仍固定同项目、同一个私有会话所有者、两边的成员代次和一个成功前缀。目标会话使用当前 Manifest。新输入通过 `POST /v1/projects/{project}/conversations/{conversation}/messages` 提交。

保持 `request_key`、`revision`、`content`、`context_snapshot_id` 和已有 `history_grant_id`。新增以下可选对象。

```json
{
  "history_sources": {
    "contract": "history-source-selection@1",
    "sources": [
      {
        "invocation_id": 31,
        "citation": 1,
        "version": 2,
        "original_sha256": "10f6281fa2980f4c5af143258b7a254752efa39cf014d1a8460b033526304f092",
        "range": {"start": 0, "end": 15}
      }
    ]
  }
}
```

每项选择固定一轮、一条历史引用、对象版本和原件 SHA-256。可从 A06 交接读取这些坐标。省略 `range` 时提供该历史引用当时保留的全部正文。传入范围时使用原文绝对字节偏移，半开区间必须落在历史轮实际保留片段内，并对齐 UTF-8 边界。即使项目另有读原件权限，A07 也使用该历史片段的边界。

一轮最多使用一个直连授权。选择列表与实际有正文的总编号各受既有 16 项上限约束。当前快照的保留来源先编号，再按请求顺序编号历史正文。不同历史轮、对象版本、执行成员或适用范围保留独立身份。历史来源一经显式选择，容量探测保留完整的所选区间。未编号的元数据定位不算作正文或可引用事实。

支持 v2 的 `archive-draft`、`document-review` 和 `experiment-draft`。仍须提交当前固定快照。`document-review` 可按既有规则选择空当前快照。旧版请求没有 `history_sources` 时继续用 C.2 摘要语义。显式传入 `null` 或空选择会拒绝。

## 正文、溯源和失败

Provider 的有效消息以 `history-source-selection@1` 标识本轮导入范围。每条历史正文记录实际 `citation_index`、原件固定版本、保留字节和摘要，以及 `historical_origin` 中的历史会话、Invocation、原编号、快照、历史摘要和旧区间。账本 `source_refs` 保存上述映射，正文在 `effective_messages` 中留档。来源类型和已有的执行及派生关系随引用保留。文本交付为 `full_text` 或 `exact_range`。历史轮只有定位时，消息只记录 `reference_only`；请求其正文范围会明确拒绝。

准入和实际派发使用同一套授权、来源解析和有效消息重建。服务沿既有 C.2 路径验证固定前缀、直接及传递授权、历史快照与真实原件。存储版本或摘要不符、原件缺失或损坏时失败。容量以最终消息执行精确 Tokenizer 或部署容量契约检查，包括选择协议和溯源字段的开销。旧历史草稿与未核实内容仍保留原角色。后续轮需显式重选才能重新发送所选原文，其历史草稿与授权依赖仍按既有规则处理。历史 unknown、旧目标或待执行建议不随选择语句自动导入。

| 情况 | 结果 |
| --- | --- |
| 轮次不在授权前缀、引用号错误、越界或拆开 UTF-8 字符 | 400，追加事务回滚。 |
| 版本／摘要与历史记录不符、原件缺失或损坏 | 409，追加事务回滚。 |
| 授权撤销、传递依赖失效、成员代次或目标会话不匹配 | 403 或 404，受影响调用和账本按现有授权规则处理。 |
| 必要内容超出输入预算 | Invocation 为 `input_rejected`，报告 `budget_exceeded` 或配置的字节上限，未发送模型请求。 |

A07 沿用 `coreb_history_dependencies` 和现有账本，不另存可绕过授权的衍生快照，不加数据库迁移。A06 查询与 A05 `research-view-compact@1` 仍可按旧版本读取。含 A07 记录的会话应由支持该契约的服务写入。旧服务的派发校验会拒绝重建 A07 等待调用，旧版历史装配也不识别新记录的选择性复用语义。跨版本混跑或降级写入尚无验收。

## 与 B05.3 的共享接口

A07 使用操作级追加参数以及原有 Provider 消息与容量接口。B05.3 负责独立的通用接纳与人工复核展示。联合时保留 B 线的 Manifest 绑定、提示词版本和等待人工复核账本字段，同时保留 A06 handoff 路由与 A07 的选择校验。两线都从同一现有 Invocation 账本读取状态。
