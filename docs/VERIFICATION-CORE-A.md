# Core-A 工程验收 · 普通资料工作流与准备快照

设计基线为 `86055b4a6ac05a7067dfc56a9a17b25985edac48`，分支为 `dev/core-a-workflow-context`。首个工程提交为 `faa5c30d74099b944d9176781ea769139743de47`，门禁恢复及队列跨页修正后的工程提交为 **`2f299818982165968a27f4eaddfc2de4aa134e0d`**。冻结依据为 [ADR 0007](adr/0007-core-completion-contracts.md)、[v1 JSON Schema](core/contracts/core-a.v1.schema.json) 和 [WF-01 / CX-01 判据](core/CORE_ACCEPTANCE_SPEC.md)。[ADR 0008](adr/0008-core-a-document-slice.md) 记录本次的运行边界。[变更清单](verification/core-a/CHANGES.md) 按 Git 路径列示工程改动。

原始日志、截图、测量数据、测试程序及架构跟踪文档归档于 `e94092132fca821995a1fad7ceb4c878b4937dc1`。后续的检索运行日志补充仅记录测量前未完成的批次及其原因。

## 实测范围

| 切片 | 已执行的检查 | 结果与证据 |
|---|---|---|
| WF-01 定义和准入 | 类型和依赖校验、稳定拓扑、固定定义发布版本、同键异请求拒绝、16 路并发准入；真实工作流从材料登记运行到具名人工门并在重启后读回 | 通过。[流程集成](verification/core-a/gate-crash.log) · [单元结果](verification/core-a/final-race.log) |
| WF-01 持久绑定和恢复 | 真实服务在 Job 绑定已提交、Job 已完成但步骤尚未记账、人工门尚未公开三个窗口中断；重启按既有 Job 接纳结果。可重试失败、永久失败和结果未知走独立处理路径 | 通过。结果未知仍阻塞，普通恢复不自动重跑。[故障注入](verification/core-a/final-fencing.log) · [崩溃窗口](verification/core-a/gate-crash.log) |
| WF-01 失效租约与撤权 | 101 个无调度授权的运行和 101 个有效租约均保持原状，后页的新运行取得一次检查点。纯步骤新尝试递增代次，旧尝试进入 `lease_expired`；撤权后旧绑定 Job 退出可领取队列，重新授权不会复活旧指令 | 通过。[跨页扫描](verification/core-a/scan-pages.log) · [故障夹具](../integration/workflow_core_a_cases.py) · [PG 结果](verification/core-a/final-fencing.log) |
| WF-01 人工决定 | 仅当前 owner 可在预期 revision 接受或退回。相同决定可重放，内容变更返回冲突。让 `gate.accept` 审计写入失败时，决定、检查点及运行 revision 均回滚 | 通过。门后复查独立候选 Finding、旧复核及验收历史。可选复核必须匹配证据草稿固定的目标、结论和证据集版本；已失效或未关联的复核返回 409。[端到端](verification/core-a/gate-crash.log) · [ADR 0008](adr/0008-core-a-document-slice.md) |
| CX-01 准备器 | 标题精确检索、中英文全文检索、固定图端点版本的一跳关系；长正文中命中的字节区间逐字节核对，Finding 用固定 revision 读取派生摘要 | 通过。[检索与版本](verification/core-a/engineering-context.log) · [Finding 投影](verification/core-a/gate-crash.log) |
| CX-01 必要资料 | 原始格式核对题同时选入发行说明与勘误，各有固定出处；显式要求 60 份长材料而最低摘录无法全部容纳时，API 返回 `budget_exceeded`，快照表零新增 | 通过。两个必要来源的原始摘录及预算在[逐项日志](verification/core-a/engineering-context.log)中。 |
| CX-01 制品、审计与权限 | 流式校验 18,060,000 字节文本并核对摘录；破坏尾部字节后拒绝并检查快照未持久化。文本前缀后二进制尾部的必要制品被拒。项目间读取、成员删除重加、同键重放和审计失败另作真实 HTTP/PG 断言 | 通过。并发准备只生成一个快照。独立 owner 对他人私有快照也受准备者代次约束。[用例](../integration/core_a_acceptance.py) · [结果](verification/core-a/gate-crash.log) |
| 公共 API 和前端 | 生产构建，真实 Chrome/Go/PG 完成发布、启动、门禁、刷新读回、准备来源及查看 `prepared`；历史 17 个目的页、档案会话、事件恢复、撤权清缓存、10,000 节点分页渲染 | 通过。[Core-A 浏览器](verification/core-a/verified-browser.log) · [17 页回归](verification/core-a/engineering-browser17.log) · [浏览器性能与版本](verification/core-a/release/engineering-browser17/graph-render.json) |
| 数据迁移 | 用 `f4ac069` 历史程序通过 API 生成 schema 5，逐表核对升级后的 34 张旧表及 19 组 HTTP 投影；真实 1,872,000 字节制品，旧 Job 无新绑定；末段 DDL 注入失败后回到 v5；缺少 guard 拒绝启动；v5、v6 分别配对恢复，读回新旧对象 | 通过。历史程序拒绝 schema 6。生产程序回滚到 v5 需要升级前成对备份。[原始记录](verification/core-a/final-migration.log) · [用例与旧程序入口](../integration/migration_core_a.py) |
| 全量短回归 | Go 模块校验、vet、race，历史队列、图谱、制品、进程与容器、复核、档案会话、公有契约和各版迁移。前端类型检查、Lint、Vitest、网关测试和 Vite 生产构建 | 通过。[后端逐命令结果](verification/core-a/verified-short.log) · [前端逐命令结果](verification/core-a/pinned-frontend.log) · [设计契约](verification/core-a/engineering-schema.log) |

### 浏览器截图

[具名复核门](verification/core-a/release/verified-browser/workflow-review.png) · [刷新后的运行记录](verification/core-a/release/verified-browser/workflow-restored.png) · [准备状态与出处](verification/core-a/release/verified-browser/prepared-context.png)

## 本机工作流测量

主机为 Intel Core i9-14900HX，服务运行于 WSL2 Linux 6.18.58.1、Go 1.26.8、PostgreSQL 18.6，`fsync=on`，8 个 WorkUnit Worker。真实浏览器是 Windows Chrome 158.0.8127.37。每格三轮，117 个实例对应 1,599 个步骤检查点和 1,482 个受管 Job。准入耗时从客户端发出请求计至收到 202；观察终态包含客户端轮询。锁等待以采样时正在等待的连接数表示。主机同时承担独立验收负载，短批次中的 P99 对调度抖动很敏感；此处给出本机观测值。[工作流逐实例数据](verification/core-a/release/verified-workflow.json) · [原始命令与返回](verification/core-a/verified-workflow-benchmark.log)

| 步数 | 并发 | HTTP 准入 P50 / P95 / P99（ms） | 观察终态 P95（ms） | 吞吐（实例/s） |
|---:|---:|---:|---:|---:|
| 1 | 8 | 21.3 / 25.6 / 26.2 | 255.9 | 30.70 |
| 8 | 8 | 24.9 / 34.7 / 35.9 | 1,636.9 | 4.89 |
| 32 | 8 | 41.8 / 57.3 / 409.1 | 6,555.3 | 1.21 |

在 32 步、8 并发这格，Job 入队事务提交至首次领取的 P95 为 86.9 ms，检查点插入至事务提交 P95 为 3.9 ms。1 步定义只有直接导入，没有可计时的 Job 领取。全部九格的分位数和每次锁采样均见原始 JSON。另一次独立运行也逐 Job 统计实际进入 running 的次数，1,482 个 Job 全部恰好领取一次，1,599 个检查点全部属于首次尝试。[逐次领取计数](verification/core-a/release/workflow-claim-counts.json) · [命令结果](verification/core-a/workflow-claim-counts.log)

## CX-01 检索、准备与验收判断

v2 有 72 道可回答题、12 道无答案题，按 12 个文档族划分，最后 3 族作为保留集。运行时输入为产品、版次及特性关键词；自然问句和金标在本地评分。SQL 对照在同一数据上切换检索规则。真实 HTTP 使用三个项目投影分别构造标题精确优先、正文全文和全文加固定版本边三种条件。每种方法在三种规模、三档并发各做 3 轮，每轮 100 个请求。SQL 及 HTTP 分别有 8,100 个逐样本结果。HTTP 快照另经一次读取校验；23,814 条返回引用的来源映射、原文摘要、摘录字节区间及派生摘要均正确，项目越界数和 fixture 预算违规数为零。每档 12 道无答案题均返回空结果。[逐规模、逐方法成绩](verification/core-a/context-v2-benchmark-summary.md) · [冻结语料清单](verification/core-a/context-v2-benchmark-manifest.json) · [HTTP 原始样本](verification/core-a/context-v2-benchmark-production-raw.json.gz) · [SQL 原始样本](verification/core-a/context-v2-benchmark-sql-raw.json.gz)

| HTTP 投影 | 规模（块） | 固定题集 Recall@5 | 保留族 Recall@5 | 固定题集必要来源遗漏 | 两侧均选入的冲突题 |
|---|---:|---:|---:|---:|---:|
| 标题精确优先 | 100 / 1,000 / 10,000 | 1.0000 | 1.0000 | 0 / 84 | 12 / 12 |
| 仅正文全文命中 | 100 | 0.9167 | 0.9167 | 12 / 84 | 0 / 12 |
| 仅正文全文命中 | 1,000 / 10,000 | 0.8472 | 0.8611 | 18 / 84 | 0 / 12 |
| 正文全文 + 固定边 | 100 | 1.0000 | 1.0000 | 0 / 84 | 12 / 12 |
| 正文全文 + 固定边 | 1,000 / 10,000 | 0.9167 | 0.9444 | 8 / 84（9.52%） | 10 / 12 |

**固定题集与实际排程给出不同的遗漏率。** 在 10,000 块的混合检索格，按每个有答案问题只计算一次，8 个遗漏来自 84 个必要来源，低于 10% 门槛；按 900 次实际请求计，遗漏 99 / 927，即 **10.68%**，超过门槛。固定题集的八个遗漏在检索候选阶段已经发生。部分词项同时命中大量近似目录，预期条目未进入候选，增加 token 预算也无法修复这一类遗漏。精确标题投影会把查询与标题匹配，不能据此推断自然语言问答质量。资料是否真正适合回答问题，还待独立人员复核金标。已有 16 MiB 以上制品及显式必要资料组合的工程回归另行计入。

10,000 块、8 并发时，混合路径从 POST 准备至 GET 快照条目完成的 P50/P95/P99 为 **39.87 / 76.92 / 598.57 ms**，三个整批合算 **129.36 次/s**；基准包含 localhost HTTP、授权、检索、快照事务及条目读取。逐轮、各并发及所有 SQL 计时见原始文件。v1 SQL 的 CTE 计时和歧义题结果仅作历史诊断，未建立可用于声称性能趋势的同题配对旧基线。[基准规范](BENCHMARK_SPEC.md)

独立资源实验使用同一固定版本 20 MiB 文本制品。三个轮次均真正重启 PostgreSQL 和 Go 进程后先做一次准备，再做一次热读。六次摘录均为 6,842 字节，估计输入 6,911 个码点，模型调用数为零。每个准备 POST 在专用 PG 中实测 33 次 SQL 调用。首读的 shared blocks read 为 32–39，随后热读为 0。Go 进程 rchar 约 41.95 MB，包含 socket 和其他文件读取；进程 read_bytes 为 0。此次未清除操作系统缓存，设备冷读未测。查询时间与 RSS 随每轮原始记录保存。[资源原始 JSON](verification/core-a/release/context-resources.json) · [逐次日志](verification/core-a/release/context-resources.log)

## Core-B 准入

**可以进入 Core-B 独立分支的 Manifest、提示词、会话持久化和显式固定来源的普通文档切片。WF-01 本期功能通过；CX-01 仅给予切片级工程准入。** 正式关闭 CX-01 或把盲检选集作为完整模型输入的门槛仍未满足。后续需用独立复核的新版保留集复测重复目录下的候选覆盖及冲突双方，追踪实际排程遗漏率，另行验证真实 tokenizer 与调用端输入。C01/C04 整体、v0.4.0 长稳及人工专业签收保持开放。

测量器先在旧版语料上运行过两组实验。歧义题与计时缺陷的原记录、修复后的 SQL 与 HTTP 数据分开存档。[初版结果与限制](verification/core-a/context-benchmark-summary.md) · [v2 运行记录及中止的批次](verification/core-a/context-v2-run-log.md)

## 复现

在 Linux/WSL、Go、PostgreSQL 客户端与服务端工具、Node/npm 和前端依赖可用的环境下，从仓库根目录运行。集成脚本使用临时数据库、临时身份、Blob 目录和普通自制材料。Windows Chrome 夹具需能从 WSL 访问宿主浏览器。前端构建按仓库 lockfile 安装依赖。

```sh
python3 docs/core/contracts/check_examples.py --schema
sh integration/verify_v041.sh
go test -race -count=1 ./...
python3 integration/migration_core_a.py
python3 integration/core_a_acceptance.py
python3 integration/workflow_core_a_cases.py
python3 integration/workflow_core_a_fairness.py
python3 integration/context_core_a_cases.py
(cd frontend && npm ci && npm run typecheck && npm run lint -- --max-warnings=0 && npm test && npm run build)
python3 integration/workbench_browser_v06.py --core-a --windows-browser --out /tmp/core-a-browser
python3 integration/workbench_browser_v06.py --windows-browser --out /tmp/core-a-pages
python3 integration/workflow_core_a_benchmark.py --out /tmp/core-a-workflow-samples.json
python3 integration/context_core_a_benchmark_v2.py --output /tmp/core-a-retrieval-v2
python3 integration/context_core_a_resources.py --out /tmp/core-a-resource-results.json
```

## 验收边界

C01 本轮覆盖五种普通文档步骤、显式依赖、校验 Job、确定性汇合及固定人工门。C04 覆盖项目内准备快照；预算由 fixture 码点计数器估计，模型调用数单独核查。真实供应商分词器、跨会话动态检索与历史总结、可扩展步骤库及跨材料的研究复核绑定见[差距清单](ARCHITECTURE_GAP_ANALYSIS.md)及[技术债](TECHNICAL_DEBT.md)。v0.4.0 的 2 小时和 4 小时长稳继续延期，人工专业签收待完成。

早期失败日志原位保留。例如 `release-gates.log` 与 `release-provenance.log` 使用了错误的审计事件名，没有触发预期异常；修正事件名后，同一测试实际收到了 HTTP 500，并沿三条读取路径确认回滚，结果在 `gate-crash.log`。`resume-short.log` 因 shell 文件换行失败，修正后的 `final-short.log` 含完整退出码。历史版本的验收材料保留原记录。
