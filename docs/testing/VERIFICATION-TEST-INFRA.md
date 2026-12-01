# Harness 测试基础设施验收记录

2026-11-30。**最终干净检出通过完整 Go race、两种短回归入口及任务要求的前端检查。** 三条新增研究回归默认关闭。开启后，真实本地夹具的授权、执行收据、来源和配对恢复都随原入口接受验证。五个原空白 Go 包均有独立测试。初次暴露的提示词断言失败和一次服务启动超时保留在下方。

## 源码身份与复现环境

| 身份 | 对应内容 |
|---|---|
| 共享工作树 `harness/continuation` | HEAD `59ab37e030e9fe86c48d9e55e317380ae8f11622`。开始时已有 37 个新增或有差异的文件，包含 Schema v15、Profile 实现及其测试 |
| 隔离输入 `12d8e1db28717f5987c6c3aa31ac6c51020ad9fe` | 在独立 Linux 检出中固定上述工作源码。补丁以此为基准。原始文件摘要见 `input-overlay.json` |
| 全量 Go race `d3e15e6a5a442d9bb8795c0be29848e225ef68cd` | 7 个新增 Go 测试文件均已就位。在干净工作树上运行 |
| 本次测试代码 `97e4eefc4931e48480a917b055ff4275cbc305b1` | 包含前端测试目录隔离、研究入口自测和 v15 测试目标修正。相对上一行仅变更 integration 下的测试文件。已对初始 Harness 源码运行两种短回归 |
| 更新后的 Harness 输入 `c8a6d6e6023a42c6cf0f58b6be7dc3552853dd1c` | 打包时发现 37 个原始文件中仅 `internal/coreb/contract.go` 有并行变化。其中一处在最终提示加入 `redteam-action@1`，另有文档 Profile 文字更新。两项随输入完整复制。证据见 `concurrent-input-change.json`，两处均不进入本次交付补丁 |
| 最终受测源码 `007ea8aed8591aabd6b04df96e2c732ceef7d6e5` | 在隔离检出中合并上述新输入和相同测试补丁，复跑指定 Go 和集成门槛。该 SHA 是验收快照，原 Harness 分支 HEAD 另列 |

运行环境为 WSL Ubuntu、Go 1.26.8 linux/amd64、PostgreSQL 18.6、Docker 29.1.3 和 Node 24.21.0。Go 模块及前端锁文件依赖使用本地缓存。每个实库用例创建专用 PostgreSQL 实例及临时目录。研究测试只访问本机服务，Provider 使用确定性回复，服务的模板和分词调用使用固定的 llama-server 和 GGUF。真实模型生成和外部付费调用均为 0。

随补丁交付的 `test-infra-evidence.zip` 内保存下列日志、原始 JSON 及 `SHA256SUMS`。`current-tested-clean.txt` 及 `current-preflight-clean.txt` 是最终检出的零字节 Git 状态输出。初始对照也分别保存干净状态。共享工作树保留用户原有修改。打包期间共享设计文档 `docs/core/QUESTION_GENESIS_DESIGN.md` 还收到一次外部更新，前后摘要见 `parallel-document-status.json`。它不在交付差异及测试代码中。

## 最终验收

| 实际命令 | 可核对结果 | 证据 |
|---|---|---|
| `go vet ./...` | 干净检出退出 0，无诊断 | `current-vet.log`、`current-vet.exit` |
| `go test -race -count=1 ./...` | 退出 0，全部 22 个项目包完成，含无独立测试的命令入口；原失败包 `internal/coreb` 输出 `ok` | `current-race.log`、`current-race.exit` |
| `AEGIS_VERIFY_RESEARCH=0 sh integration/verify_v041.sh` | 退出 0，默认模式完整运行 16 个历史子套件，末行明确 `SKIP research suites`。环境变量未设置的默认行为另由开关测试验证 | `current-default.log`、`current-default.exit`、`wiring.log` |
| `AEGIS_VERIFY_RESEARCH=1 sh integration/verify_v041.sh` | 退出 0，16 个历史子套件后依次通过复核草稿、计数器和导出故障三项。每个新增套件产生独立 JSON | `current-opt-in.log`、`current-opt-in.exit`、`aegis-research.YHuKcm51/` |
| 前端类型检查、lint、`npm test` 和 `bash integration/frontend_read_regression.sh` | 既有 Vitest 23/23、Gateway 6/6、新增纯逻辑 6/6。以上前端代码和入口与最终检出相同，沿用本轮同文件实跑 | `frontend-typecheck.log`、`frontend-lint.log`、`frontend-npm-test.log`、`frontend-isolated.log` |

最终完整入口的三份研究原件来自 `aegis-research.YHuKcm51/`。计数器的两次 stderr 分别为 52 和 0 字节，配对恢复新增请求和执行均为 0。复核草稿的六项访问与读取断言均通过，Finding 仍为候选。导出器十项故障检查通过。开关自测额外验证了子套件失败时按原退出码退出，并报告失败名称。

另在最终源码运行 `python3 integration/fixture_declaration_authz.py --out <新报告路径>`。当前声明匹配返回 202，构造空声明摘要后返回 403，重新授权后代次从 1 升至 2 并返回 202。换适配器返回 403，恢复原声明后仍有效的同代授权返回 202。该组工具执行及云端派发均为 0，见 `current-authorization.json` 和 `current-authorization.log`。

**真实 v14 授权升级对照也已通过。** 使用 `59ab37e` 旧服务经 HTTP 在真实 v14 库中签发第一代计数器授权，并确认旧表中没有声明摘要列。停旧服务后，用最终受测二进制迁至 v15。原行和程序摘要保留，声明摘要为 NULL。旧授权发起新运行得到 403；所有者显式重授后，第二代有摘要的授权得到 202。再次启动旧二进制，实际退出 1，报告 `unsupported AEGIS schema version 15 (want 14)`。两次准入比较共计零工具执行、零云端派发。证据包中 `upgrade-authz-v2/receipt.json` 含新旧服务文件摘要、代次及原始状态。`python3 upgrade-authz-v2/reproduce.py <v14检出> <最终检出> <新JSON路径>` 可使用相同两个源码版本复现。首次驱动从相邻 Go 模块构建旧夹具，被 Go 拒绝导入 internal 包，尚未签发授权；该错误保留于 `upgrade-authz/run.log`，修订后从旧模块构建。

## 初始失败和分项诊断

以下记录属于之前保留的输入快照和分项运行。所有 `.exit` 文件均保存实际进程退出码。

| 命令（仓库根目录） | 实际输出或退出状态 | 原始记录 |
|---|---|---|
| `go vet ./...` | 退出 0，无诊断 | `vet-clean.log`、`go-vet.status`，最终总入口亦完成该步骤 |
| `go test -race -count=1 ./...` | 退出 1，唯一失败测试为 `internal/coreb/TestRedTeamActionProfileCarriesItsTask` | `race-clean.log`、`race-clean.exit` |
| `sh integration/verify_v041.sh` | 退出 1，历史 v0.3 入口的全量 Go race 失败，后续用例依约停止 | `final-short-default.log` 及同名 `.exit` |
| `AEGIS_VERIFY_RESEARCH=1 sh integration/verify_v041.sh` | 退出 1，同一断言使总入口在进入研究部分前停止 | `final-short-opt-in.log` 及同名 `.exit` |
| `cd frontend && npm run typecheck && npm run lint && npm test` | 类型检查和 ESLint 成功，Vitest 23/23、Gateway 6/6 | `frontend-typecheck.log`、`frontend-lint.log`、`frontend-npm-test.log` |
| `bash integration/frontend_read_regression.sh` | 新增用例 6/6 通过，使用仓库已有 Vitest、生产客户端和分页组件 | `frontend-isolated.log` |
| `go test -race -count=2 ./internal/{platform,catalog,research,bootstrap,execution,exportcheck,server}`（Bash） | 七包均输出 `ok`，每个测试运行两次 | `targeted-final.log` |
| `python3 integration/verify_research_wiring.py` | `Ran 4 tests`、`OK`，验证默认和显式运行、失败名称与退出码、停止次序、缺报告、报告路径隔离 | `wiring.log` |
| `sh integration/verify_research_short.sh` | 独立运行三条真实研究工程回归，首次及最终单独复核均 3/3。两次之间另有一次服务启动超时 | `research-short.log`、`final-research-short.log`、`native-storage-research.log` 及各自的 `.exit` |

### Go 门槛的原始失败

在完全未加入本次补丁的输入快照上执行以下命令，得到同一条失败。

```sh
go test -race -count=1 ./internal/coreb -run '^TestRedTeamActionProfileCarriesItsTask$'
```

```text
--- FAIL: TestRedTeamActionProfileCarriesItsTask
    contract_redteam_test.go:24: task text is missing "redteam-action"
FAIL github.com/cyy081021/AEGIS/internal/coreb
```

测试先检查结果契约固定身份，该断言通过。随后检查最终提示的文本。实收测试字符串包含 `available_controls` 与 `arguments`，缺少 `redteam-action` 字面量。完整文本保存在 `preexisting-failure.log`，退出码在 `preexisting-failure.exit`。本次补丁未修改该测试及对应生产提示。执行结果能定位文本差异，模型行为没有在这里接受评分。

### 独立研究套件取得的证据

| 固定场景 | 最终复核观察 | 原始 JSON |
|---|---|---|
| 研究复核草稿 | 两次真实固定执行；草稿引用对应实际 Invocation 和来源。旁观者、其他编辑、旧代次均拒绝，资料不足项无草稿。读取没有产生附加派发，Finding 仍为 candidate | `aegis-research.CBBaUjkf/track_c_research_review_brief.json` |
| A06 计数器 | 3 轮确定性回执、2 次真实执行。一次 stderr 为 52 字节并进入下一轮固定输入，另一次为经核验的空输出。独立配对恢复读回 4 个 Blob、3 个 Invocation、2 个 Execution，新增模型请求和执行均为 0 | `aegis-research.CBBaUjkf/counter_research_b04.json` |
| B03 导出故障 | 10 项通过，包含预算、重复、调用未知、拒绝、无效返回、重启、执行未知、撤权、取消和目标修订 | `aegis-research.CBBaUjkf/export_check_faults_b03.json` |

首次三套通过的原件保存在 `aegis-research.gT4Da1ny/`。一次后续运行中，计数器在 `aegis serve` 启动恢复时报告 `resume Core-B conversations: context deadline exceeded`。进程使用既有 12 秒启动窗口，入口打印 `FAIL counter_research_b04 (exit 1)` 后停止。该轮仅复核草稿有完整 JSON，见 `aegis-research.UA11dDsU/`。最后在相同测试代码上，将分词器和模型文件复制至 WSL 本地文件系统，使用前逐个核对归档 SHA-256，单独运行后三套通过。原始失败仍有记录。现有证据无法单独归因于存储位置或并行负载。

### 独立运行历史短套件

为了检查总入口提前退出后尚未走到的代码，按原脚本的参数逐条执行其 16 个 PostgreSQL、Docker 和公共契约用例。原入口要求 race 构建的三个 Python 用例沿用 `GOFLAGS=-race`。命令形如 `python3 integration/migration_v3.py`，各用例输出见对应的同名日志。

| 执行范围 | 结果 | 原件 |
|---|---|---|
| 原测试目标 | 11 项通过。4 条迁移测试及 1 条平台状态测试仍期望当前 Schema 为 12，实际得到 15 | `legacy-standalone/results.tsv` 与同目录各脚本日志 |
| 修订后的五项 | `migration`、`migration_v3`、`migration_v4`、`migration_v5`、`platform_contracts_v041` 全部退出 0 | `legacy-current/results.tsv` 与同目录日志 |

补丁在测试侧明确指定版本 15，迁移前版本、旧二进制身份、DDL 故障回滚、恢复和错误拒绝断言继续执行。16 个用例均有单独的通过记录。初始源码的两个总入口都因 Go 断言退出 1，新输入按完整入口重新验收。三条既有研究脚本的内容保持原样。

## 交接给维护者的决定

1. **文档 Profile 的无来源中文兜底句需要由所有者处理。** 两份 Harness 源码中，`internal/coreb/contract.go` 的 document-review 提示在英文句后都含有乱码，且两版字节不同。`internal/agentruntime/document.go` 只认可固定英文句和“现有资料不足以回答。”。将原版、更新版各自提取的文本送入真实结果校验器，用同一 `insufficient_sources` 和空引用对照，提示中的两段文本均被拒，规范中英文均被接纳。若模型照抄错误文本，合乎情形的弃答也会被判无效。此处没有估测模型实际照抄的概率。建议由文档 Profile 所有者统一提示与校验器的句子，并处理提示版本兼容。原始 Unicode 记录见 `document-fallback-bytes.json`，离线 Go 复现见 `document-check/`。该文件夹内的 PASS 表示复现了差异。
2. **服务启动超时已有一次原始记录。** 单独复核通过。若同类负载下再次发生，服务所有者可以比较恢复时长、数据库等待和磁盘访问，再决定是否需要调整启动路径。此次没有改服务时限，也没有给测试加自动重试。

初始 Go 失败所涉及的提示字面量已由并行 Harness 更新处理。最终检出的完整 Go race 退出 0。本补丁保留原测试，交付差异不含该生产改动。

五个原空白包的纯测范围、需要事务或真实进程的行为、前端测试与浏览器验证的边界，以及全部集成脚本的运行条件，分别见[测试地图](TEST-MAP.md)及[集成脚本索引](INTEGRATION-INDEX.md)。
