# 一条真实拒绝案例的有界纠错验证（2026-12-05）

结论：`docs-rules-002` 的失败状态在新隔离实例重放后，真实 DeepSeek 收到拒绝反馈，自主选择重开问题，再以新观察记录反证。原问题由 `answered` 经 `open` 变为 `refuted`，落入 PostgreSQL；随后按原预算停止。本轮没有增加调用额度、放宽接纳规则或新建 Runtime/Context/账本机制。

这是一条**10 轮存档决策重放 + 2 次真实模型续行**的正例。它不是 12 轮全新的真实自主运行，不是恢复已经删除的原数据库，也没有生成 Finding 或最终总结。目标响应来自原合成对象的 HTTP 原件，本机工具实际执行重放；不能作为新对象发现能力或稳定性验收。

## 1. 改了什么

在 `020ca71b2147ff68f7245638780c6038494d7d3d` 工作树上修改既有路径：

- `internal/exportcheck/advance.go`：保留整 run 一次拒绝纠错机会；将两个已知原因说明到可操作的状态约束。`question_is_closed` 说明新观察需先重开，误读旧检查则使用已有更正动作；`finding_question_not_supported` 说明命题方向必须与已存判断一致，不能仅翻转 outcome 凑准入。平台不替模型选结论或改写输出。
- 拒绝纠错复用现有 `correctionBudgetAvailable`：主 Agent 可使用原预算的最后一轮；Worker 仍保留父轮额度。不会增加 MaxCalls。
- 授权拒绝、不可用执行环境和不存在的来源不会因为进入某个可纠错边界就获得重试；原校验、权限和证据门保持执行。
- `internal/exportcheck/refusal_retry_test.go`：补原因说明、硬失败、一次机会与预算边界检查。
- `integration/refusal_case_recovery.py`：只用于这两个已知归档案例的隔离验证；复用现有服务、临时 PostgreSQL、本机工具和 Provider 夹具。`--live-tail` 只将拒绝后的请求原样转发真实 DeepSeek，每次请求最多发送一次，未知结果不重试。

本轮开始前的 `integration/specialist_deepseek.py` 和 `internal/exportcheck/question_state_view.go` 两处修改没有改动。其 SHA-256 仍为 `8dee0dbd…d74523`、`c8942f2f…15c928`。本记录初次写作时尚未提交；用户随后明确要求将工作区全部改动提交并推送 main，包含这两处既有修改。发布时同时纳入本轮原件、两个原失败案例及短回归所需的历史请求夹具；提交号与远端状态以 Git 历史和交付回执为准。

## 2. 原失败与真实续行

原件目录：`work/docs-rules-002`，44 个文件摘要全部核对未变。

原命题是“对目录中每份文档，组外身份（含 guest carol）不会收到 internal_note，组内成员可以收到”。前三个样本曾使该问题结为 `answered`。第四个样本的 `obs:6` 显示组外身份和 guest 均得到 `internal_note`，是全称命题的反例。第 10 轮模型直接对已关闭问题提交 `check/contradicts`，原平台以 `question_is_closed` 拒绝。

原来已存在一次拒绝反馈机制；本轮没有将它冒充成从零新增的能力。

| 阶段 | 来源 | 实际结果 |
|---|---|---|
| 第 1—10 轮 | 存档决策重放 | 所有决策内容保持相同；本例没有发生任何引用/问题键重绑定变化。通过正式应用入口重建拒绝状态。 |
| 第 11 轮 | 新真实 DeepSeek 响应 | 看见拒绝和 `answered` 状态，选择 `reopen_question`，指向 `obs:6`；数据库追加 `reopened`。 |
| 第 12 轮 | 新真实 DeepSeek 响应 | 看见 `open` 状态，提交 `check/reproduce/contradicts`；数据库追加 `checked`、`refuted`。 |
| 停止 | 原预算 | `budget_exhausted / question_budget_reached`。未追加第 13 轮，未补跑。 |

旧命题和先前支持判断仍在事件序列中。真实模型改判所引对象、身份、字段和原始响应一致。成功不是仅返回合法 JSON 或输出 finish。

## 3. 预算、授权和真实性

原预算与本轮隔离计划均为 **12 次总调用槽位、6 次工具执行、163,840 字节输入、2,048 输出 tokens、1,800 秒、单批 ¥5 上限**。前缀的 10 个调用槽位同样计入 run；剩余真实调用只有 2 次，没有在转接处重置预算。

- 新外部模型调用：**2**；均有完整响应；未知发送 **0**；无自动重试。
- 实际工具执行：**5/6**，均用于重建原现场；真实模型尾部新增工具执行 **0**。
- 实际输入：95,959 和 98,372 字节，均低于原 163,840 字节上限。
- Provider 回报：54,989 输入 tokens、477 输出 tokens。费用未独立取得账单，不把沿用的预算估算当实付费用。
- Provider 配置、预算、工具二进制摘要、专业提示包摘要均与原件相同。
- 保留相同只读工具、三个合成身份和 loopback 授权范围；新实例使用新临时端口。9 条 HTTP 请求的方法、路径、响应状态和正文均与原件一致，未增加外部研究目标。
- 真实请求 wire 与 Core-B 请求摘要/有效消息一致；真实原始响应与 Core-B 回执一致。没有在 relay 中编辑真实模型决策。
- 凭据仅运行时注入；对本轮输出做精确凭据扫描，没有落入输出文件。真实 Provider 用量以 `external-dispatches.json` 为准；`research/result.json` 统计的是所有被夹具截获的 Provider 派发，不能读成 12 次新真实调用。

## 4. 验证与原件

原件根目录：`work/refusal-repair-2026-12-05/`。

| 验证 | 结果/文件 |
|---|---|
| `go vet ./...` | PASS；`vet.log` |
| `go test -race -count=1 ./...` | PASS；`race.log` |
| `sh integration/verify_v041.sh` | PASS；`verify-v041-native-archive.log`。777 个源码/夹具文件复制后逐项校验，执行后原输入未变化；`native-snapshot-archive.json`。 |
| `refusal_case_recovery.py --case docs-rules-002` | 确定性尾部通过；`rules-offline-001`，真实模型 0。 |
| 同一命令加 `--live-tail` | 真实尾部单次验证通过；`rules-live-001/summary.json`、`trace.json`、`live-11/12-request/response.json`。 |
| PostgreSQL 读回 | `rules-live-001/final-questions.json`、`final-question-events.json`、`final-checkpoint.json`。 |
| 独立字节/边界审计 | `audit.py`、`audit.json`；44 原文件、10 决策、9 HTTP 正文、2 真请求/响应、原额度及落库状态均通过。 |

短回归在 WSL 原生临时源码副本中运行，避免 `/mnt/c` 的 Git/VCS 扫描延迟；历史迁移仍从原仓库真实 Git 对象构建，没有跳过指纹。可选研究全集和长稳未运行。真实运行之后仅澄清了验证脚本头部说明；受测生产代码没有再改。

## 5. 保留的失败与未完成项

- `offline-001` 是 `docs-live-004` 夹具的环境接线错误：正式驱动清除代理变量，合成凭据请求未被本机代理接住，Provider 返回错误，0 次成功模型生成。没有使用临时真实密钥。此项不算产品缺陷或成功的离线隔离验证。
- 修正夹具环境后的 `offline-002` 能复现原拒绝并接纳脚本 `reopen_question`，但第八轮已达 81,106 / 81,920 字节，下一轮输入准入失败。未提高这个案例的 80 KiB 原上限，未为此扩建 Context；不宣称其整链通过。
- 改用原本具有 160 KiB 额度的 `docs-rules-002` 完成上述闭环。两案例保持独立归档，未把前者换名成通过。
- 本轮只证明所选拒绝恢复和一次有依据的改判。最终总结、Finding 登记、长程连续性、Worker 协作、覆盖深度及跨对象稳定性不随之升级为通过。

下一步应在既有对象和额度内验证完整研究交付；不要据此扩建通用纠错框架，也不要为了凑 Finding 加调用。本轮已满足“拒绝反馈后能重新决策并继续研究”的有限要求，停止真实模型运行。
