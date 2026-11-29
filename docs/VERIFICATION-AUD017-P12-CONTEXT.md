# AUD-017 P12 / AUD-016 §13 Context 独立复验

## 受测版本

| 用途 | 应用源码 |
| --- | --- |
| 写入历史及验证旧启动围栏 | 精确 v13 联合应用 `5acc83cfbbf1179c0716a77d5c10482cf9b43021` |
| 委托方给定的 v14 联合应用 | `69ceb595bf55393a99670b3d103b3d3633d983a1` |
| 定向跟进 | `1c870223da31b9fa125ae47f7bf63e83444d9515`，提交时获知的 B12 后继，包含持久身份不一致时的结算处理调整 |

A 线工作树分支为 `dev/a-aud017-p12`。受测应用从相应 Git 对象归档并以 `aegis_b12_fixture` 构建，二进制摘要随批次保存。唯一新增代码为独立集成驱动，业务源码由 B12 与 Track-C 维护。旧 S04 报告与原始结果独立保留。

## 结果矩阵

| 入口 | 实测行为 | 源码 / 证据 |
| --- | --- | --- |
| 旧服务退役、迁移及兼容 | v13 实际生成两条存量补读建议、一条普通已发布回复及一份历史摘要。停止旧服务、终止其数据库会话并禁止旧写入身份登录，迁移事务后历史对象保持一致。精确旧服务使用只读版本探针验证 v14 启动失败，退出码 1，未监听。v14 对旧普通 Invocation 和摘要读回完全一致。 | [迁移驱动](../integration/b12_aud017_p12_context.py) · `migration.json`、`old-v13-p12-fence.json` |
| 补读目录及存量追加 | 旧 `document-feedback` 和 `confirmed-ranges@1` 各自覆盖普通初始快照加签名目录、同原件普通与签名混合目录、权限错误、本次迁移前已存在的候选。12 次拒绝均无新投影、持久化记录或接收端请求。两种普通目录均完成补读，正确送达 259 字节固定正文。确认正文的二次冻结及后续 Manifest 绑定继续生效。 | [目录围栏](../internal/coreb/document_feedback.go#L108) · [确认范围](../internal/coreb/progressive_read.go#L117) · [Manifest 绑定](../internal/coreb/bindings.go#L43) · `feedback.json` |
| 正式发布 | 签名 HTTP 200 及有效结果产生 `succeeded / published`。私有账本可见合法正式草稿及回执，私有消息页和会话详情各有同一条 assistant。发布判定固定了该条消息的摘要。该签名来源随后撤回，已发布的私有历史仍可按原权限读回。 | [正式消息判定](../internal/server/core_b_ledger.go#L329) · `signed-published.json` |
| 仅收到回执及结算后未发布 | 请求到达确定性接收端后撤回签名来源，再释放响应。独立会话行锁令 T2 等待，验证 T1 的 HTTP 200 和 220 字节完整原始回执已提交。该时刻 `running`，无发布判定、正式草稿或 assistant。解除锁后为 `completed / not_published`，原因 `signed_reference_withdrawn`，结构 `valid`，回执保持字节一致。授权作者可读，项目 viewer 与项目外主体分别返回 404、403。 | [原回执范围](../internal/server/lifecycle_outputs.go#L116) · [结算](../internal/coreb/result_use_settle.go) · `signed-unpublished.json` |
| 历史及派生边界 | 已发布签名来源的追加和摘要均明确拒绝，摘要读回 404。未发布回执不能构成成功话轮，摘要也拒绝。普通 v13 摘要经 v14 显式授权导入并产生派生摘要，接收端消息与账本对齐。撤销普通授权后，grant、派生摘要和依赖该授权的私有回执范围均返回 403，原作者仍可读取原始摘要。 | [历史构建与事务内 memo](../internal/coreb/history.go#L215) · [授权解析](../internal/coreb/history_reuse.go#L108) · `ordinary-derived.json`、`signed-published.json`、`signed-unpublished.json` |
| 项目事件公开投影 | 私有 dispatch、receipt 及最终状态共六行，按持久事件 ID 与 viewer 的公开事件逐一对照。对象 ID 置零，回执动作归为 `coreb.invocation.receipt`。状态分别为 `succeeded`、`completed`，未公开签名来源、回执正文或私有原因。 | [事件脱敏](../internal/platform/access.go#L63) · `public-projection.json` |

两个 v14 提交均通过。每批使用独立 PostgreSQL 18.6、隔离 Blob 和本地 HTTP 确定性接收端，实际接收 11 个请求（v13 三个，v14 八个）。本地 Tokenizer 走原有容量路径，真实模型生成 0 次。S04 拒绝前后对照涵盖会话、消息、Invocation、反馈、快照、来源成员、快照绑定和审计。原始请求消息与私有 Invocation 账本逐条比对。额外离线复算了接收端请求摘要、签名原始回执摘要及 Ed25519 夹具签名。[离线复算结果](verification/b12/aud017-p12-context/independent-checks.log)

## 复验方式

```sh
go vet ./internal/coreb ./internal/contextmanager ./internal/server
go test -race -count=1 ./internal/coreb ./internal/contextmanager ./internal/server
go test -count=1 -tags aegis_b12_fixture ./internal/coreb ./internal/contextmanager ./internal/server
python3 integration/b12_aud017_p12_context.py --candidate-commit "$APP_SHA" \
  --server "$LLAMA_SERVER" --model "$QWEN_GGUF" --out "$P12_OUT"
```

Go 定向检查绑定 `69ceb595`。实库驱动从各自的精确版本重建被测应用。调用、结果及版本见 [归档目录](verification/b12/aud017-p12-context/) 和 [SHA-256 清单](verification/b12/aud017-p12-context/SHA256SUMS)。

## 源码审阅边界

`historyWalkFor` 和 `buildHistory` 中的复用对象随当前读取事务创建，既有 grant 解析和原始来源检查仍持有访问边界。签名结果的原始 Provider envelope 通过私有 Invocation 范围路由读取。普通 Artifact 的 `FixedOutputParents` 仍指向既有 Execution 派生产物，未发现绑定私有供应商回执为公用 Artifact 的新入口。上述缓存作用域及普通执行派生入口属于源码复核。P12 实测的是普通历史派生的撤权，以及签名发布无法通过现有历史路径派生。

Workflow v3/v4 仍在 [固定快照入口](../internal/workflow/context_runs.go#L43) 和 [v4 接纳入口](../internal/workflow/typed_analysis.go#L29) 明确拒绝签名来源，归 Track-C 的独立运行证据。本次未重复执行 Workflow、全套回执故障矩阵或 DB／Blob 配对恢复，P01–P04 及后续 Track-C/B12 证据保持原范围。本轮未启用正式签名读写、真实模型或新能力。
