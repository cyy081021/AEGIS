# B12 一次回传 · AUD-009 兼容围栏候选

**部署级方案可提交独立架构复审。** 正式 V04 仍未通过，V05 的实际签名 `accepted` 恢复待验。正式写路径关闭。

- 工作树 `outputs/AEGIS-B12-Signed-Reference`，分支 `dev/b12-signed-reference`。共同验收基点 `d7c7727b7449bb8e860c7133ea5a8710d6bc7340` 及联合工程 `ca63e4a6259eb72845ecab2997ee82ad95c283c3` 可读。共同基点为本分支祖先。
- 本轮集成 Track-C 的 Workflow 拒绝与书面回执。本地受测源码为 `5760d8c411c67dbadd230269cd5c1509e5e46747`。精确旧程序由共同基点源码在隔离环境构建，二进制 SHA-256 为 `f10ebae9e4b46756ba877cbf0c3aa3ea41ebf0d6a6505011f45c0d66201ea2a6`。
- 生产迁移序列保持 Schema v12。SQL 版本候选仅作用于一次性测试库。出站只到本机确定性接收端，真实生成及付费调用均为零。

## 实验结果

| 证据 | 结论 | 口径 |
| --- | --- | --- |
| [原 V04 Registry-only](verification/b12/aud008-auth/v04-registry-only.json) | **未通过。** 旧程序监听，Registry GET 返回 500 `internal_error` | 无待恢复签名调用，未采集实际发送次数。原失败原样保留 |
| [独立授权](verification/b12/aud008-auth/authorization.json) | 现有角色、分析和模型能力没有自动取得签名消费授权。显式授予、撤销和重授代次依次为 1、2、3 | 隔离工程的独立 Registry。尚未证明授权贯穿实际签名 Invocation |
| [接收端正例](verification/b12/aud009-v04-02/receiver-positive-control.json) | 同一个旧二进制的普通分析成功，本机接收端实收 **1** | 确定性回执用于接收端计数对照 |
| [热旧写者反例](verification/b12/aud009-v04-02/live-old-writer-control.json) | 仅把测试库版本推进至 13 后，已运行的旧实例仍 HTTP **201**，材料和审计各新增 **1** | 有意绕过离线升级检查来验证运行期缺口 |
| [旧角色停写](verification/b12/aud009-v04-02/old-writer-role-fence.json) | 禁止专用旧登录并清理存量会话后，旧进程尚存活。会话 **2→0**，写入返回 HTTP **500**，业务和接收端新增均为 **0** | 证明数据库侧保护。待恢复项为普通 `accepted`，派发被试验锁保持。没有覆盖已跨过 HTTP 派发检查点的旧调用 |
| [旧冷启动](verification/b12/aud009-v04-02/cold-legacy-start.json) | 可连接身份启动精确旧程序，因 `unsupported AEGIS schema version 13 (want 12)` 退出 1。未监听，源码顺序显示未进入恢复或 Scheduler，普通 `accepted` 原样，业务与接收端增量均为 **0** | 临时版本标记的启动保护。未包含签名待恢复项、正式 v13 二进制或已批准迁移 |
| [版本标记事务失败](verification/b12/aud009-v04-02/marker-transaction-failure.json) | 注入 SQL 除零错误后版本仍是 12，业务计数一致 | 只证明探针事务保护。正式迁移失败及配对恢复另行验收 |
| [Workflow 接缝](verification/b12/aud009-workflow/workflow-signed.json) | 真签名固定绑定在 v3 和 v4 均 HTTP **400** `workflow_signed_reference_unsupported`，未越权披露原因，工作流相关表及接收端零新增。同一 Artifact 普通绑定 v3、v4 均运行到成功，v4 有一份确定性 Provider 账本 | 用已合入的工程源码、真实 PostgreSQL v12 和独立 Blob 复跑；模型质量及直接签名 Invocation 另验 |

首次探针成功取得普通实收及热旧写者反例，但在验证待恢复记录时把会话的 `open` 当作 Invocation 状态，脚本断言失败。复测改为调用实际 Invocation 账本读取 `accepted`，失败试跑一并封存。[首次运行](verification/b12/aud009-v04-01/run.log) · [复测日志](verification/b12/aud009-v04-02/run.log)

在封存的受测源码上执行 `go vet ./...` 与 `go test -count=1 ./...` 均通过。[日志](verification/b12/aud009-workflow/go.log)

## 运行命令

在 WSL Ubuntu 使用 Go 1.26 与 PostgreSQL 18，独立数据库、Blob、临时身份及回环 HTTP。模型文件只用于本机容量端点，生成请求由确定性接收端响应。复现时为不同试验提供新的 `--out`。

```bash
export PATH=/usr/lib/go-1.26/bin:$PATH PGBIN=/usr/lib/postgresql/18/bin
python3 integration/b12_deployment_fence.py \
  --server ../../work/v040-inference/runtime/llama-b12681/llama-server \
  --model ../../work/v040-inference/qwen2.5-0.5b-instruct-q4_k_m.gguf \
  --out /path/to/new-v04-evidence
python3 integration/track_c03_signed_workflow.py \
  --server /path/to/llama-server --model /path/to/test-model.gguf \
  --out /path/to/new-workflow-evidence
go vet ./...
go test -count=1 ./...
(cd docs/verification/b12 && sha256sum -c SHA256SUMS)
```

## 回传条款

| 项 | 当前结论 |
| --- | --- |
| 正式 Schema v13 | 可提交独立复审。实际工程需另获批准，继续验证旧进程退场、旧入口和出站隔离、真实历史升级、故障保护、DB／Blob 独立恢复 |
| V05、F01–F07 | 候选针脚及独立试验设计已经明确。实际新签名 `accepted` 的旧版零发送、新版复核恢复、普通 wire 一致性仍待工程验收 |
| CR04–CR06 | Track-C 已确认回执和结果资格的独立语义。实际在途回执、密钥等待过期和事务竞争尚未验收 |
| A 线 | 已取得固定来源契约书面复核。最终实现的 Context、历史装配和 DB／Blob 证据尚待 |
| Track-C | 已合入 Workflow 拒绝和双层专项回执，并以独立库复跑定向测试。实际部署和直接签名 Invocation 仍按独立项追踪 |
| 受控写路径 | 留在隔离构建。生产默认关闭，未申请启用 |

[部署级专项与 F01–F07 回应](core/B12_AUD009_DEPLOYMENT_FENCE.md) · [Track-C 专项回执](core/TRACK_C03_AUD009_DUAL_FENCE.md) · [原始证据 SHA-256 清单](verification/b12/SHA256SUMS)
