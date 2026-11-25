# v0.3.0 本地工程验收

2026-11-25，分支 `dev/v0.3.0-execution-runtime`。实现提交 `3fa9f0e7ce609284e6e161fcf6da7b6ca78219d4`，基线 `ab2c7a7`。本阶段完成档案流式存储、受控本机校验和证据联合复核。阶段范围与长期产品路线分别记录。工程短测已通过。30 分钟与 1 小时长稳以各自的最终检查点判定；人工专业签收待完成。

## 验收矩阵

| 验收项 | 状态 | 实测证据与观察 |
|---|---|---|
| P0 独立 Blob Store 与历史版本 | 通过 | 以 64 KiB 块上传并读回 64 MiB，核对总长和 SHA-256。新旧接口读取同一小版本，旧 BYTEA、PG 分块与外置版本均能回读。项目隔离、精确上限、并发配额和调低上限后的历史读取均通过。[大文件](../integration/large_blob_v030.py) · [兼容与配额](../integration/blob_v030.py) |
| 文件与数据库登记及异常清理 | 通过 | 实际 512 KiB 私有 tmpfs 写满时登记回滚；损坏文件在输出前被拒；断流、SQL 审计失败、上传中进程死亡均有故障用例。维护锁保护对账，只清理无引用对象和受管临时文件。[存储契约](BLOBS-v0.3.0.md) |
| P0 多证据复核 | 通过 | 同时保留支持与反驳证据，owner 给出明确判断和理由。并发更新按 revision 排他，改换集合使旧验收失效，历史判断可回读。无证据确认、集合生效后的旧接口绕过、错误项目与方向均被拒。审计拒写触发事务回滚。[复核用例](../integration/multireview_v030.py) |
| Execution、Environment、独立权限 | 通过 | 环境登记固定工具版本、摘要、容量和条件。缺少单独执行授权时请求被拒；授权变更后旧代次失效；重复键返回原 ID，参数变更冲突。运行成功后原 Finding 保持 candidate。[接口](EXECUTION-v0.3.0.md) · [验收](../integration/runtime_v030.py) |
| 进程控制与运行日志 | 通过 | 自制正常材料触发相符、摘要不符（exit 1）、超时、取消、权限降级和工具不可用。CPU、RSS、退出状态及日志进入运行记录。有效校验输出、原始证据和终态审计一起提交。审计故障回滚产物。[执行实现](../internal/execution/run.go) |
| 服务重启、暂存耗尽 | 通过 | 实际 SIGKILL 服务后子进程消失，匿名输入自动回收；重启将未知结果记作 interrupted，同键重放保留原 ID。第二个活跃服务不会接管现存执行。64 KiB 私有暂存盘产生真实 ENOSPC。[故障用例](../integration/runtime_v030.py) |
| 独立容器实验 | 通过 | 以本地 scratch 镜像运行相同校验器，验证容器内有效身份、capabilities、禁止提权、loopback、只读根及 cgroup 限额；分别验证符合与不符的退出码和实际摘要，检查容器及镜像清理。[实验](../integration/container_v030.py) · [探针](../integration/container_probe/main.go) |
| v3→v4 历史升级及恢复 | 通过 | 从 ab2c7a7 构建旧程序，通过旧 API 创建真实含复核与验收的数据；逐表核对历史列，复读旧 API。后段 DDL 冲突回滚至 v3；升级前备份在独立库由旧程序读取。[迁移演练](../integration/migration_v4.py) |
| 数据库与 Blob Store 一致恢复 | 通过 | 活动上传期间备份等待同一维护锁。以导出的快照和内容清单成对恢复，回读历史数据和外置字节。损坏对象、不完整清单在提交前被拒；并发恢复只有胜方发布目录。原地 schema 降级及备份点之后的补录另列下表。[备份恢复](../ops/blob_backup.py) |
| v0.1.1 / v0.2.0 回归 | 通过 | 原内核恢复、持久化派发、旧 attempt 拒绝、授权与审计回滚；旧制品、双图、跨项目、复核、目标验收及重启。v1 与 v2 真实历史起点均再次升级至当前 v4，升级前备份由对应旧程序复读。[完整命令与输出](benchmarks/v0.3.0/regression.txt) |
| 重复 Benchmark | 已测 | 运行时、制品及取消在 tmpfs 和 ext4 各五轮；新旧版队列与图回归各三轮。保存原始数据、P50/P95/P99、吞吐与正确性。[测量报告](benchmarks/v0.3.0/REPORT.md) |
| 1800 / 3600 秒持续运行 | 已启动，待终态 | 两个私有 PostgreSQL 集群分别运行成功、预期不符及取消任务。逐次比对持久化记录，每约 30 秒采样连接、RSS、描述符、进程、活动执行和暂存文件。9 秒试跑已校验最终资源回收。正式运行以分支外检查点为准，下一轮构建先检查其状态。[负载](../integration/endurance_v030.py) · [状态读取](../integration/endurance_status.py) |

## v0.2.0 遗留项

| 遗留项 | 处理状态 | 证据或边界 |
|---|---|---|
| 单制品版本 1 MiB | 已解决 | 大文件走受配额约束的流式接口；旧 JSON 继续支持原有大小。64 MiB 实测见上表 |
| 每次判断仅一条主证据 | 已解决 | 集合历史、支持与反驳、验收失效及旧复核回读均有真实数据库回归 |
| 备份无法涵盖外置字节 | 已解决 | 维护锁、共享快照、库身份和逐文件摘要协调数据库与目录恢复 |
| 长时压力与资源回收 | 部分解决 | 已建立 30/60 分钟独立持续负载和失败检查。最终结果随检查点更新 |
| 短批次和跨机器性能 | 部分解决 | 同机 tmpfs 与 ext4 分别重复五轮并保存分布；跨机器、生产设备与实际并发负载延期处理 |
| 生产规模迁移时长 | 延期处理 | 已验证真实版本和旧数据结构的测试库，尚无经授权的生产规模副本与停写窗口实测 |
| 原地 schema 降级、备份点后增量合并 | 延期处理 | 提供向前事务迁移与迁移前独立恢复。程序回退后只可连接兼容版本库。[兼容边界](MIGRATIONS.md) |
| 主机和数据库管理权限 | 延期处理 | 当前部署信任服务账户及主机和数据库管理员，未做对特权运维人员的隔离验收。[ADR](adr/0004-local-runtime.md) |
| 证据充分性、目标范围、专业签收 | 待人工签收 | 保留 owner 判断、理由、集合版本与目标验收历史。工程测试未代签任何实际研究结论 |

## 复现与后续构建

Linux/WSL 普通账号需要 Go、Python、PostgreSQL 服务端与客户端、支持 O_TMPFILE 的本地暂存目录、可用的用户和挂载命名空间以及本地 Docker daemon。环境为 WSL2 linux/amd64、i9-14900HX、32 个逻辑 CPU、Go 1.26.8、PostgreSQL 18.6。测试使用独立临时库。下面从仓库根目录运行。

```sh
export PATH=/usr/lib/go-1.26/bin:$PATH
export PGBIN=/usr/lib/postgresql/18/bin
soaks=../AEGIS-v0.3.0-endurance
sh integration/verify_v030.sh "$soaks/soak-1800.json" "$soaks/soak-3600.json"
python3 integration/endurance_status.py --require-complete "$soaks/soak-1800.json" "$soaks/soak-3600.json"
```

短回归包含 Go 依赖验证、vet（含 integration 标签）、race 单测、两个历史系列、迁移、联合复核、运行时、存储和容器测试。未启动持续测试的独立检出可单独运行 `sh integration/verify_v030.sh`。已启动的环境向其传入两个检查点，遇到失败、过期心跳或进程消失时以非零状态停止。原始输出中 PostgreSQL 的库存不一致错误来自刻意遗漏对象的反向用例，该用例随后检查新库为空且目标目录不存在。另外使用 `AEGIS_TEST_TMPDIR=/var/tmp` 在 ext4 重跑 `python3 integration/large_blob_v030.py` 和 `python3 integration/migration_v4.py`，均通过。其他测量命令见 [Benchmark 规范](BENCHMARK_SPEC.md)。

**v0.4.0 准入判断**　可进行设计评审；本报告保留 v0.3.0 长稳与人工签收两项开放状态。两个指定时长均通过后再更新工程准入结论；实际专业签收和发布决定由负责人记录。
