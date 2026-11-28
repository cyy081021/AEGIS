# A04 跨任务实验上下文与证据交付验收

**两种固定研究任务的实验出处和实际输入通过工程验证。真实 Qwen 续轮的状态使用未通过。** 实际读到输出的三次生成均建议重复已经执行的控制，Runtime 已拒绝。第二种任务由真实模型自主发起实验仍未通过。

| 基线或交付 | 提交 |
| --- | --- |
| A03 验收 | `181fdb5dee621765861ed0b4e0226663c71ccb53` |
| A03 祖先 B03 工程 | `738e588fe97086d1e366cdb4173c8d21618da35f` |
| A03 祖先输入正文修复 | `536dc8990babddde3b89ba542e3daa41ca917029` |
| B 线给出的共同基线 | `ae19b4652fe730aa58bf372a451be7507564eb25` |
| B04 工程 | `a9d44e6ca77c85891fc250487cc19d11f4f76d2a` |
| 联合运行代码 | `3647f8627e528eb0dbf3cfd942893fb6317603fd` |
| Inspector 和受控真实续轮脚本 | `2087ee878dd719fba657f43b986029570636f4d2` |

两次祖先检查均通过。共同基线到 A04 保留原分支、Core-C 质量成绩、A03 原始批次和 B04 原验收。A04 使用独立工作树和分支 `dev/context-experiment-evidence-a04`。[共同基线](VERIFICATION-A03-B03-JOINT.md) · [B04 验收](VERIFICATION-B04.md)

## A03 封存容量复算

| 轮次 | 有效消息字节 | 完整 HTTP 请求体字节 | 消息准入余量 | 供应商输入 / 生成 / 推理 Token |
| --- | ---: | ---: | ---: | --- |
| 1 | 7,776 | 7,936 | 24,992 | 1,739 / 481 / 156 |
| 2 | 16,891 | 17,051 | 15,877 | 4,114 / 762 / 259 |
| 3 | 26,798 | 26,958 | 5,970 | 6,681 / 592 / 105 |

A03 使用独立 Manifest #2 v1，部署为 `gpt-6.2-sol` High、`openai-chat-completions-json-object@1`。上限 32,768 字节核算的是最终序列化 `messages`，生成上限 2,048 Token。三条记录均为 `verified`，收到 HTTP 200。脚本验证实际请求体摘要、消息摘要和两处原始消息数组字节完全一致，并逐轮从请求体独立量出 160 字节封装。云端原批次没有本地 Tokenizer 计数。另一个 8,192 窗口离线回放的 1,958、4,256、6,662 Token 只对其自己的有效消息有效。用量明细和 Manifest 摘要保存在复算记录。[逐轮复算](verification/context-experiment-a04/capacity-a03.json)

## 契约和验收边界

A04 在 `research-working-state@1` 中追加可选 `experiment-evidence@1`。两种固定任务均可在原请求用 `"context_evidence":"experiment-evidence@1"` 显式选择投影。已有请求继续使用原工作视图和容量路径。实验成员通过同项目授权及执行中实际记录的方向、角色与顺序号核对。输入与接纳时钉住的 Artifact 进一步复核，Observation 使用现有输出证据关系。Inspector 显示当前引用、范围、实际正文状态及缺口，原件链接经过既有会话网关和 API 授权。

程序保留硬拒绝，包括越权、错误的执行或版本、无效范围以及摘要不符。只有调用实际收到的固定字节才计入正文交付。原件定位、有出处的部分预览、真实的空 stderr、未采集和结果未知各有明确状态。Profile 声明需要完整正文还是固定范围。执行状态与研究判断分别保存。A04 无新表与迁移。B04 既有加法迁移和恢复证据由 B 线归档。[契约与接入](core/EXPERIMENT_CONTEXT_A04.md)

## 实际请求与模型使用

使用实际 `aegis serve`、隔离 PostgreSQL、正式 Conversation/Invocation、固定 R.1 工具和本地 llama.cpp b12681。确定性 Provider 控制用于复现接线。模型实际调用采用已登记的本地 Qwen2.5 0.5B Q4_K_M，生成限额 700 Token。一共五次真实本地生成，云端调用 0、外部费用 US$0。凭据在本轮安全配置中未找到，Sol High 的新版派发未做。历史 Sol 运行留在 A03，不并入本轮。

| 联合运行 | 工程与来源 | 后续使用 |
| --- | --- | --- |
| 导出器，确定性 Provider | 三轮、两次真实执行。实际正常输入和 stdout 配对，缺必填字段时的真实输出及 Observation 进入第三轮。 | 夹具完成流程，认定仅限两个固定控制。 [原始账本](verification/context-experiment-a04/export-a04-final.json) |
| 导出器，真实 Qwen | 首轮选正常控制。第二轮完整收到输入、stdout 及 Observation，引用编号和摘要核对通过。 | 提议再次运行同控制，`duplicate_control` 阻断。 [真实回执与核对](verification/context-experiment-a04/export-native-final-delivery.json) |
| 自制计数器，正常及反例构建，确定性 Provider | 正常构建三轮、两次真实执行，参考样本包含两行 blue，stdout 为 `{"blue":2,"red":1}`，结构读取的元数据进入续轮。变体两轮、一次执行，参考样本相同，真实 stdout 为 `{"blue":1,"red":1}`。两者退出码均为 0。 | 正常构建继续验证结构，反例在取得实际不一致值后结束。这是确定性决策验证。 [正常轨迹](verification/context-experiment-a04/counter-formal.json) · [反例轨迹](verification/context-experiment-a04/counter-variant.json) |
| 自制计数器，真实 Qwen 从首轮开始 | 首轮正式请求和回执可核对，未发起执行。 | 模型输出 `finish / insufficient`，系统保留缺证。 [首轮原始回执](verification/context-experiment-a04/counter-native.json) |
| 自制计数器，夹具选首项控制，真实 Qwen 续轮 | 两个构建均成功执行一次。同样输入以及不同 stdout 和对应 Observation 确实进入了各自真实续轮。 | 两次真实回复均没有提及所测观察，并选择重复控制。程序均保留重复阻断，真实反证使用未通过。 [正常续轮](verification/context-experiment-a04/counter-followup.json) · [反例续轮](verification/context-experiment-a04/counter-followup-variant.json) |

正向账本逐轮核对请求 SHA、来源 ID、版本、表示、字节范围、摘要、输入成员角色、已提交执行和 Observation。未发现来源或版本错配。两个真实计数续轮分别有 5,056 和 5,102 输入 Token，各生成 81，缓存命中为零。真实导出器两轮分别 2,002 和 5,177 输入 Token，生成 276 和 262，缓存命中为 0 和 380。用量来自本地实际回执。不据此推断云端费用、缓存收益或模型能力的一般规律。

## A04 容量与增长

联合部署使用明确的 12,288 本地窗口，可用输入 11,524 Token。导出三轮有效消息依次为 7,969、16,905、26,285 字节，实测 1,998、4,939、7,996 Token。计数器正常构建的三轮为 9,069、18,045、27,263 字节，实测 2,165、5,056、7,909 Token。分词受各自实际日期、运行记录和消息内容影响。

旧导出路径用原 8,192 窗口完整跑通，第三轮 22,241 字节、6,652 Token。显式启用 A04 后，以相同窗口重新验证，第三轮 26,285 字节、7,994 Token，超出可用的 7,428 Token，保存 `budget_exceeded` 后未派发。新版和旧版当前固定来源的正文摘要一致。两边当前来源各占 6,493 序列化字节。第三轮增加的 4,044 字节位于研究状态消息。A04 第三轮分解为系统 2,089、工作历史 5,503、研究状态 10,145、当前来源 6,493、当前问题 2,040、结构分隔 15 字节。扩展重用当前引文，未重新发送输入或输出全文。没有观察到可归于本轮的压缩或成本改善。[原 8K 回归](verification/context-experiment-a04/export-legacy-final.json) · [显式新投影 8K 拒绝](verification/context-experiment-a04/export-capacity-8192-delivery.json)

## 回归和仍待验证

| 检查 | 结果 |
| --- | --- |
| 相同正文字节、不同制品版本、执行、角色顺序号与错误范围 | Go 定向负例通过。固定的二进制按原件定位，文本摘要不冒充内容。 |
| 历史的同编号及非恒等引用、恢复、缺失历史 Blob、撤权 | 独立 PostgreSQL 与本地 TLS 回归通过。旧 #1 重绑到当前 #3，缺失来源期间零派发，撤权恢复后的旧代次继续被拒绝。 [原始结果](verification/context-experiment-a04/history-final.json) |
| 预算、重复、拒绝、无效输出、取消、目标 revision、执行 unknown 与 Invocation unknown | B03 兼容故障测试在联合源码通过。 [原始结果](verification/context-experiment-a04/faults-final.json) |
| 未知状态与缺失内容 | Go 投影测试通过，空输出、未知和原件定位分别呈现。固定研究流程当前遇到中断会先停止，跨会话 unknown 续接和活跃同运行目标修订尚待 B 线完整恢复契约。 |
| DB / Blob | 计数器的两条 Execution、三次 Invocation 及四个 Blob 在独立配对恢复后成功复算，恢复读取产生零模型请求和零新执行。 [原始结果](verification/context-experiment-a04/counter-formal.json) |
| Go 与历版短回归 | `go vet ./...`、`go test -race -count=1 ./...`、`sh integration/verify_v041.sh` 均通过。 [原始日志](verification/context-experiment-a04/short-final.log) |
| Inspector | Lint、8 项组件测试、2 项网关测试和生产构建通过。新增展示测试核对未知、原件定位及固定下载链接。 [原始日志](verification/context-experiment-a04/frontend-final.log) |
| 独立自然人签收、两小时及四小时长稳 | 待验及延期。 |
| Sol High A04、完整研究能力 | 本轮未验证。Core-C 综合质量与 Core-D 正式准入仍按原记录。 |

## 复验

```bash
go vet ./...
go test -race -count=1 ./...
sh integration/verify_v041.sh
python3 integration/context_capacity_a04.py /tmp/a03-capacity.json
python3 integration/context_history_parent_a03.py --out /tmp/a04-history.json
python3 integration/export_check_faults_b03.py --server "$llama_bin" --model "$gguf" --out /tmp/a04-faults.json
python3 integration/export_check_b03.py --server "$llama_bin" --model "$gguf" --out /tmp/a04-export --experiment-evidence --context-window 12288
python3 integration/counter_research_b04.py --server "$llama_bin" --model "$gguf" --out /tmp/a04-counter.json --experiment-evidence --context-window 12288
python3 integration/counter_research_b04.py --server "$llama_bin" --model "$gguf" --out /tmp/a04-followup.json --experiment-evidence --context-window 12288 --native-followup
python3 integration/context_delivery_a04.py /tmp/a04-followup.json /tmp/a04-followup-audit.json
python3 integration/context_delivery_a04.py docs/verification/context-experiment-a04/export-capacity-8192.json /tmp/a04-pair.json --legacy docs/verification/context-experiment-a04/export-legacy-final.json
cd frontend
npm run lint
npm test
npm run build
```

可在计数器命令附加 `--variant` 获取反例构建。省略 `--experiment-evidence` 可复验旧视图。导出测试将显式 A04 的窗口设为 8,192 时，预期在保存第三轮记录后报告容量拒绝。[原始证据校验表](verification/context-experiment-a04/SHA256SUMS)
