# B04 联合研究流程与恢复验收

**共享行动、两种工具路径和独立恢复通过工程验收。第二种流程的真实模型闭环及按观察调整行动未通过。** 两次本机模型均在第一次回执提出结束，并将结果标为资料不足。服务保存缺证终态，两次均无工具派发。

| 基线 | 提交 |
| --- | --- |
| A03 验收 | `181fdb5dee621765861ed0b4e0226663c71ccb53` |
| A03 中的 B03 工程 | `738e588fe97086d1e366cdb4173c8d21618da35f` |
| A03 最终输入正文修复 | `536dc8990babddde3b89ba542e3daa41ca917029` |
| 合入的 B03 原验收 | `1c317a8b072e0fe339f446b0d4602f84b16548d4` |
| A04 共同 HEAD | `ae19b4652fe730aa58bf372a451be7507564eb25` |
| B04 工程 | `a9d44e6ca77c85891fc250487cc19d11f4f76d2a` |

B03 历史 Qwen 两例仍未通过。A03 指定 Sol High 配置的固定导出真实反馈按原报告通过。合并提交的工程文件与 A03 一致，只补证据和导航。[联合基线](VERIFICATION-A03-B03-JOINT.md)

## 公共行动与第二种任务

同一有界运行表、Workflow/Scheduler、Core-B Invocation、R.1 Execution、Context 快照及证据库承载两种任务。Profile 选择固定控制，程序固化能力、版本、操作、输入、来源 Invocation、准入 revision、预算及授权。新增状态 v2 在读取时连接已登记的输出成员。旧导出接口及数据按 v1 解释。C01–C09 继续开放。[A04 契约与夹具](core/B04_RESEARCH_ACTION_CONTRACT.md)

本轮任务固定为在两个合成颜色样本中找一个精确计数的反例。正常与变体使用相同任务、模型参数、预算和候选行动。两个不同构建都由自制源生成。变体只修改合成计数语义，摘除源码和预期结果后向模型提供目标和既有能力。已用开发样本单列，预备的两组后续输入仍未派发。[后续输入](core/fixtures/counter-followup-inputs.v1.json)

| 批次 | 真实工具、观察及续轮 | 判定 |
| --- | --- | --- |
| 已知构建、确定性 Provider | Invocation 1 选参考样本，WorkUnit 1、Workflow 1、Execution 1 的 stdout 为 `{"blue":2,"red":1}`。Observation 3 和精确输入进入 Invocation 2，提出结构读取。WorkUnit 2、Workflow 2、Execution 2 返回 ELF64、x86-64 等实际元数据，Observation 4 进入 Invocation 3，随后有界结束。 | 工程通过。夹具可选择结构补证和另一个行为控制。[原始轨迹](verification/research-b04/known-fixture.json) |
| 计数变体、确定性 Provider | 参考样本两行 blue 的实际 stdout 为 `{"blue":1,"red":1}`，进程仍退出 0。Invocation 2 读到精确输入、stdout 和 Observation 3，给出反例并结束。 | 工程通过。两条路径差异由真实输出触发，决策为确定性夹具。[原始轨迹](verification/research-b04/variant-fixture.json) |
| 已知构建、真实 Qwen | 1 次正常本机 Provider 回执。首轮 `finish / insufficient`，没有提出实验。 | `needs_evidence / draft_finished_with_open_conditions`。[首次真实回执](verification/research-b04/known-qwen-first.json) |
| 计数变体、真实 Qwen | 1 次正常本机 Provider 回执，相同首轮决定。 | 同样保留缺证终态。[首次真实回执](verification/research-b04/variant-qwen-first.json) |

四批均使用正式 `aegis serve`。确定性批次保存 WorkUnit、Workflow、Execution、实际 stdout／stderr／解析产物、Observation、精确输入和下一轮请求，并逐一核对请求 SHA 和来源正文。两个真实批次均有独立回执，但因首轮未提议行动，真实模型—工具—模型和观察分歧质量验收均无通过证据。找一个反例的停止语义仅用于本开发任务。现有 Finding 仍为 `candidate`。

本机实际配置为 Qwen2.5 0.5B Instruct Q4_K_M、llama.cpp b12681、输出上限 700、temperature 0，每运行上限 4 次模型调用、2 次执行和 120 秒。两次本地模型回执输入各 2,135 Token，输出 369 与 371，缓存命中均为 0。云端调用 0，外部费用 US$0。本轮环境没有可用的独立云端凭据。变体初次准备遇到 Go internal 导入路径限制，使用覆盖编译修正。还有并行验证时的服务启动超时，发生在模型派发前，降低并行重试后通过。原错与首次实际回执分开归档。

## 独立恢复与短回归

| 验收 | 结果 |
| --- | --- |
| 联合 B03/A03 状态 | 在真实 PostgreSQL 和真实固定导出工具运行上生成成功、Invocation unknown、Execution unknown 三类对象。服务恢复到独立数据库和 Blob 目录后比对 23 个 API 读取、17 份字节来源、7 个 Blob、Evidence 行、回执和目标 revision。数据来自确定性 Provider 与真实产品工具执行，A03 已归档的付费模型运行保持原证据。[独立恢复](verification/research-b04/b03-product-pair.json) |
| A03 旧二进制兼容 | 使用 `181fdb5` 构建的真实 A03 二进制生成同类历史状态，备份并恢复后执行 B04 加法迁移。数据库基础 schema 9、Context v8，新增研究行动组件 v1。原 API 与精确字节读回一致。[旧库恢复后迁移](verification/research-b04/a03-upgrade-pair.json) |
| 新状态 v2 | 第二种已知流程的 3 次 Invocation、2 条 Execution 和 4 个 Blob 在独立数据库和目录恢复。读取和输出复算通过。[状态 v2 独立恢复](verification/research-b04/known-fixture.json) |
| 恢复副作用与故障 | 读取未新增模型请求、Execution 或进程收据。已恢复 unknown 保持原状态。缺失 Blob、清单摘要错误、事务内库存不一致三项均拒绝发布。失败目标无已提交关系，目标目录与临时阶段均未残留。 |
| 授权与历史 | B03 联合故障跑覆盖撤权、取消迟到回执、unknown、重复行动、目标修订、执行结果已保存后的重启。第二 Profile 所需的结构读取授权单独撤销时，任务准备被拒绝。已通过 Go vet、race、历史短回归及 I01 固定来源/TLS 派发回归。部署使用单写者，混合二进制并行写入未验。[历史短回归](verification/research-b04/short-regression.log) · [I01 TLS 复验](verification/research-b04/i01-projection.json) |

## 复验入口

在 WSL 仓库根目录，以已有 b12681 及 Qwen 模型作为 `$llama_bin` 和 `$gguf`。旧库对照的 `$a03_bin` 从 `181fdb5` 的源码档案构建。

```bash
sh integration/verify_v041.sh
go test -race -count=1 ./internal/agentruntime ./internal/coreb ./internal/exportcheck ./internal/server
python3 integration/research_pair_restore_b04.py --server "$llama_bin" --model "$gguf" --out /tmp/b04-pair.json
python3 integration/research_pair_restore_b04.py --server "$llama_bin" --model "$gguf" --baseline-binary "$a03_bin" --upgrade-binary "$b04_bin" --out /tmp/b04-a03-upgrade.json
python3 integration/counter_research_b04.py --server "$llama_bin" --model "$gguf" --out /tmp/b04-known.json
python3 integration/counter_research_b04.py --server "$llama_bin" --model "$gguf" --out /tmp/b04-variant.json --variant
python3 integration/counter_research_b04.py --server "$llama_bin" --model "$gguf" --out /tmp/b04-known-native.json --native
python3 integration/counter_research_b04.py --server "$llama_bin" --model "$gguf" --out /tmp/b04-variant-native.json --native --variant
```

A04 可以继续对接状态 v2。B04 整体验收保持开放，剩余退出条件是可信的第二任务真实闭环、实际观察引发的行为差异与独立自然人签收。通用研究能力、Core-C 综合质量和 Core-D 正式准入按各自门槛继续追踪。延期长稳仍延期。历史证据和工作区原分支保留。[原始证据校验清单](verification/research-b04/SHA256SUMS)
