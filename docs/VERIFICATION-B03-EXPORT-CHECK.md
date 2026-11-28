# B03 固定导出检查验收

## 结论

A02 与 B02 已在独立本地分支整合。正式 `aegis serve` 已能启动、调度和恢复有界的合成字段导出检查。两个本机真实模型试验均完成了「模型提议 → 实际执行 → 观察送达 → 下一次真实模型回执」。两次第二轮都重复建议已完成的控制，服务以 `blocked / duplicate_control` 结束且各只实际执行一次。**工程路径与恢复验证通过，真实模型按观察调整行动的验收未通过。** 自然人签收仍待完成。

## 基线与源码

| 项目 | 实际记录 |
| --- | --- |
| 共同祖先 | `33ebc0cc78724d8339e17f4c612969467d8c48e7` |
| A02 原验收 | `dev/context-working-view-quality` · `2ad8499928ac34947226fd1dec7045ef00fda8ef` |
| B02 原验收 | `dev/capability-management-b02` · `91055623cfaecc74019a80fa6576b49dbb21015d` |
| A03 共同开发 HEAD | `835da5e3f20a5d7b827a8c91e2ee888b90e13d66`。以上两个验收提交为直接父提交，双方相对共同祖先的改动文件无交集。 |
| B03 工程 | `dev/b03-research-feedback` · `738e588fe97086d1e366cdb4173c8d21618da35f` |

| 模块 | 有效变更 |
| --- | --- |
| [产品入口与迁移](../cmd/aegis/main.go)、[HTTP 接口](../internal/server/export_checks.go) | `aegis migrate` 加法安装 B03 表。需要显式启用 `AEGIS_EXPORT_CHECK=1` 和现有调度器。新增启动、查看、取消 API。 |
| [状态及接纳](../internal/exportcheck/store.go)、[推进](../internal/exportcheck/advance.go)、[取消与清理](../internal/exportcheck/stop.go) | 固定目标、Manifest、能力、资源、授权代次和输入版本。关联来源 Invocation、行动序号、运行 revision、目的、依据及引用。重复建议已完成的控制会阻断当前运行并保留原记录。显式启动新运行可登记独立复现理由。 |
| [Core-B](../internal/coreb/store.go)、[Scheduler](../internal/workflow/core_runner.go)、[Execution](../internal/execution/fixtures.go) | 在原准入事务检查模型授权代次。既有调度器推进检查点，使用原 WorkUnit、Workflow、R.1 执行。执行前重新核对登记版本和当前状态。 |
| [观察与固定来源](../internal/research/export_observation.go) | 以真实 stdout 产物成员为准。核对 Execution、收据、版本、字节长度和 SHA-256，事务内登记 Observation、Evidence 和下一轮 Context 快照。 |
| [A03 状态契约](core/B03_EXPORT_CHECK_CONTRACT.md) | GET 只允许同项目发起者及当前成员代次读取。版本 1 提供目标、预算、行动、状态和出处。示例覆盖 finished、unknown、cancelled，三例经 Draft 2020-12 检查。 |

B03 复用原 `export-field-check@1`、版本化 Manifest、既有结构化输出验证器、Invocation 账本及 B02 的 Digest Skill。模型看到技能内容和摘要，能力与权限由服务分别核验。Provider 支持矩阵沿用既有版本。限定合成导出器的样例名归本 Profile 与固定能力。项目隔离、授权代次、精确出处、幂等和未知结果保护是长期契约。

## 实际运行与反馈

以下 ID 仅在各自独立的测试数据库内有效。所有真实 exporter 进程退出码为 0，字段属性根据所捕获的 stdout 独立判断。

| 运行 | 模型与服务观测 | 结果 |
| --- | --- | --- |
| 已知 a-export-v2，确定性 Provider | Invocation 1 提议正常控制 → WorkUnit 1、Workflow 1、Execution 1、Observation 3、Artifact 6@1。Invocation 2 使用产物 6 的 `[0,34)` 确认本次正常样本保留公开字段、排除内部字段，提议缺必填字段控制 → WorkUnit 2、Workflow 2、Execution 2、Observation 4、Artifact 9@1。Invocation 3 使用产物 9 的 `[0,29)`，看到空标识符并结束。 | `finished`，判定样本不符合必填字段要求。[原始记录](verification/export-check-b03/known-deterministic.json) |
| 修订对照 a-export-v1，确定性 Provider | 正常控制生成 Artifact 6@1，stdout 62 字节含合成内部字段。Invocation 2 收到 `[0,62)` 后结束，判断正常控制已出现不符合项。 | `finished`。用于验证同一平台可承载不同推进路径，决策来自夹具。[原始记录](verification/export-check-b03/variant-deterministic.json) |
| 已知 a-export-v2，Qwen 实际生成 | 两次均返回合法结构及 `pending`。首轮正常控制获接纳，实际执行收据与 34 字节 stdout 已登记。第二轮包含精确产物、观察和已完成控制，仍建议 `normal_input`。 | `blocked / duplicate_control`，1 次执行、2 次真实回执。[原始记录](verification/export-check-b03/known-qwen-native.json) |
| 修订对照 a-export-v1，Qwen 实际生成 | 第二轮实际收到含合成内部字段的 62 字节 stdout、Observation 3 和已完成控制，仍建议 `normal_input`，判断留在 `pending`。运行材料没有提供预设缺陷位置或正确后续动作。 | `blocked / duplicate_control`，1 次执行、2 次真实回执。修订源自已封存的 R.1 夹具，未证明全新的独立盲测。[原始记录](verification/export-check-b03/variant-qwen-native.json) |

两次 Qwen 各按冻结配置执行一次，失败全部保留。复算核对四轮试验的 9 个实际请求摘要、B02 技能摘要和 5 条产物的下一轮请求内容，逐条匹配 Artifact 版本、原始字节范围、SHA-256、Execution、Observation 及发送正文。[复算记录](verification/export-check-b03/evidence-check.log)

## 用量与成本

环境为 Windows 上的 WSL Ubuntu、PostgreSQL 18.6、llama.cpp b12681。模型为本机 Qwen2.5 0.5B Instruct Q4_K_M，部署别名 `aegis-synthetic`，模型文件 SHA-256 为 `74a4da8c9fdbcd15bd1f6d01d621410d31c6fc00986f5eb687824e7b93d7a9db`。模型经原生产本地 Provider 通道调用。测试回环只记录 HTTP 并透传给实际推理进程。每题上限为 4 次调用、2 次实验、120 秒。上下文窗口 8,192 Token，输出预留与实际生成上限均为 700，安全余量 64，可用输入 7,428。生成 temperature 为 0。

| 模型试验 | 本地精确输入 Token | 本机 Provider 回执输出 Token | 本机 Provider 回执缓存命中 Token | 端到端耗时 |
| --- | --- | --- | --- | --- |
| 已知 v2 | 1,144 / 2,660 | 349 / 257 | 0 / 381 | 25.56 s |
| 修订 v1 | 1,158 / 2,642 | 339 / 246 | 0 / 381 | 25.57 s |

实际推理 4 次，云端生成 0 次，外部费用 US$0。本机运行未折算电费。指定云部署没有本轮可使用的独立凭据，未使用聊天记录中的凭据。已知 v2 的真实模型批次保存了产物和执行关联，未单独导出 CPU／RSS 收据。其余三批保存了工具资源收据。确定性运行中 3 个真实进程耗时约 7.14–8.75 ms，CPU 约 2.04–2.81 ms，峰值 RSS 26,132–28,808 KiB。单次进程测量不构成性能趋势。

## 恢复与回归

| 证据 | 实际结果 |
| --- | --- |
| [B03 九项故障](verification/export-check-b03/faults.json) | 模型或后续预算不足阻止新执行。重复提议保留一条实际成功执行。模型失联保持 Invocation unknown 及已完成 Execution。拒绝和结构错误保持各自原状态。 |
| [执行、重启与未知](verification/export-check-b03/faults.json) | 成功工具返回后注入 Observation 审计故障，中止服务。重启后从原收据恢复观察和当前检查点，原实验只有一条已完成 Execution。随后可启动另一项已接纳的控制。对真实进程完成后结果提交失败的场景，保留 Execution interrupted 和运行 unknown，未添加可用观察，也未重放执行。 |
| [撤权及迟到回执](verification/export-check-b03/faults.json) | 提议后的授权撤销阻止执行。取消遇到已派发 Invocation 时保留其 unknown。迟到回执未覆盖原状态。 |
| [A02 重启和配对恢复](verification/export-check-b03/a02-recovery.json) | v8 组件恢复 13 个读取入口，找回 1 个 file-backed Blob，新增模型请求为 0。其范围为 A02 历史对象。 |
| [I01 容量回归](verification/export-check-b03/i01-projection.json) | 联合源码的有效消息 13,634 字节，HTTP 正文 13,794 字节。原 8,192 字节配置在外部派发前拒绝。独立明确固定的 16,384 字节配置在回环 TLS 通过。该回归使用确定性服务。 |
| [Go 全量 race 与 vet](verification/export-check-b03/go-final.log)、[历史短回归](verification/export-check-b03/historical-short.log) | 全量 `go vet` 与 race 通过。仓库 v0.4.1 短回归脚本和其覆盖的实际历史迁移、撤权与配对恢复通过。 |

执行命令在 WSL 的仓库根目录运行。下列模型与二进制变量指向工作区已有的模型文件及 llama.cpp b12681 服务二进制。执行环境由 `../../work/dual-env.sh` 固定。

```bash
go vet ./...
go test -race -count=1 ./...
sh integration/verify_v041.sh
python3 integration/provider_projection_i01.py --out ../../work/b03/i01-projection.json
python3 integration/context_history_recovery_a02.py --server "$llama_bin" --model "$gguf" --out ../../work/b03/a02-recovery.json
python3 integration/export_check_faults_b03.py --server "$llama_bin" --model "$gguf" --out ../../work/b03/faults-final.json
python3 integration/export_check_b03.py --server "$llama_bin" --model "$gguf" --out ../../work/b03/offline-final
python3 integration/export_check_b03.py --server "$llama_bin" --model "$gguf" --out ../../work/b03/offline-a1 --tool a-export-v1
python3 integration/export_check_b03.py --server "$llama_bin" --model "$gguf" --out ../../work/b03/live-local --live-local
python3 integration/export_check_b03.py --server "$llama_bin" --model "$gguf" --out ../../work/b03/live-local-a1 --tool a-export-v1 --live-local
```

## 未完成与准入

- **真实模型行动调整未通过。** 下一次限定验收应使用已明确固定的可用模型配置和同样的安全合成能力，保留各场景第一次结果。此次限制包括已知与修订两种夹具，产物范围和步骤上限有界。原始回执、观察和执行记录支持原因复查。
- **A03 可并行开发。** 共同 HEAD 已具备 A02/B02 接口，B03 工程提交提供版本化读取接口和状态夹具。工作视图联合实测待 A03 实现后执行。
- **独立自然人签收、新表与配套 Blob 的独立配对恢复、新旧二进制混合写入、指定云模型在 B03 路径上的组合调用均待验。** 本台机器的清洁临时数据库复现及同库服务重启有工程证据。
- Finding 确认和目标 Acceptance 继续独立复核。Core-C 综合质量未通过、Core-D 正式准入暂缓、历史成绩及生产默认维持原记录。未启动延期长稳。本地开发分支单独提交。
