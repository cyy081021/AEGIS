# Core-C.3 短回归记录

测试在 WSL Ubuntu、临时 PostgreSQL 18 实例以及本机 Chromium 上运行。涉及历史二进制的测试从仓库中的对应提交构建，保存的快照、请求及界面截图沿用各自测试的原始格式。以下命令从此次 Core-C.3 工作树根目录执行。`R=docs/verification/core-c3/regressions`，`S=../../work/v040-inference/runtime/llama-b12681/llama-server`，`M=../../work/v040-inference/qwen2.5-0.5b-instruct-q4_k_m.gguf`。WSL 的统一环境为 `../../work/dual-env.sh`。旧版本打包使用工作树的 Linux 绝对 `GIT_DIR` 和 `GIT_WORK_TREE`，避免 Git 将 Windows 工作树路径误解为 Linux 路径。

|回归命令|实测结果与原始记录|
|---|---|
|`go vet ./...`、`go test -race -count=1 ./...`|通过。无测试的 Go 包依照包级输出保留。[go.log](go.log)|
|`sh integration/verify_v041.sh`|通过，包括原有任务、研究数据、执行与权限、公开契约、跨项目、撤权及历史短回归。[verify-v041.log](verify-v041.log)|
|`python3 -u integration/core_a_acceptance.py`|通过，16 个并发准入、任务恢复、门禁、取消及审计事务回滚均获验证。[core-a.log](core-a.log)|
|`python3 -u integration/core_b_acceptance.py --out "$R/core-b.json"`|通过。三轮确定性会话和持久化调用账本覆盖重启后的未知结果、尚未派发的恢复与后端权限隔离。[原始账本](core-b.json) · [运行日志](core-b.log)|
|`python3 -u integration/core_b_revocation.py`|通过。实际模型 HTTP 派发期间撤销再授权，旧代次收到的迟到草稿被拒绝，仅派发一次。[core-b-revocation.log](core-b-revocation.log)|
|`python3 -u integration/core_c1_corrupt_recovery.py`|通过。确定性异常端点配合临时 PostgreSQL，损坏的固定输入触发审计并阻止重新派发。[故障记录](corrupt-recovery.json)|
|`python3 -u integration/migration_core_c0.py`|首次因 WSL 中的 Git 路径导致归档失败，补充显式 Git 环境后重试通过。五条路径分别验证历史行、DDL 注入回滚、数据库/Blob 配对恢复及重复迁移。此处验证的是旧路径终点 C.0。C.1→C.2 另测。[首轮](migration-c0-five.log) · [五条迁移](migration-c0-five-retry.log)|
|`python3 -u integration/core_c2_joint.py --server "$S" --model "$M" --out "$R/joint"`|通过。冻结 C.1 历史库升级、占用拒绝、注入回滚、旧写入进程拒绝、独立恢复均实测。涵盖撤权、跨会话约束、取消或重启后的未知调用，以及必要来源预算超限时拒绝派发。原生配对 3,161→1,171 个输入 Token；12 项历史摘要事实均能溯源。历史铺设使用合成草稿。[迁移及故障](joint/migration-and-faults.json) · [运行输出](joint.log)|
|`python3 -u integration/core_c2_outputs.py --out "$R/output-lifecycle.json"`|通过。校验原始字节、范围、原始可见权限、项目/成员代次、清理与配对恢复。日志中的不一致数据库/文件错误为刻意注入，脚本确认拒绝恢复。[逐项结果](output-lifecycle.json) · [运行输出](outputs.log)|
|`python3 -u integration/context_core_a_resources.py --out "$R/large-artifact-resources.json"`|通过，20 MiB 的临时制品运行三组进程冷/热读取，保留摘录与完整性、SQL 与进程资源观察。[原始测量](large-artifact-resources.json) · [摘要输出](large-artifact.log)|
|`npm --prefix frontend run build`|生产构建通过。前端沿用锁文件匹配的本地依赖。[frontend-build.log](frontend-build.log)|
|`python3 -u integration/workbench_browser_v06.py --windows-browser --out "$R/ui-v06"`|真实前后端通过 17 页导航、10,000 节点分页、真实 503 与恢复、跨项目及撤权后清理。[日志](ui-v06.log) · [截图目录](ui-v06)|
|`python3 -u integration/browser_core_c0.py --windows-browser --history --out "$R/history-ui"`|真实浏览器通过 C.0 资料与调用双向追溯、Core-A 工作流与具名门禁、A.3 候选解释及 Core-B 三轮会话的重载/停止。[日志](history-ui.log) · [截图](history-ui/browser/fixed-input.png)|
|`python3 -u integration/browser_core_c1.py --windows-browser --server "$S" --model "$M" --out "$R/browser-c1"`|真实接收端及浏览器通过输入哈希、原生计数、固定范围及重新打开。[browser-c1.log](browser-c1.log)|
|`python3 -u integration/browser_core_c2.py --windows-browser --server "$S" --model "$M" --out "$R/browser"`|真实浏览器通过父消息、键盘展开、刷新、离线隐藏和重新授权；撤权事件到达后，未完成的请求不会恢复敏感字节。[browser.log](browser.log)|

C.1 近窗口实验另存了三组真实送达与计数证据。原平台 Benchmark 的 48 次准入中，“省略可选元数据”的 12 次有 11 次达到 128 Token 输出上限并截断。当前组件直接运行旧联合脚本时，历史 fixture 要求组件 2，未派发便被挡住。随后分别使用冻结 C.1 二进制以及当前组件的兼容回放驱动实测旧模型断言，原始失败保留。[复测命令与结果](c1-replay/RESULTS.md)

本清单覆盖短回归。独立人员签收和已延期的 2/4 小时长稳不计入本轮统计。
