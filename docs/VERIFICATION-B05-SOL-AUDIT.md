# B05 Sol 定向复测补充审计

冻结基线为 A04/B04 联合验收 `8b2373497a5dc392833a6336cbc7e0b91325d148`。本次追加只读证据和账本说明。两份 B04 HTTP 200 原始回执、原结构拒收和原始动作标签均按归档解释。

## 两份 B04 首轮的实际契约

| 检查 | 正常构建 | 修订构建 |
| --- | --- | --- |
| 供应商返回 | HTTP 200，结束原因为 `stop` | HTTP 200，结束原因为 `stop`。此前独立 `before_send / input_rejected` 仍单列 |
| 正式结果 | `invalid_output` | `invalid_output` |
| 说明 `recommendation.rationale` | 601 个 Unicode 码点 | 379 个 Unicode 码点 |
| 冻结 Schema 离线校验 | 唯一报错字段为该说明的 `maxLength: 360` | 同左 |
| 正式建议 | `pending / request_evidence` | `pending / request_evidence` |
| 说明中描述的控制 | 优先用 `b-counter` 取得 `compare_boundary` 结果，再依据频数是否一致决定复核或继续 | 请求 `b-counter compare_boundary`，登记输入行、实际频数及退出状态 |

两份出站请求的 `response_format` 均为 `{"type":"json_object"}`。实际模型可见消息中没有数字 360，也没有嵌入结果 Schema。服务端 Schema 和 Go 验证器仍明确执行该上限。两份回复已正常结束，长度拒收可复算。现有样本没有证明显式提示上限即可消除错误。[Schema](../internal/agentruntime/counter_comparison_v1.schema.json#L103) · [Go 校验](../internal/agentruntime/export_field_check.go#L127) · [生产请求组装](../internal/agentruntime/cloud.go#L174)

### 能力与证据的实际可见性

- 两份消息都显示了目标、固定程序摘要、参考和边界输入的固定摘要、剩余 2 次执行额度，以及 `b-counter` 与 `b-elf-structure`。用户消息点名 `compare_reference` 和 `compare_boundary`，并说明它们使用已绑定输入。唯一可引用的正文是目标材料 `#1`。模型看到了能力和固定版本身份，首轮还没有输入行原文、stdout、已完成实验或反证。现有 Profile 可直接提议固定动作，由程序找出绑定的样本并独立检查授权。
- 两份说明描述的都是用现成能力取得边界控制的结果。说明要求核对的构建和样本身份、精确输入、派生计数及 stdout，属于该控制的出处或结果。原文未列出需要先由用户或其他资料来源提供的额外材料。正式 action `request_evidence` 在运行时进入 `needs_evidence`，无法接纳 `compare_boundary`；本次两份回复实际在此之前已被长度校验拒收。
- 公共政策允许提出下一步，程序负责授权。业务系统提示明确允许观察前使用 `pending`。同时，系统和最后一条任务提示都在收尾处强调“请求缺失证据或结束”，没有同样明确地区分“缺口可由已列出的控制直接填补”和“确需另行补入材料”。这是一处可查证的表达不对称，当前两份回执不足以证明它导致了标签选择。 [Profile](../internal/coreb/contract.go#L83) · [动作装配](../internal/exportcheck/advance.go#L166) · [动作接纳](../internal/exportcheck/advance.go#L258)

原始说明保留。校验报告只定位错误，正式分数和动作仍取原始存档。两份旧回执只能支持首轮协议归因，不能评价观察使用或真实工具反馈。

## 三道 A04 封存观察与认证依赖

| 冻结题 | 有效消息字节 | 保留的供应商状态 | Sol 语义 |
| --- | ---: | --- | --- |
| 导出观察 | 17,954 | 上一轮 HTTP 401 `invalid_api_key` | 未评分 |
| 计数正常观察 | 18,045 | 未派发 | 未评分 |
| 计数反例观察 | 18,045 | 未派发 | 未评分 |

三份消息及正式 Provider 组装正文的 SHA-256 均和预检记录一致，来源顺序、Prompt、结果验证器和 GPT-6.2 Sol High 参数仍使用原冻结版本。凭据检查发现 Windows 用户环境中的唯一配置与历史 401 回执的掩码相符，过程、机器和 WSL 环境未提供替代配置。没有再次以该凭据发请求。此次新增请求、生成、工具执行均为 0。历史认证拒绝没有可计量用量。

下一次需由用户通过本机安全配置更新 `OPENAI_API_KEY`，然后确认执行进程读取更新后的配置。导出观察使用独立尝试关联已归档 401。两道计数题各保留自己的首次 Provider 回执。本次禁止从提议触发工具动作的范围仅限封存输入诊断。

拿到三份真实生成后，可先以原 Profile 单独验证一项变更，例如将既有长度限制显式交付给模型。动作边界的指导作为另一项单变量对照保留。此次未调整 Prompt、Context、Schema 或接纳逻辑。原 B05 正式研究反馈验收待完成本次诊断后继续。A05 工作线保持独立。

[审计结果与冻结正文摘要](verification/b05-sol-targeted-audit/audit.json) · [正常构建完整请求与回执](verification/b05-sol-targeted-audit/known-wire.json) · [修订构建完整请求与回执](verification/b05-sol-targeted-audit/variant-wire.json) · [原 A04 验收](VERIFICATION-CONTEXT-A04.md)
