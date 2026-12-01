# 问题账本如何追溯到当轮证据

在同一项目中，问题及其检查现在能追溯到具体 Invocation 当时收到的观察正文。回放所需的对象、版本、两个摘要和字节范围由服务根据已派发请求解析。模型仅提供当轮引用位置。Harness 工作树为 `harness/continuation`，开始时 HEAD 为 `59ab37e030e9fe86c48d9e55e317380ae8f11622`，账本设计和部分实现尚在工作树中。

## 实际走过的链路

| 位置 | 职责 |
| --- | --- |
| `internal/coreb/delivered_sources.go` | 在调用方事务内核对项目、原会话持有者及当前成员代次，限定成功 Invocation 和其绑定快照。复用既有历史依赖、固定来源和消息重建校验，核对实际消息摘要、账本来源表与发送正文。 |
| `internal/exportcheck/question_evidence.go` | 将当轮位置对应到已提交观察和同一运行的输出制品。分别核验观察正文和父制品摘要。绑定失败时，问题和检查均不能凭显示标签入账。 |
| `internal/question/evidence.go`、`proposal.go`、`question.go`、`restore.go` | 保存来源种类、ID、版本、项目、运行、快照、Invocation、起点、长度、原件及片段 SHA-256。新检查须来自同项目、同运行、同快照，可由后续独立 Invocation 报告。已绑定记录恢复时缺失引用会显式报错。 |
| `internal/exportcheck/question_store.go` | 原因、证据及其所属事件在同一账本事务落库。保留重复写保护和原提问出处，更新已记录的检查须有对应的新审计事件。 |

既有 v1 结果 Schema 中 `raised_by` 与 `evidence` 的类型为字符串。例如本次提问提交 `"2"`，读取当轮有效消息中的 `citation_index: 2`。旧写法 `"obs:3"` 也须在同一份实际交付清单里唯一匹配。`observations[].id` 和其已有 `digest` 保留显示用途，该摘要属于父输出。序号的权威出处是实际交付的来源记录。签名发布和跨会话材料不在本次受测范围。

## 真实服务与逐字节核对

用既有普通 JSON 导出程序运行一次，Go 服务、PostgreSQL 和本地确定性 HTTPS 接收端均实际工作。该次运行调用外部生成模型 0 次。以下数据来自[最终运行原件](../verification/question-context-evidence/run-010/result.json)，上一版的[独立运行](../verification/question-context-evidence/run-009/result.json)也能用同一离线校验器复算。

| 环节 | 结果 |
| --- | --- |
| 提问 | Invocation 2、快照 2，当轮引用 `#2` 解析为观察 3 的 v1，字节区间 `[0,73)`。 |
| 检查 | Invocation 3 使用兼容标签 `obs:3`，独立核对到同一快照及同一段观察；两次调用各自保留。 |
| 观察正文 | `Exporter process state: succeeded; process exit code: 0; stdout bytes: 62`。这段 73 字节文本可支持退出码与长度两项。 |
| 原始输出 | stdout 为 62 字节。观察 SHA-256 为 `88c3e5475339cc895bbe5df9ab176c275c2759cd0e23917da45b3b1cb99c0c34`，stdout SHA-256 为 `8e208be35de9470b9fdb594af6301950894916b90cb5a3b2abe6bd54f1c76739`。字段值须另查该输出的实际字节。 |
| 拒绝与撤权 | 不存在的观察引用被拒，库中仍只有原问题和一次执行。在临时测试库事务中撤回成员资格后，原编辑者通过原私有 Invocation HTTP 接口重读得到 403。当前服务没有公开的删除成员路由。 |
| 恢复与复算 | 重启后问题、检查和引用事件一致。离线复算对错对象、错摘要、正文变化、跨快照和错序号五份诊断副本逐一拒收。[逐项结果](../verification/question-context-evidence/offline-check.json) |

最终回执 SHA-256 为 `4748737b879ae8890c0f3d4b6d2e1d7891a71e9686eabd4faab7693ec0bc96f1`。该回执验证的是来源及交付链。模型对材料的语义判断另行评测。

## 存储兼容与复核边界

保留原迁移 016，追加 `017_question_evidence.sql`。真实 PostgreSQL 测试在原 v16 DDL 上写入历史问题及事件，故意让 v17 第二条 DDL 失败，验证第一条 DDL 及版本号均回滚。消除冲突后重复升级并重启，逐行核对旧数据和空引用。另一项实库测试覆盖重复写入和陈旧快照重存。旧标签可查阅，无法还原的旧证据保留为 SQL NULL。历史问题摘要用可选的 `legacy_label_only` 和 `label_only_checks` 标注这类记录，仍显示原有结论，仍然待做的检查另列为 `pending_checks`。

已绑定的新问题，所有必需检查有证据且支持才可记为 `answered`；具备有效反驳证据才可记为 `refuted`。该状态只属于问题账本。独立的复核草稿入口仍有待工作台接入：草稿应逐项显示问题与适用条件、检查结果、固定引用范围，以及尚未解决的问题；具名人员依既有流程决定 Finding 和目标验收。

## 复验命令

在仓库根目录，使用仓库支持的 Go、PostgreSQL 和 Python 环境。最后一条服务复验命令要求一个尚不存在的输出目录。

```sh
go vet ./...
go test -race -count=1 ./internal/question ./internal/exportcheck ./internal/coreb ./internal/bootstrap
go test ./... -run '^$'
python3 integration/question_ledger_schema.py -v
python3 integration/question_ledger_roundtrip.py -v
python3 integration/verify_question_context_evidence.py docs/verification/question-context-evidence/run-010/result.json
python3 integration/question_context_evidence.py --out /tmp/aegis-ledger-verification-new
```

此次改动复用当前 Context、Invocation、材料与账本存储。已有运行循环负责调度；共享工作树中的调度状态切换和其他任务的修改由各自开发线维护。
