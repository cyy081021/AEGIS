# AEGIS

方案 C 的独立安全研究平台。v0.1.1 提供单机 Go 服务、PostgreSQL 存储和本地 HTTP API。可以用一份材料演练从登记证据、领取任务到崩溃恢复与审计复核的完整过程。

## 从哪里开始

- [架构](docs/ARCHITECTURE.md)、[架构决策](docs/adr/0001-single-host.md)、[领域模型](docs/DOMAIN_MODEL.md)
- [HTTP 接口契约](docs/INTERFACE_CONTRACTS.md)、[工作流与恢复](docs/WORKFLOW_SPEC.md)、[版本路线](docs/ROADMAP.md)
- [Benchmark 规范与人工验收](docs/BENCHMARK_SPEC.md)、[v0.1.1 验收与实测](docs/VERIFICATION-v0.1.1.md)、[基线记录](docs/VERIFICATION.md)

## 跑一遍完整验收

在项目根目录用 Linux 或 WSL 普通用户执行。需要 Go 1.23 或以上、Python 3 和 PostgreSQL 服务端工具。本次实测版本见验证记录。首次构建按 go.sum 下载 Go 依赖。

```sh
# 本次 Ubuntu 安装路径，其他系统可使用已有 PATH 和 pg_config。
export PATH=/usr/lib/go-1.26/bin:$PATH
export PGBIN=/usr/lib/postgresql/18/bin
python3 integration/acceptance.py
python3 integration/migration.py
python3 integration/platform_benchmark.py
```

脚本在权限为 0700 的临时目录中建库，使用私有 Unix socket，启动真实服务进程。它会终止自己的进程、重启临时数据库、检查恢复结果并回收测试目录。成功时最后一行输出状态、尝试次数、审计条数和固定摘要。

查看应用版本可运行 `go run ./cmd/aegis version`。已有 v0.1 数据应先停止旧服务并备份，再执行 `go run ./cmd/aegis migrate`。启用自动派发需要设置 AEGIS_WORKERS 并授予相应项目权限。[部署决策](docs/adr/0002-kernel-v011.md) · [工作流配置](docs/WORKFLOW_SPEC.md) · [升级与恢复](docs/MIGRATIONS.md)

## 使用自己的本地数据库

以下示例在 WSL shell 中运行。由数据库管理员预先创建专用空数据库 `aegis_local`，将其所有权分配给应用账户。示例假设该账户可以使用本机 PostgreSQL 默认的 Unix socket 和 peer 认证。其他本机配置可调整连接字符串。

```sh
export AEGIS_DSN='dbname=aegis_local host=/var/run/postgresql sslmode=disable'
export AEGIS_IDENTITIES="$(mktemp)"
export TOKEN="$(python3 -c 'import secrets; print(secrets.token_urlsafe(32))')"
python3 - <<'PY'
import hashlib, json, os
with open(os.environ["AEGIS_IDENTITIES"], "w") as f:
    json.dump({"researcher": hashlib.sha256(os.environ["TOKEN"].encode()).hexdigest()}, f)
PY
go run ./cmd/aegis init
go run ./cmd/aegis serve
```

保管令牌、身份配置和数据库连接信息。实际使用时应将身份配置放入持久的私有目录，数据库登录账户只交给服务端。更换令牌后重启服务加载摘要。数据库管理员和有权控制该进程的主机管理员在本阶段的信任边界内。

在持有同一令牌的终端创建项目。请保留返回的项目 ID，以及之后登记材料和任务时返回的 ID，后续接口按这些 ID 查询。

```sh
curl --fail-with-body -sS http://127.0.0.1:8701/v1/projects \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"name":"证据复核练习"}'
```

## 工程来源与分工

本轮在独立工作目录从零实现。ARTEX 仅作背景参考，复用代码清单为空。未来引入第三方源码时记录来源仓库、版本、文件、许可证及声明义务，再决定是否引入。Go 依赖由 go.mod 与 go.sum 固定。

架构负责人维护领域与接口决策。Codex 按契约实现和修复。独立审查者检查实现与事务边界。确定性程序负责可重复判定，研究人员负责解释证据和专业签收。专业能力的授权、审计和判断标准随各自版本单独评审。
