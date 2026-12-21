# 普通源码委托的三人协作团队模式

2026-12-21。接续 [team-collaboration-20261221.md](team-collaboration-20261221.md)，把已经验证过的“主 Agent—共享黑板—Worker A/B/C”回路接到普通源码委托入口。工作树仍以 `dev/architecture-refactor` 的 `5695fbf` 为基线，包含此前未提交的源码委托与共享黑板改动。

## 本次加法

普通源码委托请求增加以下可选字段：

- `team_mode: true`：启用三人团队；
- `probe_url`：动态 Worker 唯一被允许执行的 HTTP GET URL；
- `team_workers`：`{docs_logic, source_static, dynamic_http}` 三个 manifest id，未填写的角色回落到 `specialist_manifest_id`。

约束：

- 只允许与 `source_archive` 同用，不能与普通材料、`include_originals` 或本机校对混合；
- 仍需选择与主研究配置不同的 Worker 配置；三个角色可以共用配置，但每个角色的配置都必须与主研究配置不同；
- 模型调用至少 8 次、执行至少 2 次；
- URL 必须是 `http`/`https`，不能包含用户名或密码；服务端把它钉在本次委托的 brief 材料下；
- 动态工具必须已在部署注册、项目制品匹配且获得工具授权，否则返回 `source_team_probe_unavailable`。

没有新增数据库迁移或状态库。目标 URL 不直接作为任意参数传给 Worker：服务端把它写成固定的 `target` 制品，内容包含固定 GET 方法、超时和精确的 host:port 允许列表；`http-probe` 只接受该制品。重复提交同一请求时复用相同目标制品；同一请求键改 URL 会作为幂等冲突拒绝。

## 生成的计划

团队模式使用：

- 工具一：`read_source`，沿用现有 `material-query@1`，读取固定源码 ZIP；
- 工具二：`probe`，沿用现有 `http-probe`，输入为已授权程序、协议和目标制品；
- 三个 Worker：`docs_logic`、`source_static`、`dynamic_http`；
- 主研究的 `coordinator_controls` 为空，主 Agent 只负责提出问题、委派和最终判断；
- 前两个角色只拥有 `read_source`，动态角色只拥有 `probe`；
- 每个角色按 `team_workers` 固定各自的 manifest/version；未填写的角色回落到 `specialist_manifest_id`。三个角色可以重复使用配置，也可以分别使用不同配置，但每个都必须与主研究配置不同；

委派仍然一次只运行一个 Worker；三个角色共用同一运行授权、预算、问题账本、观察、委派和审计。Worker 可以提交自己的问题检查与带证据的摘要，正式 Finding 仍由主 Agent 保存，独立复核与签收不变。

## 界面

普通源码委托表单新增可选的“组建三人协作团队（资料、源码、动态 HTTP）”开关。勾选后显示三个角色各自的研究配置选择（资料、源码、动态），以及必填的 HTTP GET URL。为避免用户开了团队却仍停在默认 4 次调用的预算，切换到团队时界面会把过低的调用/执行次数调到 `min(16, 上限)` 和 `min(6, 上限)`；服务端仍独立执行最低预算检查。

错误文案覆盖团队模式的输入约束、URL、预算和工具缺口。普通源码单 Worker 模式以及普通材料委托的既有请求形状不变。

## 验证

命令在仓库根目录、普通用户 Linux/WSL 环境运行。

```sh
go vet ./...
go test ./...
go test -race -count=1 ./...
python3 -B integration/source_team_commission.py
python3 -B integration/source_commission.py
python3 -B integration/commission_start.py
python3 -B integration/team_collaboration.py
cd frontend && npx tsc --noEmit && npx eslint src && npx vitest run && npx vite build
```

全部通过。前端当前 21 个测试文件、152 项测试。

`integration/source_team_commission.py` 是本次的端到端确定性验收，使用隔离 PostgreSQL、真实 AEGIS HTTP 服务、回环模型夹具、真实 `material-query` 与 `http-probe` 执行和本地合成 HTTP 目标：

- 普通 `/research-commissions` 请求被接受，计划工具为 `read_source`、`probe`，`coordinator_controls` 为空，三个 Worker 各自指向自己的 Worker manifest；
- 同一请求重放返回同一运行；
- 13 次确定性模型调用；`read_source` 两次（资料 Worker 读 `manual.md`、源码 Worker 读 `app.py`）加 `probe` 一次；目标恰好收到 1 次请求；
- 三个 Worker 都返回；
- 问题最终为 `refuted`：`mechanism` 由 `source_static` 记录为 `supports`，`reproduce` 由 `dynamic_http` 记录为 `contradicts`；
- 共享黑板把两项检查正确归属到对应 Worker 并给出一条分歧；
- 缺少 URL、带凭据 URL、团队预算不足、同一请求键更换目标、把主研究配置当作某个角色配置分别被明确拒绝，未增加模型调用或目标请求；
- 单测同时覆盖未填写角色回落、重复/独立角色 manifest 的计划与重放差异。

此前的普通单 Worker 源码委托、普通材料委托和直接 `/research-checks` 团队集成同时回归通过。

## 尚未完成

- 动态工具必须由部署与项目所有者准备好；本轮只在测试环境注册并授权了 `http-probe`。普通部署没有该工具时，团队模式会给出明确阻塞，而不是退化为伪造的动态 Worker。
- 三个角色已可各自选择已发布的研究 manifest，但配置内容本身仍由项目发布；界面尚未提供在委托表单里临时编写提示或拆分配置的能力。角色仍顺序执行。
- 动态角色只做单目标、单次固定 GET，不带自定义请求头、身份或重定向；没有通用浏览器、PHP/WordPress 运行时或任意命令执行。
- 团队模式只覆盖源码快照；普通材料委托还未接入团队入口。Worker 仍顺序执行。
- 这次通过的是确定性夹具；真实模型能否稳定完成同样的委派、检查和改判尚未验收，也不能据此宣称专业研究质量。
