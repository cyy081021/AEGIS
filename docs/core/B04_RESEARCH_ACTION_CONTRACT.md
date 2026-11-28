# B04 有界研究状态与行动契约

A04 可从 [联合基线](../VERIFICATION-A03-B03-JOINT.md) 启动。B 线持有目标、固定输入、状态、预算、能力及执行接纳。A 线消费有授权的已提交版本，并负责视图和模型输入方案。现有 `research-working-state@1` 保留固定引用、字节范围及真实派发校验。

## 版本化定位

| 入口 | 结果契约 | 能力范围 |
| --- | --- | --- |
| `POST /v1/projects/{project}/export-checks` | `export-field-check@1`、状态 v1 | 已有合成导出器的两项控制 |
| `POST /v1/projects/{project}/research-checks` | `counter-comparison@1`、状态 v2 | 自制固定计数器的格式元数据和两个预绑定输入 |
| `GET /v1/projects/{project}/research-checks/{check}` | 按原运行返回 v1 或 v2 | 同项目、发起人及成员代次 |
| `POST /v1/projects/{project}/research-checks/{check}/cancel` | 当前 revision | 复用原取消与在途对账 |

启动沿用固定目标、Manifest、Workflow 和初始快照。第二 Profile 提供 `counter_inputs.reference` 和 `counter_inputs.boundary`，两者的角色为 `fixture-input`。可执行标签为 `inspect_structure`、`compare_reference` 和 `compare_boundary`。结构读取要求 `b-elf-structure/r1@2`，只读取固定计数器自己的 ELF 格式与节表元数据。计数要求 `b-counter/r1@1`，处理预绑定的合成颜色行。两项能力必须绑定同一已登记程序摘要且分别授权。输入的实际字节始终与固定成员核对。没有原生 tool_calls 接入。

已接纳动作保存来源 Invocation、序号、准入 revision、能力 ID、版本、操作、输入成员、短依据和待验证条件。动作标签承载有限参数选择。环境契约固定 Linux amd64、部署摘要和 10 秒执行上限。每运行最多 2 项执行、4 次模型调用及配置内的墙钟时间。接纳使用原授权代次和各项预算，旧状态和越权都会阻断。

状态 v2 从原 Execution 读取已提交的输出成员，记录种类、版本、长度及摘要。结论和观察有各自的记录。稳定执行键用于对账，同一控制重复建议被阻断。新版本或有记录目的的独立复测使用新运行。阶段内自动重试不具有重新执行未知动作的权限。读取输出、观察、回执和旧状态不派发任务。

Provider 在本地严格 JSON Schema 和已登记的 OpenAI／DeepSeek JSON Object 协议中识别 `counter-comparison@1`。独立业务验证器约束动作、引文和判断。真实模型验收应单独检查配置、协议和原始回执。模型提出结束时，程序按现有推进语义登记有界结束或缺证状态。最终 Finding 和 Acceptance 沿用独立具名机制。

## 部署与风险

`aegis migrate` 加法安装 `fixed_research_action_schema` v1 并更新允许的 Manifest 结果契约。数据库基线保持 schema 9，Context 组件保持 v8。旧运行的存储形状按原版本读。启用原 `AEGIS_EXPORT_CHECK=1` 时需要迁移和既有调度器。升级采用单写者停机路径，现阶段混合二进制并行写入尚无证据。

第二 Profile 增加固定本地结构读取入口。程序摘要、协议、输入角色、分别授权及已有进程隔离继续强制。结构信息不能证明内部控制流，计数结果只适用于被测输入与构建。更广目标、能力分发和任意载入均超出本次验证范围。长期约束为授权、真实性、幂等、未知保护、可对账及独立复核。固定颜色程序、平台、先决材料和轮数是本阶段的验证范围。

[状态 v1 Schema](schemas/export-check-state.v1.schema.json) · [状态 v2 Schema](schemas/research-check-state.v2.schema.json) · [状态 v2 夹具](fixtures/research-check-state.v2.fixture.json)
