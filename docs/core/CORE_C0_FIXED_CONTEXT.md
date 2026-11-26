# 固定来源会话接口 · Core-C.0

以下路径均位于 `/v1/projects/{project}` 下。客户端以当前身份访问；同一项目中其他成员也不能读取本人的私有准备记录、固定快照和会话。

| 记录 | 产生条件 | 可复核数据 |
|---|---|---|
| 检索候选 | 创建 semantic search | 评分、排序、选入或遗漏原因、查询策略和编码器 |
| 检索最后选集 | 读取查询回执中 `selected=true` 的项目 | 实际选入材料、版次、完整材料 SHA-256 与选入区间 |
| 固定来源快照 | 操作者明确挑选有序摘录并提交 | 搜索 ID、材料 ID、摘录字节、原文和摘录 SHA-256、版次、权限代次、整份快照摘要 |
| Effective Messages | 当前成员、会话清单和能力授权通过，首轮或追加请求被接纳 | 角色消息数组的 UTF-8 原文、输入摘要和本轮绑定。无模型回包也可以有该记录 |
| Model Invocation | 模型调用持久化 | 供应商、部署模型、调用状态、输入证据阶段 |
| 返回结果 | 当前授权下登记调用结果 | 有效结构化结果成为会话助手草稿；研究结论与人工验收使用各自的接口 |

## 固定摘录

先以 editor 查询 `POST /semantic-searches` 或读取本人历史回执。选择已选入材料及其区间内任一非空 UTF-8 子串，向 `POST /fixed-context-snapshots` 提交下面的结构。示例中的 ID、摘要及范围应替换为同一回执的实际值。

```json
{
  "search_id": 17,
  "sources": [
    {
      "material_id": 42,
      "sha256": "<完整材料的64位小写十六进制SHA-256>",
      "range_start": 16,
      "range_end": 58
    }
  ]
}
```

`sources` 为 1 至 16 个不重复的摘录。区间使用原始 UTF-8 的字节偏移，包含起点、排除终点。服务端校验完整正文、回执内容与范围、字符边界。输出含 `id`、`search_id`、`digest` 和有序 `sources`；数组顺序决定本轮引用编号。相同准备记录、顺序及区间重复提交时返回同一快照和 HTTP 201。编辑权限允许创建，当前成员至少具有查看权限才可读取本人的 `GET /fixed-context-snapshots/{id}`。

快照随当时的检索登记固定 family、edition、language、encoder 和 policy。后续重标保留原来的版次。重新加入项目会取得新的成员代次。旧 Core-A `context_snapshots`、语义检索回执和本接口的固定快照分别有自己的 ID 空间，调用者只向 `context_snapshot_id` 传入本接口返回的 ID。

## 首轮、追加与回读

```json
{
  "request_key": "calendar-turn-1",
  "manifest": {"id": 3, "version": 1},
  "message": "手册支持哪一种导出格式？",
  "context_snapshot_id": 23
}
```

向 `POST /conversations` 提交首轮；追加使用 `POST /conversations/{id}/messages`，传入 `request_key`、当前 `revision`、`content` 和本轮来源。旧客户端仍可单独提交 `refs`。每轮只能指定一种来源；同时指定有效快照和非空 refs、未选候选、重复摘录、切断字符或越界的范围均被拒绝。会话权限与 `model.invoke@1`、清单指定能力的授权分别检查。检索时的预算和会话的字节预算各自生效；有效输入超限时接纳失败，不会悄悄截去已固定摘录。

读取 `GET /invocations/{id}` 可拿到 `effective_messages_utf8`、`input_sha256`、结构化消息和来源引用。使用固定摘录时另附 `context_snapshot_id`、`context_snapshot_digest`。完整消息摘要包含系统提示、历史轮次、当前用户内容及出处；它与原文摘要、摘录摘要和来源快照摘要分别校验不同对象。

| input_evidence | 可作出的判断 |
|---|---|
| prepared | 有效输入已持久化，尚无派发审计 |
| dispatch_checkpoint | 本地已持久化派发动作。仅凭该字段无法确定对端收到请求、生成了什么内容 |
| response_recorded | 已记录成功、拒绝或无效输出等返回结果的分类，具体见调用 state。只有成功且结构有效的答复作为助手草稿保存 |

撤权、取消及重启可能留下已派发但结果未知的调用。恢复器只处理有确定未派发记录的重试，已处于 running 的遗留调用标记 unknown。调用结果不更新 Finding 或 Acceptance。[真实实收及配对恢复记录](../verification/core-c0/local-model.json) · [联合故障测试](../../integration/core_c0_joint.py)
