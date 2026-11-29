# AEGIS 项目交接给 Harness

交接日期为 2026-11-29。**在本机打开 `outputs/AEGIS-Harness-Workspace`，从 `harness/continuation` 接手。** 这是独立 Git 仓库，已包含三线共同候选和工程证据。该分支在联合验收提交上只增加本交接说明和索引。代码开发、实验观察、模型回答、人工签收各有自己的证据与权限。

## 版本依据

| 身份 | 准确位置 | 接手用途 |
| --- | --- | --- |
| 最终受测产品代码 | `aa0a0928794095cb81e84e626e862924f58af376` | 三线共同运行的服务、前端与 Gateway |
| 共同验收与开发起点 | `dev/composable-research-workbench-candidate` · `21e00901ae4e13f4a0c3782b36cffe76687e5eb3` | 比受测代码多一个仅含报告和两份索引的提交 |
| GitHub 已推送的 B 线 | `dev/b-research-workbench` · `7b663bd0ecbe2a1d06e91e78264a7fe7a3e0f1c0` | 公开仓库中可取。联合候选比此分支多 7 个提交，含配套后端、Context 和最终证据 |
| GitHub main | `88dcca74ac6c4ad87cbd4ebd92296d96f52939ca` | Core-A.1 历史基线。随包保留的**本地** main 又是另一个历史指针 `dcb09c431448db5de4b6d18de8ade5804df2d987` |
| Quartz 有效诊断 | `dev/b12-signed-reference` · `9b038d28d7b46f801eb7dad8904db21bafcb300b` | 独立证据分支。模型交付成立，B/C 完整质量 0/2 |
| 导出器后续证据 | `dev/track-c-aud012-runtime-cutover` · `9a7d0ca2330b077a001878de32108b13f38680af` | v1/v2 固定样本、首次 401 和后续有界实测均有归档 |

GitHub 仓库已按用户要求改为公开。匿名网页和 Git 分支读取已核对。公开远端为 `https://github.com/cyy081021/AEGIS.git`。本次远端复核分别按分支名查询 B 与 main。联合候选的同名分支未在 GitHub 查到。完整交接使用随包的 Git 对象和引用；即使离线也能从共同版本工作。

## 项目交到哪一步

AEGIS 是独立、单机优先的授权安全研究平台。用户给定目标和边界，版本化组件提供模型、资料及固定能力；程序维持项目权限、调用与执行的生命周期；观察、候选结论和具名专业复核分别记录。普通资料、两版自制导出器和固定计数器是不同层次的验收对象。

目前工作台能查找**本发起者、同一成员代次**的既有研究运行，从已接纳的复核草稿追到 Invocation、固定来源、实际字节和执行收据，再进入已有人工复核。联合验收在隔离 Schema v14、PostgreSQL、Go 服务和 Chromium 上完成。其 Provider 使用确定性回复。通用研究任务创建、跨 Profile 的组合启动、第二种任务在通用 Runtime 中的完整真实模型反馈、专业人员签收均仍开放。

| 需要了解什么 | 去哪里 |
| --- | --- |
| 项目目的、三线职责、源码、核心对象、C01–C09 与阶段结论 | [架构与完成度](docs/handoff/harness/ARCHITECTURE-AND-STATUS.md) |
| 本机导入、离线构建、空库启动、界面、恢复边界和故障处理 | [接手运行手册](docs/handoff/harness/RUNBOOK.md) |
| 关键提交、可离线复算的原始证据、历史失败、包外边界 | [证据与版本沿革](docs/handoff/harness/EVIDENCE.md) |
| 给 Harness 的首条指令、近期可执行事项和交付条件 | [Harness 首次交接](docs/handoff/harness/HARNESS-BRIEF.md) · [本机 Harness 入口核验](docs/handoff/harness/HARNESS-LOCAL.md) |
| 全部原有分支、原工作树及未提交内容、原件校验 | [分支快照](docs/handoff/harness/git-branches.json) · [工作树快照](docs/handoff/harness/source-worktrees.json) · [原件复核](docs/handoff/harness/joint-raw-checks.json) |

## 本机和换机

本机可直接将下面的目录选为 Harness 工作目录：

```text
C:\Users\11279\Documents\Codex\2026-11-25\referenced-chatgpt-conversation-this-is-an\outputs\AEGIS-Harness-Workspace
```

需要换机时，解压 `AEGIS-Harness-Handoff-20261129.zip` 到短路径，先在解压目录校验，再克隆。两个步骤都可断网运行：

```powershell
python verify.py
git -c core.longpaths=true -c core.autocrlf=false clone -b harness/continuation ./AEGIS.bundle AEGIS
git -C AEGIS status --short --branch
```

交接分支尖端和所有归档分支随包列在 `TRANSFER.json` 与 `docs/handoff/harness/git-branches.json`。解压目录的 `EVIDENCE/` 保留 Git 以外的浏览器实物、隔离配对包、补件和本次运行日志。新仓库的 `git rev-parse HEAD^` 应为上表共同验收提交。已有工作树和实验室模型均可继续保留在各自位置。

Core-C 综合质量仍未通过，Core-D 正式准入暂缓。正式环境按 Schema v12 管理。签名消费的正式启用、生产部署、独立专业签收和延期的 2/4 小时长稳各自追踪。
