# Core-C.1 固定来源 Conversation 接口

同一项目使用现有 Conversation、Manifest、固定快照和 Invocation 主键。旧档案接口按其已登记的原版本解析。新增写入需要基础库 9 和固定来源组件 2。模型容量由部署者通过本机容量契约登记。[模型部署与计数口径](CORE_C1_MODEL_CAPACITY.md)

## 登记来源

编辑者调用 `POST /v2/projects/{project}/fixed-context-snapshots`，传入 `contract_version: 2`、按引用顺序排列的 `sources`，以及可选的 `optional_source_roles`。省略的角色默认必要。一个快照最多 16 个来源，至少一个必要来源。每个来源固定种类、项目内字符串 ID、正整数版本、角色、来源方式、表示及原始 SHA-256。正文区间使用 UTF-8 半开字节坐标，同时固定摘录 SHA-256。快照按操作者和成员代次隔离。显式选择无需检索；基于选集的材料还要提供本人当前代次的 `search_id`，选定区间必须处于已选命中内。相同登记可幂等重放。

| 种类 | ID 和版本所指对象 | 可进入本轮的内容 |
|---|---|---|
| material | 项目内材料 ID，版本 1 | 不可变正文的固定摘录或元数据 |
| artifact | 制品 ID 和确切版本 | UTF-8 摘录或元数据。登记为解析产物的文本走 converted_text |
| execution_output | 实际输出制品 ID 和确切版本 | 先从输出成员回查唯一执行、角色与序号。原始标准输出可取原文，已归档解析文本保留直接父项及配方 |
| observation | Exploration Graph 内观察节点 ID 和版本 | 该版本的登记文字，附登记时的制品版本。此来源只代表观察记录 |

`metadata` 没有正文区间与摘录。外部 Blob 对完整版本做流式完整性校验，即使只请求开头或末尾。未登记的摘要转换直接拒绝。返回值中的 `fixed_sources` 记录内容、顺序和确切出处。旧快照继续返回原有 `sources`，沿用其摘要和成员代次。[真实请求与拒绝用例](../../integration/core_c1_sources.py)

## 发布与执行

项目 owner 先通过既有 agent-configs 发布本地部署配置。向既有 `POST /v1/projects/{project}/agent-manifests` 增加 `contract_version: 2` 和 `result_profile`，可取 `archive-draft` 或 `experiment-draft`。清单保存公共政策、业务 Profile、Provider 协议、结果 Schema 及容量契约的摘要。发布清单和授予模型调用、工具能力分别操作。

`POST /v1/projects/{project}/conversations` 及后续 messages 沿用原幂等键、版次和取消协议。v2 使用 `context_snapshot_id` 绑定同一代次的新版快照。有效消息依次包括公共政策与业务指令、该会话可用的历史、带有引用编号的来源数据和本轮问题。最终来源编号与快照原序号单独保存。优先保留完整输入。超限时先验证全部必要项，再按提交顺序尝试可选项的完整范围、受限 UTF-8 前缀或省略。预算计划同时保留原始与实际发送的范围、摘要和引用编号。元数据按整体选择。每次重新选材都对真实序列化消息重新计数。生成请求的 Schema 按本轮可引用编号收紧，完整请求字节另存摘要；持久化的业务契约仍由 Manifest 固定。

调用详情在 `GET /v1/projects/{project}/invocations/{invocation}`。该轮的 `budget_plan`、`capacity_status`、`capacity` 与 `effective_messages_utf8` 表示准备记录。原生分词计数的单位为 tokens。历史字节阈值仍按字节解释。派发检查点保存请求摘要；正常接收端返回时可对照原始响应、Provider 的 prompt_tokens 与解析草稿。审计中已登记派发的在途调用遇重启按 unknown 对账。生成模型的实验记录进入会话消息，Finding、Review、Acceptance 继续由研究接口管理。已收件、格式有效、回答事实正确与人工签收分别核查。[联合测试](../../integration/core_c1_joint.py)

## 运维与边界

新增原生容量部署只支持受信本机文本聊天服务。启用 `AEGIS_MODEL_CAPACITY_FILE` 后，同一部署的新本地档案生成也执行计数保护。历史 v1 无 Token 记录可读。现有 Mock 供确定性回归使用。旧部署可继续运行历史档案路径。对于需要本轮容量保障的环境，运维必须设置此文件并校验所指服务；缺少配置时 v2 清单无法发布。旧路径上的历史记录没有凭据可证明当时精确计数。容量组件不承担检索评分、生成答案验证或历史压缩。
