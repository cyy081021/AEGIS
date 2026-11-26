# Core-C.1 新版固定来源与真实模型容量验收

**固定来源与容量管理通过本轮工程验收，可进入 Core-C.2 设计与独立分支开发。实验草稿的事实正确性仍未通过。** 真实模型在已经收到 `[{"public_id":"paper","count":7}]` 的情况下，产生过遗漏数值和自相矛盾的答复。模型回执、结构校验和研究复核各有独立记录。两道普通问题不足以计算通用回答正确率。

| Git 核查 | 本机结果 |
|---|---|
| 起点 | R.1 验收 `09edfa8ba3e6b63acf4cfa8e97d151abca4c42e1`。原工作树干净，检查本地分支及已登记工作树时没有独立 C.1 实现 |
| 本轮分支、工程提交 | `dev/core-c1-fixed-input-capacity`，`cc3d6cc1a77b5d45860af3feb5db6f54862938c3` |
| 源码与证据 | [49 个工程路径](verification/core-c1/changes.txt) · [原始记录 SHA-256 清单](verification/core-c1/SHA256SUMS) |
| 历史基线 | `main` 为 `dcb09c431448db5de4b6d18de8ade5804df2d987`，R.1 分支、ADR 0013、历史实验及验收数据仍指向原有内容 |

## 模型实收与账本

本机在 WSL2 使用 llama.cpp b12681、Qwen2.5-0.5B-Instruct Q4_K_M、单槽 4096 Token 和 4 个推理线程。模型、内嵌 Tokenizer、模板和构建均有固定身份。测试只使用自制材料。在真实模型前用数值回环地址转发 HTTP，逐轮比较请求 SHA、消息 UTF-8 原字节、固定版本、引用序号、来源角色、原始及摘录摘要、转换父项、模板输入和模型返回的 prompt_tokens。生产验证依据是已登记发送及其回执；本次独立接收端另存实际 HTTP 字节。[原始请求、模型响应、Token ID 和草稿](verification/core-c1/joint-model.json)

| 最终联合测试，输出预留 384、安全余量 64 | 派发前精确计数 | 模型报告 | 草稿及出处 |
|---|---:|---:|---|
| 旧 v1 档案 Profile，真实本机模型 | 257 | 257 | 旧消息格式和位置引用正常，正确回答 plain text |
| v2 档案 Profile | 348 | 348 | 单条必要固定材料，正确引用 1 |
| 同一会话第二轮 | 585 | 585 | 完整保留上轮消息和草稿，重新核算本轮窗口 |
| 实验 Profile，原始 stdout、解析制品及登记观察 | 1421 | 1421 | 三个来源进入输入，草稿只说有一条记录，未回答所问 count |
| 实验 Profile，仅给原始 stdout | 755 | 755 | 草稿引用 1，观察中抄出 count 为 7，limitations 又声称资料缺少所问信息 |
| 必要材料及超窗可选正文 | 2802 | 2802 | 必要正文完整，实际发送的可选前缀、字节范围及新 SHA 逐字节核对 |

数字来自本次恢复后的具体对象与运行。复跑时 ID、派生元数据或模型答复可有变化，应重算每一轮。此前单来源复跑也曾得到“未定义 paper”的答复。最后一轮仅“含数字 7”的机械检查为真，语义一致性仍有失败。两条实验草稿均未产生 Finding、Review 或 Acceptance 的状态提升。[原始问句与机器检查代码](../integration/core_c1_joint.py) · [首次多来源失败样本](verification/core-c1/initial-experiment-answer.log)

## 来源、预算和异常语义

- Context Manager 的同一固定快照可登记 Material、Artifact、Observation 和有实际输出成员的 Execution 产物。派生文本从 R.1 既有直接父项读取。在固定版本的 1,260,019 字节外部制品上验证完整哈希和局部读取。17 项拒绝或故障覆盖跨项目、错版、UTF-8、伪造摘要、未选中资料、撤权重加、二进制与损坏记录。4 个并发相同登记只写一份快照和一条审计。损坏外部 Blob 的既有存储错误对 HTTP 仍表现为 500，未绑定损坏内容。[来源实测](verification/core-c1/fixed-sources.json)
- 分词器独立测试的预留为 768，安全余量 64。6 次实际生成的输入计数分别为 33、49、48、41、41 和 3264，与 Provider 逐次一致。3265 Token 的候选未送至生成端。另用仅预留 1 Token 的契约实收一次。样本含中文、组合字符、emoji、JSON 转义、角色特殊标记和历史。每条均保存消息、原生渲染、原始 Token ID 和计数模式。[原始计数](verification/core-c1/native-tokenizer.json)
- 同一启用容量的部署拒绝了必要输入 5032 Token 的 v2 调用以及 4738 Token 的旧版调用，两者的生成请求数均为零。只有明确可选的文本才能缩短；预算计划记录原始与实收范围、摘要及遗漏。另用不可分割的可选元数据验证整项舍弃。无可信转换的 summary 请求被拒绝。[预算选择与实际接收端](verification/core-c1/platform-benchmark.json)
- 派发前取消终止为 cancelled；已经登记派发的请求遇停止或进程重启保留 unknown，恢复无额外发送。成员撤权再授予后，旧代次迟到响应不能写入草稿。拒绝、不合规输出、服务错误、连接中断和超时分别验证。三种损坏的已接纳消息在恢复时各写一次拒绝审计，生成请求合计零。[联合故障测试](verification/core-c1/joint.log) · [HTTP 传输故障](verification/core-c1/transport-faults.log) · [损坏输入恢复](verification/core-c1/corrupt-recovery.json)

## 数据库、备份恢复与兼容性

从检出的 R.1 Git 对象构建旧程序，经实际 HTTP 创建现有会话、三输入实验、原始和解析输出、精确证据链接、登记观察及候选发现。基础 schema 保持 9，固定来源组件从 1 升为 2。现存旧客户端会阻止升级，末端 DDL 失败回滚，两次 migrate 幂等。旧 R.1 的 serve 与 migrate 在升级后均被拒绝。另在独立恢复库禁用新成员校验触发器，新程序也拒绝使用不完整组件。[实库迁移、拒绝原因、逐表摘要](verification/core-c1/migration.json)

升级前由旧程序读回独立 DB/Blob 配对恢复。升级后，在仍有旧代次授权时，复读 4 份新版快照、14 条 HTTP 记录和 3 个外部 Blob 对象，额外生成请求为零。撤权后再次配对恢复，旧代次请求仍被拒绝，底层 7 张关键表逐行比较，包括 15 个 Invocation、持久化消息及原 R.1 输出证据链接。另对 A.2、A.3、Core-B、A.3→B、B→A.3 经 C.0 的五条历史路径分别验证。没有平行 C.1 分支，R.1/C.1 反向安装没有可运行的独立构件。原地降级未实施；恢复旧写者使用升级前配对备份。[五条路径](verification/core-c1/history/five-paths-c1.json) · [迁移与回退边界](MIGRATIONS.md)

## 性能与实际失败

平台测试使用 i9-14900HX、Go 1.26.8、PostgreSQL 18.6。每组 3 个短批次，每批每条件 4 次；每条件 12 个样本的 P95 与 P99 都会落到最大样本。独立原生计数器热测采用 3×20，同一部署下观测到每秒 417.47 次计数。下表单位均为 ms。数据库 INSERT 计时只覆盖服务端该条 SQL，HTTP 接纳另有逐次计时。[逐次平台数据、资源与计时边界](verification/core-c1/platform-benchmark.json) · [早期整段舍弃策略原始数据](verification/core-c1/platform-benchmark-whole-spans.json)

| 操作 | 样本 | P50 | P95 | P99 |
|---|---:|---:|---:|---:|
| 已加载原生计数器核算最终消息 | 60 | 2.32 | 3.03 | 3.73 |
| 冻结 1,344,000 字节磁盘制品的固定摘录 | 12 | 8.80 | 16.06 | 16.06 |
| 预算选择，必要来源全量可用 | 12 | 3.57 | 4.76 | 4.76 |
| 预算选择，可选 UTF-8 摘录缩短 | 12 | 24.44 | 29.41 | 29.41 |
| 预算选择，必要来源超窗 | 12 | 7.15 | 9.84 | 9.84 |
| 持久化 Invocation INSERT | 48 | 0.257 | 0.555 | 0.609 |

48 次平台接纳包含 **25 份有效草稿、12 次必要来源超窗拒绝、11 次模型输出无效**。最后 11 次都在靠近输入上限、仅预留 128 输出 Token 的同一组发生，模型报告 `finish_reason=length`，JSON 未完整闭合。该组 12 次仅 1 份有效草稿。另一个真实接收端样本核对了 Unicode 字节区间从 [21, 9021) 收窄至 [21, 4519)，实收 4498 字节。本批次采样的进程树 RSS 峰值为 Go 服务 20.10 MiB、PostgreSQL 195.00 MiB、模型服务 816.79 MiB；进程树 RSS 相加可能重复计算共享页。首次计数器加载含模型文件全量哈希，实测 3.424 s。此次短测没有估计长期资源趋势。

## 实际命令与回归

下面在普通 WSL 用户及隔离 PostgreSQL 上运行。模型参数指向既有本机 llama.cpp 二进制与固定 GGUF；Windows Chrome 经回环访问生产前端。历史脚本中会写入固定路径的测试在独立源码快照执行，快照指纹和各批次退出码保存在历史说明中。随后复测受派发变动影响的 B、C.0、本机模型路径以及当前工程的完整 Go 检查。

| 实际命令 | 结果与原始输出 |
|---|---|
| `go vet ./...`、`go test -race -count=1 ./...` | 通过。[vet](verification/core-c1/go-vet.log) · [race](verification/core-c1/go-race.log) |
| `python3 integration/core_c1_joint.py --server "$LLAMA_SERVER" --model "$GGUF" --out docs/verification/core-c1` | 真实旧库、迁移故障、实际推理、模型账本、生命周期及配对恢复通过。回答质量按本报告上表单列。[运行结果](verification/core-c1/joint.log) |
| `python3 integration/core_c1_sources.py --out docs/verification/core-c1/fixed-sources.json`、`python3 integration/core_c1_corrupt_recovery.py` | 固定身份、出处、撤权及损坏输入检查通过 |
| `python3 integration/core_c1_tokenizer.py --server "$LLAMA_SERVER" --model "$GGUF" --out docs/verification/core-c1/native-tokenizer.json`、`python3 integration/core_c1_platform_bench.py --server "$LLAMA_SERVER" --model "$GGUF" --out docs/verification/core-c1/platform-benchmark.json` | 原生计数、最终接收和平台资源数据已归档；包含无效草稿 |
| `sh integration/verify_v041.sh`、Core-A 系列、Core-B、Core-C.0、Core-R.1 的 API/故障/迁移短套件、`python3 integration/migration_core_c0.py --through-c1` | 旧版端到端、五条升级路径、R.1 的 11 次执行及证据回读通过。旧整行比较器在新增列后曾失败，原失败保留，替代检查逐主键比较所有旧字段及新增列的精确历史默认值。[完整命令与过程结果](verification/core-c1/history/README.md) |
| `npm --prefix frontend run build`、`npm --prefix frontend run lint`、`npm --prefix frontend test` | TypeScript、生产构建、Lint、3 个前端单测及 2 个网关测试通过。[构建](verification/core-c1/frontend-build.log) · [Lint](verification/core-c1/frontend-lint.log) · [单测](verification/core-c1/frontend-test.log) |
| `python3 integration/workbench_browser_v06.py --windows-browser --out …`、`python3 integration/browser_core_c0.py --windows-browser --history --out …`、`python3 integration/browser_core_c1.py --windows-browser --server "$LLAMA_SERVER" --model "$GGUF" --out …` | 17 页面、旧深链和撤权、工作流、三轮对话及实际调用预算刷新均通过。[工作台](verification/core-c1/browser.log) · [历史浏览器](verification/core-c1/browser-history.log) · [预算检查器](verification/core-c1/browser-c1.log) · [真实截图](verification/core-c1/browser-c1/invocation-budget.png) |

首次真实档案请求返回空引用并被拒绝。随后将实际派发的解码约束收紧到该轮合法编号，同时保持冻结业务 Schema 摘要。首个成功回执的详情读取曾返回 HTTP 500，修复 PostgreSQL 文本解码并在同一一致性读事务中组装详情后重测通过。[初始无效结果](verification/core-c1/initial-archive-invalid.log) · [初始详情错误](verification/core-c1/initial-ledger-read-failure.log)

## 下一阶段

准入限于以已验证的固定来源、实际输入账本和真实容量组件开展 **C.2 的溯源压缩设计与独立开发**。本地部署信任运维控制的模型文件与同一原生服务，尚无远程证明。更多供应商、多模态模板及未登记的转换仍需独立验证。近窗输出截断、同内容多来源解释和样例中的矛盾回答列入 C.3；不得据此自动确认结论。自动检索仍保留原 G0–G8 和按语言的门槛，C01–C09、独立自然人签收及延期的 2 小时/4 小时长稳保持开放。完整产品发布验收另行进行。
