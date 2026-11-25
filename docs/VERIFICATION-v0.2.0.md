# AEGIS v0.2.0 工程验收

2026-11-25，在已有开发仓库核对分支和 Git 对象后，从干净的 `dev/v0.1.1-kernel`（`f2e4f13`）建立 `dev/v0.2.0-research-state`。本次测试只使用临时 PostgreSQL 集群和自制 Widget 手册。所有记录均对应本地版本。工程验收已通过，可开始 v0.3.0 设计。人工专业签收待完成。

## v0.2.0 验收矩阵

| 验收项 | 结果与证据 |
| --- | --- |
| 1. 材料、证据与制品 | **通过。** 沿用原项目、材料、证据 ID。材料快照返回正文 SHA-256。制品原始字节、文件名、版本和摘要同库存储。测试核对二进制和空文件、路径形式文件名、1 MiB 边界以及越界拒绝。两个并发追加仅一个成功，旧内容可按版本取回。[存储实现](../internal/artifact/store.go) · [制品回归](../integration/artifact_cases.py) |
| 2. 两张图、来源与项目隔离 | **通过。** 软件组件和文档归入 asset，研究目标、观察、事实、假设及结论归入 exploration。节点修订固定制品版本，边固定两端版本。实测跨图和跨项目引用拒绝、过期版本冲突、并发更新一胜一败、分页以及归档后历史保留。[约束](../internal/bootstrap/migrations/003b_graph.sql) · [图回归](../integration/graph_cases.py) |
| 3. Finding、Review、目标验收 | **通过。** 模拟任务计算出预期 SHA-256 后，Finding 仍为 candidate。具名 owner 才能提交 confirmed、refuted 或 insufficient；确认或反驳必须引用对应观察、证据和方向正确的关系。验收绑定当前已确认复核和目标版本。随后改判能使旧验收失效，三次判断仍可分页重读。[复核实现](../internal/research/store.go) · [全流程测试](../integration/research_acceptance.py) |
| 4. API、事务与审计 | **通过。** 制品、节点、关系和研究状态经真实 HTTP 服务读写；节点支持增删改查，制品、证据链接、边、复核和验收按只增语义保存。项目角色、游标、过期 revision、重复提交、并发复核均有回归。数据库注入审计拒写后，Finding revision 和复核历史一起回滚；随后成功请求的 actor、动作和对象在审计中各出现一次。[API](INTERFACE_CONTRACTS.md) · [全流程测试](../integration/research_acceptance.py) |
| 5. 历史数据库升级与备份恢复 | **通过。** 从本地 Git 构建 v0.1.1 二进制，经旧 API 创建成员、材料、证据及 blocked/queued 任务，含非零 revision 与真实幂等键。升级前后逐行核对六张业务表的全部旧列，重放原提交键返回原任务，在旧材料上新建制品成功。第三段 DDL 注入冲突时版本和旧数据保持 v2，移除故障后重试成功。升级前 dump 恢复至独立空库并用旧程序复读。人为停用复核保留触发器后，v3 服务拒绝启动。[迁移检验](../integration/migration_v3.py) · [操作说明](MIGRATIONS.md) |
| 6. 端到端、恢复与旧接口 | **通过。** 从固定手册到图节点、证据、候选发现、owner 复核和目标验收。对 v3 先做备份并恢复到独立数据库，再终止服务并立即重启原测试数据库。两条路径均用 API 比对制品原始内容、节点旧版本、关系、证据链接、复核、验收及审计。原 v0.1.1 套件在三个新集群通过，含一轮带 Go 竞态检测。[研究档案](../integration/research_acceptance.py) · [旧内核验收](../integration/acceptance.py) |
| 7. 节点梯度与配对调度 | **通过。** 100、1,000、10,000 节点分别在 1、4、8、16 并发下运行。每格六项 API 操作，每项 100 次，共 7,200 次计时请求，12 格正确性断言全部通过。另从 `f2e4f13` 构建旧版本，在相同环境与负载下与新版本作调度对照。两版自动队列均 120/120 成功，各 12 轮竞争每轮一个赢家。[完整性能报告及原始 JSON](benchmarks/REPORT-v0.2.0.md) · [复测规范](BENCHMARK_SPEC.md) |

## v0.1.1 原 11 项回归

| 原验收项 | 本轮核查 |
| --- | --- |
| 独立项目和技术栈 | Go 模块校验、构建通过，服务进程使用真实 PostgreSQL 18.6。 |
| 架构和 ADR | 已核对现有执行边界和事务模型，并记录存储、双图与复核决策。[ADR 0003](adr/0003-research-state.md) |
| 领域模型 | 历史项目、成员、材料、证据、任务和审计经 v1/v2 数据库升级与恢复后可读。 |
| 工作流状态机 | 原六种状态、显式恢复、取消与过期操作员 revision 通过旧套件。 |
| 持久化调度 | 静止服务重启后重新扫描授权项目，过期租约可重领，阻塞或取消任务不被领取。 |
| 模拟 Worker | 固定输入摘要正确。执行中角色降级、取消、执行失败和停机均有真实数据库测试。 |
| PostgreSQL 与迁移 | 空库初始化和重放、历史 v1→v3 和 v2→v3、独立恢复库和未知版本拒绝均通过。 |
| 权限与审计 | 项目隔离、角色、事务回滚、审计游标提交顺序和幂等任务重放通过。 |
| 故障恢复 | 强制终止服务、数据库立即重启、过期 attempt 拒绝和重复完成幂等通过。三次主场景均为 attempt 2、9 条事件及相同摘要。 |
| Benchmark 基础设施 | 原 SHA-256 微基准独立运行，三次为 232.8、221.7、221.1 ns/op；平台读写与队列计时另见实测报告。 |
| 后续扩展接口 | 代码核对保留本地 Executor、Catalog、Workflows 和审计读取接口。本轮验收至接口层，跨设备通信未测。 |

## 环境与复现

WSL2 Ubuntu，linux/amd64，Intel Core i9-14900HX，32 个逻辑 CPU。Go 1.26.8、PostgreSQL 18.6、Python 3.14.4。以普通用户从仓库根目录执行，使用临时私有 Unix socket 和 loopback HTTP。旧版本测试需要仓库内的 `dcb09c4` 与 `f2e4f13` 两个 Git 对象。实测控制台输出按运行顺序保存在 [测试日志](verification-v0.2.0.txt)。

```sh
export PATH=/usr/lib/go-1.26/bin:$PATH
export PGBIN=/usr/lib/postgresql/18/bin
go run ./cmd/aegis version
go mod verify
test -z "$(gofmt -l cmd internal integration)"
go vet ./...
go vet -tags integration ./integration
go test -race -count=1 ./...
python3 integration/research_acceptance.py
python3 integration/migration_v3.py
python3 integration/migration.py
python3 integration/acceptance.py
GOFLAGS=-race python3 integration/research_acceptance.py
GOFLAGS=-race python3 integration/acceptance.py
python3 integration/acceptance.py
go test ./internal/workflow -run '^$' -bench BenchmarkMock -benchmem -benchtime 100000x -count 3
python3 integration/research_benchmark.py --samples 100
python3 integration/platform_benchmark.py --jobs 120 --concurrency 8 --claim-rounds 12 --claim-contenders 16
```

以上命令通过，版本输出为 `0.2.0`。普通 Go 单测以 workflow 包为主。黑盒套件实际构建服务、经 HTTP 鉴权并执行 PostgreSQL 事务；旧内核套件还调用带 integration 标签的 Go 测试。带竞态检测的两轮设置了单独的 GORACE 日志目录，退出时其中没有竞态报告。配对调度均使用 8 个入队客户端、4 个自动 Worker、12 轮 × 16 个手动竞争者，原始 JSON 包含详细计时边界。

## 复核发现、未验证范围与下一版本

- 独立代码审查发现，最初只核对证据链接所属项目，同项目的无关证据也能用于确认。已把复核收紧到特定观察版本与结论版本之间的 supports 或 contradicts 边，并在复核记录中保存 edge_id。回归明确拒绝无证据、指向其他节点、结论版本不符和反驳时只有支持关系四种情况。
- 本轮没有未解决的工程测试失败。归档后历史保留，单制品版本最多 1 MiB，一次确认或反驳引用一条主证据链接。数据库和主机管理员属于信任边界。关系的语义、证据是否充分、目标是否满足仍由研究人员判断。
- 未验证生产库升级时长、长时压力、跨机器性能、原地 schema 降级或备份点后的增量合并。性能结果是同一台机器的一次配对观测。
- **可进入 v0.3.0 设计。** 人工专业签收待项目负责人完成。本地提交只覆盖 v0.2.0 研究档案和相应工程验收。
