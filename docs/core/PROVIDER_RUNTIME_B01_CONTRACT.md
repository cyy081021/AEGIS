# B01 Provider 运行与 A 线交接契约

> 本文保留 B01 当时的配置与验证范围。后续研究委托支持 DeepSeek Flash 和 MiniMax M4 的显式 Max 配置，详见[当前委托说明](../refactor/commission-local-verification-20261213.md)与[无密钥配置示例](../refactor/commission-cloud-max.example.json)。下文的双供应商示例与 DeepSeek 关闭推理的行为仅对应原版本。

2026-12-14 格式恢复补充：当前 DeepSeek Max 请求仍使用 `response_format: {"type":"json_object"}`、`thinking: {"type":"enabled"}` 和 `reasoning_effort: "max"`，不发送原生工具定义。公开 content 中的 DSML 不属于工具协议，完整响应仍以 `invalid_output` 保留，不截取 JSON 前缀、不解析标签。仅显式启用 `research-step-correction@1` 且工具全部为既有 `material-query@1` 的协调者运行，可对已验证摘要、模型、完整 inline/stop 回执和当前送达来源的这类格式失败，复用全运行唯一一次纠错机会。纠错请求不回显 DSML，不推断原动作；模型须重新提交完整 JSON 并通过原有引用、问题、动作、归档路径与执行准入。原失败、纠错预约、请求摘要和新调用分别留存；撤权、预算/截止期耗尽、结果未知和第二次失败不重试。

该行为依据 [DeepSeek Chat Completions](https://api-docs.deepseek.com/api/create-chat-completion/)、[JSON Output](https://api-docs.deepseek.com/guides/json_mode/) 与保存的 live-005 真实拒绝回执；它不证明供应商格式错误已消失，也不扩展原生工具接入。定向重放入口为 `integration/source_archive_recovery.py`，前五轮为历史回执，之后的真实调用须单独计量。

## 启用和固定版本

`AEGIS_CLOUD_PROVIDER_FILE` 指向部署自有 JSON。未设置时，Mock 及原数值回环服务沿用现有行为，既有固定上下文 v8 数据库可直接启动。云端启用前执行当前版本的 `aegis migrate`。配置文件版本为 1，支持显式配置以下两个 Provider。

```json
{
  "version": 1,
  "providers": [
    {
      "provider": "openai",
      "model": "gpt-6.2-sol",
      "endpoint": "https://api.openai.com/v1/chat/completions",
      "protocol": "openai-chat-completions-json-object@1",
      "reasoning_effort": "high",
      "max_input_bytes": 8192,
      "provider_max_generation_tokens": 2048,
      "timeout_seconds": 75
    },
    {
      "provider": "deepseek",
      "model": "deepseek-flash",
      "endpoint": "https://api.deepseek.com/chat/completions",
      "protocol": "deepseek-direct-json-object@1",
      "max_input_bytes": 8192,
      "provider_max_generation_tokens": 700,
      "timeout_seconds": 75
    }
  ]
}
```

凭据由服务进程环境读取，分别为 `OPENAI_API_KEY`、`DEEPSEEK_API_KEY`。项目和 Manifest 不接收密钥、URL 或代理参数。已有 TLS 验证规则继续启用。拦截跳转，公开参数及正文单独入账。未配置有效形状的凭据时，目录显示 `credential_unavailable`，对应 Provider 无法接纳调用。目录的 `configured` 表示本机配置与凭据形状合规；是否取得远端回执由实际 Invocation 证明。

项目配置显式选择上表的 provider 和 model。创建 v2 Manifest 时，用 `provider_protocol` 固定对应协议。当前云端支持 `archive-draft`、`document-review`、`experiment-draft` 和 `export-field-check`。JSON Object 只约束 JSON 表达，既有业务 Schema、精确引用、跨项目和授权校验仍在平台端执行。OpenAI 请求带 `reasoning_effort`、`max_completion_tokens` 和 `store:false`。DeepSeek 使用 `thinking.type=disabled` 和 `max_tokens`。部署设置摘要在 Manifest 中固定，包括生成上限、端点、输入字节上限和超时；变化产生 `deployment_changed`，需以明确的新 Manifest 确认。项目配置的记录参数不会替换部署参数。[OpenAI 协议](https://developers.openai.com/api/reference/resources/chat/subresources/completions/methods/create) · [DeepSeek 协议](https://api-docs.deepseek.com/api/create-chat-completion/)

## A 线接收字段

- 调用详情 `GET /v1/projects/{project}/invocations/{id}` 增加可选 `provider_dispatch`，仍须是同项目的会话操作者，且访问代次有效。它包含 `contract_version:1`、`deployment`、`request_body_utf8`、`request_sha256` 和可空的 `receipt`。入账和派发检查点同事务。记录是应用实际交给 HTTP 客户端的正文，授权头通过单独的 TLS 请求携带。HTTP 状态、响应模型、供应商请求标识和阶段保存在 `receipt`。现有输出账本继续保存实际响应。
- `capacity.count_mode=cloud_message_bytes@1` 时读取 `input_bytes` 和 `max_input_bytes`。字节准入采用现有有效消息；供应商模板与 Tokenizer 在此流程无本地计数，云端容量报告省略本地 Token 字段。原本地 llama.cpp 计数和模板摘要原样沿用。
- `receipt.usage_status` 为 `reported`、`missing` 或 `invalid`。 `usage` 可为空。各项计量为可空整数，包括输入、生成、推理、缓存命中、缓存写入和未缓存输入。生成量已经包含供应商计入其中的推理量。OpenAI 只有三个输入字段齐全才推算未缓存输入；DeepSeek 直接保留供应商的缓存未命中计数，缓存写入未提供时保持空。缺数字与实际返回零分别处理。本组件不维护成本账本；B01 的用量来源是同一 Invocation 的供应商回执。
- `receipt=null` 可能是尚未收到回执、取消或受中断恢复保护的派发。显示时同时读取既有 Invocation 状态。已记录派发且无法确认结果时保留 `unknown`，不会自动再次发出。HTTP 客户端没有可回卷的生成请求体。确定在 HTTPS 连接可用前失败时记 `input_rejected`。可确认的应用控制停止在派发前记 `cancelled`，派发后保留未知。调用超时和业务回复不合规则分别保存。
- 能力健康接口的可选 `deployment_providers` 数组公开 provider、model、protocol 和配置状态。查询沿用项目访问控制，云端一侧未执行生成或远端探测。已有本地和固定 MCP 能力的只读探测与授权方式继续有效。

数据库增量只占用独立的 `coreb_provider_dispatches` 表及不可变性触发器。基础 schema 9 和固定上下文组件 v8 沿用原版本，没有历史数据回填。与 A 线联调时保留有效消息实际字节语义，协调 `coreb/admission.go`、`dispatch_contract.go` 与 `modelcapacity.Report` 的接口边界。Provider 根据准备阶段给出的消息送出请求；A 线仍决定搜索、历史投影和输入装配。恢复与重试语义按现有 Invocation 生命周期。
