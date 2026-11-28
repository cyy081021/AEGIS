# B05.3 · 联合基线、行动契约与受控产品核查

本轮在联合分支完成了固定研究草稿的只读复核，以及正式服务上的补证停止验证。用户随后确认了两项固定本地运行，首次实际收据、草稿和 stderr 送达证据见 [人工确认的产品验收](VERIFICATION-B05.3-OPERATOR.md)。以下工程记录和历史真实回执按原批次归档。

## 联合基线

| Git 位置 | 提交 |
| --- | --- |
| 共同祖先 | `8b2373497a5dc392833a6336cbc7e0b91325d148` |
| B05.2 验收 | `86bae15ed9880b973ffb964a52019b8c1dab0886` |
| A05.1 验收 | `d8c2165f4877e3fe8becc5992e5699251e8903d0` |
| 两验收提交的联合基线 | `daa00f7cd1f104546b7282c658327b692d60a60a` |
| B05.3 工程交接 | `6b640eb189f3a4ec2c0350406860a11072ce59b5` |

联合分支为 `dev/b05-3-a051-joint`。A05 精简投影及其来源绑定来自生产代码。A05.1 在其基础上增加对照脚本与证据。B05 的生产代码可通过 Manifest v2 固定 `prompt_profile_version=3`，并维持 `counter-comparison@1`、原判断枚举、观察对象、行动枚举及 360 Unicode 码点校验。Prompt 默认版本仍为 1。验证部署显式固定 `gpt-6.2-sol`、`reasoning_effort=high`、JSON Object、32,768 输入字节上限及 2,048 云端生成 Token 上限。部署摘要为 `0689944828cdc9486884324dc5a9b84743c7933b84d97073949c3d07336ae96c`。

本地 Tokenizer 按本地部署窗口及预留计量。云端输入按 `cloud_message_bytes@1` 校验最终有效消息，2,048 限制供应商生成量，含推理与可见正文。隔离实库切换部署后，旧 700 Manifest 在派发前返回 `input_rejected / deployment_changed`。同一素材与消息下，新配置的请求正文仅改变 `max_completion_tokens`。实际供应商 usage 继续读取回执。此次测试的本地 TLS 响应仅用于工程核查。 [精简投影](../internal/contextmanager/research_compact.go) · [提示版本绑定](../internal/coreb/bindings.go) · [结果 Schema](../internal/agentruntime/counter_comparison_v1.schema.json) · [容量回归账本](verification/b053-joint/provider-budget-joint.json)

## `request_evidence` 的消费与显示

| 原始建议或说明 | 正式消费方式 |
| --- | --- |
| `request_evidence`，说明确实缺少外部资料 | 研究运行进入 `needs_evidence / model_requested_evidence`。原标签、模型说明和引用可供人工复核。 |
| `request_evidence`，说明描述的是已登记实验 | 同样保留补证状态和两项原始内容。复核人可判断是否适用既有授权和确认入口。 |
| 当前约束下没有可继续的步骤 | 复核人根据模型说明、未决条件及程序状态判断。沿用现有状态和人工入口。 |
| 结构化行动为已登记实验 | 继续使用现有行动接纳、授权、固定输入和预算检查。操作建议与执行收据分别记录。 |

支持 `action_review` 的只读账本字段通过原调用访问边界返回。它提供已接纳草稿的原标签、原说明及原引用顺序。界面新增“研究行动待人工复核”区块，展示于会话实际输入与 Context Inspector。本轮无需迁移。手工核对、正式结果接纳和研究运行分别采用现有入口。 [接口契约](INTERFACE_CONTRACTS.md) · [研究状态机](../internal/exportcheck/advance.go#L258) · [账本投影](../internal/server/core_b_ledger.go#L26) · [工作台显示](../frontend/src/InvocationCapacity.tsx#L38)

## 工程验证与历史真实结果

| 证据 | 实际结果 |
| --- | --- |
| B05.2 正常计数原始 Sol 回执 | v3／700 以 `length` 结束且无正文。v3／2048 以 `stop` 结束并通过原校验，正确使用实际输入及 stdout。模型原标签是 `request_evidence`，说明提及已登记的 `compare_boundary`。该行动不一致保留。 |
| 正式服务封存回放 | 使用隔离 PostgreSQL 与本地 TLS 回放原始 2048 模型回执。四条固定来源正文、角色及顺序与原记录一致。复核面板数据保留原标签、说明与 `[3,4,1]`。同项目另一成员读调用账本返回 404。新账本的请求摘要与本地接收的独立正文一致。本次回放使用新测试项目和装配消息。 |
| 正式研究补证路径 | 在 `research-view-compact@1` 和 `experiment-evidence@1` 下，以本地确定性响应验证 `request_evidence`。运行停在 `needs_evidence / model_requested_evidence`，保留 `succeeded` 的草稿调用，接纳行动数及新增执行数均为 0。现有 Finding 为 `candidate`。 |
| Provider 与旧 Manifest | 本地 TLS 覆盖正常返回、预算耗尽、结构错误、拒绝和结果未知。旧部署不匹配在发送前拦截。 |
| A05.1 历史对照与联合离线复算 | 原 Sol 精简配对为导出观察与计数反例，两题均在各自 700 配置下接纳。联合源码继续通过两份离线准备与 stderr 显示回放。正常计数 v3／2048 的精简视图质量尚无新模型回执。 |
| 现有真实工具收据 | B05.2 的颜色计数器实际处理 `red / blue / blue`，stdout 为 `{"blue":2,"red":1}`，退出码 0，非空 stderr 52 字节。A05.1 的正常导出观察仍引用既有实际输入和 stdout。 |
| 本阶段人工确认后的实际运行和最终草稿 | 后续获确认，两项固定本地运行各一次，两份本地 Provider 草稿通过原严格校验。分别归档真实执行收据和本地 Provider 回执。 |

本轮新增云端模型调用和供应商费用均为 0。历史供应商回执、失败和费用口径沿用各自记录。正式服务测试的回放与确定性夹具只用于工程验收。人工确认产品路径、独立专业签收、Core-C 综合质量、Core-D 正式准入及延期长稳继续单独追踪。 [正式服务回放与状态证据](verification/b053-joint/review-formal-pause.json) · [历史 Sol 2048](VERIFICATION-B05.2-SOL-2048.md) · [历史 A05.1 精简配对](VERIFICATION-CONTEXT-A05.1-LIVE.md)

## A06 交接

复用 B05.2 的真实 stderr 原件、版本、Execution 成员、输入与环境摘要。归档中标识仅适用于原测试库。A06 产品送达应核对所在项目的 `execution_output`、固定版本、`stderr` 成员、完整字节、摘要及实际出站正文。精简配对继续使用 `research-view-compact@1`，如复测正常计数则固定 Sol High、v3、2048 及原冻结结果契约。已有 2048 完整视图可直接作为对照。 [交接清单](verification/b053-joint/handoff-a06.json) · [实际 stderr 原件和收据](verification/b052-budget-contract/stderr-capture.json) · [显示回放](verification/b053-joint/stderr-render-replay.json)

## 验证命令

以下命令在 WSL Ubuntu 中运行。Go race、前端 lint、前端 9 项单测和 2 项 Gateway 测试、生产构建以及下列联合定向集成使用当前联合源码。历史全套集成脚本及延期长稳未在本阶段重跑。

```bash
go vet ./...
go test -race -count=1 ./...
(cd frontend && npm run lint && npm test && npm run build)
python3 integration/research_product_b053.py --out /tmp/b053-joint.json
python3 integration/provider_budget_b052.py --out /tmp/b053-budget.json
python3 integration/context_quality_a051.py --b05 docs/verification --out /tmp/b053-a051.json
python3 integration/context_quality_a051_live.py docs/verification/context-quality-a051-live --out /tmp/b053-a051-recomputed.json
```

首轮正式研究补证脚本用错了 API 字段名，修正为既有 `suggested_action` 后通过，服务代码沿用原逻辑。 [Go race](verification/b053-joint/go-all-joint.log) · [前端验证](verification/b053-joint/frontend.log) · [首轮脚本日志](verification/b053-joint/harness-assertion-initial.log) · [证据校验与原始文件](verification/b053-joint/SHA256SUMS)
