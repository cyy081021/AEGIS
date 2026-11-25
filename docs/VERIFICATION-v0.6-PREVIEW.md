# AEGIS v0.6 Preview 工程验收

2026-11-25 在独立分支 `dev/v0.6-research-workbench` 完成。工程提交为 `d0f4b9b1de492255b518bfb05b3d7d6939274588`，直接父提交为 v0.4.1 验收 `ff6c503`，对应后端工程 `51a0142`。本次新建工作台和测试夹具，Go 服务、schema 5 和历史验收文件沿用原版。全部测试数据来自独立临时库和自制软件文档。

## 验收结果

| 检查 | 结果 | 证据和边界 |
|---|---|---|
| 前端工程 | 通过 | TypeScript、ESLint 零警告、3 个客户端用例、2 个网关用例和 Vite 生产构建。[构建日志](verification/v0.6-preview/frontend.txt) |
| 工作台接入 | 通过 | 生产构建连接真实 Go 与 PostgreSQL。浏览器打开 17 个页面，核对身份、项目创建、刷新登录、材料创建及正文读回。逐页数据来源与操作见[接口覆盖矩阵](WORKBENCH_API.md)。 |
| 制品、双图与固定来源 | 通过 | 上传 1,100,001 字节二进制、原件逐字节一致；追加 v2 后由历史深链再次读回 v1。历史资产 v1 的 contains 与 v2 的 documents 各自可见，探索图单独显示 supports。当前页只画属于所选固定版本的边，旧版本写入口禁用。 |
| 档案会话、上下文和报告 | 通过 | 界面启动内置预设，读取持久化会话并下载 JSON 草稿，核对会话 ID 和材料引用。独立 Inspector 读取会话来源投影，浏览器请求记录表明未额外取完整提示词。模型用确定性 Mock，本轮没有测量外部模型的效果。 |
| 发现与具名复核 | 通过 | 会话完成后 WorkUnit 仍为 queued，Finding 仍为 candidate。随后以 owner 身份指定证据集合版本、复核理由和验收理由，核对服务端验收中的具名身份、目标版本、review_id 和有效标志。这是测试身份完成的工程流程，专业签收待具名人员另行完成。 |
| 独立授权、隔离和撤权 | 通过 | 跨项目读返回 403；撤回成员资格后原材料正文与项目游标被清除。owner 缺少独立执行授权时，请求本机校验返回 403，执行记录数与 ID 均未变化。网关用例另检查跨源写、任意鉴权头和注销失效。 |
| 目录、事件与故障 | 通过 | 四个可用预设提供入口，四个不可用描述项的卡片无启动按钮。中断增量轮询后在断线期间写入一条真实事件，恢复到正确游标、只展示一次。临时库版本表离线触发真实 503，恢复表后重新读取 ready。 |
| 桌面与小窗 | 通过本轮用例 | Windows Chrome 在 1440×1000 桌面和 390×844 视口实际渲染，窄窗通过导航进入系统页，检查无水平溢出。未对全部页面逐控件做多浏览器、读屏器或真机移动验收。 |
| 历史短回归 | 通过 | `verify_v041.sh` 逐层运行 Go vet/race、历史库迁移和独立恢复、审计失败回滚、旧 attempt 拒绝、多证据版本复核、Blob、本地进程及离线容器、档案运行时、权限撤销、公共 API 与游标的短回归。[完整后端日志](verification/v0.6-preview/backend-short.txt) |
| 核心差距、长稳及签收 | 延期／待签收 | C01–C09 均保持开放。v0.4.0 的 2 小时和 4 小时长稳本轮未启动，保持延期、未验收。人工专业签收待完成。[差距表](ARCHITECTURE_GAP_ANALYSIS.md) · [技术债](TECHNICAL_DEBT.md) |

整套浏览器断言、故障和最终退出结果见[浏览器日志](verification/v0.6-preview/browser.txt)与[浏览器用例](../frontend/e2e/browser.mjs)。开发过程中修复了会话跳转丢失选中记录、同一节点的历史边混显及 SVG 关系文字重叠。在正式留档的一轮中同时检查了这些路径。

## 运行环境与命令

服务与构建在 WSL2 Ubuntu 上运行，Intel Core i9-14900HX，32 个逻辑 CPU，Go 1.26.8，PostgreSQL 18.6，Python 3.14.4，Node.js 24.21.0，npm 11.19.0。浏览器使用 Windows Node.js 24.22.3 与 Chrome 158.0.8127.37，由 Playwright 1.65.1 驱动。React 19.3.1、TypeScript 5.9.3 和 Vite 7.3.8 由 lockfile 固定。

以下命令可从仓库根目录在 Linux / WSL 重跑。输出目录选择新的空目录，保留本次归档。Go 和 Node 需在 PATH 中，`PGBIN` 指向含 initdb 的 PostgreSQL 安装目录；历史容器用例需要本机 Docker。最终前端检查在 WSL 原生文件系统的源码副本执行，使用相同源码、锁文件和查询归档，随后在仓库内对生成的 dist 运行浏览器用例。

```sh
cd frontend
npm ci
npm run typecheck
npm run lint -- --max-warnings=0
npm test
npm run build
cd ..
sh integration/verify_v041.sh
python3 integration/public_query_benchmark_v06.py --output /tmp/aegis-v06-rerun/public-query.json
python3 -u integration/workbench_browser_v06.py --windows-browser --out /tmp/aegis-v06-rerun/browser
```

本轮以 WSL 启动真实服务，浏览器输出实际写入工作目录，再归档成功批次。纯 Linux 环境可安装 Playwright Chromium，并省略 `--windows-browser`。[日常启动说明](../frontend/README.md)

## 性能实测

公共查询覆盖项目、身份、系统、功能、目录、材料、工作单元、会话和执行列表。每个接口在并发 1、4 各跑三轮，每轮 24 次，共 54 格、1,296 次鉴权响应，逐次比对预读快照全部一致。并发 4 时，项目列表三轮 P95 为 8.45–10.22 ms、吞吐 500.73–511.82 请求/秒；材料列表 P95 为 9.50–53.49 ms、吞吐 261.91–542.30 请求/秒。各格原始样本、P50/P95/P99、吞吐和环境都可重算。样本包含本机 HTTP、鉴权、数据库和解码，短批次高分位受单次慢请求影响。[原始查询数据](verification/v0.6-preview/public-query-benchmark.json) · [正确性记录](verification/v0.6-preview/public-query.txt)

图谱夹具共 10,000 个节点，资产图和探索图各 5,000 个，共 9,998 条有向边。下表为桌面浏览器三轮原始耗时，单位为毫秒。首屏和下一页各检查 50 个节点，邻接图选择一个含一条有向边、两个可操作节点的固定版本。三项都含本机请求和渲染等待。没有测量全图一次绘制、14 条邻边的最坏耗时或跨机器性能趋势。[浏览器原始数据](verification/v0.6-preview/graph-render.json)

| 轮次 | 首屏 | 下一页 | 固定版本邻接图 |
|---|---:|---:|---:|
| 1 | 24.74 | 44.10 | 45.41 |
| 2 | 45.26 | 30.90 | 47.20 |
| 3 | 18.20 | 27.56 | 47.53 |

## 交付物与后续准入

[前端源码与启动说明](../frontend/README.md)、[页面覆盖矩阵](WORKBENCH_API.md)、[需求追踪](REQUIREMENTS_TRACEABILITY.md)、[当前架构](ARCHITECTURE_CURRENT.md)、[目标架构](ARCHITECTURE_TARGET.md)、[核心补全计划](CORE_COMPLETION_PLAN.md)、[路线图](ROADMAP.md)。

实际截图为[桌面总览](verification/v0.6-preview/dashboard.png)、[资产图](verification/v0.6-preview/asset-graph.png)、[上下文检查](verification/v0.6-preview/context-inspector.png)和[小窗总览](verification/v0.6-preview/mobile-dashboard.png)。

**本地前端 Preview 具备交付和人工试用条件。** 本轮没有变更现有执行权限和后端接口。专业能力线仍须按其独立计划评审。v0.5 正式准入及 v0.6 正式发布继续保留，需后续核心补全、实际长稳和人工验收分别提供证据。
