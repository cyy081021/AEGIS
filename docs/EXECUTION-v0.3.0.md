# 本地执行接口 · v0.3.0

服务在 Linux/WSL 上运行固定版本的本地 SHA-256 校验工具。输入是当前项目中一个不可变的制品版本。服务先把验真的字节写入匿名文件，再将文件描述符作为工具的标准输入。文件名、材料内容和请求参数均无法指定程序或命令。模拟任务、真实工具进程、具名人工判断各自保留状态和历史。

## 启用本机环境

在本机管理员控制的私有目录中构建并固定校验器。以下命令在仓库根目录的 Linux shell 执行。请先配置数据库与身份文件。生产或长期使用时，把下面的目录放在持久、受保护、支持 Linux 权限的文件系统中。

```sh
umask 077
install -d -m 700 ./local-runtime ./local-runtime/blobs ./local-runtime/stage
go build -trimpath -o ./local-runtime/aegis-checksum ./cmd/aegis-checksum
export AEGIS_CHECKSUM_PATH="$(realpath ./local-runtime/aegis-checksum)"
export AEGIS_CHECKSUM_SHA256="$(sha256sum "$AEGIS_CHECKSUM_PATH" | cut -d' ' -f1)"
export AEGIS_STAGE_DIR="$(realpath ./local-runtime/stage)"
export AEGIS_BLOB_DIR="$(realpath ./local-runtime/blobs)"
go run ./cmd/aegis migrate
go run ./cmd/aegis serve
```

服务在启动时检查文件权限、Go 模块身份和 SHA-256，并固定打开的可执行文件描述符。每次启动执行前复查工具和匿名暂存条件。暂存文件系统需支持 `O_TMPFILE`。未配置校验器时，已有档案和模拟工作流仍可用。每个服务进程最多同时接纳两次真实执行。环境登记记录工具版本、摘要、OS、架构、CPU 数、并发容量、运行条件和初始健康状态。当前环境查询另行返回即时检查结果。

## HTTP 契约

下表路径相对 `/v1/projects/{project}`。身份来自 bearer token。请求、结果及审计都按项目隔离。

| 方法与路径 | 谁可以调用 | 输入与返回 |
|---|---|---|
| GET `/execution-environment` | viewer 及以上 | 200，返回环境登记和 `current_health` |
| PUT `/execution-grants` | owner | `{"actor":"editor","enabled":true}`，204。授予对象须持有项目写权限 |
| POST `/executions` | editor 或 owner，另须本人持有执行授权 | 下列类型化请求，202 和 `{"id":…}` |
| GET `/executions/{id}` | viewer 及以上 | 200，返回执行状态、原因、输入版本、环境快照、日志、资源统计、产物与证据 ID |
| POST `/executions/{id}/cancel` | 仍能访问项目的提交者，或 owner | 空请求体，204。可安全重复请求取消 |

```json
{"artifact_id":12,"artifact_version":1,"request_key":"manual-check-1","timeout_ms":10000,"pace_ms":0}
```

`expected_sha256` 可省略，也可为 64 个小写十六进制字符。填写时校验器比较预期与实测摘要。每 64 KiB 块的测试延迟 `pace_ms` 为 0–25，默认 0。`timeout_ms` 必填，范围 1–30000，覆盖输入准备与执行。`request_key` 为 1–100 个无空格的可打印 ASCII 字符，按项目和提交者去重。重放相同输入返回原执行 ID，变更参数返回 409。参数非法返回 400，权限不足返回 403，并发槽已满返回 429，环境不可用返回 503。请求者可读取原记录确认结果。

## 终态与证据

| 数据库状态 | 客户端应如何解释 |
|---|---|
| running / cancel_requested | 已接纳 / 已请求取消，可轮询直至 finished_at 出现 |
| succeeded | 工具正常退出，输出摘要与登记版本相符 |
| failed | 工具返回非零，或输入校验、暂存或运行条件出错。结合 reason 与 exit_code 解释 |
| timed_out / cancelled / revoked | 时间到、主动取消或执行授权已变更。进程组已停止 |
| interrupted | 进程失去持有者或终态事务无法提交。结果不确定；若需重做，人工明确提交新请求键 |

服务在执行期间检查授权代次，终态事务再次验证角色与代次。将成员降级后重新授权也会使旧执行失效。每次执行的数据库会话锁保护仍在运行的服务实例。重启或定期恢复只处理已经失去持有者的未完成记录。子进程配置父进程退出信号，输入的匿名文件在最后一个描述符关闭后回收。

标准输出、标准错误各限 64 KiB，记录退出码、启动及运行耗时、CPU 时间和峰值 RSS。正常完成的比对（含预期不符）保存原始标准输出制品及关联 Evidence。产物、证据、执行终态与审计在同一事务中提交。Finding 的状态由后续具名复核决定。容器实验单独验证其约束和清理，详见 [容器与工具](CONTAINER-v0.3.0.md)。
