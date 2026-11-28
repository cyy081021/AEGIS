# B12 签名参考资料的固定来源接缝

本文件保留初始评审提案。AUD-007 后续有条件批准，实际授权、旧版保护和共享责任以 [AUD-007 前置核对](B12_AUD007_COORDINATION.md) 为准。共同工程与验收锚点见 [AUD-005 归档](../reviews/AUD005_B12_BASELINE.md)。

## 现有缺口

`internal/contextmanager/fixed_v2.go` 的 `PinRequestV2.UnmarshalJSON` 校验固定字段集合，`resolveTyped` 针对普通 Artifact 仅校验固定版本、原件与片段。二者不接收用户选定的签名发布身份。`internal/server/skill_releases.go` 的 `readSkillDocument` 和 B10 同步行数消费者已能检查发布、Ed25519 签名、密钥、当前状态和原件，但当前 Core-B Invocation 不关联这些检查。直接使用普通 Artifact 的调用在签名撤回前后仍按普通授权运行。

## 拟议最小变更

- 在明确选择的 Artifact 固定来源上增加可选版本化 `signed_reference`，固定发布 ID、逻辑发布版本及 revision。原 Artifact 版本、半开字节区间和摘要继续独立校验。该选项随现有快照摘要、固定成员及 Invocation 引用账本保存，并共享原有 SQL 引用。旧请求、摘要、Manifest、Profile、结果 Schema 和 PostgreSQL Schema v12 保持原语义。
- 复用同一签名原件校验。固定来源冻结、接纳和派发围栏检查同一发布与同一原件。经过既有编辑者、原成员代次、适用分析 grant 和 `model.invoke@1` 的独立检查。发布撤回或密钥失效不波及普通 Artifact 或独立历史复核。
- 首个验收路径为明确选择、非可选、首次单轮、本机 `document-review`、既有资料分析能力。未验证的自动选材、跨会话复用、后续轮次及 Workflow 路径应明确拒绝带此签名身份的资料，不通过删除字段继续运行。后续授权范围由实际需求确定。
- 模型继续看到现有版本化参考资料正文。对于同一 Artifact 的普通来源和签名来源，`document-review` 的可见来源字段应相同。Invocation 引用账本仍可区分签名发布及当前授权。发布资料中的文本始终位于参考资料消息，不赋予命令或策略权限。
- 在对外派发的现有持久状态围栏前核验已保存输入、当前信任及权限。发布和密钥变更使用现有行锁序列化。时间型过期在提交前重新核验。真实 HTTP 接收次数单独记录。已标记派发与尚未派发的状态不互相替代。

该提议没有新增执行目标、工具、队列、通用 Skill Runtime 或迁移。Context 专项只涉及可复现的来源身份缺口和相关围栏。实施需独立评审结论。
