# AEGIS B12 · AUD-011／AUD-012 隔离验收

本轮交付 Schema v13 隔离迁移、旧写者保护、签名资料的独立授权和调用级兼容验证。生产仍为 v12，正式签名消费保持关闭。真实模型生成、付费调用均为零。正式 V04 及启用均需独立复审。

## 基线与工程

- 原共同基点 `d7c7727b7449bb8e860c7133ea5a8710d6bc7340`，精确旧程序由此构建。前轮归档为 `682a5cd7e49fe7ccdba23493ca67469d5f2a3e20`，此前 Workflow 联合受测为 `5760d8c411c67dbadd230269cd5c1509e5e46747`。
- 迁移由 `5b6d208fd7a0571b2ddaa942c09a99e8bf7870e7` 注册。`7adc016cad14a34ea0428e10af4f6b588777e997` 修正实测发现的 Core-B 兼容检查上限。迁移使用现有离线连接和事务检查。升级保留普通来源、历史 Invocation、签名发布及 Blob。
- 签名隔离工程为 `67ed0b87391be1451c77c0559b3a51e753451844`，固定来源末端校验与扩展回归为 `5acc83c`。Track-C 六态驱动及状态专项送审由 `87b44c59137a3b89591a4eef76ef9577f61e1126` 交接，本地合入 `bd38b8e422a8859079bd889d7691fd7b496601c4`。
- Track-C 独立验收为 `4aff5a375e1a468d209ccff5a19342b58b000f9b`，18/18 份当前原件可独立复算。B12 合入六态及配对对账工程，另在同一组受测二进制上核对 v1–v4 历史。
- 只使用评审批准的非执行型普通参考资料。默认构建不接受签名来源；`aegis_b12_fixture` 只为独立工程试验打开。普通来源无签名附加授权。

[迁移及保全操作说明](MIGRATIONS.md) · [Track-C 联合回执与结果专项提案](core/TRACK_C_AUD012_RUNTIME_RESULT_REVIEW.md)

## 停写、实际迁移与在途调用

| 条款 | 本轮隔离证据与适用范围 |
| --- | --- |
| D01／R01 | 旧 HTTP 进程停止且监听关闭。实际启动过 Scheduler 和恢复 worker 的六态试验验证中断后无额外领取或恢复请求。普通迁移夹具单独禁用旧数据库身份、清除连接、验证存活旧程序写入失败，以及同一旧身份重试登录失败。旧角色与新版单写者使用不同的非超级用户。只读／断网命名空间分别验证 Blob 写入拒绝和接收端零新增；命名空间试验只针对隔离候选。正式服务管理器策略和正式 Blob 账户 ACL 未实测。 |
| D02／R02 | 六态实测保留实际接收、结果未提交及 unknown 的差异，见下文。 |
| D03／R03 | 由精确旧程序写入有历史数据及文件 Blob 的 v12 库，实际执行注册的 v13 迁移。在版本更新上注入故障，检查 v12 版本、前序约束、旧表行摘要和 Blob 原样。排除故障后迁移成功并可幂等执行，精确旧二进制因版本不符退出。新版独立写者读写后，使用配对工具分别恢复原 v12 和带新数据的 v13，验证原件和新增正文。 |
| D04／R04 | 迁移失败原地回滚。成功升级后的回退使用独立 v12 配对副本。v13 已有的新业务由 v13 包保全。涉及已出站的同一 Invocation 执行两库复读及对账，两个回退副本均未运行 Runtime。 |
| V04 | 旧版实际 Schema 拒绝、角色与资源隔离、真实迁移故障、在途处理、历史兼容和配对恢复证据已备齐，提交独立复审。原 Registry-only 失败保留。正式服务管理器、账户隔离和正式部署尚未验收。 |

最终迁移夹具以 `fa5f1c9f2f3cf512efbba0fe957170e39069aa2e` 为候选。使用精确旧 v12 API 登记签名发布和同一原件的普通固定来源，保留真实签名、正文、版本和摘要。实际升级后的新版读回、v12 配对独立恢复与 v13 配对独立恢复三次逐项相等。旧版先前拒绝缺少声明头的试验材料，其 HTTP 400 回执一并封存。最终使用既有封存参考资料。

[旧进程与资源隔离](verification/b12/aud012-cutover-13/d01-old-writer-retirement.json) · [实际迁移注入回滚](verification/b12/aud012-cutover-13/d03-migration-fault-rollback.json) · [DB／Blob 配对及旧签名发布读回](verification/b12/aud012-cutover-13/d03-d04-paired-upgrade-and-rollback.json)

Track-C 使用精确旧二进制、实际 v12 数据和 v13 迁移运行了六种情况。独立 Provider 接收端累计实收 4 次，传输中继共接收 5 次，其中一次没有最终送达的确认。接纳未派发项由新版校验后实收一次。已登记派发但送达不明、实际已送达待回执、已取得回执但结果事务未提交三条分别保留证据，重启后为 `unknown`，无重派。原已提交 v4 Workflow 的 Attempt、Checkpoint、结果、私有来源接口及 Invocation 账本保持一致。切换过程中的启动配置故障未产生新发送或账本变化。

B12 在相同新旧二进制上补充了 v1、v2、v3 历史 Workflow。原 v12 服务经合法 API 建立定义与运行，分别覆盖具名门禁等待、固定 Artifact 输入和授权确认。真实迁移后，三版定义、运行和步骤响应逐项相同。v4 继续用 Track-C 的合法已提交结果、试次、检查点及真实调用历史核对。[v1–v4 联合对照](verification/b12/aud012-runtime-history/runtime-cutover.json)

实际 v13 派发后执行 D04 对账。两次分别恢复 v12 升级前和 v13 升级后配对包，都保留历史账本。相同的 Invocation 2 在旧副本仍为 `accepted`，在新副本已派发并有回执。两个恢复副本均未启动 Runtime，附加接收为零。故障回退前须保留 v13 原历史并先对账，禁止从旧副本直接重放这一项。

首轮真实迁移撞到 Core-B 旧上限，保留失败原件。用该失败二进制重跑对照，实证 Schema 回到 12、账本保持。后续修正同时覆盖 Core-B 安装和检查两处入口。

[六态及升级后两份恢复对账](verification/b12/aud012-runtime-final/runtime-cutover.json) · [首轮实际迁移失败](verification/b12/aud012-runtime-first/runtime-cutover.json) · [原二进制故障对照](verification/b12/aud012-runtime-fault-control/runtime-cutover.json)

## 签名调用与兼容证据

| 要求 | 证据与结论 |
| --- | --- |
| R05、F01、F07 | 本地标记使用既有 Manifest 持久化字段及旧预检拒绝分支。相同内容、同一问题下普通绑定与签名绑定的实际 HTTP 请求逐字节相同，Provider Endpoint、生成参数和结果 Schema 保持。普通 JSON 省略新增字段，固定来源摘要和幂等标识稳定。 |
| R06、R07、F02–F04、V05 | 两个独立库中均由正式 API 写入真实签名固定来源和 `accepted`。当前有效消息、输入摘要、固定来源摘要、来源账本一致。v12 调用级专用构建只从迁移清单省略 013，以便实测精确旧 worker 内部拒绝；没有改变调用运行代码，没有把 v13 降为 v12。旧程序进入恢复，终态为 `input_rejected`，原因 `unsupported_result_contract`，没有出站检查点或实收。独立 v13 调用由新版恢复并正常实收一次。旧拒绝历史未重置。 |
| CR03、F05、F06 | 保存主体、项目、成员代次、原分析能力与代次、`model.invoke@1` 代次及独立 `skill.reference.model-use@1` 代次。持有原两项 grant 时未自动获得签名使用权；撤销、重授后原代次 1 入参被拒，零实收，新代次 3 的独立调用正常完成。 |
| CR04–CR06 | 分别记录接纳、持久派发检查点、接收端实收、回执和结果。以真实 PostgreSQL 审计锁使接纳和恢复派发都跨过密钥有效期。接纳事务回滚，派发明确拒绝，两组均零实收。派发前撤回签名发布也使恢复拒绝且零实收，原 Artifact 普通分析成功，历史发布仍可审阅。派发前授权和固定来源核查与检查点同事务，事务提交后才发 HTTP，不跨请求持有签名发布或授权行锁。派发后签名信任变化的结果使用待专项。 |
| V08 | 真实签名记录、已完成调用与另一个中断后的 `unknown` 随 v13 DB／Blob 配对备份恢复，在独立库及目录复读完整账本、固定来源与结果。恢复无附加请求，已取得回执与 `unknown` 分别保留。 |
| A 线组合 | 正常 Artifact 与签名固定身份分别比较，`artifact / explicit / original_excerpt` 限定延续。合法主体可核查私有调用账本，签名历史摘要及再装配明确拒绝。普通业务继续通过。v3／v4 本轮实库回归均明确拒绝签名绑定，公开负例无额外业务写入或网络请求。最终证据已转协调侧，由原 A 线专项复核。 |

上述签名调用全部使用独立本机确定性接收端。真签名、实际字节和持久化是工程证据，模型语义及 A／B／C 质量尚未验收。原 Registry-only V04 失败仍保留。[AUD-009 原失败](verification/b12/aud008-auth/v04-registry-only.json)

[隔离调用级旧版拒绝](verification/b12/aud012-signed-03/v12/legacy-recovery.json) · [新旧两次接纳比对](verification/b12/aud012-signed-03/matched-controls.json) · [v13 恢复和实收](verification/b12/aud012-signed-03/v13/new-recovery.json) · [签名 v13 配对恢复](verification/b12/aud012-signed-03/v13/paired-restore.json) · [实际接收端记录](verification/b12/aud012-signed-03/receipts.json)

## 结果使用契约边界

与 Track-C 审查了原始回执获得与持久化、既有结果 Schema 验证、当前发布资格、合法历史读取及后续复用五个维度。签名资料信任改变与成员撤权分别处理。已经拿到的原始回执需要准确记录，当前有效结果不能从收到回执推断。

现有前端将 `input_rejected` 解释为派发前拒绝。若专项选择借用该存储投影，必须另提供版本化可核对语义，并验证旧界面、API 和消费者不会把已收到的回执当作未派发。不能依赖时戳猜测。对合法历史成功保留原状态，当期再次使用需另核授权和信任；对真正未知结果保留 `unknown` 及零自动重派。专项方案待审，未实现 `signed-result-use@1`、`withheld`、生产发布语义或结果状态迁移。

## 回归与历史证据范围

在 WSL Ubuntu、Go 1.26、PostgreSQL 18、独立临时 socket、Blob 和回环接收端执行。每轮指定新输出目录：

```sh
export PATH=/usr/lib/go-1.26/bin:$PATH PGBIN=/usr/lib/postgresql/18/bin
python3 integration/b12_v13_cutover.py --out "$B12_CUTOVER_OUT"
python3 integration/track_c_aud012_cutover.py --old "$AEGIS_V12" --new "$AEGIS_V13" --server "$LLAMA_SERVER" --model "$QWEN_GGUF" --out "$B12_RUNTIME_OUT"
python3 integration/b12_signed_dispatch.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" --out "$B12_SIGNED_OUT"
python3 integration/track_c03_signed_workflow.py --expect-schema 13 --server "$LLAMA_SERVER" --model "$QWEN_GGUF" --out "$B12_WORKFLOW_OUT"
go vet ./...
go test -race -count=1 ./...
go test -count=1 -tags aegis_b12_fixture ./internal/coreb ./internal/contextmanager ./internal/server ./internal/workflow
(cd docs/verification/b12 && sha256sum -c SHA256SUMS)
```

旧写者试验还需 Linux 上可运行的 `bubblewrap`，用于临时同用户文件与网络命名空间。签名和普通运行的接收端均仅在本机。失败试跑继续保留；前序工程候选启停失败、切换脚本参数和夹具错误不计为通过。

保持原 24/24（B12）及 16/16（Track-C03）的各自独立结论。更早 B11 的 23 份和 Track-C02.1 的 20 份仍不属于协调侧或监察侧取得全部原件独立复算的范围，AUD005-E01 记录继续保留。

Core-C 综合质量维持未通过，Core-D 正式准入维持暂缓，C01–C09 其余未完成条款及独立专业签收继续开放。Track-C03 原质量成绩未改。未推送、合并 main、发布或启动延期长稳。
