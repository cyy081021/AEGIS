# Benchmark 规范

## Core-A · 普通资料工作流与固定版本检索

**WF-01** 用 1、8、32 步的文档定义，分别以 1、4、8 个并发客户端运行三轮。每个实例有一个导入步骤，其余步骤经真实 WorkUnit 计算校验和。客户端测 HTTP 准入与观察到终态的时间；临时 PostgreSQL 集群开启 `track_commit_timestamp`，独立测量 Job 入队提交至首次领取及检查点插入至事务提交。1 步定义没有 Job，领取延迟不适用。锁等待采样值是当时等待中的连接数。每轮核对唯一检查点、尝试号和 Job 记录。原始 JSON 按实例与步骤保存，分位数用 nearest-rank，各格有 3、12 或 24 个实例。[工作流测量程序](../integration/workflow_core_a_benchmark.py)

**CX-01** 分别统计检索前五名、准备快照的必要来源、每条引用的字节范围与来源版本、无答案题及项目隔离。每档 100、1,000、10,000 个可检索块，并发 1、4、8，各格至少三轮、每轮 100 次。区分同一语料的 SQL 检索对照、经公开 API 持久化准备快照的测量、独立保留文档族的成绩。公开路由没有切换检索通道的请求开关。v1 语料中有重复的查询及不同的期望出处，旧数据保留于原路径；SQL v1 的服务端 CTE 计时不足以描述查询延迟。v2 的数据、测量口径、是否达到冻结阈值及已知限制以[Core-A 验收报告](VERIFICATION-CORE-A.md)为准。[冻结判据](core/CORE_ACCEPTANCE_SPEC.md)


## v0.3.0 执行与制品

在 Linux/WSL 和实际 PostgreSQL 上运行。每个样本经认证 HTTP 上传一份内容不同的 4 MiB 正常材料，检查实际后端为 file_sha256，读取后重新核对所有字节的摘要，执行一次匹配校验，再取消一次已启动的进程。启动延迟取自 OS 进程创建调用；CPU 时间与峰值 RSS 取自子进程的 wait 统计。取消计时从发送取消请求至观察到终态并确认进程消失。读写吞吐包含 HTTP、授权、读前校验或持久化登记；报告中注明实际承载文件系统。

```sh
python3 integration/runtime_benchmark.py --rounds 5 --samples 10
AEGIS_TEST_TMPDIR=/var/tmp python3 integration/runtime_benchmark.py --rounds 5 --samples 10
python3 integration/platform_benchmark.py --jobs 120 --concurrency 8 --claim-rounds 12 --claim-contenders 16
python3 integration/research_benchmark.py --samples 100
go test ./internal/workflow -run '^$' -bench BenchmarkMock -benchtime 100000x -benchmem -count 3
```

平台队列和图查询各运行三轮。队列对照从 ab2c7a7 构建 v0.2.0，使用相同机器和队列参数。图测试使用 100、1000、10000 个节点，各运行 1、4、8、16 并发。样本数较少时 P95/P99 受单次波动影响，分别报告每轮分位、吞吐、正确性以及跨轮区间。历史 SHA-256 微基准单独保存。[v0.3.0 测量结果](benchmarks/v0.3.0/REPORT.md)

## 持续运行

用两个独立 PostgreSQL 集群、服务与文件库分别运行 1800 秒、3600 秒，循环确定性成功、摘要不符及取消。每约 30 秒保存采样并核对数据库终态计数，检查长期未结束的事务、连接数、存活工具进程、暂存文件与 blob 临时文件。相对初次样本 RSS 增长容差为 128 MiB、服务描述符增长容差为 16，连接数上限 12。退出后再查数据库连接与进程。完整经过指定的工作负载时长，最终清理通过，检查点达到 passed，才能计入长稳通过。

```sh
python3 integration/endurance_v030.py --seconds 1800 --output "$NEW_30M_JSON"
python3 integration/endurance_v030.py --seconds 3600 --output "$NEW_60M_JSON"
python3 integration/endurance_status.py "$NEW_30M_JSON" "$NEW_60M_JSON"
python3 integration/endurance_status.py --require-complete "$NEW_30M_JSON" "$NEW_60M_JSON"
```

从相同 Linux 环境读取检查点。普通检查遇到失败、停更或进程消失返回非零，正常在跑会显示已运行秒数；验收模式还要求两项都已完成。

## 验收对象

输入为 UTF-8 文本 `AEGIS immutable material`，无换行。固定模拟器输出如下。

```text
sha256:93723cf03e3116bdf2b8b16a649de30683050f5afd72eb0a8bd22e84a7c8be97
```

每轮使用新的 PostgreSQL 数据目录、随机本地端口和独立进程。数据库时钟负责租约，测试仅在中断场景内将该任务租约调到过去。重放比较业务字段，随机令牌、端口、事件时间和数据库自增 ID 不参与比较。

| 场景 | 故障或输入 | 必须观察到 |
| --- | --- | --- |
| 身份和边界 | 无效令牌、伪造 actor 字段、跨项目材料、viewer 写入 | 分别拒绝，其他项目的材料无法成为证据或任务输入 |
| 持久化 | 同一 schema 初始化两次、登记材料与注记 | 两次初始化成功，快照保留正文及来源材料 ID |
| 审计一致性 | 让数据库拒绝一条审计写入 | 对应材料写入也回滚 |
| 审计分页 | 第一笔事务先分配 ID，提交前第二笔尝试写入 | 同项目后写者等待，恢复后游标可读到下一事件 |
| 并发 | 两个编辑请求领取同一任务 | 一次 200 和一次 409，attempt 为 1 |
| 中断 | 强制结束服务进程，PostgreSQL immediate 停机后重启 | 任务仍为 running，变更租约后旧尝试被拒绝，新尝试为 2 |
| 重放 | 用新尝试完成两次 | 最终 succeeded，一次完成事件，主项目共 9 条事件，摘要匹配 |
| 阶段通过 | 从空库独立运行三轮 | 每轮通过全部断言，最终规范化 JSON 相同 |

执行入口为 `python3 integration/acceptance.py`，具体环境见 README。程序异常或退出码非零即判该轮失败。调度竞争只比较结果集合，无需固定线程先后。测试在专用临时库中实施故障，故障注入只存在于测试代码。

## v0.1.1 平台测量

使用真实 loopback HTTP、单机 Go 服务和隔离的 PostgreSQL。每轮创建新库。两组项目分别运行手动入队/竞争领取和四槽位自动派发。固定输入、并发、采样窗口和预期正确性，测量过程不依赖真实 AI。运行 `python3 integration/platform_benchmark.py --jobs 120 --concurrency 8 --claim-rounds 12 --claim-contenders 16`，标准输出为 JSON。

持久化入队从客户端发出请求计到收到 201。竞争请求在 barrier 汇合后发出，延迟样本包含每次成功和预期的 409，轮次吞吐计入轮次准备和状态读取。每轮竞争须恰好一个领取成功。自动队列统计客户端提交至观察到成功的时间，轮询从整批提交完成后开始。另取数据库 created_at 至 updated_at 作为入队事务开始到终态更新的观测。报告 P50/P95/P99、吞吐、审计条数与结果摘要；任一正确性断言失败即中止该次报告。[实测记录](VERIFICATION-v0.1.1.md)

## 摘要微基准

```sh
go test ./internal/workflow -run '^$' -bench BenchmarkMock -benchmem -benchtime 100000x -count 3
```

记录 CPU、GOOS/GOARCH、Go 版本、每次耗时和分配量。该微基准测量固定材料的摘要计算。跨机器比较时保持输入、迭代次数和并发配置一致，同时单列机器和工具链差异。v0.1 的发布判据采用上表中的一致性断言，吞吐和延迟的服务级目标留到 v0.8 按实际负载制定。

## 人工专业验收

验收人使用两种项目角色走一遍示例，从快照中找到证据的原始材料，再对照审计定位提交、领取和完成者。对恢复前后的材料摘要做独立计算，核实重放只产生一次完成事件。记录测试版本、环境、审核人、日期、通过项和遗留意见。模拟器输出只验证输入一致性，安全发现的专业结论需另行提供领域证据。本轮签收状态见验证记录。

## v0.2.0 图与平台基准

图基准在一个本地临时 PostgreSQL 集群和活跃数据库中依次跑完 12 格；每格创建新项目，但不重启数据库。节点数为 100、1,000、10,000，并发为 1、4、8、16。每格通过 SQL 预置一半 asset、一半 exploration 节点、`N-2` 条固定端点版本的边和 `N/2` 条 observation/evidence 关联；该 SQL 夹具、约束检查及 `ANALYZE` 均在 HTTP 计时窗口之外。每项操作采 100 个客户端单调时钟往返样本，以最近秩计算 P50/P95/P99 和操作吞吐。操作包括创建、读取、更新、邻接查询、证据分页和逻辑归档。读取是 viewer GET 请求，不执行写审计；其延迟不包含审计写入。各格执行正确性断言，失败时采集器以非零退出。

平台基准沿用 v0.1.1 中持久化入队、领取竞争、自动处理端到端延迟和吞吐的计时边界。配对基线从提交 `f2e4f13` 用 `git archive` 导出临时源码快照，在相同环境中运行同一平台采集命令。领取尝试吞吐包括预期的 409；成功领取吞吐只计算赢家。自动处理端到端时间从入队请求开始至首次观察到 `succeeded`，包括排队和轮询发现延迟。配对实测仅描述两次运行的差异，不能证明某项代码改动导致了差异。

在 AEGIS 仓库根目录使用 Bash 运行三项采集：

```sh
mkdir -p docs/benchmarks
python3 integration/research_benchmark.py --samples 100 > docs/benchmarks/v020-graph.json
python3 integration/platform_benchmark.py --jobs 120 --concurrency 8 --claim-rounds 12 --claim-contenders 16 > docs/benchmarks/v020-queue.json

baseline=$(mktemp -d)
trap 'rm -rf "$baseline"' EXIT
git archive --format=tar f2e4f13 | tar -xf - -C "$baseline"
(cd "$baseline" && python3 integration/platform_benchmark.py --jobs 120 --concurrency 8 --claim-rounds 12 --claim-contenders 16) > docs/benchmarks/v011-paired.json

python3 integration/benchmark_report.py
```

生成器默认从 `docs/benchmarks` 读取输入并将报告写回该目录，不需要仓库外的文件。传入 `--source-dir PATH` 时可从临时目录读取，并将 JSON 证据复制到 `docs/benchmarks`；源与目标相同时会跳过复制。生成前它会校验 12 格、六项操作样本及配对负载/环境和正确性。报告包含源 JSON 的 SHA-256。100 个样本只给出描述性分位数，不构成置信区间。结果仅代表本次单机 WSL2 与隔离数据库配置，不是生产环境性能承诺或服务级目标。
## v0.4.0 会话基准

在 Linux 或 WSL 的仓库根目录运行 `python3 integration/agent_benchmark.py --rounds 3 --samples 10`。各轮单客户端依次测量运行时初始化、授权与持久化来源读取及快照编译、纯提示词编译、空目录首次注册、HTTP 会话提交到持久化确认、提交到观察到终态。每次首次注册使用空 v5 数据库副本，复制数据库及建立连接的时间排除在组件计时之外。会话 HTTP 路径包含本机网络、鉴权与数据库提交。终态观测包括轮询等待。

保留每个样本的秒数、每轮 P50/P95/P99、样本数除以总耗时的串行速率、环境和正确性核对。短批次的高分位数接近最慢样本，多轮给出离散范围。各阶段基准使用不同负载，跨版本趋势需专门的配对实验。[数据与复测](benchmarks/v0.4.0/REPORT.md)

## v0.6 Preview 公共查询与图谱分页

公共查询在一次性 PostgreSQL 实例与真实 Go 服务上运行。九个列表或状态接口各按并发 1、4 测三轮，每格 24 次，计入鉴权、HTTP 与 JSON 解码。每次结果都与同一身份在固定数据上的预读快照比较。每格保留所有样本、最近秩 P50/P95/P99 和整格吞吐。浏览器另以 10,000 个节点与 9,998 条有向边测三轮，分别记录 50 个节点出现在列表、下一页出现以及固定版本邻接图可见的时间。测量含本机网络和浏览器等待。复测命令与环境见[工作台验收报告](VERIFICATION-v0.6-PREVIEW.md)，各轮读数见[公共查询 JSON](verification/v0.6-preview/public-query-benchmark.json) 和[浏览器 JSON](verification/v0.6-preview/graph-render.json)。

## Core-A.1 检索消融与盲测

固定查询的 G0/G1/G2 配对数据、独立自然问句、两种压力集及授权拒绝独立归档。固定题按题去重，实际请求保留并发排程中的重复。10,000 份材料另以轮换策略顺序独立测量「准备回执」和「准备＋取全页出处＋校验」两条路径，两者包含的 HTTP 操作不同。逐样本结果、资源口径、失败尝试及复算命令见 [Core-A.1 验收报告](VERIFICATION-CORE-A1.md)。

## 双线工程实测

固定语料区分必要来源、等价来源、版次和无答案；另以 100、1,000、10,000 篇可检索资料，1/4/8 并发、每格 3×100 个请求测有鉴权的 G7 检索与快照持久化。 [原始测量和分母](VERIFICATION-CORE-A3.md)

记录不可变工厂清单装配和固定来源文档会话的接纳、追加、客户端观测等待。真实本地模型样例与确定性短批次分列。 [原始测量和分母](VERIFICATION-CORE-B.md)

## Core-C.0 联调的测量边界

---

## E01 · 科研评测统一契约（2026-12-26 冻结版 `eval-score@1`）

> 适用范围：静态配对鉴别评测（PrimeVul Paired、NIST Juliet 1.3 双构建 `source / elf-symbolic / elf-stripped`）及同模型架构对照/消融评测（E02）。本节补充统一统计口径，不替换上方既有平台与子系统微基准规范。

### 1. 强制评分不变量（`uniform_non_refuted_completed_only@1`）

由 [integration/eval_score.py](../integration/eval_score.py) 强制执行，所有配对评测必须满足：

1. **未完成样本绝不计为阴性（Safe/TN/FN/P-B）**：仅终态属于 `{"finished", "completed"}` 的运行进入分类分母；`blocked / failed / timeout / unknown` 单独计入 `incomplete_samples`、`incomplete_states` 与 `completion_rate`，禁止用中断样本抬高 TN 或压低误报率。
2. **零成果报告绝不计为“100% 证据完整”**：无 Finding 的已完成运行返回 `evidence_complete = None`；`evidence_complete_rate` 仅在 `evidence_samples_with_findings > 0` 时计算并强制披露分母 `(n)`，无成果时报告 `n/a (0)`。
3. **双模式采用一致正例判定口径**：`baseline` 与 `aegis` 主口径均以 `findings_non_refuted > 0`（总入账数减去被 Verifier 主动 `refuted` 数）判正，防止未复核 Finding 被静默丢弃为安全；严格复核口径（`verified_only`：`confirmed + downgraded > 0`）作为独立并列指标输出，不得替代主口径。
4. **零真值泄密与样本披露**：打包盲测快照严禁包含 CVE/CWE 编号、提交说明、`bad/good/vulnerable/patched` 命名或原始标注；任何报告必须显式披露 `dataset`、样本对数 `N`、`sampling_rule`、`context_level / track`、Git SHA、资源与成本（来自 SQL Provider 账本，未知值不得置零）、`credential_leak_check` 状态；当 `complete_pairs < 50` 时自动附带小样本烟测警示（禁止外推通用检出率）。
5. **首次结果与失败样本保留**：严禁删除失败/阻塞样本或事后放宽评分标准来制造通过结论；修补后重跑必须以独立运行目录归档并与首次结果并列呈现。

### 2. E02 同模型架构对照与消融分组契约

后续开展架构收益分析时，必须在**冻结样本集、同一基础模型与推理档位、同一预算上限、同一 `eval-score@1` 评分器**条件下并列记录：

| 对照组 | 评价变量 | 必须输出的独立指标 |
|---|---|---|
| `Baseline` | 单 Agent + 直接工具（无委派/无黑板/无 Verifier） | 完成率、`P-C / P-V / P-B / P-R`、`Precision / Recall / F1 / FPR`、`verified_only` 指标、`Evidence% (n)`、SQL Token/缓存命中率/费用/耗时、失败原因分布 |
| `AEGIS-NoVerifier` | 多角色委派 + 上下文/黑板/图谱（关闭独立复核） | 同上（剥离多角色分工与图谱/黑板相对单 Agent 的独立贡献） |
| `AEGIS-Full` | 完整协作 + 独立对抗 Verifier（`require_verifier=true`） | 同上 + Verifier `confirmed / refuted / downgraded / unverified` 分布（量化独立复核对误报压降与成本的净影响） |

**声明边界**：工程测试通过（L2）与受控/小样本实弹通过（L3）不得宣称为通用真实软件检出率（L4）；独立模型复核 `confirmed` 永远不等同于具名人工正式签收。

本次复核显式来源、网络接收端消息、数据库恢复、浏览器交互及历史回归。G0–G8 保留原冻结策略及测量。单份手册的本地模型输入与输出可复算；回答质量的总体分母、无答案题及版本冲突将由 C.3 的独立协议采集。[阶段证据](VERIFICATION-CORE-C0.md) · [分期评测](core/CORE_C_IMPLEMENTATION_PLAN.md)

## Core-C.2 配对信息保留

两组从同一 C.1 历史出发，固定问题、资料版本及部署。最终请求按原生模板及 Tokenizer 复算，另行记录模型原始回答、服务进程资源和重复计数耗时。[冻结门槛](core/CORE_C2_DESIGN.md) · [配对结果](verification/core-c2/paired-measurements.json) · [金标及出处](verification/core-c2/summary-and-gold.json)
