# B12 AUD-008 限定工程与兼容候选

共同基线为 `d7c7727b7449bb8e860c7133ea5a8710d6bc7340`，Schema v12。AUD-008 批准独立非执行型授权 `skill.reference.model-use@1` 的限定实现。正式启用仍待共同工程、版本兼容与生命周期证据和独立复核。普通构建保持关闭。工程构建以 `-tags aegis_b12_fixture` 明确隔离，测试仅用已有本机确定性接收端。

## 独立授权

新键只描述将明确选定的签名参考资料交付直接分析的权限。Registry 验证定义，现有 owner grant 入口决定独立权限及代次。它没有 MCP 工具名、命令、执行入口或自动授予行为。能力状态展示以 `authorization_only` 解释。普通模型、词数和行数工具继续使用原 grant。

签名组合在现有 v2 Manifest 协议引用附加 `signed_reference_grant`，额外的 Invocation grant 代次与原 `grant_generation` 分开。用其替换原配置能力会被明确拒绝。候选本机牌号 `local-chat-json-signed-reference@1` 固定额外检查，模型实际 HTTP 格式、模型配置和 `document-review@1` 结果 Schema 沿用原契约。

## V04 Registry 单项保护未通过

以 `git archive d7c7727` 源码构建精确旧服务。真实 Schema v12 包含新授权登记时，旧服务仍开始监听。读取旧 Registry 得到 HTTP 500，前后审计和 Invocation 数一致。此隔离启动试验没有排入 signed Invocation，旧恢复内部分支与出站保护须另验。Registry 解释失败不会在旧服务的启动阶段阻止 `Resume`。

Track-C 已同意在现有协议检查中实测逐调用派发针脚。旧进程可能拒绝并终结相应 accepted 记录，该结果须按原状态保留。同条件独立 accepted 可供新版恢复对照。V04 仍需独立裁定，即使逐调用围栏成功也不表示其他旧服务接口和混合写入已有保护。

[AUD-007 评审依据](B12_AUD007_COORDINATION.md) · [Track-C 结果使用契约](TRACK_C03_AUD008_RESULT_USE.md)
