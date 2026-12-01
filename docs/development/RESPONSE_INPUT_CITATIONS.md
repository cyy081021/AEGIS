# 响应派生动作引用契约：有界离线修补

2026-12-01。分支 `codex/autonomous-research`，基线 `9f4422584df67698393cc8c14ea66ea483fab91f`。本轮只处理已封存动作的引用要求、模型可见说明及拒绝原因；没有新的模型调用、研究工具执行、数据库迁移或恢复机制。

## 确认的失败

`work/http-identity-live-001/rounds/round-03.json` 保存第三轮实际消息和供应商原始回执。Invocation 3 正常取得响应，形状通过 `research-step@1`。模型选择了 `inspect_item`、`source_observation:"obs:2"`、`json_pointer:"/items/0/id"`，未提供 `citations`。

当轮实际送达索引 1 是完整 stdout：Artifact 9、版本 1、960 字节，SHA-256 `d5a4df37b0931957b751414d40727cb2eb020cd278f227993fed19d9e41f2e46`。索引 2 是 Observation 2。索引 3 是手册，4 是原目录请求模板。Observation ID 与引用序号是不同标识，即使此例数字碰巧相同。

原服务日志记录 `response_input_source_not_delivered_or_cited`；运行保持 `blocked / response_input_admission`。本例确认两项来源均送达，失败是没有引用。它不能证明模型下一项操作或漏洞判断正确。

保留原历史：源运行由 `9972145f9748c63c32d6a70874bf958914d38e26` 构建；没有恢复或重跑该运行。当前原件的文件摘要可核对，不声称其获得了独立监察签核。

## 最小修订与兼容

- `http-response-input@1` 的既有接纳条件保持：同轮实际送达所选观察与完整 stdout，顶层 `citations` 至少引用该匹配对中的一个当前索引。
- 新组装的 `available_controls[].response_input` 增加 `guidance_version:2` 和结构化 `citations` 要求（`required:true`、`min_items:1`、具体匹配来源）。初轮和续轮都含此元数据。
- 初轮说明区分通用形状与动作条件，并给出使用实际 control 名称、顶层 citations、观察身份及 JSON Pointer 的完整示例。示例的来源映射明确标注为假设，不能当作当前证据。续轮沿用固定会话说明，重新交付当前目录内的结构化要求。
- `research-step@1` 通用 Schema、Provider、Manifest 和旧原始消息均不修改。其他动作允许不带引用的原有语义保持。该特定动作的条件由具有目录和真实输入账本的接纳层校验，不能用通用形状通过替代它。
- 在原授权、当前 revision、成功回执、观察关联及实际交付校验之后，抽出同一个引用检查。新拒绝码通过封闭白名单保存到既有 run.reason；状态仍为 blocked，不新增状态。权限和其他内部失败沿用原边界，原运行的 reason 不回写。

| 新原因 | 含义 |
|---|---|
| `response_input_missing_citations` | 该动作未声明非空 citations；这是引用检查的首个阻断点。 |
| `response_input_source_not_delivered` | 该同轮匹配对未完整、有效地送达，包括版本、范围或正文摘要不匹配。 |
| `response_input_source_mismatch` | 匹配对已送达，但声明的引用未指向其中任何一项。 |

前置权限、账本或通用结构检查失败时仍先按原规则拒绝；例如越界索引可能先被 Provider 结果校验拒收。上述原因不是对所有失败阶段的重分类。没有根据对象位置推断或补填引用，也没有自动重试。

新增说明经既有 `roundMessage → Create/Append` 进入最终容量检查，不跳过预算。测试的单 control 初轮消息为 6192 UTF-8 字节，续轮为 1141 字节；它们不是 Token 数，也不是历史真实请求的新计数。本轮未重新调用真实 Tokenizer 或供应商。

## 离线验证

`internal/exportcheck/testdata/response-input-missing-citations.json` 为原回执和实际交付成员的忠实摘录，带原文件、原回执和实际输入摘要。其内容包含自制样本的实例标识，仅供测试；生产代码不读取该文件。

16 个回放子例覆盖缺失/空引用、引用 stdout/观察/两者、无关手册/模板/非当前索引、缺正文/缺观察、错误版本/类型/摘要/范围和正文修改。原始模型输出保持不变。正例仅给诊断副本提供引用，验证引用校验函数，不创建 Invocation、派生 Artifact 或 Execution，不能计作修复后的真实模型成功。

此外验证封闭原因映射、初轮与续轮实际组装结果、完整示例的形状和参数、普通旧动作兼容；已有完整性、JSON Pointer 和模板范围负例保持通过。

实际命令与日志：

```sh
go test -race -count=1 -v ./internal/exportcheck -run 'TestHTTPResponse|TestRepeatedHTTPControl'
go test -race -count=1 ./internal/exportcheck ./internal/agentruntime ./internal/coreb ./internal/modelcapacity
go vet ./...
git diff --check
```

日志和摘要清单位于 `docs/verification/response-citations-001/`；本机工作日志保留于 `work/response-citations-001/`。首次测试编译发现新增测试对嵌入字段使用了错误的结构体字面量，已修正测试初始化，并保留该首次失败日志。

本轮未运行真实服务实库、完整 `verify_v041.sh`、新模型生成或工具实验，不能声称验证了新的端到端研究结果。浏览器阶段记录下载继续单列待验，不阻塞本次离线修补收口。旧授权、撤权、执行和未知结果策略未改。

## 原件映射

| 原件 | SHA-256 |
|---|---|
| `work/http-identity-live-001/rounds/round-03.json` | `74b8f351bb682e5948f79b2f908a89768743018534351ab5db4d1c34e7151857` |
| `work/http-identity-live-001/latest-run.json` | `6458b4805a500d1fbe5e6479904c7c3c075377f325987bed815c94191d30973a` |
| 回执原字符串 | `d269b5a66de72f5b78ee983d56ea09ca026f5bd3ad7401d2aba9e097bcbd2f86` |
| 实际输入原序列化消息 | `21d0fea41c342a5a5ca3bf671fc2286bb2a99a9fc298322fd33356b7806103ee` |
| 测试摘录 JSON | `a4055b71221ec37acac29868f65745e114e69da385b7c80918c8b510ad806d97` |

本修补降低契约表达歧义并让失败可解释，尚未证明真实模型漏填率降低。完成针对性检查后结束本轮，不衍生重试框架或新 Runtime。
