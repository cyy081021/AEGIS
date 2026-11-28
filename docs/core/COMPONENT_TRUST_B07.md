# B07 组件装配与签名资料契约

## 组件装配 @1

项目配置通过 `assembly_version: 1` 启用依赖校验。组件写接口沿用 `PUT /v1/projects/{project}/agent-configs/components/{kind}/{key}`。请求接受现有的 `revision`、`value` 和可选的 `assembly_rules`。规则按组件版本保存。已配置依赖规则的组件要求 Profile 明确启用装配版本。

```json
{
  "revision": 0,
  "value": "document-reader",
  "assembly_rules": {
    "requires": [
      {"kind": "domain", "key": "manual", "version": 1, "max_version": 2},
      {"kind": "goal", "key": "edition-notes", "version": 1, "optional": true}
    ],
    "conflicts": [{"kind": "template", "key": "single-edition", "version": 1}]
  }
}
```

- `(kind,key,version)` 固定项目内的版本。未声明 `max_version` 时只接受指定版本。兼容区间验证明确选入的版本。未有显式选择时读取 `version` 指定的固定版本。
- 缺失的可选版本可以省略。已经明确选入或已经存在的可选版本继续接受冲突与兼容校验。解析总量最多 64 项，包含缺失的可选候选。输出按排序后的根和依赖生成确定的拓扑顺序。
- `Config.components` 指定实际覆盖字段的组件。传递依赖做装配约束。任意缺失的必选项、环路、不兼容版本或冲突拒绝发布，并返回稳定的 `reason`。
- 既有 `/agent-manifests/preview` 提供固定版本配置预览；发布仍用 `POST /agent-manifests`。新装配落在不可变 `effective.assembly`，包含闭包、各组件摘要、来源、依赖声明及整体摘要。既有历史快照继续按原格式读取。
- `GET /agent-manifests/{id}/assembly` 复查固定配置和闭包并返回 `reconstruction`、`configuration` 和可选 `reason`。原闭包用于历史复建和会话调用。后来发布的可选版本只影响新装配。
- v2 清单继续固定公共 Policy、Profile、Prompt、Provider 协议、结果 Schema 和计量部署摘要。当前部署失配会报告 `deployment_changed`。实际模型准入仍验证最终输入和独立的成员与能力授权。

## 能力发布 @1

用项目范围 `/capability-releases` 发布并分页列出版本。读取 `/{key}` 查看发布头，读取 `/{key}/versions/{version}` 查看固定版本和最近状态事件。显式 `PUT .../state` 使用 `revision`、`state`、`reason` 修改状态。发布头只用于查询。执行选择保留固定键。

发布状态为 `published`、`enabled`、`disabled`、`withdrawn`。发布定义及状态事件分别保留，撤回不可逆。项目 owner 管理本项目元数据与限制，影响范围限本项目。启用前解析依赖和冲突，保存固定版本闭包。同一版本重新启用时复查原闭包。只有版本精确对应已有编译内置能力时，才关联既有执行定义。其他能力发布是描述记录。

发布与停用会使相应固定能力的旧 grant 失效。依赖停用或撤回同步处理引用它的固定能力 grant，保留代次事件。重新启用后需要独立的授权决定。健康和登记见既有能力管理接口，兼容装配见清单接口，当前主体授权见版本详情。服务在模型准入、派发和发布结果时继续复核固定装配与授权。

## 受信 Skill 发布 @1

部署管理员通过服务环境 `AEGIS_SKILL_TRUST_ADMINS` 显式列出可管理信任锚的主体，以空白分隔。主体还须是该项目 owner。项目发布人从已登记的项目 Artifact 固定版本导入资料。仅支持有界 UTF-8 的 Markdown 和声明式文档，最大 1 MiB。工作台把资料作为原始文本查看。

- `POST /skill-trust-keys` 写入 `key_id`、`public_key_base64`、可选 `expires_at`。轮换时先添加新公钥，旧密钥可 `retire`。退役密钥允许复核及读取已签发有效版本，新导入被拒绝。撤回或过期使当前使用不可用。轮换和撤回保留旧公钥与声明。
- `POST /skill-releases` 导入签名声明及 `signature_base64`。签名域前缀是 `AEGIS-SKILL-RELEASE\x00v1\x00`，跟随紧凑 UTF-8 JSON。签名字段顺序为 `project_id, logical_id, version, media_type, artifact_id, artifact_version, sha256, byte_length, key_id`。ID 和长度为整数，摘要为小写十六进制，签名为 Ed25519 标准 Base64。密钥 ID、逻辑 ID 和版本为受限 ASCII。
- 导入和详情读取通过既有 Artifact / Blob API 验证实际内容、摘要和签名。签名快照、原件版本、撤回状态和审计绑定分别保存。
- `GET /skill-releases/{id}` 校验当前状态。显式 `?history=1` 在项目读取权限下返回历史签名及原始资料，附 `key_state`、`available_for_use`、`historical` 和验证结果。内容损坏时拒绝交付。资料目录和事件记录按 ID 有界读取，签名、导入和读取均不改变当前 grant。
- 部署方仍负责离线保管私钥和分发信任锚。本切片使用项目内受信公钥和固定 Artifact 引用。跨项目统一分发、上游证书链和常驻调度留在后续验收。

所有路径位于 `/v1/projects/{project}` 下。历史读取继续要求该项目当前成员身份。Skill 或能力元数据不得解释为命令或自动安装代码。

## 存储与 A09 接口归属

v10 新增组件规则、版本化能力和签名资料。迁移前停写并配对备份 v9 数据库及原 Blob；补充安装在同一迁移事务中完成。失败时保留 v9。旧服务使用独立恢复的 v9 配对副本，v10 由新版服务读取和恢复。部署信任管理员名单由配置管理保存。

A09 继续拥有渐进读取、历史父链和 Context 最终输入投影。B07 负责配置依赖、能力发布、签名资料及清单重建。共同文件 `internal/coreb/bindings.go` 中，B07 的 `BuildPinned` 和装配入口校验提供固定配置，供 A09 后续内容装配复用。调用前后的准入与撤权仍由 `coreb.invoke` 提交。A09 不依赖本阶段新增工具。
