# 同证据纠错与成果修订：修复及验证

任务日期：2026-12-03。工作树：`AEGIS-Harness-Workspace`，分支 `harness/continuation-v2`。基线：`f09c5cadbc5e5876f60d4ace22514bf9cff4f6b9`；本报告对应其后的工作区改动。

本轮目标是让已经保存的错误判断能够被纠正，并让已有 Finding 的撤回或范围修订进入持久化历史和报告。沿用现有 Question、Finding、Run checkpoint、事务与审计；没有新增 Runtime、Context 机制或数据库版本。用户的长期目标仍是默认自主、全面且深入的专业研究；本轮工程验证不等于该目标达成。

## 核实的原因

1. `saveLedger` 允许 fresh `corrected` 更新 check，但闭合问题的状态变更只认可 `reopened`。将先前已存储的 answered 改为 refuted 时，旧状态和旧 checks 会被恢复，造成更正事件与当前问题不一致。旧存储测试先在内存中 Correct 再首次保存，没有覆盖更新已有闭合行。
2. `work/verify/corr4.log` 的失败来自固定计数断言，已经通过“运行仍可重试”的断言。旧纠错夹具增加一轮后还要求 `len(frames)==8`，而原 trace 有 9 轮。日志不足以支持“审计错误被错误分类成 blocked”，故本轮没有放宽 `admissionError` 或审计回滚语义。
3. 旧 correction 场景还把 count 7 的观察与 count 9 的 stdout 配在一起，将已经被反驳的命题改回 supports。该夹具不能证明同一证据误读更正，已用独立的新场景替代；原运行文件保留。
4. 原 `revised` 入口强制要求新观察或更正，无法表达“问题与检查判断正确，但成果文字夸大范围”。该情况现在可用原证据修订成果，无须假造新实验或修改问题。

## 实现边界

- 只有超过数据库事件序号的新 `corrected`，才能改变已关闭问题的状态；旧快照、旧更正事件不能覆盖最新判断。存储测试覆盖先保存旧结论、同事务重复保存、更正读回、stale 保存拒绝，以及改为 inconclusive 后保持 open。
- `correct_question_check` 必须引用本轮确实送达的原 check observation；仍保留同一证据引用。其控件名同时列入保留名称校验。
- 没有新观察的 `revised` 只允许原冻结 Question 与当前 Question 完全相同、命题方向不变，并提交完整 assessment。授权、当前模型回执、引用来源、旧证据保留、Observation links、版本 CAS、审计事务继续执行。
- 旧 correction 若已经包含在该 Finding 的冻结问题里，不能再次充当撤回依据。必须相对该已存判断存在新的问题/check 变化；专门负例已覆盖。
- 同证据修订验证的是来源和状态一致性，不会自动证明模型的文字真的缩小了影响范围，也不会保证结论正确。研究质量仍需要实际证据复核。
- 将既有第 18 版迁移登记为 `018_question_correction.sql`，修正迁移编号测试及公共测试的 schema 预期。SQL 原字节未改，SHA-256 为 `2d026ac6b7f5ac5486861b68be03ad7f6c9855683610d671cb7aedad93c26237`；未增加 schema 19。
- 兼容回归另查出 `ops/blob_backup.py` 只接受 schema 4–17，使既有第 18 版数据库无法备份。已补齐 18 的白名单支持；原摘要、存储身份、空库恢复和维护锁校验保留。`migration_v4` 的实际备份、恢复、并发恢复隔离和损坏包拒绝检查已通过。

## 最终实库验证

证据根目录：[`work/codex-revision-repair-20261203`](../../work/codex-revision-repair-20261203)。使用 WSL Ubuntu、Go 1.26、临时 PostgreSQL、确定性本地 Provider 和真实本地导出工具，外部模型调用为 0。

| 场景 | 本地 Provider 回合 / 实际工具 | 最终结果 |
| --- | --- | --- |
| `correction-final` | 7 / 1 | 同一 count 7 observation 被故意误读并形成旧 Finding，随后 corrected 为 contradicts；问题 refuted，原 Finding 新版 withdrawn。没有 reopen，没有新实验。 |
| `scope-final` | 6 / 1 | 只查 Sample 2，问题与检查保持 answered/supports；成果由两个样本的夸大标题修订为仅 Sample 2，Sample 1 明确未测试。没有修改账本事件或检查。 |
| `counter-observation-final` | 9 / 2 | 原有新反证路径回归通过：新观察、reopen、contradicts、撤回、finish。 |

三场景均断言：注入审计失败后仍只有旧结论版本、旧证据集和一个 checkpoint Finding；无修订审计事件、无部分写入。停止服务、撤掉故障后重启，复用原 Invocation 回执，只新增最后一个 finish 回合，工具不重复执行。原 Artifact 字节和摘要保持一致，新版、Finding 列表/详情、ReviewBrief 与报告一致；没有自动生成正式 Review 或 Acceptance。

每个场景的 `revision-helper-integration-test.log` 都实际执行了带 `-tags integration` 的 `TestAgentFindingRevisionStoredReplay`，四项子测试覆盖原创建回放、修订回放与改写拒绝、陈旧版本/未授权主体拒绝、旧具名签收失去当前效力而历史不被删除。

[`verification-summary.json`](../../work/codex-revision-repair-20261203/verification-summary.json) 记录最终三个场景、修改文件摘要及工作区基线。三个场景冻结的 322 个 Go 源码/模块文件摘要已逐一与工作区核对；旧、新 assessment Artifact 摘要另行复算。原有 `question_state_view.go` 用户修改未动，摘要保持 `7fa454d77e9219bff65d65e9e6c5117adb9033dc15f6d6ca352dd0cac27162a8`。

## 运行方法与其他检查

在仓库根目录，使用已有 Go/PostgreSQL 安装。`GOFLAGS=-buildvcs=false` 仅跳过 Windows 挂载目录中耗时的 VCS 元数据扫描，源码摘要由夹具另外保存，不改变产品验证规则。

```sh
export PATH=/usr/lib/go-1.26/bin:/usr/local/bin:/usr/bin:/bin
export GOTOOLCHAIN=local GOPROXY=off GOFLAGS=-buildvcs=false
export PGBIN=/usr/lib/postgresql/18/bin
python3 integration/specialist_revision.py --scenario correction --max-input-bytes 81920 --out work/NEW-correction
python3 integration/specialist_revision.py --scenario scope --max-input-bytes 81920 --out work/NEW-scope
python3 integration/specialist_revision.py --scenario counter-observation --max-input-bytes 81920 --out work/NEW-counter
AEGIS_QUESTION_LEDGER_LOG=work/NEW-ledger.log python3 integration/question_ledger_roundtrip.py
go test -race -count=1 ./internal/exportcheck ./internal/bootstrap
go vet ./internal/exportcheck ./internal/bootstrap
```

输出目录必须未存在。81920 是本地测试的显式现有容量，本轮没有提高生产默认容量。所有失败和中间结果保留：`correction-01` 的 plan 因继承 Worker 控件不在筛选后的工具列表中而拒绝（0 Provider 回合）；后续修正夹具声明后另开目录。`ledger-runner.log` 的首轮构建因跨盘 Git 状态扫描被终止，`ledger-runner-02.log` 与 `ledger-go.log` 为实际存储测试通过原件。`short-regression-01.log` 保留迁移编号失败及终止的首次全套检查；后续检查单独记录。

最终定向 race、vet、两项 Question 存储实库测试、三场景实库和修订回放检查已通过。`short-regression-02.log` 记录全仓 `go vet ./...`、integration vet 与 `go test -race -count=1 ./...` 通过，19 个有测试的 Go 包全部通过。

旧版兼容回归的 16 个 Python 脚本已逐项通过，按断点接续，不声称某一次 `sh integration/verify_v041.sh` 完整退出 0。原 shell 运行在 `migration_v4` 暴露 schema 18 备份白名单遗漏；修复后接续。各次结果与最终汇总见 [`legacy-verification.json`](../../work/codex-revision-repair-20261203/legacy-verification.json)：

- `legacy-results.json`：基础 API、研究 API、v1 迁移、v2 迁移四项通过；保存当时 v3/Blob 迁移的备份版本拒绝。
- `legacy-resume/legacy-results.json`：v3/Blob 迁移、多审查历史、主机执行三项通过；保存 Blob 脚本缺少 `PGBIN` 的环境错误。
- `legacy-final-remaining/legacy-results.json`：Blob、大文件、离线容器隔离、Agent 配置、Agent 运行、v4 迁移、公共列表、Context 契约、平台契约九项通过。

静态本机测试校验器构建现在显式使用 `-buildvcs=false`，避免其清空 `GOFLAGS` 后重新触发跨盘 Git 扫描；仍保留原 CGO/静态构建方式及服务 race 检查。补齐 `PGBIN=/usr/lib/postgresql/18/bin` 后另开日志目录执行，没有覆盖失败原件。容器回归实际验证隔离，并清理了测试容器和镜像。

交付状态：代码、说明和证据均在本 Harness 工作区，尚未提交或推送；已有用户修改保持不变。

## 仍未证明

这些是确定性工程场景，不是历史 `live-018`、`narrow-009` 被改写成通过，也不是新一轮真实模型能力验收。真实模型能否自主发现误读、正确缩小范围、完成 Worker 实验与回报、在未预告问题的新对象上取得全面深入覆盖，仍需各自的真实任务证据。本轮没有追加此类调用。
