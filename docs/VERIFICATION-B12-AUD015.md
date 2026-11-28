# B12 · AUD-013／014／015 正式收口及后续送审

**隔离兼容专项已按原监察裁决收口。** 当前交付包括原件复算、A 线固定来源十项独立回执、`signed-result-use@1` 共享候选、实验室试验准备和目标部署待验清单。B12 整体尚未完成。目标环境验收、正式部署、正式签名消费写路径和实验室真实签名模型试验均另有门槛。

## 基线和裁决

| 记录身份 | 已核对的提交 |
| --- | --- |
| 共同开发起点 | `d7c7727b7449bb8e860c7133ea5a8710d6bc7340` |
| B12 实际受测应用 | `5acc83cfbbf1179c0716a77d5c10482cf9b43021` |
| 迁移／回退最终夹具 | `fa5f1c9f2f3cf512efbba0fe957170e39069aa2e` |
| B12 原验收与归档 | `08ff890ceaaf81cb588247dfe0e70bd6ee840c1e` |
| Track-C 工作树生产源码基点、驱动工程和验收归档 | `67ed0b87391be1451c77c0559b3a51e753451844`、`ca2fa94934c913b7745320ecf2e8bd5fa5d77013`、`4aff5a375e1a468d209ccff5a19342b58b000f9b` |

B12 在 `dev/b12-signed-reference` 上核实共同起点→受测应用→最终夹具→原归档的祖先关系，受测应用至原归档的 `cmd/`、`internal/` 和 `ops/` 无差异。Track-C 生产基点→驱动工程→验收归档亦有实际祖先关系。两条线的测试驱动和发布物身份分别记录。生产运行仍按 Schema v12，获验收的隔离运行兼容为 Schema v13。

| 条款 | AUD-015 执行状态 |
| --- | --- |
| D01／R01 | 隔离退场机制通过；真实服务管理器、OS／DB 账户、Blob ACL 和目标环境出站待验证。 |
| D02／R02 | 六态切换限定通过。原实收、回执已落库与否、`unknown` 均按原证据解析。Track-C 隔离专项正式收口。 |
| D03／R03 | 正式 v13 隔离迁移通过。原隔离升级和故障回滚试验保留。 |
| D04／R04 | 独立配对与调用级回退对账限定通过。实际回退启用另验。 |
| V04 | 隔离兼容工程通过，目标环境验收开放。原 Registry-only 失败永久保留。 |
| V05／F01–F07 | 实际签名 `accepted` 逐调用围栏限定通过，相关受测工程证据已接受。 |
| CR03／CR04–CR06 | 独立消费授权实际贯穿限定通过，已覆盖的派发前场景通过，派发后竞争开放。原分析能力、`model.invoke@1` 与独立 `skill.reference.model-use@1` 代次继续分开。 |
| V08 | 普通实体配对包可校验。签名隔离恢复记录及固定身份对照已接受，签名实体原件证据有限。 |

以上不重新申请首次隔离验收。历史叙述以原报告的记录日期理解。 [原工程验收](VERIFICATION-B12-AUD012.md) · [Registry-only 原失败](verification/b12/aud008-auth/v04-registry-only.json) · [Track-C 独立验收](../../AEGIS-Track-C-AUD012/docs/VERIFICATION-TRACK-C-AUD012.md)

## 二进制与运行身份补档

以下摘要在[复算原件清单](verification/b12-aud015/originals.json)中可核对。构建条件按原记录或相应源码的实际指令登记，未知构建环境不反推。

| 运行 | 实际构建对象和条件 | 实际证据 |
| --- | --- | --- |
| B12 隔离迁移冷启动 `aud012-cutover-13` | 精确旧 `d7c7727…` 的 `cmd/ internal/ go.mod go.sum` 归档，普通 `go build`，无显式测试标签。新版从父表所示 `fa5f1c9…` 驱动自己的归档构建，应用树与 `5acc83c…` 一致。Linux／WSL 隔离；旧 DB 登录与 v13 Writer 分开。 | 旧 ELF 原运行记 SHA-256 `c93505e5e6d8d8551fd2e8080619b2185955144f3b64268e8ad0bb248259fb1e`，Schema 13（want 12）、退出 1、未监听。新版 ELF 原试验未单独记录摘要，旧冷启动与新版 migration 不能赋同一摘要，本轮未重编。 [原件](verification/b12/aud012-cutover-13/d01-exact-old-cold-rejection.json) |
| B12 逐调用恢复 `aud012-signed-03` | 精确旧 `d7c7727…` 普通构建。签名 v13 用 `5acc83c…`、`-tags aegis_b12_fixture`。相同源码的 v12 专用隔离构建仅在临时副本省略 013 迁移注册，同一标签，供旧版进入逐调用恢复检查；已验证旧版及新版是两条独立数据库记录。默认 v13 在该试验还做了写路径关闭的无标签对照。 | 原运行旧 ELF `add1cbd137972e59b1aff324701608115349fc71de6ae75d51e33958e6eb6046`，v12 专用 `d504e7373b47b78d1532b1d22ddc692f868cf496ee9113f522fed7f881a2f456`，签名 v13 `8c6346136fa1f1128204f72e2afdbc4fe9d4e247a37cf23a4f71c5c3fd716ff8`；默认对照未单独保存 ELF 摘要。旧版零发送，新版合法恢复实收一次。 [构建记录](verification/b12/aud012-signed-03/source.json) · [精确旧行动](verification/b12/aud012-signed-03/v12/legacy-recovery.json) · [默认关闭](verification/b12/aud012-signed-03/v13/default-closed.json) |
| Runtime 六态与回退 | 精确旧 `d7c7727…`，新版 `5acc83c…` 普通构建。Track-C 驱动 `ca2fa94…`；隔离 PostgreSQL 18、两个本机 HTTP 接收层、确定性回执。Track-C 记录归档构建、离线 Go 与 `-buildvcs=false`，未去除临时路径差异。各轮按自己的原件使用。 | 旧 `f0d000e58c82a3e9fd0b43c30fc5fca52040ec0f313e549c9691cd7048a1acf6`。B12 所存 006 记录的 v13 为 `2c1bd80ed17923c2b44d8506be9d938d5afb41cf25cc487babeda4940755efb4`，Track-C 007 与 B12 加历史对照实际为 `bdb32017abf8614c3c0ba3b7a9b19a238eb3775456de65210087cf27e72edd92`。007 在手的新旧 ELF 已重新散列并精确匹配；不同 v13 摘要各自保留。 [006](verification/b12/aud012-runtime-final/runtime-cutover.json) · [B12 历史对照](verification/b12/aud012-runtime-history/runtime-cutover.json) · [Track-C 007](../../AEGIS-Track-C-AUD012/docs/verification/track-c-aud012/r02-d04-007/runtime-cutover.json) |

V05 的**正式裁决口径为解析后的 accepted 对象一致**。本次另读归档的两个 `accepted.json` 并对原始文件比较，均为 SHA-256 `6e75e3f94db81c61e30b806bb7eb6d4cb0d02c3a68deac358f6906ec0542feb9`，字节也相等。这是本轮追加的只读复算；它不扩大 AUD-014 已核准的独立监察复算范围。对象或字节相同亦不表示复用同一数据库记录。 [本轮原件复算](verification/b12-aud015/originals.json)

## V08 分层与实物保全

- **普通迁移实体。** 在 `work/b12-evidence/aud012-cutover-13` 对两份存在的配对实体核对 dump SHA-256、各自 Blob 根目录 UUID、文件清单、体积及实际内容摘要。v12 2 个、v13 3 个 Blob 出现次数全部一致。原件含历史签名发布与普通迁移材料，运行作用域没有真实签名 Invocation。 [静态复算及文件位置](verification/b12-aud015/originals.json)
- **签名恢复记录。** 签名 `succeeded` 与 `unknown` 读回、固定来源摘要和零新增发送仍可核对。本轮检查原归档、`work/b12-evidence/aud012-signed-*` 与 WSL 临时目录的特定试验前缀，没有找到对应实体 `db.dump`、Blob 与完整清单。原驱动把配对体写入退出释放的 `TemporaryDirectory`，只持久保存读回记录。保留证据限制，不重跑迁移或再生成模型请求。 [配对读回](verification/b12/aud012-signed-03/v13/paired-restore.json) · [签名成功原账本](verification/b12/aud012-signed-03/v13/new-recovery.json) · [未知原账本](verification/b12/aud012-signed-03/v13/unknown.json) · [驱动](../integration/b12_signed_dispatch.py#L325)
- **历史清单。** 原 B12 117、Track-C 当前 18、Track-C03 历史 16 全部再校验匹配。跨线复制不计新增独立实验。B11 23 和 Track-C02.1 20 份合计 43 的原件限制不变，AUD005-E01 丢失事实永久保留。 [复算](verification/b12-aud015/originals.json)

## 交付、审批和两条路线

| 项 | 状态 |
| --- | --- |
| A 线独立组合 | 十项书面回执已取得。A 线独立复算签名归档 18/18、六份本机实收请求、固定片段与请求账本，并另用撤回对照的完整信封验签。主样本缺独立签名信封，V08 签名实体缺件，混合补读目录仅有源码证据。后续共享契约变更的受影响入口须再验。 [A 线回执](../../../work/B12-AUD015-A-CONTEXT-FINAL-REVIEW.md) · [原件封存副本](verification/b12-aud015/a-context-original.txt) |
| S01–S04 | [唯一共享候选](core/SIGNED_RESULT_USE_AUD015.md) · [实际消费者清单](core/SIGNED_RESULT_USE_CONSUMERS_AUD015.md) 交原「AEGIS构建审核」独立审查。未实施新状态、API、DB 格式、迁移或 `withheld`。 |
| 实验室 A／B／C | [原评分与冻结准备](core/B12_AUD006_LAB_QUALITY_PLAN.md) 已登记。A 线已回执，待契约独立获批、共同工程定向验收及试验独立授权。真实生成 0，付费 0。 |
| 目标环境部署 | [独立待验清单](core/B12_AUD015_TARGET_DEPLOYMENT.md) 已登记，目标形态待定。部署与正式签名消费启用各自审批。 |

A 线回执封存副本与原文 SHA-256 均为 `ea8b2fb3b1d9e8a116ac2f8c68f2ef3881411a0fbca028d75b566214782e7ab7`。原文中的相对链接以原回执位置为基准。

保留 LIM-22 限定关闭、RT-09 限定补齐和原 27 完整／3 部分、Track-C03 主质量 0/3 及辅助 0/2。LIM-18、4／5 个原始来源直入 v4 负例、第二种研究任务完整真实反馈、C01–C09 未完成项继续开放。Core-C 综合质量未通过，Core-D 正式准入暂缓，独立专业签收和延期长稳分别追踪。没有新建分支、A10、Track-C04、生产迁移、发布或真实模型请求。
