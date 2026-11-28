# AUD-016 S04 · A 线补读目录专项

共同基线为 `02f3e15c469255c0918770f6771373a362e93ef4`。本地分支 `dev/a-aud016-feedback-catalog` 的受测工程为 `a37dc77f77f4ad5bda7f759c9d33d9edc4474005`。A 线改动限定于 `internal/coreb/document_feedback.go`、专项驱动和证据。B12 保持 HTTP、签名资格与迁移协调，Track-C 保持 Runtime 和结果使用契约责任。此工作树与 B12 工作树分离。

`loadFeedbackCatalog` 先调用既有 `LoadFixed`。对加载成功且具有合法来源的目录，在 `feedbackItems` 或候选投影之前使用既有 `HasSignedReferences`，拒绝含签名绑定的目录。允许访问目录的主体获得统一 409 `feedback_signed_reference_unsupported`。不可访问者继续收到原权限错误。旧反馈和 `confirmed-ranges@1` 在创建和追加时共用该入口。

确认正文路径仍逐项检查范围并二次冻结，随后执行既有 `bindTurn` 和 Manifest 匹配。此次差异局限于目录消费入口，普通 Artifact 的固定身份、历史读取及上下文围栏继续沿用。`FixedSourceV2`、正式签名开关、发布判定及持久化由 B12 协调。

## 实测方法

在 WSL 的独立 PostgreSQL 18.6 测试实例（AEGIS Schema v13）、Blob 目录和确定性接收端运行。签名对象使用既有封存的 Quartz 普通文档。驱动保留该次实际签名导入声明、公钥、服务端验签回执和原件。前版和修复版都以 `aegis_b12_fixture` 构建，各自二进制摘要与源提交随证据保存。先由前版登记存量候选并封存历史账本，停止前版后在同一测试数据库上启动修复版。候选复现使用合成资料和本机确定性响应。

```sh
go vet ./internal/coreb ./internal/contextmanager ./internal/server
go test -race -count=1 ./internal/coreb ./internal/contextmanager ./internal/server
go test -count=1 -tags aegis_b12_fixture ./internal/coreb ./internal/contextmanager ./internal/server
python3 integration/b12_aud016_feedback_catalog.py --server "$LLAMA_SERVER" \
  --model "$QWEN_GGUF" --out "$AUD016_S04_OUT"
```

本地 Tokenizer 执行既有容量检查，全部请求均由确定性接收端响应。`go vet`、三个受影响包的 `-race` 和带夹具标签测试、真实 PostgreSQL 七组验收均通过。真实模型生成及新增 T1／T2 记录均为 0。运行及编译记录见 [run.log](verification/b12/aud016-s04/run.log)、[go.log](verification/b12/aud016-s04/go.log) 和 [source.json](verification/b12/aud016-s04/source.json)。

## 七组结果

| 验收项 | 结果与依据 |
| --- | --- |
| 普通初始快照及含签名来源的目录 | 两种模式均在 `loadFeedbackCatalog` 返回 `409 feedback_signed_reference_unsupported`，未产生候选投影。 |
| 旧 `document-feedback` | 新建及存量候选追加均被拒绝。合法普通目录仍能从建议读取推进到完成。 |
| `confirmed-ranges@1` | 新建及存量确认追加均被拒绝。普通范围确认保留固定版本、摘要、范围和当前引用。 |
| 普通与签名同原件 | Artifact 版本、范围与正文相同，目录摘要不同且签名身份独立。含两者的目录在两种模式下均拒绝。 |
| 权限保密 | 同项目非所有者读取两类私有目录都返回相同的 404。项目外主体返回 403。响应均省略签名信息及具体拒绝原因。 |
| 存量候选 | 前版实际生成两条补读建议。旧路径保留目录元数据，确认范围路径含签名引用元数据。两次前版有效消息均只交付普通引导正文。修复版的两次追加均拒绝，历史会话和原 Invocation 账本逐对象相等。 |
| 普通回归 | 两种模式各完成两次确定性请求，补读实际送达的 259 字节与固定快照及普通 Artifact 原件相符。普通和签名固定快照仍可按原授权独立读取。 |

12 次拒绝共计 6 个 409、4 个 404 和 2 个 403。各次拒绝前后对照了会话、消息、Invocation、反馈、快照、来源成员、快照绑定和审计总量，均无增量，接收端收到 0 个拒绝请求。正常对照共收到 6 次请求，其中 2 次由前版生成存量建议，4 次用于修复版普通补读。独立复算确认 6 个请求正文哈希及其 `messages` 与私有账本一致。Ed25519 签名、公钥、原件 SHA-256 和签名声明中的 259 字节长度独立复核通过。前版证据确认了隔离夹具中的元数据投影，实际请求中的正文限于普通引导材料。没有正式服务泄露证据。逐项结果及原始数据见 [checks.json](verification/b12/aud016-s04/checks.json)、[六次接收记录](verification/b12/aud016-s04/receiver.json)、[目录快照](verification/b12/aud016-s04/catalogs.json)、[签名信封](verification/b12/aud016-s04/signed-envelope.json) 和 [摘要清单](verification/b12/aud016-s04/SHA256SUMS)。

## §13 联合复验

本回执覆盖 A 线 S04 对目录加载、历史追加、确认范围和普通读取的独立复核。最终联合工程提交形成后，须复验实际发布判定与历史摘要、反馈消费的交叉入口，并检查普通对照和拒绝时的私有／公共记录。当前证据绑定 `a37dc77`，联合版本的 §13 回执仍待最终共同提交。
