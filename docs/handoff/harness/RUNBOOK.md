# Harness 接手运行手册

## 1. 选工作目录，核对版本

本机打开与本文件同仓的 `AEGIS-Harness-Workspace`。这是从项目全部分支独立复制的 Git 仓库，使用 `harness/continuation`。同级 `AEGIS-Harness-Handoff-20261129` 是只读资料包。原工作区大目录及各条线的旧 worktree 继续保留。命令从新仓根执行：

```sh
git status --short --branch
git rev-parse HEAD
git rev-parse HEAD^
git diff --exit-code aa0a0928794095cb81e84e626e862924f58af376 HEAD -- cmd internal frontend integration ops go.mod go.sum
git branch -a
```

在首次交接时，父提交是 `21e00901ae4e13f4a0c3782b36cffe76687e5eb3`，最后一项源码比对退出 0。继续开发有了新提交后请按实际 HEAD 对账。GitHub 远端叫 `origin`，项目全历史的本地只读材料叫 `archive`。在新机器上按下面流程恢复时也可使用相同命名。

```powershell
# 在解压出的资料包顶层，新目录 AEGIS 尚未存在
python verify.py
git -c core.longpaths=true -c core.autocrlf=false clone -b harness/continuation ./AEGIS.bundle AEGIS
git -C AEGIS config core.longpaths true
git -C AEGIS config core.autocrlf false
git -C AEGIS remote rename origin archive
git -C AEGIS remote add origin https://github.com/cyy081021/AEGIS.git
git -C AEGIS branch --unset-upstream
git -C AEGIS status --short --branch
```

Bundle 自包含。只想查历史材料时，用 `git show archive/dev/b12-signed-reference:docs/VERIFICATION-B12-AUD019-QUARTZ.md`，或 `git show archive/dev/track-c-aud012-runtime-cutover:docs/VERIFICATION-TRACK-C-EXPORT-V1-COMPARISON-02.md`。无须改当前分支。包内也提供可直接阅读的报告副本。

## 2. 核心依赖与短回归

Go 模块最低 1.23，`go.mod/go.sum` 固定 lib/pq。前端要求 Node ≥22.13，依赖由 `frontend/package-lock.json` 固定。Linux／WSL 普通用户适合复现，竞态检测需要 C 编译器。实库检验需要 PostgreSQL 服务端及客户端、Python 3。交接实测环境为 Ubuntu、Go 1.26.8、Node 24.21.0、npm 11.19.0、PostgreSQL 18.6。Windows 桌面端可用 Git 和 Python 校验资料包。

对本机已有缓存，可直接按下列命令复跑。请在完整仓库、独立工作目录运行；Workflow 单测实际读取 `integration/fixtures/track_c02/acceptance.json`。

```sh
# WSL，从独立克隆根运行。本机工具链示例，其他环境可沿用其 PATH。
export PATH="$HOME/.local/bin:/usr/lib/go-1.26/bin:$PATH"
export GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off
build_dir=$(mktemp -d)
go build -trimpath -o "$build_dir/aegis" ./cmd/aegis
"$build_dir/aegis" version
go vet ./...
go test -race -count=1 ./...
(
  cd frontend
  npm ci --offline --no-audit --ignore-scripts
  npm run typecheck
  npm run lint
  npm test
  npm run build
)
```

本机历史 CLI 的 `version` 仍返回 `0.4.1-core-a`。区分应用提交、构建二进制摘要和数据库基础版本。新的机器如缺少缓存，先按受信的日常依赖流程准备 `go mod download` 和 `npm ci` 所需内容，模型、密钥和历史数据库均不属于编译依赖。Node 安装目录可用 `command -v node` 核实。

如要复现这次最小启动检验，资料包的 `EVIDENCE/checks/serve_smoke.py` 接收**已构建的二进制路径与新的结果 JSON 路径**。脚本以普通用户创建临时私有 PG 与 Blob，只在回环监听；校验登录与未登录的项目读取、空项目和零调用，然后关闭自己的服务及测试库。

```sh
# PACK 指向解压资料包，build_dir 为上面的临时构建目录
PGBIN=/usr/lib/postgresql/18/bin python3 "$PACK/EVIDENCE/checks/serve_smoke.py" "$build_dir/aegis" "$build_dir/fresh-read.json"
```

## 3. 手工启动一个新的隔离工作台

以下示例使用新数据库、独立 socket 和 Blob 目录，只启动基础浏览。先确认本机 8701 空闲。执行到 `serve` 后，在第二个终端启动前端。所需 AEGIS 用户令牌可用当前实验室身份配置，本示例会在私有目录创建一次性身份，文件只允许当前用户读取。

```sh
umask 077
LAB=$(mktemp -d /tmp/ae-harness.XXXXXXXX)
export PGBIN=/usr/lib/postgresql/18/bin
mkdir -m 700 "$LAB/socket"
"$PGBIN/initdb" -D "$LAB/db" -A trust --no-locale -E UTF8
"$PGBIN/pg_ctl" -D "$LAB/db" -l "$LAB/pg.log" -o "-k $LAB/socket -c listen_addresses=''" -w start
"$PGBIN/createdb" -h "$LAB/socket" aegis_harness_lab
export AEGIS_DSN="host=$LAB/socket dbname=aegis_harness_lab sslmode=disable"
export AEGIS_BLOB_DIR="$LAB/blobs"
export AEGIS_IDENTITIES="$LAB/identities.json"
export AEGIS_ADDR=127.0.0.1:8701 AEGIS_WORKERS=0
unset AEGIS_EXPORT_CHECK AEGIS_CLOUD_PROVIDER_FILE AEGIS_MODEL_ENDPOINT AEGIS_MODEL_ID AEGIS_MODEL_CAPACITY_FILE AEGIS_SELECTOR_PROVIDER_PROTOCOL AEGIS_R1_FIXTURES
python3 - "$LAB" <<'PY'
import hashlib, json, secrets, sys
from pathlib import Path
directory = Path(sys.argv[1])
token = secrets.token_urlsafe(32)
(directory / "login.token").write_text(token)
(directory / "identities.json").write_text(json.dumps({"researcher": hashlib.sha256(token.encode()).hexdigest()}))
PY
"$build_dir/aegis" migrate
"$build_dir/aegis" serve
```

```sh
# 第二个终端，从仓库的 frontend/ 运行，使用已准备的依赖
AEGIS_API_ORIGIN=http://127.0.0.1:8701 npm run dev -- --host 127.0.0.1
```

使用终端给出的地址，通常为 `http://127.0.0.1:5173`。浏览器用本机实验身份登录，令牌仅用于当前本机。项目选择和同源 Gateway 建立后进入 `#/research-workbench`。静态 `dist` 单独打开缺少会话和转发。空库的列表可以是空；上面关闭固定研究运行的条件性部署，足以验证启动与私有读取，不会凭空出现历史运行。在已有、获准的专用验收部署上，研究两条 GET 的开关为 `AEGIS_EXPORT_CHECK=1` 并要求 `AEGIS_WORKERS>0`，该配置会启用已有调度与恢复；其含义见 `cmd/aegis/main.go`。如只需查看先前效果，可直接使用随包截图、固定收据和已核对的 JSON。

在各自终端结束前台进程，再在建立实验库的原终端运行 `"$PGBIN/pg_ctl" -D "$LAB/db" -w -m fast stop`。保留 `$LAB` 可供本机复核。生产 DSN、生产 Blob、历史 accepted 队列和现有用户配置均不参与该流程。

## 4. 数据、恢复与 Provider

- 权威数据是 PostgreSQL 和与其绑定的 Blob 目录。迁移注册在 `internal/bootstrap/schema.go`，扩展由 `cmd/aegis/main.go` 的同事务初始化注册。只读 API 仍需要正确的基础及扩展 Schema。
- `ops/blob_backup.py` 的参数为 `backup|restore --bundle <目录> --blobs <目录>`，目标数据库由 `AEGIS_DSN` 指定，工具路径由 `PGBIN` 指定。恢复测试使用独立空库和独立 Blob 目录。原包的 DB 摘要、存储身份与每个 Blob 的大小和摘要须同时匹配。五个历史停写包已随交接运输，本次只复算字节。
- 有模型派发历史的库可能含 `accepted`、`running` 或 `unknown`。恢复出数据和允许 worker 上线是两个操作。先按原检查点和实际回执对账。签名结果有 T1/T2 两阶段，合法的本地续结算不能重发旧请求。
- Provider 及授权分开设置。先核对 Manifest 中固定的部署摘要、协议和返回格式，再核对当前主体、项目、成员及 grant 代次。不要把本地精确 Token、云端消息字节、预留输出和供应商含推理的生成上限相加。供应商缺失的 usage 与账单用量分别登记。
- 升级 R.1 研究工具的声明时，先比较解析后的完整声明摘要和数据库中 `r1_fixture_grants.declaration_digest`。`Format`、`Args`、`PeerTool`、`Observation` 都纳入声明摘要；任何解析后值变化都会使旧 grant 不匹配。角色顺序调整及空字段仍回落到相同 legacy 声明时，解析结果和摘要保持相同。迁移后历史 program-only grant 的摘要为 `NULL`，保留历史含义但不能授权新执行；对主体和工具重新签发 grant。旧的冻结研究运行也固定了 `FixtureFence.Declaration`，摘要改变时恢复会被拒绝；重新授权后应建立新的冻结/运行。升级前备份须配对保留数据库和 Blob；回退时一起恢复到同一检查点，不能让旧应用直接使用新 schema。
- 默认构建用于一般工程开发；Quartz 的 `aegis_b12_fixture` 是既有隔离试验条件。签名资料影响真实模型交付的历史实证已封存。恢复此仓不需要任何真实模型密钥、模型权重、付费调用或重跑 Quartz。
- 浏览器实库驱动 `integration/workbench_research_b.py` 和 `integration/workbench_review_b.py` 会准备专用 PG 与本机固定工具。后者还使用本机模板／Tokenizer 和确定性接收端。其工作量应与纯构建、静态查看、真实生成区别记录。

## 5. 常见误判

| 现象 | 先查 |
| --- | --- |
| 前端打开，API 404 或未显示私有运行 | 检查是否用三线版本、同源 Gateway、部署开关和当前用户。单用 GitHub B 分支会缺这轮后端读接口 |
| 401、403、404、409 | 401 检查当前身份；403 检查项目角色；私有资源 404 可能来自其他发起者或过期成员代次；409 应复核会话修订和结果绑定 |
| 工作台出现计数，误以为模型实验成功 | 检查实际 Invocation、Provider 回执及执行收据。固定工具和确定性回复仅在各自层级提供证据 |
| 受测报告可打开，截图链接找不到 | 历史文档的相对路径有的依赖旧目录布局。优先使用包内 `EVIDENCE/joint/` 及证据映射，再按归档 SHA 取原件 |
| 版本、登记或健康符合，能力却不能使用 | 查看当前 grant、版本、信任、项目、运行状态和作用域，各自能独立拒绝 |
