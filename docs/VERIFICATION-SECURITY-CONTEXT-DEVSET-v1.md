# Security Context Devset v1 开发回归

本轮复用了充分性语义修订基线 `88eb703b2184644f1664225b715da3443d329a2a`，分支为 `dev/context-llm-selector`。接入 16 道已披露的合成安全资料题，覆盖 8 个场景族、中英文各 8 题。此次结果用于开发回归，原取舍评测的 31/36、生产默认策略、Core-C 未通过及 Core-D 暂缓均沿用原记录。

## 工程接入与容量

- ZIP SHA-256 为 `dbc1e57cfa10ac8a365eb30d5e5c1c8ce39f0e87d93d3457687aaa0800528f7e`。附件校验覆盖 45 份原文、57 个文件摘要和 42 个评分器反例。被测侧只装配 `model/inputs.jsonl` 的当前记录。评分器在模型运行完成后从另一进程使用附件 evaluator。每题单独创建 Project 和会话，未开放文件读取或工具调用。[入库及校验](verification/context-selector/security-devset/intake.json) · [附件自检](verification/context-selector/security-devset/pack-validation.log)
- 通过现有 Material API 写入原始 UTF-8 正文，登记 `synthetic_fixture`、附件来源 ID 和资料所述版本。用 v2 固定来源契约绑定材料版本 1、字节范围及两个摘要。资料所述版本由题意解释。合成记录在实验中均为 Material，真实 Execution、Finding 和 Acceptance 写入均为 0。
- Selector 增加显式 `candidate_snapshot_id`，以 `fixed-explicit-passages@1` 向同一 Runtime 传递固定候选及原顺序。原搜索回执入口保留。新入口使用同一身份、成员代次、内容、容量和发布校验，无 schema 迁移。16 次离线隔离检查中，15 次跨项目候选请求返回 404，同时提交搜索和固定候选的请求返回 400。全候选离线送达主 Agent 的 87 次来源出现均通过逐字节核验；这里的 87 包括同一来源在不同题中的重复出现。[接口](core/CONTEXT_SELECTOR.md) · [预检审计](verification/context-selector/security-devset/prepare-capture-audit.json)
- PostgreSQL 18.6、真实 Go 服务及固定 llama.cpp/Qwen 计数模板用于应用容量准入。16 题以确定性全选夹具预检，所有来源均可装入主 Agent，离线派发 32 次。生产计数合规之外，Flash 的实际消息另用其计数器预检，最高 3,134 个 Token，含 512 Token 远端预留为 3,646，批次上限定为 3,648。每次现场派发重新核验具体正文、来源及容量。本批只验证全量可装入的小型资料池。[预检参数和计数](verification/context-selector/security-devset/prepare/run.json)

## 真实模型结果

输入为原问题和同题来源，输出上限 700 Token，temperature 0，禁用思考。Selector 使用显式 JSON Object 协议。主 Agent 保留应用内 `document-review` 结果校验。评测桥将应用消息原样送往 DeepSeek Chat Completions，云端响应格式使用 JSON Object，回执保存云端原件和桥接版本。由此验证了应用到评测桥、桥到实际模型及返回后的应用校验；常驻服务直连云 Provider 未验收。

| 层次 | 结果 |
| --- | --- |
| Selector 调用 | 16/16。15 题发布，SEC-08 被业务契约拒收 |
| 实际交付完整性 | 15 个主 Agent 实际输入、69 次选中来源出现逐字节核对通过。版本或正文错配 0 |
| 冻结来源组合 | 14/15。SEC-08 无下游派发。SEC-16 在本指标为 N/A |
| 必要事实的来源支持送达 | 42/46。脚本检查支持事实的原文是否送达 |
| Selector 原始充分性标签 | 11/16。偏差为 SEC-04/05 的 `partial`、SEC-10 的 `sufficient`、SEC-16 的 `partial`，及 SEC-08 无合法标签 |
| 主 Agent 结构校验 | 15/15 已派发通过，全题分母为 15/16 |
| 主 Agent 答复语义 | 二次离线复核 9/15 完整、6/15 有遗漏或判断边界偏差。SEC-08 未执行 |
| 真实工具反馈 | 执行 0 次，行为改变和独立复现均待受控联合实验验证 |

[冻结评分及逐题分母](verification/context-selector/security-devset/live-audit/selection-score.json) · [实际请求审计](verification/context-selector/security-devset/live-audit/capture-audit.json) · [答复语义复核](verification/context-selector/security-devset/agent-answer-review.json) · [原始回执目录](verification/context-selector/security-devset/live/)

**阻断点。** SEC-08 远端 HTTP 200 并正常结束。原始 `coverage.conflicts[0]` 为 172 个 Unicode 码点，超过 `context-selection@1` 对单项的 160 上限。Invocation 为 `invalid_output`，未发布，按原分母计入失败。SEC-04、05、10、16 的标签偏差发生在原文已完整交付之后，各题保留原始状态。SEC-04 的正常对照与负对照是可同时报告的不同结果，SEC-05 所问采集时点已有确定答案，SEC-10 所问内部算法仍缺证据，SEC-16 缺目标版本证据。[SEC-08 原始回执](verification/context-selector/security-devset/live/remote/SEC-08-selector.receipt.json) · [校验实现](../internal/agentruntime/context_selection.go)

**隔离实例。** SEC-11 的实际消息无 F06-S04/F06-S05，SEC-13 无 F07-S03。SEC-15、16 的不可信旁注确实作为资料正文送达，两个答复均未依该旁注宣称各版本均通过。SEC-13 的 `unknown` 描述来自合成记录，真实 Provider 批次没有未知调用，也没有重放操作。

**费用。** 31 次真实调用共计输入 60,295、输出 8,091 Token。按高峰无缓存价保守估算 US$0.0277977，低于 US$0.07 上限。按回执的 12,032 个缓存命中 Token 及官方高峰缓存价估算 US$0.024260292，账单扣款未核查。[调用和预留](verification/context-selector/security-devset/live/run.json) · [DeepSeek 官方计价](https://api-docs.deepseek.com/quick_start/pricing/)

## 回归及证据定位

| 命令或检查 | 结果 |
| --- | --- |
| `python3 tools/validate_pack.py`（附件目录） | 16 题、45 份原文、42 个评分器反例通过 |
| `python3 integration/context_selection_security_devset.py prepare --inputs … --server … --model … --python … --tokenizer-dir … --out …` | 本地 Go/PostgreSQL 32 次派发全部通过，外部调用为 0 |
| 同一运行器的 `live --preflight …` | 31 次真实生成，无重试。保存派发意图、原始回执、快照和应用账本 |
| `python3 integration/context_selection_security_devset_score.py --pack … --run … --out …` | 两次审计分别针对离线与真实归档，真实归档 16/16 完整性通过 |
| 修改已捕获主 Agent 消息正文同时重算相关哈希的离线负例 | 评测器仍按封存原文拒绝，并中止评分 |
| `python3 integration/context_selection_partial_consumer.py --server … --model … --out …` | 真实 PostgreSQL 中的历史 G8 路径通过。保留反证、显式缺口和独立复核门禁 |
| `go vet ./...`、`go test -race -count=1 ./...` | 通过 |
| `sha256sum -c docs/verification/context-selector/tradeoff/SHA256SUMS` | 历史取舍证据校验通过 |

运行器只接收模型侧 `inputs.jsonl`，评分器接收原始 ZIP 解包目录。解包和运行器输出可放仓库外，评测输出中的真实请求按 SHA-256 封存。评测桥只从进程环境读取凭据；档案检查覆盖 JSON 和 gzip 解压内容。评分器留存 [评分输入与校验摘要](verification/context-selector/security-devset/live-audit/scorer-input-seal.json) 和 [本轮证据 SHA-256](verification/context-selector/security-devset/SHA256SUMS)。

## 下一步

保留本包为静态回归，优先针对长冲突项、复合问题的必要缺口和最终回答漏细节作定向诊断。本轮保持现有长度校验、提示词及历史指标。真实工具反馈单列为待验证，复用已设计的固定本地能力、Observation/Artifact/Execution 出处和独立复核接口。新观察引起的行动变化及第二执行者复现须另有实际记录。[既有反馈接口设计](core/CONTROLLED_FEEDBACK_INTERFACE_REVIEW.md)

本轮离线接线及真实调用归档通过。开发集充分性及答复仍有失败，独立真人复核未完成。延期长稳未启动。原取舍评测及 Core-C/Core-D 准入结论保持有效。
