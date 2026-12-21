# 主 Agent—共享黑板—Worker A/B/C：协作回路第一切片

2026-12-21。工作树基于 `dev/architecture-refactor` 的 `5695fbf7b4ae5663bd512fe2b5151e4dec2dc4a9`，连同上一轮未提交的源码委托改动继续开发。本文记录工程验证边界，不把确定性夹具当作真实模型能力。

## 已打通什么

用现有研究运行组成一个主 Agent 和三个专业 Worker，并让它们围绕同一个研究问题协作：

- **Worker C · 资料与逻辑** `docs_logic`：通过 `material-query@1` 读取固定的手册 ZIP，返回文档策略。
- **Worker A · 静态分析** `source_static`：通过 `material-query@1` 读取固定源码 ZIP，记录 `mechanism` 检查。
- **Worker B · 动态分析** `dynamic_http`：通过现有 `http-probe` 执行真实的本地 HTTP 请求，记录 `reproduce` 检查。
- **主 Agent**：先让资料 Worker 读取手册；根据已经送达的观察提出问题；把同一问题分别交给静态和动态 Worker；接收支持与矛盾检查；最后根据矛盾证据说明文档策略未在运行中执行。

三个 Worker 都是独立 Agent conversation，拥有独立 manifest 和有限控制子集。每个 Worker 仍共用同一个研究运行、授权、预算、问题账本、观察、委派和审计；没有新建黑板书库、队列或权限路径。

这条回路在隔离 PostgreSQL、真实 AEGIS HTTP 服务、回环模型夹具和本机合成 HTTP 目标上跑通：13 次确定性模型调用、`read_docs`、`read_source`、`probe` 各一次实际工具执行，三个 Worker 均返回；问题因动态复现的矛盾检查被反驳。静态 Worker 的 `supports` 与动态 Worker 的 `contradicts` 同时保留在问题账本中。

## 共享黑板

新增只读投影 `GET /v1/projects/{project}/research-checks/{check}/blackboard` 与工作台/研究委托详情中的“共享黑板”面板。它只从现有运行、账本和委派派生：

- 当前目标、运行状态和版本；
- 每名 Worker 的说明、状态与委派摘要；
- 问题、已记录检查和 Worker 归属；
- 同时存在支持和矛盾结论时的“关键分歧”；
- 尚未关闭的问题、待检查项以及已观察证据引用。

Worker 归属由记录检查的 invocation 所属委派反推；未识别时不补造归属。黑板的显示不会修改研究状态，也不替代运行账本、正式复核或交付。`internal/exportcheck/blackboard.go` 的实现不新增存储，`frontend/src/ResearchBlackboard.tsx` 只读展示。

## 验证

在普通用户 WSL 环境、仓库根目录运行：

```sh
go vet ./...
go test ./...
python3 -B integration/team_collaboration.py
python3 -B integration/source_commission.py
python3 -B integration/commission_start.py
```

全部通过。前端 `tsc --noEmit`、`eslint src`、`vitest run`（21 个文件、148 项测试）和生产构建通过。`integration/team_collaboration.py` 的结果为：

- 三个 Worker 都执行了自己的已授权控制，观察到三份证据；
- 本地 HTTP 目标恰好收到一次动态请求；
- 文档 Worker 的证据被主 Agent 用于提出问题；
- `mechanism` 由 `source_static` 记录为 `supports`，`reproduce` 由 `dynamic_http` 记录为 `contradicts`；
- 问题最终为 `refuted`，黑板保留一条分歧并把两项检查归属到对应 Worker。

首次原型运行在动态矛盾检查已经使问题关闭后，夹具模型仍断言问题应为 `open`，因此停在夹具自身错误上；原始记录保存在外部验收目录。该记录说明引擎已接纳两项检查，随后只修正夹具判定，未改产品状态机。

## 尚未完成

- 最初这条回路通过 `/research-checks` 的计划声明组成 Worker、控制子集和 manifest；随后已增加普通源码委托的可选三人团队入口（`team_mode` + `probe_url`），并支持通过 `team_workers` 为三个角色分别选择配置；动态角色依赖已注册并授权的 `http-probe`。详见 `source-team-commission-20261221.md`。普通材料委托和普通单 Worker 源码模式不在此列。
- 三个 Worker 顺序执行，单个委派仍独占；没有并行 Worker 调度、同时读写黑板或优先级抢占。
- Worker 可独立提交问题检查和判断性摘要；运行中的 Worker 尚不能保存正式候选 Finding，正式 Finding 仍由主 Agent 保存、正式复核和签收独立。
- 动态 Worker 使用的是现有受控工具 `http-probe` 和本地合成 HTTP 服务；没有通用隔离运行环境、WordPress 运行时或任意目标执行权限。
- 本轮是确定性模型夹具；真实模型在这条回路上的选择、争论和改判质量尚未验收。
