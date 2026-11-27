# AEGIS I01 联合验收

| 基线 | 提交 |
| --- | --- |
| 共同祖先 | `720412e303d6c402583bbec8f44e8fdba2bbde16` |
| A01 验收 | `ca5ed9a68d9015adafa3177270bf8c5e915d58f9` |
| B01 验收 | `9f955e6f29402338ca647fc6cc66ea21a877911f` |
| I01 工程 | `3a5d06e8327848b0f1efa64b33058eaa9ab3cbfd` |
| 分支及工作树 | `dev/integration-a01-b01`，`outputs/AEGIS-Integration-I01` |

起始两条工作树干净，Git 实测只有 `internal/coreb/admission.go` 同时修改。合并后逐处核对 A01 的投影、来源映射以及 B01 的部署容量选择、派发重核和原 Invocation 回执。未改写双方原验收证据。联合版本在派发时核对计量模式、部署上限、消息身份和原生计数证据。对云端额外验证所构造 HTTP JSON 中的完整 `messages` 字节逐一等于有效消息账本，才允许登记派发。

## 容量、来源与真实 Provider

| 联合路径 | 实测结果 |
| --- | --- |
| A01 4K 本地回放 | 物理窗口 4,096，本地可用 3,332 Token。三轮 736 / 2,063 / 3,292 Token，第三轮 11,996 序列化消息字节。原封存 A01 第三轮为 3,295 Token。两次窗口均可容纳，独立运行的动态出处名称影响少量分词。归档原始组第三轮为 4,343 Token。必要来源超限控制为 4,236 Token，`input_rejected`，未派发。固定来源、历史问答、C.2 摘要、配对恢复及撤权复读保持一致。 |
| 原云端部署 8,192 字节 | 新的合成三轮夹具在原部署上完成前两轮，第三轮投影后为 13,634 字节，`budget_exceeded`，无供应商派发记录，TLS 夹具未接收。 |
| 改配置后继续用旧 Manifest | `deployment_changed`，无派发。原 Manifest 的部署摘要不变。 |
| 独立 16,384 字节部署 | 新 Manifest 固定新摘要。同一课堂合成夹具在本地 TLS 对照和一次正式 HTTPS 调用中，最终有效消息均为 13,634 字节，完整 HTTP 正文均为 13,794 字节，正文 SHA-256 一致。历史引用 #1 映射到当前 #1，重复依据只送一次，共用任务尾段按 614 字节登记，当前两份资料、原问题、版本、范围及摘要保留。 |
| Sol High 正式回执 | 前两轮为本地夹具，第三轮是新会话的唯一真实请求。供应商回 HTTP 200，应用 `succeeded`，固定合成负对照为 `observed_nonconformance`，引用正常及负对照，建议结束。真实用量输入 3,937、生成 377（含推理 79）、缓存命中 0、缓存写入 3,934、未缓存 3 Token。无工具执行，无历史调用重派，未核对账单。 |

[4K 回放原始数据](verification/integration-a01-b01/local-4k.json) · [TLS 联合账本](verification/integration-a01-b01/projection-local.json) · [正式回执](verification/integration-a01-b01/projection-live.json)

`cloud_message_bytes@1` 量的是最终有效消息序列化为 UTF‑8 JSON 数组后的字节数，与 A01 报告的序列化消息字节是同一范围。HTTP 包装字段及生成参数另计，全文 SHA-256 对应交给 HTTP 客户端的完整正文。云端 usage 不回写本地精确 Token，原 8,192 字节部署配置不改动。两套夹具的 11,996 与 13,634 字节来自不同输入。

## 接口与生命周期

- B01 的 `provider_dispatch`、`request_body_utf8`、`request_sha256`、`receipt`、`receipt.usage_status`、可空用量及部署摘要继续生效。沿用同一 Invocation 计量账本。同项目调用操作者按当前成员代次可读完整字段，其他人和跨项目拒绝；角色降级再升回也无法读取旧代次。
- OpenAI 和 DeepSeek 云端适配均保留 `archive-draft`、`document-review`、`experiment-draft`、`export-field-check`。联合服务通过 OpenAI 发布四种 Manifest；DeepSeek 的既有真实回执保留在 B01。本轮实际测试两个未支持 Profile：`context-selection-v2` 和 `document-feedback` 均返回 HTTP 400、`reason=unsupported_result_contract`。Flash 旧 `brief_rationale` 响应及 `invalid_output` 原记录保留。
- 独立 PostgreSQL 与合成 TLS 服务验证 13 个调用状态，接收 10 份 HTTP 正文。撤权在在途调用返回前生效，进入 `revoked`，派发证据保留、迟到回执不落账；跨代次读取 HTTP 404。取消与在途重启保留 `unknown`，同请求键无重复派发。[故障注入](verification/integration-a01-b01/provider-lifecycle.json)
- PostgreSQL / Blob 配对恢复覆盖真实 70,372 字节 Provider 响应，存储类型为 `file_sha256`。恢复前后通过受权范围接口重组原始字节，响应 SHA-256、派发请求及 receipt/usage 相等。配对包含两个 Blob；损坏 Blob 使恢复失败，目标库和目录未发布。[配对恢复记录](verification/integration-a01-b01/provider-pair-restore.json)
- 真实 Chrome 经工作台登录为调用所属角色，从 Context Inspector 查看云端派发及实测用量，再核对 Capability Center 的部署状态。后端为真实 Go + PostgreSQL + 本地 TLS 夹具。浏览器未联系收费供应商，零值与缺失的区分沿用 B01 组件回归。[浏览器日志](verification/integration-a01-b01/browser.log) · [派发 UI 截图](verification/integration-a01-b01/cloud-dispatch-inspector.png) · [能力 UI 截图](verification/integration-a01-b01/cloud-capability-health.png)

## 回归与交接

| 命令 | 结果 |
| --- | --- |
| `sh integration/verify_v041.sh` | 通过。包含 Go vet、全量 race、历版后端短回归和 PostgreSQL 恢复。 |
| `python3 integration/context_working_history_a01.py --server <llama-server> --model <GGUF> --out <dir>` | 通过。本地精确计数、固定来源及权限负例、成对恢复。 |
| `python3 integration/provider_projection_i01.py --out <json>` | 通过。独立 TLS 源验证所有实际发送参数、请求摘要和完备 A01 投影。 |
| `python3 integration/provider_projection_i01.py --live --out <json>` | 通过。显式固定新测试部署，仅第三轮联系供应商。 |
| `python3 integration/provider_runtime_b01.py offline --out <json>` 和 `… migration --out <json>` | 通过。状态、跨代次、旧库、失败回滚与重试迁移。 |

[证据校验清单](verification/integration-a01-b01/SHA256SUMS) · [A01 验收](VERIFICATION-CONTEXT-A01.md) · [B01 Provider 契约](core/PROVIDER_RUNTIME_B01_CONTRACT.md)

I01 验收提交为 A02 与 B02 的共同可用基线。后续历史投影或装配改动仍需复算最终发送字节，并确保云端报告保持独立计量。原生产默认、历史成绩、Core-C 未通过、Core-D 暂缓及延期长稳沿用。云端联合真实回执覆盖 Sol High；DeepSeek 联合实派、供应商账单、新旧写实例并行、人工专业签收未验证。没有采用新旧二进制同库并行写入。
