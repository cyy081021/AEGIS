# 普通文档结果契约复审

## 历史冲突题

B1 历史记录包含 14 mm 和 17 mm 两个未获验收的读数。模型用正确的业务状态和两个有效引用表达了冲突，原始请求保留 384 个生成 Token，供应商在 `finish_reason=stop` 时实报 120 个生成 Token。摘要有 508 个 Unicode 码点。Go 对嵌套文档结果做同一校验，产生 `invalid_output`，会话没有提交终答。留存的供应商响应仍可复核。[原始回执](../verification/document-feedback/flash-bc-live/calls/B1/contradiction/2.receipt.json) · [历史验收](../verification/document-feedback/FLASH_BC_RESULT.md)

500 最早进入普通文档结果契约，用于限制交付的摘要字段。早期规范给出这个值和 UTF-8 码点单位，没有记录某个业务场景必须选择 500 的定量依据。上述英文答复重复复述两次审批状态，原始文本越限。正确的业务表达可以把两个来源数值、未验收和无法择优的事实在一次简短叙述中完整说明。该例记录了边界与提示不一致造成的损失。[C.3.1 契约](CORE_C31_CONTRACTS.md)

| 层 | 计量与行为 |
| --- | --- |
| Provider 输出 | 容量契约使用生成 Token，评测保留为 384。供应商的 `finish_reason` 和实际用量进入回执。历史 Flash JSON Object 保证对象响应，生产仍负责 Schema 和业务校验 |
| 业务 Schema | 文档摘要 maxLength 500，按 Unicode 码点解释。反馈 finish 复用同一摘要和引用规则。引用编号按本轮可见来源收窄 |
| Go 校验 | UTF-8 文本通过 `utf8.RuneCountInString` 检查 500。中文、补充平面字符和组合码点按同一单位计量。空值、非法编号、重复引用与错误状态受现有规则约束 |
| Profile | 历史文档审阅 Profile 提到 500 characters。历史反馈 Profile 描述动作与状态，未明确摘要码点上限及单次读取数量。修订实验通过项目 Profile 的 System 追加明确约束，Manifest 固定其版本与内容 |
| 前端 | 显示获接纳的平铺文档结果及反馈 finish 的摘要和引用，不对正文做 JavaScript 长度判定。该视图保留换行并折行。非终态动作仍显示记录。无引文弃答省去空引用行 |

## 改动与兼容

普通文档结果 Schema 和既有契约摘要保持原样。反馈读取和搜索的 Schema 与 Go 解码器共用原有数值。没有增加动作或来源权限。显式约束 Profile 使用现有配置和发布流程，实验结果由原本的 document-feedback@1 校验，历史 Profile 文本及已发布 Manifest 保留。

新增 Go 边界回归覆盖 500 与 501 个 ASCII、汉字、补充平面字符及组合码点，独立检查生成预留 384 Token 的实际请求字段。前端测试核对平铺和嵌套结果中的 Unicode 摘要全文及引用，并保留旧文本和动作记录。完整来源对照与反馈组在新开发样本中覆盖长事实陈述、版本比较、条件、冲突和无答案题。统计按原始答复、最终接纳及语义质量分别计算。[扩样协议](DOCUMENT_FEEDBACK_EXPANDED_PROTOCOL.md)
