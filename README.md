# AEGIS

AEGIS 的产品目标是一个以研究目标驱动、默认自主推进、多领域专业协作的授权安全研究平台：用户给出对象、目标、材料和授权边界，由 AI 自主形成问题、组织专业 Worker 开展实际分析和测试，根据证据修正研究方向，并交付全面、深入、可独立复核的研究成果。

**接手项目前先读：[项目初衷、完整要求与验收标准](docs/PROJECT_PURPOSE.md)。** 该文档记录用户确认的产品意图，不宣称这些能力已经全部实现。核心要求是研究全面、有深度、证据充分；每个对象不必产生 Finding。普通研究过程默认无需人工逐步推动，正式复核和具名签收另行记录。

2026-12-02 历史批次代码与证据见[引用提示修复交接](docs/development/CITATION_GUIDANCE_FIX_2026-12-02.md)；跨环境复制与版本确认见[云端接手说明](docs/CLOUD_HANDOFF.md)。

实现与验证范围见[自主研究阶段状态](docs/development/AUTONOMOUS_RESEARCH_STATUS.md)及相应提交的原始验收记录。阶段状态可能落后于后续提交，需对照代码版本和实际运行证据；工程测试通过、成功调用工具和生成报告各自不能代替真实研究质量。

以下 v0.6 Preview、v0.4.1 和 schema 5 描述保留为历史前端与接口入口，不是最新后端版本或整个产品的长期定义。**v0.6 Preview 研究工作台**的 17 个中文页面、启动命令和身份配置见[前端 README](frontend/README.md)。[页面与接口](docs/WORKBENCH_API.md) · [该阶段验收](docs/VERIFICATION-v0.6-PREVIEW.md)

研究档案、材料、任务、会话、本机执行、双图、Finding、上下文与证据复核是现有系统的公共支撑。专业研究能力应复用这些系统，并由实际任务验证；历史上的单机档案与证据管理实现范围不能替代上述产品目标。

前端实施请从[接入清单与页面契约](docs/FRONTEND_API-v0.4.1.md)开始；该历史版本短验收入口为 [`integration/verify_v041.sh`](integration/verify_v041.sh)，其中包含[公开列表](integration/public_lists_v041.py)和[上下文来源投影](integration/context_contract_v041.py)用例。本机校验器和多证据复核仍沿用 v0.3.0 接口。历史背景见 [v0.4.0 会话示例](docs/AGENT_RUNTIME.md)、[v0.4.0 验收与长期测试状态](docs/VERIFICATION-v0.4.0.md)及 [v0.3.0 历史验收](docs/VERIFICATION-v0.3.0.md)。

## 本地测试与证据（2026-12-23）

完整说明见[本地测试说明与执行记录](docs/testing/LOCAL_TEST_STATUS_2026-12-23.md)，逐文件范围见[测试源码目录](docs/testing/LOCAL_TEST_CATALOG_2026-12-23.md)，文件摘要和本机归档位置见[完整清单 JSON](docs/testing/local-test-inventory-20261223.json)。

本次盘点包含 **155 个 Go 测试文件、23 个前端测试文件、301 个集成脚本及辅助文件**，并索引 **33 个本机归档目录、5,829 条报告/日志/回执等文件记录**。这些数字是文件清单，**不是已通过测试的数量**。

- 工程与前端记录分别列出版本、环境、首次失败、复测、跳过项及未定位的原件。12 月 23 日全仓 Go 与 Phase 1–5 的 PASS 目前为报告声明，已检查位置未找到同批原始工程日志；不据此宣称最新 HEAD 已全量通过。
- 近期模型批次分别列出终态、调用、委派返回、成果数量、源码冻结情况和费用估算。`finished`、HTTP 成功、生成 Finding 与独立研究质量通过不同；VaultGrid 两条成果仍未独立验证。
- 本次仅更新说明与证据索引，没有重新运行产品测试或追加模型调用。原始失败和旧评分保留，本机原始回执没有整体上传。
- 盘点基线为本地开发提交 `54e95aa`；文档发布前 main 为 `b4ae530`。清单明确区分同版本、main 中不同版本、仅开发分支及未跟踪文件，不能将本地全部开发改动视为已经发布。

## 从哪里开始

- [本机执行与授权](docs/EXECUTION-v0.3.0.md)、[大型制品与配额](docs/BLOBS-v0.3.0.md)、[多证据复核](docs/MULTI_REVIEW-v0.3.0.md)、[ADR 0004](docs/adr/0004-local-runtime.md)
- [架构与模块边界](docs/ARCHITECTURE.md)、[领域模型](docs/DOMAIN_MODEL.md)、[ADR 0003：研究档案设计](docs/adr/0003-research-state.md)
- [HTTP 接口契约](docs/INTERFACE_CONTRACTS.md)、[制品存储](docs/ARTIFACTS.md)、[双图接口](docs/GRAPHS.md)
- [迁移与恢复](docs/MIGRATIONS.md)、[产品与版本路线](docs/ROADMAP.md)
- [v0.2.0 验收记录](docs/VERIFICATION-v0.2.0.md)、[Benchmark 规范](docs/BENCHMARK_SPEC.md)、[历史 v0.1.1 验收](docs/VERIFICATION-v0.1.1.md)

## 当前功能入口

所有 HTTP 请求使用 Bearer token 和项目角色授权。项目内新增的制品、图、证据链接、Finding、复核、目标验收和审计事件均通过数据库事务与审计记录一起提交。

- **来源与制品**：原有材料和证据注记；小制品保留原 JSON 接口，大制品经流式 API 写入私有 Blob Store，按配置限制资源并记录 SHA-256。文件名仅作显示字段。
- **Asset Graph**：记录 component、document 节点及其依赖、包含和文档关系。
- **Exploration Graph**：记录 goal、observation、fact、hypothesis、conclusion 节点及研究关系。节点版本固定引用制品版本；边固定两端节点版本。
- **证据与结论**：ObservationEvidence 将观察版本与同一材料的原始证据相连；Finding 固定引用目标和结论版本；owner 逐次记录具名复核，并可对当前确认结果作目标验收。
- **模拟工作流**：保留任务状态、租约、重试、后台派发与审计。任务状态不会自动形成研究 Finding 或人工验证结论。

REST 路由、请求字段、权限、游标分页和状态码以[接口契约](docs/INTERFACE_CONTRACTS.md)及专项说明为准。

## 本地运行

在 Linux 或 WSL 普通用户环境运行。需要 Go 1.23 或以上、Python 3 和 PostgreSQL 服务端工具；工具链与可重跑命令见 [v0.3.0 验收记录](docs/VERIFICATION-v0.3.0.md)。首次构建按 go.mod/go.sum 获取依赖。以下脚本各自使用专用临时 PostgreSQL 数据目录或数据库，适合本地工程验收：

```sh
export PATH=/usr/lib/go-1.26/bin:$PATH
export PGBIN=/usr/lib/postgresql/18/bin
sh integration/verify_v030.sh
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
