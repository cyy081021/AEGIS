# B05.1 · 结果契约可见性

| 项目 | 记录 |
| --- | --- |
| 冻结基线 | `5ea53f036e2f78ffec11f5b1be9e9dd8848c7991` |
| 工程提交 | `c15d1bb4098a1be695382204455dd2dba1149cfa` |
| 分支 | `dev/b05-1-result-visibility` |
| 改动对象 | 固定计数器的 `counter-comparison` 提示 Profile，显式选用 v2 或 v3 |

原 Sol 封存观察成绩继续是原始语义 3/3、正式接纳 1/3。正常计数题的动作标签仍与说明不一致。B04 两道首轮的 601／379 码点说明继续按旧契约拒收。本轮用原始回复回放验证约束及派发工程，模型回答质量没有新分数。[历史观察证据](VERIFICATION-B05-SOL-OBSERVATIONS.md) · [首轮审计](VERIFICATION-B05-SOL-AUDIT.md)

## 实际出站契约与根因

| 约束 | 冻结 Schema 与 Go 验证 | 旧实际出站消息 | B05.1 显式选用 |
| --- | --- | --- | --- |
| `judgment` | 只允许 `pending`、`observed_conformance`、`observed_nonconformance`、`insufficient` | 计数系统提示提到 `pending`，缺少完整枚举。导出 Profile 在正文中提到四个值。 | 计数 v2 列全四个字符串。 |
| `observations` | 数组最多六项。每项严格为 `text` 与 `source_indices` 对象。Go 再核对当前引用范围、唯一性及实际观察所需的引用。 | 计数列出字段名，未说明数组元素形状。导出提到两个元素字段，未完整描述对象形状。 | 计数 v3 在 v2 基础上单独增加对象形状和当前引文示例。 |
| 字段长度 | `hypothesis` 320、观察 `text` 420、`conditions/unresolved` 每条 260、`recommendation.rationale` 360，计 Unicode 码点。 | 两个归档 Profile 的有效请求均未呈现完整长度约束，首轮两份计数回复未收到 360 码点上限。 | v2、v3 保留原校验，本轮没有新增长度措辞。 |
| `action` | 计数允许 `inspect_structure`、`compare_reference`、`compare_boundary`、`request_evidence`、`finish`。选用固定动作才进入程序接纳，并继续单独检查权限。 | 任务消息列出固定操作，系统提示和任务收尾都强调补证或结束。未明确区分已能用固定动作取得的观察和真正需要另行补入的证据。 | 保留原动作措辞和语义。运行时 `request_evidence` 表示缺证终态，说明中的实验名称不参与接纳。 |

正式 Sol 引擎使用 `openai-chat-completions-json-object@1`。出站参数是 `response_format={"type":"json_object"}`，没有携带严格业务 Schema。平台持有的结果 Schema、已签章的 Profile 与实际到模型的消息是三个可独立核对的边界。本地严格 JSON Schema 路径仍由原 Provider 组装。真实失败回执均正常 `stop`，两条计数观察的结构拒收发生在接收后。提示可见性缺口可以从请求原文复核，其对模型行为的影响还要真实对照。

[原计数 Schema](../internal/agentruntime/counter_comparison_v1.schema.json) · [Go 校验](../internal/agentruntime/export_field_check.go#L104) · [Provider 出站](../internal/agentruntime/cloud.go#L174) · [动作接纳](../internal/exportcheck/advance.go#L257)

## 版本与兼容

在原 Manifest v2 创建请求中，仅计数结果 Profile 可指定 `"prompt_profile_version":2` 或 `3`。省略字段和显式 v1 等效。新提示用新的项目配置版本或独立配置发布，原 Manifest 始终按持久化的 `profile_ref.version` 重建并校验摘要。对同一不可变版本改用不同提示版本返回冲突。公开策略、结果 Schema ID/摘要、Provider 协议、授权、执行接纳与数据库保持原契约。此次不新增业务结果版本。

- **v1 → v2** 只增加一段枚举说明。
- **v2 → v3** 只增加一段观察对象说明。示例使用无任务答案的占位表述。
- 实际两道封存计数题均从 18,045 有效消息字节增至 18,178（v2）和 18,456（v3），皆低于 32,768。删去新增说明可逐字节恢复归档请求，其他消息及 Provider 参数保持一致。

[发布与版本重建](../internal/coreb/contract.go#L171) · [绑定](../internal/coreb/bindings.go#L62) · [实际回放请求](verification/b051-result-visibility/formal-replays.json) · [两题配对预检](verification/b051-result-visibility/paired-preflight.json)

## 定向回归

真实 `aegis serve`、隔离 PostgreSQL 和本地 TLS 回执夹具。夹具重放五份已归档模型结果，固定来源原文及引用顺序以隔离材料形式载入。夹具中的材料不登记为新实验或生产观察。新 Manifest、权限和请求账本通过实际服务链核验，模型生成次数为 0。

| 原始回复 | v1 重放 | v2／v3 重放 | 结果校验边界 |
| --- | --- | --- | --- |
| B04 正常首轮 | 拒收 | 均拒收 | 长度 601，原动作 `request_evidence` |
| B04 变体首轮 | 拒收 | 均拒收 | 长度 379，原动作 `request_evidence` |
| A04 计数正常观察 | 拒收 | 均拒收 | 正确读取对照的输入和输出。枚举越界及两个字符串观察保留，原动作 `request_evidence` |
| A04 计数反例观察 | 拒收 | 均拒收 | 正确识别反例。观察对象有效，判断枚举越界，原动作 `finish` |
| A04 导出观察 | 接纳 | 本次仅用原导出 Profile | 原约束、原出站和原接纳结果保持 |

13 次本地 TLS 回放均核对了实际请求体与 Invocation 账本摘要。跨结果 Profile 选用和未知版本被拒，同一请求键的 v1 重放等效，编辑者无发布权限，执行数为 0。原拒收仍拒收是校验回归的预期。Go vet、全量 race 与历史短回归见原始日志。

```bash
go vet ./...
go test -race -count=1 ./...
sh integration/verify_v041.sh
python3 integration/counter_prompt_b051.py --out /tmp/b051-formal-replays.json
```

[服务回放日志](verification/b051-result-visibility/formal-replays.log) · [历史短回归](verification/b051-result-visibility/short.log) · [证据校验清单](verification/b051-result-visibility/SHA256SUMS)

## 真实配对与准入

本机已配置的 `OPENAI_API_KEY` 仍与历史 `401 invalid_api_key` 的凭据掩码一致。未发现当前可用的安全配置。此次云端请求、生成和成本用量均为 0，聊天中明文凭据未用于本轮。

已预检的下一对照只使用此前拒收的两道计数观察。固定 Sol High、生成上限 700、协议、全部材料及出站消息顺序。各题先一次 v2，与已有 v1 结果分别比较判断枚举、观察对象、长度、行动、观察理解和接纳。v3 作为独立的第二对照，每题至多一次，比较其与 v2 间的结构差异。最多四次生成，不执行任何建议，不重写失败，缺失使用量保留为未知。

工程入口、版本兼容和容量满足受控封存复测条件。真实模型配对及第二任务正式反馈闭环尚无新通过证据。在现有合成任务和人工控制范围进入正式验证，仍需有效凭据和真实配对结果。B04 首轮长度提示及动作标签的对照继续独立安排。生产默认、Core-C 和 Core-D 准入结论照旧。
