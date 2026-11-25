# AEGIS

AEGIS 是单机运行的安全研究档案与复核平台。当前代码版本为 **v0.2.0**、数据库 schema 为 **v3**。它在原有项目、成员、材料、证据、模拟工作流和审计内核上，增加了带版本的制品存储、双图、证据链接、研究发现、owner 复核及目标验收。

当前版本用于验证研究状态能否按项目隔离、保留来源版本并复核历史。它不执行图节点或边，也不运行真实安全分析工具；工作流执行器仍是对登记材料正文计算 SHA-256 的确定性模拟器。**自动化工程验收与人工专业签收是两项工作：人工签收仍待完成。**

## 从哪里开始

- [架构与模块边界](docs/ARCHITECTURE.md)、[领域模型](docs/DOMAIN_MODEL.md)、[ADR 0003：研究档案设计](docs/adr/0003-research-state.md)
- [HTTP 接口契约](docs/INTERFACE_CONTRACTS.md)、[制品存储](docs/ARTIFACTS.md)、[双图接口](docs/GRAPHS.md)
- [迁移与恢复](docs/MIGRATIONS.md)、[产品与版本路线](docs/ROADMAP.md)
- [v0.2.0 验收记录](docs/VERIFICATION-v0.2.0.md)、[Benchmark 规范](docs/BENCHMARK_SPEC.md)、[历史 v0.1.1 验收](docs/VERIFICATION-v0.1.1.md)

## 当前功能入口

所有 HTTP 请求使用 Bearer token 和项目角色授权。项目内新增的制品、图、证据链接、Finding、复核、目标验收和审计事件均通过数据库事务与审计记录一起提交。

- **来源与制品**：原有材料和证据注记；制品按原始字节保存在 PostgreSQL `BYTEA` 中，每版本最多 1 MiB，返回 SHA-256。文件名仅作显示字段。
- **Asset Graph**：记录 component、document 节点及其依赖、包含和文档关系。
- **Exploration Graph**：记录 goal、observation、fact、hypothesis、conclusion 节点及研究关系。节点版本固定引用制品版本；边固定两端节点版本。
- **证据与结论**：ObservationEvidence 将观察版本与同一材料的原始证据相连；Finding 固定引用目标和结论版本；owner 逐次记录具名复核，并可对当前确认结果作目标验收。
- **模拟工作流**：保留任务状态、租约、重试、后台派发与审计。任务状态不会自动形成研究 Finding 或人工验证结论。

REST 路由、请求字段、权限、游标分页和状态码以[接口契约](docs/INTERFACE_CONTRACTS.md)及专项说明为准。

## 本地运行

在 Linux 或 WSL 普通用户环境运行。需要 Go 1.23 或以上、Python 3 和 PostgreSQL 服务端工具；实测工具链与逐项结果见 [v0.2.0 验收记录](docs/VERIFICATION-v0.2.0.md)。首次构建按 go.mod/go.sum 获取依赖。以下脚本各自使用专用临时 PostgreSQL 数据目录或数据库，适合本地工程验收：

```sh
export PATH=/usr/lib/go-1.26/bin:$PATH
export PGBIN=/usr/lib/postgresql/18/bin
python3 integration/acceptance.py
python3 integration/migration.py
python3 integration/migration_v3.py
python3 integration/research_acceptance.py
python3 integration/research_benchmark.py --samples 100
```

`acceptance.py` 覆盖原内核；`migration.py` 从历史 v1 起点升级并检查旧版恢复；`migration_v3.py` 使用 v2 历史二进制检查 v2→v3 迁移、失败回滚与恢复；`research_acceptance.py` 覆盖制品、双图、研究复核及备份恢复。`research_benchmark.py` 是固定数据集的本地测量工具，其负载和解释边界见 [Benchmark 规范](docs/BENCHMARK_SPEC.md)。工程脚本通过不代表人工专业签收，也不构成正式发布批准。

查看程序版本：

```sh
go run ./cmd/aegis version
```

v0.1 的数据库应先停止旧服务并备份，再用新版运行 `go run ./cmd/aegis migrate`。迁移与恢复注意事项见 [MIGRATIONS.md](docs/MIGRATIONS.md)。

## 使用本地数据库

以下示例在 WSL shell 中运行。数据库管理员预先创建专用空数据库 `aegis_local`，并将其所有权分配给应用账户。示例假设账户可通过本机 PostgreSQL 默认 Unix socket 和 peer 认证连接；本机配置不同则调整 DSN。

```sh
export AEGIS_DSN='dbname=aegis_local host=/var/run/postgresql sslmode=disable'
export AEGIS_IDENTITIES="$(mktemp)"
export TOKEN="$(python3 -c 'import secrets; print(secrets.token_urlsafe(32))')"
python3 - <<'PY'
import hashlib, json, os
with open(os.environ["AEGIS_IDENTITIES"], "w") as f:
    json.dump({"researcher": hashlib.sha256(os.environ["TOKEN"].encode()).hexdigest()}, f)
PY
go run ./cmd/aegis migrate
go run ./cmd/aegis serve
```

妥善保管令牌、身份配置和数据库连接信息。身份配置应放在持久私有目录，数据库登录凭据只交给服务端。更换令牌后重启服务以加载新摘要。数据库管理员和能够控制该服务进程的主机管理员属于本阶段信任边界。

持有同一令牌的终端可创建项目：

```sh
curl --fail-with-body -sS http://127.0.0.1:8701/v1/projects \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"name":"证据复核练习"}'
```

请保留项目 ID，以及后续登记材料、制品和任务时返回的 ID；其他接口按这些 ID 查询。

## 工程来源与职责

本轮在独立工作目录实现。ARTEX 仅作背景参考，复用代码清单为空。引入第三方源码时，先记录来源仓库、版本、文件、许可证与声明义务。领域和接口决策由架构负责人维护；实现按契约完成，独立审查和可重复程序负责工程核验；研究人员负责解释证据并完成人工专业签收。
