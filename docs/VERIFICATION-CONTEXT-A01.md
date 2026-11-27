# A01 Context 生命周期与成本优化验收

以既有真实反馈切片为负载，在独立工作树 `outputs/AEGIS-Context-A01` 的 `dev/context-lifecycle-efficiency` 分支进行。基线为 `720412e303d6c402583bbec8f44e8fdba2bbde16`，工程提交为 `cdd59bdccbcd3990e2f52403a778346763b0115d`。所有历史成绩、源回执和正式准入记录沿用原档。验收在 WSL、PostgreSQL 18.6、固定 llama.cpp 构建及原 GGUF 上进行。

## 三轮回放

应用窗口为 4,096，扣除 700 输出 Token 和 64 安全余量后，可用输入为 3,332。原始组取实际归档消息，以同一模板和 Tokenizer 重数。工作组由真实 PostgreSQL 和应用重新装配并发给隔离的本地记录端；前两轮对端使用已归档回复，第三轮记录模拟的传输未知。

| 轮 | 原始／工作 Token | 原始／工作序列化消息字节 | 独立重复内容 Token | 原始／工作剩余输入 Token |
| --- | ---: | ---: | ---: | ---: |
| 1 | 736 / 736 | 3,465 / 3,465 | 0 | 2,596 / 2,596 |
| 2 | 2,060 / 2,060 | 7,992 / 7,992 | 0 | 1,272 / 1,272 |
| 3 | 4,343 / **3,295** | 14,971 / **11,996** | 889 → 0 | −1,011 / **37** |

第三轮减少 1,048 个实际部署输入 Token。已记录的两个重复消息共 2,016 UTF-8 字节，独立正文计数为 561+328；整段收益含角色边界、任务尾段和格式压紧，不能用独立正文计数推算。新执行的 stdout 显示名由系统单独生成；控制比较仅对齐这两个非语义显示名，得到 3,293，不改变实际出站的 3,295。初版仅压缩重复固定来源仍有一次真实装配测出 3,333，应用拒绝，故最终版本保留更长的可复原任务尾段。37 是本回放实测余量，应用对每次装配照常精确检查。

[原始与优化消息、逐轮计数和容量证据](verification/context-selector/a01-working-history/comparison.json) · [实库时间线及本地收件记录](verification/context-selector/a01-working-history/timeline.json)

## 原件、工作视图与容量路由

- 原始对话、原始 JSON 草稿、固定快照及现有 Invocation 账本仍为原件。C.2 的既有摘要和跨会话导入继续按原 pin 解释。新工作投影只启用于显式采用 `export-field-check` 的原始历史路径，包括未选择 C.2 摘要或额外导入的固定会话。工作视图的任务进度来自原问题，观察来自固定来源；Finding、Workflow、Execution 和 Evidence 继续提供权威状态。
- 精确匹配已解析来源的全部字段和正文，包括身份、版本、表示、角色、字节范围、摘要、输出执行、父项及复核元数据。只替换历史副本；当前引用和全文仍排在原有当前消息尾部。若相同正文来自另一版本、执行或角色，或当前有歧义编号，保留历史原文。该匹配只查看应用按项目、会话和原有权限装入的历史。
- `history_to_current_citations` 附于受影响历史轮的原问题，明确旧编号与当前轮的映射；此次是 1→1、2→2，当前 1–4 的四条完整来源全部送达本地记录端。历史任务中 544 字节与当前末尾逐字节一致的完整尾段共享显示；原有不同的控制进度保留，并可按 `same_suffix_as_current_question_bytes` 从未改动的当前任务复原。只有受影响轮的旧草稿被压紧 JSON 空白；字段、引用和字符串逐值相同，前一轮草稿保持原貌。
- `direct_full@1` 在回放中维持完整固定集，优化先于现有预算筛选。必须组合在 3,332 预算下实测 4,236 的负例返回 `input_rejected / budget_exceeded`，接收端为零。需要取舍时维持调用方显式使用现有版本化接口。以 4,096 窗口单独复核了 `context-selection@2` 的发布，并通过现有 G8 搜索、Selector 发布、容量拒绝及最终消费对照。Selector 发布的目标仍是 `document-review`，A01 的导出反馈继续使用固定快照直供。生产检索默认和冻结 G8 策略保留原值。
- 应用服务重启后，已有 Execution 复读结果不变。配对备份恢复验证了原会话、三份新回放 Invocation、C.2 摘要及四个 Blob 的可读性。外项目快照被拒绝（404）；降级成员后历史读取被拒绝（403）；恢复角色后旧快照（404）和旧历史（403）仍被拒绝。针对同正文不同版本／执行／角色及多重当前编号的单测均通过。
- 当前变更都在 Context 装配和回放测试，无公共 API 或数据库迁移。与 B 线的交接点是既有 `effective_messages` 和容量账本。Provider、Runtime 状态机、Execution 和 Evidence 写路径沿用基线。上一轮真实反馈与本轮本地模拟的第三轮都是 `unknown`；外部调用数为零。

[G8 与旧版生命周期回归](verification/context-selector/a01-working-history/selector-g8.json) · [Selector v2 发布与实际容量](verification/context-selector/a01-working-history/selector-v2.json)

## 缓存和成本

实测模板 Token 公共前缀，在第 1→2 轮原始与工作组均为 736，第 2→3 轮从原始组的 2,060 变为工作组的 1,038。只压紧受影响轮的旧草稿，保留了更早的原始前缀。被省略的历史跨度仍可能降低供应商可用前缀，实际命中由 Provider 回执验证。

重读封存的两次实跑批次共有 6 份带计量回执及 1 次未知。历史已知输入为 6,060，其中命中 0、写入 3,340、其余输入 2,720。输出计量 2,874，其中推理 1,209，余下 1,665 为回执中的非推理输出。未知使用量单列。优化后的云端命中、写入、费用和模型语义质量均待实际验证；本轮没有新增云端生成或费用实测。

给 B 线的计量接口需求是在既有 Invocation 尝试与请求 SHA 下保留供应商返回的原始字段，分别暴露输入总量及命中／写入／其余输入、输出总量及推理、缺失计量和 Provider 请求 ID，并标注单位与输出口径。Context 的精确本地统计和模板公共前缀继续独立记录。维护现有 Provider 的缓存机制，现有证据不足以把本地 Token 降幅直接换算成外部账单。

## 校验记录

已实测实库装配、4,096 容量准入、原始模型回执回放、固定身份及引用保持、授权负例、配对恢复与已有 Selector 集成。模型消化压缩后的别名、外部实际用量、扩大到其他 Profile 的质量仍待独立验证。原 31/36、历史模型成绩、Core-C/Core-D 准入与延期长稳保留原记录。

- `python3 integration/context_working_history_a01.py --server <llama-server> --model <固定 GGUF> --out <新目录>`
- `python3 integration/context_selection.py --server <llama-server> --model <固定 GGUF> --out <新文件>`
- 复用 `integration/feedback_contract_migration.py` 中的 `publish_v2_selector`，独立在 4,096 窗口对接 PostgreSQL 和隔离本地测试端。
- `go vet ./...`、`go test -race -count=1 ./...` 和 `sh integration/verify_v041.sh` 均通过。完整短回归退出码为 0，覆盖基础任务、研究数据、迁移恢复、本地执行、档案会话与公共接口。运行记录见 [完整短回归日志](verification/context-selector/a01-working-history/full-short.log)。

[证据 SHA-256](verification/context-selector/a01-working-history/SHA256SUMS)
