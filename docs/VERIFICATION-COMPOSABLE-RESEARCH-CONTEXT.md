# 可组合研究运行 · A 线工程验收

## 基线与交付

基线 `70b9d54cf5743884e4dbe602d9355a05ac8b4332` 的直接父提交为 `71da7587310d8f8910c1ea9e9c3f3636ae9615aa`。该基线属于实际应用源码。B12 后续验收记录与应用分开保留。A 线在 `dev/a-composable-research-evidence` 独立工作树完成工程提交 `b254bf4a596e27bed97201e9a2e8bdedf4d07341`。

- 在既有实验视图中区分已组装、已记录派发检查点和已有响应。采集前缀、原件定位、核实为空和未采集单独呈现。
- 从当前私有账本核对执行身份、输出成员、固定版本和引用。检查通过后显示固定版本原件链接与输入范围。不同执行和重复编号留在缺口状态。沿用已部署的普通 Artifact 读取鉴权。
- 普通与签名来源校验完整身份。两者可以指向相同的 Artifact、字节和版本，仍需按各自的发布身份核对。未修改固定来源契约、历史账本或数据库。

[共享消费者接线与 A 线限制增量](core/COMPOSABLE_RESEARCH_CONTEXT_HANDOFF.md)

## 实库验证及口径

在 WSL、独立 PostgreSQL 和隔离 Blob 目录中，复用固定本地计数夹具、既有 Context 机制及确定性接收端。实际运行 2 次本地程序，研究会话生成 3 次确定性接收记录。非空的 stderr 为 52 字节，实际请求中的正文、字节范围、制品 SHA-256 与原执行成员逐项相符。另一执行的 stderr 为经核实的零字节。两次执行的 stdout 及观察与对应 Invocation 对照。测试结束时 Finding 保持 `candidate`。

附带历史兼容路径有 4 次确定性接收记录，其中 1 次为固定的 502 回执。普通材料 v1/v2、来源完整性和原文恢复可核对，撤权后继续拒绝。按钉住的前提测试执行和授权处理。真实模型生成和外部付费请求均为 0。

全包 `go vet` 和竞态测试通过。前端类型、Lint、18 个组件与逻辑测试、3 个 Gateway 测试、生产构建通过。另用实际 stderr Invocation 账本渲染生产组件，复核 52 字节范围、固定原件路径、待发标记及错误 Execution 时省略下载的行为。这是应用组件渲染核对，联合工作台的浏览器操作仍待统一验证。[Go 日志](verification/a-composable-research/go.log) · [前端日志](verification/a-composable-research/frontend.log) · [组件接线](verification/a-composable-research/component.log)

```sh
go vet ./...
go test -race -count=1 ./...
npm run typecheck
npm run lint
npm test
npm run build
python3 integration/counter_research_b04.py --a06 --context-window 12288 \
  --server "$LLAMA_SERVER" --model "$QWEN_GGUF" --out "$COUNTER_TRACE"
```

[证据清单](verification/a-composable-research/SHA256SUMS) · [实库原始数据](verification/a-composable-research/counter.json.gz) · [独立复算](verification/a-composable-research/checked-delivery.json)

## 共同候选

A 线既有入口处理本轮普通资料、当前实验正文和引用的证据已取得。新通用运行的轮次、固定目标与 Execution 绑定由 Track-C 维护，Workbench/Gateway 及真实捕获由 B 线维护。下次共同候选需用新运行的私有账本和浏览器逐项核对模型实际输入、普通来源定位、权限及候选结论复核。新运行及两条产品任务的整体验收待共同候选。真实模型判断质量另行验收。
