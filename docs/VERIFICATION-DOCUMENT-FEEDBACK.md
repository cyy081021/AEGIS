# AEGIS 普通文档反馈工程验收

2026-11-27 补测。DeepSeek Flash 的完整资料校准、真实补读及同检查点恢复已完成。两条配对任务都观察到正确的分支行动。B1 的完整正确率为 5/6，未达到冻结质量门槛。[A 组实测](verification/document-feedback/FLASH_A_RESULT.md) · [B/C 实测](verification/document-feedback/FLASH_BC_RESULT.md)

2026-11-27 扩样。已完成结果契约复审及 60 道新留出题的三组本机实测。B1 原版完整可交付 13/45，显式约束组为 8/45，普通文档质量门槛仍未达到。[扩样验收](VERIFICATION-DOCUMENT-FEEDBACK-EXPANDED.md)

以下内容为当时的本地工程验收和试验计划。

**有界只读反馈、重启与历史压缩的工程路径已验证。真实 Qwen 会提出补读请求，但本次未证明它能根据后续观察可靠修订判断。较强模型与新版结果契约的质量验证仍待本批次付费授权。**

基线为检索扩样提交 `d49fde93eb7b72daddb2e80535fa423439a0630d`。独立分支 `dev/core-c3-document-feedback` 的生产工程提交为 `8aff92e794455329b0ceb075fba57a8bd6b2a672`。[复用清单、契约与架构决定](adr/0014-bounded-document-feedback.md) · [HTTP 接口](INTERFACE_CONTRACTS.md) · [冻结评测和成本计划](core/DOCUMENT_FEEDBACK_EVALUATION.md)

## 工程结果

现有 Core-B Conversation 保存模型动作，服务器推进接口只消费最新成功、仍授权的 Invocation。已批准目录中的固定片段通过原 Context Manager 读取。读取成功生成新的固定快照，工具请求及回执随下一条会话消息入库，实际发送的正文与编号可在 Invocation 账本核对。只读句柄与引用索引分开。工具集合限于固定目录的标题搜索和批准的文本片段读取；邻近片段或其他版本需要预先登记各自的句柄。可选 WorkUnit 只投影状态和 revision。目前推进器由客户端请求，实际派发通过原 Core-B 生命周期。研究结论与验收状态继续由原流程管理。

| 证据 | 实测结果 |
| --- | --- |
| 反馈因果链 | 两份合成任务首轮的任务、目录和实际正文相同，过期时间字段随会话变化。可控 Provider 首次均选择 h2。收到 amber 时选择 h3 并交付红色包装，收到 jade 时选择 h4 并交付蓝色包装。客户端推进调用没有指定下一份材料。证明了作用链接线；动作策略是确定性测试函数。[amber](verification/document-feedback/verified/fixture-amber-feedback.json.gz) · [jade](verification/document-feedback/verified/fixture-jade-feedback.json.gz) |
| 同一检查点原文与压缩 | 将已成功提出首次读取的同一个数据库及 Blob 检查点恢复到两个独立库。两臂均准确续读 h2 与 h4，保留初始任务、引用身份和最终蓝色包装。对应的原历史为 843、1219 个输入 Token，压缩后为 891、1266。短历史增加 48、47 个 Token。[配对原始轨迹](verification/document-feedback/checkpoint.json) |
| 独立重启续跑 | 已完成的工具结果和已返回的下一条动作在重启后仍能消费。压缩输入的父消息匹配，最终正确引用 blue wrapper。另有一条模型调用在派发后中断，被登记为 `unknown`，重启后调用数保持不变，推进返回 409。[压缩与重启](verification/document-feedback/verified/compression-restart.json.gz) · [故障证据](verification/document-feedback/verified/faults.json.gz) |
| 取消和权限 | 派发途中取消后丢弃迟到草稿。撤权和再授权后的旧推进分别返回 403。跨项目快照返回 404。非法动作字段、目录外句柄及完全重复读取按不同状态记录，后续只允许结案。[故障证据](verification/document-feedback/verified/faults.json.gz) · [参数和身份](verification/document-feedback/bounds.json) |
| 审计和容量 | 注入工具审计插入失败后，推进与快照绑定未提交，同一请求可重试，重复接纳返回原 Invocation。过大必要内容经原生计数为 12,493 Token，拒绝发生在派发前，Provider 调用数为 0。[故障证据](verification/document-feedback/verified/faults.json.gz) · [容量](verification/document-feedback/bounds.json) |
| 历史兼容 | 组件 4→5，基础 schema 9。真实旧二进制和历史数据升级前后各恢复一份完整 DB/Blob 配对，均有 3 个旧对象。活跃写进程和迁移后旧二进制均被拒绝。注入末段失败后组件保持 4，工具表没有泄留。旧快照原文、C.3.1 文档结果、空来源、撤权与压缩仍可实跑。[迁移记录](verification/document-feedback/migration.json) · [C.3.1 回归](verification/document-feedback/c31-regression/engineering.json.gz) |

开发首轮真实调用曾在只允许完成时仍返回读取请求；服务器拒绝推进，测试停止。修复后按当前投影收紧动态 Schema，接收端独立检查允许动作。又将已读与未读句柄混合的请求改为只执行其中的新句柄，原请求、已计调用和真正读入的句柄分别保存。纯重复动作仍触发无新增信息。早期原回执完整保留。[首次失败](verification/document-feedback/run.log) · [中间复验](verification/document-feedback/retry.log) · [最终工程回归](verification/document-feedback/verified.log)

## 本地真实推理

8 道新合成任务在调用前封存，包括 6 道可回答题、9 项必要事实、2 道资料不足题。另对 2 道配对任务运行压缩诊断。全部使用本地 Qwen2.5-0.5B，测试语料和金标独立保存。下表的「正确且有引用」来自冻结表达匹配和可解析的来源身份，不构成完整语义或自然人复核。推理秒数为原服务报告的预填充与解码相加。[封存](../integration/fixtures/document_feedback/SEALED.json) · [逐题指标](verification/document-feedback/holdout-metrics.json) · [逐次实际输入与响应](verification/document-feedback/holdout)

| 条件 | 模型 / 工具调用 | 输入事实覆盖 | 正确且有引用 | 整题完整 | 合法 Invocation | 输入 / 输出 Token | 推理秒数 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| A 完整资料 | 8 / 0 | 9/9 | 0/9 | 0/6 | 7/8 | 2,702 / 736 | 15.6 |
| B0 初始读集 | 8 / 0 | 3/9 | 1/9 | 1/6 | 8/8 | 3,599 / 334 | 11.7 |
| B1 允许补读 | 22 / 20 | 7/9 | 1/9 | 1/6 | 22/22 | 16,195 / 499 | 39.8 |
| B2 补读加缺口提示 | 23 / 23 | 6/9 | 0/9 | 0/6 | 23/23 | 18,884 / 543 | 48.7 |
| C 两道压缩诊断 | 4 / 2 | 0/2 | 0/2 | 0/2 | 4/4 | 2,640 / 108 | 5.9 |

B1 执行补读后必要事实覆盖从 B0 的 3/9 增到 7/9，完整作答仍为 1/6。B2 增加调用且没有得到更完整的回答。本地模型收到不同复核后，B1 的两道配对任务皆未选择正确的下一片段，一条选了旧假设对应的规则，一条再次请求已读句柄。B2 也未成功。压缩诊断重新生成了初次动作，两条均先请求已读句柄，无法用这两条模型回执估计压缩对相同动作检查点的因果影响。同检查点的见证来自上面的确定性工程恢复。

完整固定资料组的 A 有一次 `length` 截断，其他输出虽有合法结构，仍漏掉所问事实。B0/B1/B2 宣称完成或冲突但缺必要证据的题分别为 7/8、4/8、5/8。三组对 2 道无答案题均未生成合格的业务资料不足状态。B0 的保修日期题还把任务投影的到期时间错认成保修期限，另有回复照抄提示示例。两项都保留为解释生成失败的原始反例。新样本较少，C.3.1 阈值用于判断这次已测条件；本轮工程演示只覆盖普通材料的有界反馈。[任务与事实金标](../integration/fixtures/document_feedback/gold.json) · [评测数据](verification/document-feedback/holdout-metrics.json)

## 较强模型与下一步

本批次没有已确认授权覆盖的较强 Provider 或安全配置中的可用凭据，实际云调用为 0。Flash 正式方案只发送冻结的 8 道合成任务。高峰、无缓存估算为 US$0.132，拟定最高 **US$0.15**，最多 **78 次**，每次最多 4,096 个供应商输入 Token 和 384 输出 Token。分组预算、计量条件与限制均已登记。Flash 的新版结果兼容、真实模型标识、语义质量和 B/C 推理效果均待新回执。历史 Flash 回执保留为早期对照。[试验与预算](core/DOCUMENT_FEEDBACK_EVALUATION.md) · [官方价格](https://api-docs.deepseek.com/quick_start/pricing/)

建议先获授权并完成 **A 的完整资料校准**，含两次校准最多 10 次，按同一上限约 US$0.017。达到文档事实和引用要求后，再使用相同部署检验 B1 的配对行动。当前证据足够确认工程链路，无法确认真实模型已可靠做到「发现缺口、补查、根据新证据修订」。Core-C 的综合质量、Core-D 准入、C01–C09、人工专业签收及延期长稳仍按原状态追踪。

## 实跑命令

从 WSL 的项目目录运行。现有 Go、PostgreSQL 和本地模型路径由 `../../work/dual-env.sh` 提供。Windows worktree 的历史归档在 WSL 下通过 `GIT_DIR=$PWD/../AEGIS/.git/worktrees/AEGIS-Core-C3` 与 `GIT_WORK_TREE=$PWD` 指明。以下重跑使用新证据路径。

```sh
go vet ./...
go test -race -count=1 ./...
S=../../work/v040-inference/runtime/llama-b12681/llama-server
M=../../work/v040-inference/qwen2.5-0.5b-instruct-q4_k_m.gguf
O=$(mktemp -d)
python3 -u integration/document_feedback.py --server "$S" --model "$M" --out "$O/engineering"
python3 -u integration/document_feedback_migration.py --out "$O/migration.json"
python3 -u integration/document_feedback_bounds.py --server "$S" --model "$M" --out "$O/bounds.json"
python3 -u integration/document_feedback_checkpoint.py --server "$S" --model "$M" --out "$O/checkpoint.json"
python3 -u integration/core_c31.py --server "$S" --model "$M" --out "$O/c31"
python3 -u integration/document_feedback_holdout.py run --server "$S" --model "$M" --out "$O/holdout"
python3 integration/document_feedback_holdout.py score --raw "$O/holdout" --out "$O/metrics.json"
```

[Go race 日志](verification/document-feedback/go-final.log) · [证据摘要清单](verification/document-feedback/SHA256SUMS)
