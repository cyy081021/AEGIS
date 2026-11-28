# A09 普通文档渐进读取

A09 扩展现有 v2 `document-feedback`，采用相同 Provider、固定来源、接纳事务和 Invocation 账本。会话创建显式提交 `document_feedback.mode="confirmed-ranges@1"`，并提供项目内已授权的 `catalog_snapshot_id`。初始固定快照可包含已经提供的有限摘录，也可按 v2 文档契约为空。旧反馈模式、Manifest 结果 Schema 和生产默认沿用历史语义。

## 目录与逐步交付

许可目录由已有固定快照提供，最多 16 项。可读项是有版本、摘要、UTF-8 区间的固定文本，每个目录范围最多 8,192 字节。元数据项是定位。目录字段含 `body_availability`、固定身份与原件长度，`covered_ranges` 列出当轮输入计划中的已有范围。只有已经选入当前固定快照的正文进入该轮引用。

| 字段或状态 | 含义 |
| --- | --- |
| `body_availability=locator_only` | 有固定原件定位，目录没有可确认的正文范围。 |
| `body_availability=bounded_range` | 目录允许在该固定范围内确认正文。 |
| `delivery=none` | 当前输入未选入正文。 |
| `delivery=partial` | 当前固定快照只包含目录范围的部分正文。 |
| `delivery=complete` | 当前固定快照覆盖已明确允许的整个目录范围。原件可能还有区间在目录之外。 |

模型继续返回 `{"action":"read","handles":["h1"]}` 作为只读提议。工作台可从授权的 Invocation 读取该回执，并从同轮有效消息获取候选句柄、身份、已覆盖区间和剩余预算。列目录与检索标题只产生元数据。正文读取须由会话所有者显式确认。

## 确认接口

沿用 `POST /v1/projects/{project}/conversations/{conversation}/document-feedback/advance`。

```json
{
  "request_key": "confirm-1",
  "revision": 3,
  "confirm_read": {
    "proposal_invocation_id": 12,
    "ranges": [
      {
        "handle": "h1",
        "version": 1,
        "original_sha256": "10f6281fa2980f4c5af143258b7a254752efa39cf014d1a8460b033526304f092",
        "start": 0,
        "end": 16
      }
    ]
  }
}
```

追加事务根据上一条成功 Invocation 和当前会话修订检查提议，确认内容纳入幂等指纹。调用方可确认提议的部分句柄，每个句柄确认一个半开字节范围。服务从批准目录解析对象身份。过期提议、错误版本或摘要、越界、拆开 UTF-8、仅定位、未提出的句柄或与现有范围交叠均拒绝。读前重验成员代次、Model 和 Capability 授权。已认证的缺失原件或内容损坏分别返回 409 `feedback_original_missing`、`feedback_source_integrity`。

成功接纳记录 `tool_result.confirmed_ranges`，包括原句柄、当前引用编号、固定身份、最终范围与片段摘要。`content_state=prepared` 标明已装配。实际收到的正文以 Provider 接收证据及对应 Invocation 的请求记录为准。工作台对 `input_rejected`、`revoked`、`unknown` 分别展示状态。确认做不到的目录项保留原先定位或缺口。

新模式复用 A05 精确来源映射。历史中已经作为当前固定正文送达的同一来源只用历史引用指向当前编号。原始对话消息和每次 Invocation 有效账本保留全量。旧证据的独立身份、不同版本和非同一范围继续区分。当前分支保留旧 C.2 摘要和 A06–A08 独立读取契约，短渐进会话采用精确别名。该模式的确认请求不接受旧 C.2 摘要参数。

## 容量与上线边界

| 情况 | 程序处理 |
| --- | --- |
| 必要固定范围可装入 | 沿现有直供路径装入并计量最终有效消息，记录实际版本、范围、引用。 |
| 需选择部分资料 | 使用现有可选项规则，或由用户选择经确认的目录子范围。已确认范围均为必要输入。 |
| 需进一步读取 | 由模型提交可核查的补读提议，保持未覆盖状态，等待用户选择。目录命中不能证明资料充分。 |
| 必要信息本身超限 | 保留准备记录，以 `input_rejected / budget_exceeded` 或现有部署字节上限拒绝，Provider 不收到该次请求。 |

沿用反馈的 120 秒、最多 3 次模型调用、4 次有界读或检索、总 12,096 Token 及部署上限。迟到或重复请求沿现有事务和恢复规则处理。旧写进程把新模式识别为冻结的单轮反馈，不能隐式推进。A09 从第一条应用生成消息解析版本化模式，保留原数据库约束，未新增迁移。

B06 使用同一固定来源、Invocation 与容量结构。本轮提供工作台接入契约，通过现有接口完成提议与确认核对。专用确认面板、A08 历史目录在新反馈中的自动串接、供应商真实质量及跨范围工作负载仍需独立验证。服务在固定原件校验中可能扫描整件，物理读取量和送达片段字节分别计量。
