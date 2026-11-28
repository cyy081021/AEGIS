# AEGIS B06 · 公共内核产品集成

## 共同基线

| Git 对象 | 完整 SHA |
| --- | --- |
| 实际共同祖先 | `d8c2165f4877e3fe8becc5992e5699251e8903d0` |
| A07 验收 | `9c950fa5cc1e3731f50f626800dffdf3cc43fa37` |
| B05.3 联合验收 | `f7b0e4debda6cb3d32c3320d54dad6c25aeff894` |
| B05.3 两项操作者确认的本地验收 | `bbf75afb49641b9d03e4ffe015a8120c66d2b3c7` |
| B 线最新真实模型证据 | `77e96349042cc018664a3e7bb8c1423433071b0d` |
| 双父联合提交 | `ef7640da4115ae537ad2cffeced93314597eae8f` |
| 工作台工程交付 | `494b709e998c9aa7c30d6ac4702c82f3980416d7` |

在独立本地工作树 `AEGIS-B06-Integration` 建立 `dev/b06-product-integration`。真实合并以 B 线最新证据及 A07 验收为直接父提交。三个共同改动文件按 Git 自动合成，并通过联合实库路径检验。B06 工作台改动沿用后端契约和现有 Schema。

## 公共接口归属

| 产品入口 | 权威接口与归属 | B06 接入 |
| --- | --- | --- |
| Agent Console | Core-B Conversation、C.2 摘要／授权、A06 handoff、A07 `history-source-selection@1` | 同项目私有会话内建授权、固定成功前缀、逐条预览和选择来源、提交固定版本和字节范围、撤销。区分当前 Manifest 目标和历史目标。 |
| Context Inspector | Core-B Invocation 账本，以及 A07 `historical_origin` 和 B05.3 `action_review` | 分组显示当前来源和已送达历史正文或引用。每条保留原轮编号、版本、区间和摘要。显示正式结果、原始行动、实际消息、容量和 Provider 回执。 |
| Execution Center | 既有 Research Check、R.1 Execution 和输出证据 API | 只读进入运行诊断、调用、执行成员、Observation 及原件。保留独立执行入口的项目、工具授权和范围校验。 |
| Capability Center | 既有 B02 Capability Registry、健康及授权历史接口 | 从固定运行导航到对应项目能力，继续分开呈现能力登记、健康、提供方配置及授权。 |
| Workflow Studio | 既有工作流实例、步骤及具名门禁 | 服务状态 `waiting_review` 显示为等待人工确认，确认使用原入口。 |

A07 一轮继续使用一个有效直连授权。摘要版本、调用、原引用、原件版本和 SHA 固定。授权代次变化会隐藏旧私有读值。已有选项在失效后需要重选或显式清除。选入定位的项目不增加正文引用。浏览器读取和写入继续经现有 API Gateway 与服务端权限校验。

普通会话分列派发前拒绝、容量不足、Provider 失败、结果校验失败、模型拒绝、撤权及结果未知。固定运行分列缺证、预算耗尽、真实联动执行、取消和结束待独立复核。待人工复核提示取自正式 `action_review`。原始说明只供阅读，运行诊断没有接纳或执行入口。

## 证据归属

| 证据类别 | 当前结论 |
| --- | --- |
| 人工确认的真实产品路径 | B05.3 固定导出器和计数器各实际执行一次，授权、真实收据、出处和后续接纳可核对。草稿由本地确定性 Provider 返回。 |
| 确定性工程回归 | 联合复跑的 A07 实库、Provider 预算和 B05.3 补证路径使用隔离库与本地接收端。 |
| 封存资料的真实模型判断 | 已有 A06 单样本 Sol High 结果，正确解读 stderr。行动标签与解释仍待独立复核。 |
| 正式 Runtime 的真实模型运行 | A03 固定导出器有既有真实有限闭环。第二种任务在正式 Runtime 的真实自主反馈继续开放。 |

[人工确认记录](VERIFICATION-B05.3-OPERATOR.md) · [A06 精简正文送达](VERIFICATION-CONTEXT-A06.md) · [真实 Sol 单样本](VERIFICATION-A06-SOL-STDERR.md) · [A03 既有闭环](VERIFICATION-CONTEXT-A03.md)

## 联合回归与准入

| 联合验证 | 实际结果 |
| --- | --- |
| A07 `context_history_a07.py` | 实库、外置 Blob、精确 Tokenizer 和确定性接收端通过。固定范围与双版本进入实际请求，22 项拒绝、超预算拒发、撤权、重启及成员代次回归通过。 [原始记录](verification/b06/a07.json) |
| A06 `counter_research_b04.py --a06 --compact-context --context-window 16384` | 3 次本地确定性回复、2 次既有固定夹具执行，终态 `finished`。非空 stderr 的 `full_text` 与真实空捕获的 `empty_verified` 均通过。配对恢复后行数与原件一致，新增派发及执行均为 0。 [原始记录](verification/b06/a06.json) |
| B05.3 `research_product_b053.py` | 仅回放与补证状态。两次本地接收，状态 `needs_evidence`，操作接纳与实际执行均为 0。 [原始记录](verification/b06/b053.json) |
| B05.2 `provider_budget_b052.py` | 700／2048 固定配置、旧 Manifest 派发前拒绝、正常回执、预算用尽、结构失败、明确拒绝与 unknown 回归通过。 [原始记录](verification/b06/b052.json) |
| Go 与历史短回归 | `go vet ./...` 和 `go test -race -count=1 ./...` 通过。首轮 `verify_v041.sh` 因 Linux Git 无法解析 Windows worktree 的 `.git` 指针而停止。使用本地独立 Git clone 和同一双父提交重跑通过。 [首轮日志](verification/b06/short-first.log) · [完整短回归](verification/b06/short-standalone.log) |
| 前端工程 | `npm run lint`、11 项 Vitest、2 项 Gateway 测试、TypeScript 和生产构建通过。 [实际日志](verification/b06/frontend.log) |
| Chrome 产品验收 | 在同一 `aegis serve`、PostgreSQL 和 Blob 实例内完成 A07 历史授权、两版历史来源与精确 UTF-8 选材、定位、实际送达、撤销。固定验证页读取 `needs_evidence`、原始建议、独立正式草稿、容量与供应商用量。另一个测试项目只运行一次测试身份明确接纳的本机计数器，浏览器沿 Invocation → Execution → Observation 跳转并取回完整的 52 字节 stderr。 [浏览器日志](verification/b06/browser.log) · [测试执行及发送记录](verification/b06/browser-fixture-execution.json) |
| Chrome 兼容回归 | 既有具名工作流门禁的等待、提交、刷新与恢复通过。私有检查器断线隐藏、重连再鉴权及授权事件清除通过。 [门禁日志](verification/b06/browser-workflow.log) · [私有资料日志](verification/b06/browser-privacy.log) |

浏览器首轮检查在嵌套下拉控件定位失败。随后发现历史授权读取返回 `{grant, summary}`，修正工作台消费后复跑。最终浏览器请求对账为 4 次本地文档 Provider 夹具和 2 次本地 TLS 夹具，无供应商请求。 [授权与选材](verification/b06/history-selection.png) · [实际输入与历史出处](verification/b06/invocation-provenance.png) · [行动人工复核](verification/b06/research-action-review.png) · [执行成员与观察](verification/b06/research-execution-provenance.png)

WSL 使用现有 Go 工具链、PostgreSQL 客户端与固定 Qwen GGUF。浏览器为 Windows Chrome `158.0.8127.37`，产品用例使用 1440 × 960 视口。下列命令从项目根执行，历史短回归在可解析提交历史的独立 clone 中执行。

```bash
go vet ./...
go test -race -count=1 ./...
sh integration/verify_v041.sh
python3 integration/context_history_a07.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" --context-window 4096 --out /tmp/b06-a07.json
python3 integration/counter_research_b04.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" --a06 --compact-context --context-window 16384 --out /tmp/b06-a06.json
python3 integration/research_product_b053.py --out /tmp/b06-b053.json
python3 integration/provider_budget_b052.py --out /tmp/b06-b052.json
python3 integration/browser_product_b06.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" --windows-browser --out /tmp/b06-browser
python3 integration/browser_core_c2.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" --windows-browser --out /tmp/b06-privacy
python3 integration/workbench_browser_v06.py --core-a --windows-browser --out /tmp/b06-workflow
```

新增真实模型生成和付费 API 调用均为 0。本次验收覆盖目标功能的 Chromium 桌面路径。跨浏览器、生产身份部署及旧新版混写仍待独立验证。Core-C 综合质量未通过，Core-D 正式准入暂缓。C01–C09、独立签收和两项延期长稳分别追踪。A08 可基于本分支的 B06 交付 HEAD 开发固定来源与受信只读切片。自动选材、正式 Runtime 的第二任务真实反馈及专业能力仍按各自原有判据验收。 [剩余建设矩阵](B06_PUBLIC_CORE_MATRIX.md) · [28 份证据 SHA-256](verification/b06/SHA256SUMS)
