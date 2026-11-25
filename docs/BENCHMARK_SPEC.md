# Benchmark 规范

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
