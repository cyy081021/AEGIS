# AUD-016 · Track-C 持久化差异与旧 v13 围栏核定件

AUD-017 已核定一次隔离基础迁移。实查原注册表止于 013，下一基础版本为 14，由 B12 唯一登记。独立分支 `dev/track-c-aud012-runtime-cutover` 从 `20ed52f4cb0fbb355fd565bb17f29341f793073b` 延续。参考上一版精确受测 v13 `5acc83cfbbf1179c0716a77d5c10482cf9b43021` 及 B12 共享设计 `02f3e15c469255c0918770f6771373a362e93ef4`。Track-C 不另登记迁移。

## 为什么需要一次基础兼容边界

旧 v13 的 `Resume` 选择所有 `accepted` 和 `running`，`invoke` 在读取 Manifest 或结果契约之前锁住 Invocation，将 `running` 写为 `unknown`、写审计并提交。从该版本看，新 T1 后待 T2 的记录与普通 `running` 无从区分。仅增加结果格式、独立标记或扩展表无法保护已运行的旧 worker，也无法使其冷启动拒绝。原 V05 判断只在 `accepted` 进入预检时发生。[恢复分支](../../internal/coreb/invoke.go#L41) · [预检](../../internal/coreb/dispatch_contract.go#L30)

**一次基础兼容升级**复用 `bootstrap.Check` 精确版本检查及离线迁移。旧实例停止接纳、实际退场，禁止旧数据库身份重连、确认零旧会话后，才向独立测试库安装核定版本。`pg_stat_activity` 检查是迁移时点观察，不能单独防止启动竞争。新测试写身份、数据库及 Blob 目录独立。旧二进制用有查询权限的探针身份进入同一兼容边界时，必须因版本错误退出且未进入恢复或监听。先取得该围栏证据，才能实际写入新 T1/T2 数据。真实中间态建成后保持隔离，核对旧启动保护、原账本未改及接收端无新增。实际版本不降低，旧新写者不并行。[迁移离线检查](../../internal/bootstrap/schema.go#L75) · [精确版本核对](../../internal/bootstrap/schema.go#L163) · [启动检查在恢复以前](../../cmd/aegis/main.go#L85)

## 最小持久化差异

| 对象 | 拟议最小变化 | 兼容与约束 |
| --- | --- | --- |
| `coreb_invocations` | 可空 `result_use_contract`，新签名直接分析在接纳时固定 `signed-result-use@1`。状态约束增 `completed`。 | 历史和普通行保持 NULL，不回填。针脚仅能在现有本机签名 Manifest、固定签名来源和独立授权的交集中写入；同一调用不改钉。`completed` 仅此针脚且必须有与回执和判定相符的 `not_published`。原 `accepted`／`running` 继续占用待办，终结后释放。 |
| `corec2_invocation_outputs` | 复用项目／调用唯一键、不可变约束及现有 inline／Blob。仅候选签名行增加 T1 事实的版本、请求摘要、真实 HTTP 状态、有限交换错误分类、实际保全字节长度。增加 `http_status_only` 及明确未读取正文原因，分离实际读到字节与已保全字节。 | 普通行原约束、原投影和原二进制语义兼容。新签名完整正文按现有长度／SHA 校验。部分正文保留在原额度内，保存字节摘要不冒充完整正文；溢出探针计入读到字节但不得扩大保全额度。未知 HTTP 状态可空，无取得回执事实时不造 T1。`file_sha256` 清单按实际保全长度计算，普通行按原 `bytes_seen`，仍使用相同维护锁、摘要、配置信任和配对工具。 |
| 独立不可变判定（暂名 `coreb_signed_result_publications`） | `(project_id, invocation_id)` 主键，固定版本，外键关联 Invocation 与回执。记录请求、输入、回执摘要和固定结果 Schema 钉、`validation`、`decision`、有限原因、DB 判定时间。`published` 时记录现有 assistant 的会话及消息序号和结果摘要。 | 一次权威判定。`published` 与有效 assistant、终态及审计同时生效；未发布时无正式引用。无完整原件但具备实收状态或部分回执时不能晋升。跨表约束或等效受控事务必须阻止无对应判定的 `completed`、未发布带正式引用、以及候选 `succeeded` 缺正式判定；同事务写入，历史 NULL 不受影响。 |

显式标记、回执和判定的关系会被恢复和私有输出共同使用。原件现有 `raw_result` 是 inline 存储，不是发布授权；原 Workflow 的正式结果表、旧 provider ledger、audit 对象和项目公开状态都不会成为第二个判定源。新审计类别避开将 `signed_reference_*` 一律公开归类为派发前 `input_rejected` 的既有路径。[原回执结构](../../internal/coreb/c2_archive.sql#L2) · [原状态及待办](../../internal/coreb/schema.go#L64) · [事件脱敏](../../internal/platform/access.go#L63)

## 写入闸门与恢复影响

- 新 signed 的 T1 在原持久派发证据成立后独立提交，持久化事实允许符合身份的迟到回执入档，原已有终态不会被重开。`http_status_only` 相同状态和证据可幂等复读，信息相矛盾时拒绝发布并保留原件。不为保全新数据改变原有未取得正文行为。
- 历史签名 `accepted` 缺最终结果使用钉，不自动派发。若仍待处理，会在新程序预检明确 `input_rejected`，保留派发未发生的事实；历史 `running` 继续走原 `unknown` 恢复语义。既有终态和原回执不回填新身份。
- T2 在签名限定恢复分支只读 T1 和固定契约并本地结算。待结算状态占用名额有界。原件已缺失、损坏、身份冲突或超过结算窗口时，按明确已有失败类终结并审计，经基础设施错误中断的事务由真实提交状态判断；没有审计及事务可用性时不得宣称结算。原 `unknown` 无自动发送。
- 隔离备份工具需接受核定版本及新原件清单；临时数据在独立库、独立 Blob 目录。覆盖 T1 后 T2 前的 inline 和 Blob 小批恢复，原件缺失或配对冲突阻止完成，实际接收端计数不增。普通 v12/v13 历史证据保持各自原范围。
- B12 负责核定后共同迁移注册、版本检查及备份适配；Track-C 负责持久化业务契约、T1/T2、状态与私有/公开消费者；A 线负责不支持签名的补读目录边界。保留原鉴权与审计。S04 不等待版本号核定即可完成独立源码修改与普通负例准备。
