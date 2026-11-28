
# Track-C02 准备阶段与 AUD-002 回执

本阶段交付类型化步骤草案、架构防偏移审查、可运行的验收准备和本地 Runtime 预检。生产 Workflow、Core-B、Context、公共 API、持久化合同与工作台未发生改动。Track-C02 的实现和完整验收尚未完成。

## 基线与交接

| 对象 | 复核结果 |
| --- | --- |
| 独立准备分支 | `dev/track-c02-typed-workflow-prep`，父提交为 Track-C01 验收 `868ec3038e3105ee2d3641c480a8b43d0d0509c6`。 |
| B08 验收 | `f095986ce1ff903fdcb4cc82dda5462c2dc7792f`，与 Track-C01 共同祖先为 `3587a127e2bacee2d6f376bf21ed6ef6f1449ae6`。 |
| B09 联合代码 | `dev/b09-joint-core-closeout` 上的 `061c096671800a0d4d04e50a3cae66e1646c66b1`，两个父提交分别是 B08 与 Track-C01 验收。B 线工作目录已有联合迁移通过日志，覆盖 B08 写入的 schema 10 历史、失败回滚、schema 11 独立配对恢复和无重放。本轮核对时，B 线尚未封存对 Track-C02 生效的正式联合验收 HEAD。 |
| 主分支 | `dcb09c431448db5de4b6d18de8ade5804df2d987`。 |

[Git 核查记录](verification/track-c02-prep/baseline.txt)

## 已交付的准备材料

- [类型化步骤契约与对象职责矩阵](core/TRACK_C02_TYPED_WORKFLOW.md)。审阅了 v1 对端口的固定约定、v2 的 R.1 制品绑定、v3 的固定快照与人工确认，以及现有 Core-B 的准入、派发、结果提交和 Workflow 关联。提出独立目标端口、确定性选择及汇合、固定输入成员和与有效 attempt 绑定的结果引用。
- [结构草案](core/contracts/track-c02.workflow-draft.schema.json)与[验收夹具](../integration/fixtures/track_c02/acceptance.json)。含 30 项场景，覆盖正例、定义负例、流程故障和独立 Runtime。实际已校验 JSON Schema、两种库存输入和 10 处定义变更的可复现性。循环、类型语义、不可达判定和事务轨迹留给引擎实现验收。
- [统一限制登记提交](reviews/aud-002/TRACK_C02_LIMITS_CONTRIBUTION.md)。列出既有不变量、当前局部工程限制与拟议首批支持范围。条目待 B09 维护者核对编号后纳入统一入口。
- 独立源码复核补充了三项原先未封闭的边界。解析失败或持久化判据丢失时阻断汇合；区分调用路径和流程取消路径的行锁顺序；已归档的旧尝试成功结果仍可读，后继只接纳当前有效尝试。三项均有明确的待执行故障夹具。

## AUD-002 专项响应

| 要求 | 本轮处理及证据 | 状态及剩余差距 |
| --- | --- | --- |
| 一 公共架构防偏移 | 对照 ACR-01、ADR 0013、领域模型和目标架构，定位固定端口、v3 限定步骤、全上游成功与结束后调用的实际代码。将库存字段及内容范围归入 Profile。见[源码复审](core/TRACK_C02_TYPED_WORKFLOW.md#aud-002-架构防偏移复审)。 | 审查完成。v4 兼容性、可达性及图行为待验。 |
| 二 Runtime 独立验收 | 本机真实 Provider 已完成 v2 双来源分析，核对 Manifest、固定快照、真实请求、既有结果验证器和账本。见下表及[原始回执](verification/track-c02-prep/model-v2.json)。 | 已验证既有 Runtime 入口。流程内调用、后续消费和针对新接缝的故障测试未执行。 |
| 三 长期不变量 | 拟用具名确认、独立能力授权、项目及成员代次围栏，持久化各自的状态和证据。Track-C01 重跑验证现有取消、授权及未知保护。 | 旧路径回归通过。新接缝需要并发、审计和恢复验证。 |
| 四 Context 冻结 | 本轮直接使用现有固定来源、版本、字节范围与账本。登记有可复现缺陷或评审需求时的 A 线专项入口。 | 本轮没有提交 Context 变更。后续如有缺口，附复现、影响、兼容性和验收条款。 |
| 五 组件收口真实性 | 接缝草案明确 B09 负责组件、Provider、协议和工作台合同；由 B09 分别提供组件状态、实际运行、模型质量和正式验收证据。 | 本轮完成归属交接定义。C03、C05、C06、C07、C08 以 B09 回执为准。 |
| 六 限制登记 | 列出三项既有不变量、六项阶段约束或验收范围，并附范围、影响、验收与负责人。 | 准备分支已提交条目。统一入口待合并确认。 |
| 七 验收回执 | 本报告逐项记录已完成、预检通过和未执行。 | Track-C02 完整验收待实施。 |

### 独立 Runtime 验收

| 子项 | 证据与结果 |
| --- | --- |
| RT-01、RT-02 工作流步骤调用、Manifest 与实际输入 | 流程内接缝已起草。既有 Core-B v2 单轮实测用两个固定来源，模型请求含正确的内容与角色，实际发送请求摘要和有效消息与账本一致。步骤和调用的事务关联尚未执行。 |
| RT-03 已有版本化结果验证 | 既有 `archive-draft` 接纳了返回内容 `Expected count: 12, Observed count: 9` 和引用 `[1,2]`。单个本机样本也正确表达了两项事实。 |
| RT-04、RT-08 后续非执行步骤实际消费与出处链 | 夹具规定后续归档处理必须消费已提交的分析结果、引用和来源，记录有效 attempt 与 checkpoint。未执行。 |
| RT-05、RT-06 拒绝、取消与撤权 | 旧 Workflow 回归包含授权及回滚。新流程需要分别验证非法结构、容量拒绝、取消、撤权和拒绝均不能释放下游。 |
| RT-07、RT-09、RT-10 重启、竞争与迟到结果 | 旧运行独立配对恢复通过。新接缝需验证已提交结果的对账、unknown 无重放、取消与派发竞争和失效结果拒绝。 |

## 实际执行

环境使用 WSL2 Ubuntu、Go 1.26.8、PostgreSQL 18.6。实库验证各自使用独立临时数据库和 Blob 目录。模型为已经验证的本地 Qwen2.5-0.5B-Instruct GGUF，使用同一 llama.cpp 构建及冻结模型摘要。共 **4 次本地真实生成、0 次外部或付费生成**。

```sh
go vet ./...
go test -race -count=1 ./...
go test ./internal/workflow ./internal/coreb ./internal/modelcapacity
python3 integration/fixtures/track_c02/validate_preparation.py
python3 integration/track_c01.py --baseline "$JOINT_V10_BINARY" --out track-c01.json
python3 integration/core_b_local_model.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" --out model-v1.json
python3 integration/track_c02_model_preflight.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" --out model-v2.json
```

- Go 静态检查、竞态测试和三个模块的短回归通过。[静态检查](verification/track-c02-prep/go-vet.log) · [竞态测试](verification/track-c02-prep/go-race.log) · [模块结果](verification/track-c02-prep/go-baseline.log)
- Schema 草案与夹具准备通过，实验日志明确把引擎结果标为 `not_run`。[离线验证](verification/track-c02-prep/fixture-validation.log)
- Track-C01 旧接口的混合来源、具名门、草稿、授权及独立配对恢复通过。[轨迹](verification/track-c02-prep/track-c01.json) · [执行日志](verification/track-c02-prep/track-c01.log)
- Core-B v1 的三次真实调用通过，v2 单次双来源调用通过。v2 的最终模板精确输入为 621 Token，窗口 4096，输出预留 768，安全余量 64。四次测量均在旧有独立会话入口执行。[旧 v1 结果](verification/track-c02-prep/model-v1.json) · [v2 请求、响应与容量](verification/track-c02-prep/model-v2.json) · [v2 执行日志](verification/track-c02-prep/model-v2.log)
- 原始记录含合成材料、固定来源、有效消息及本地接口回执。未执行新版本联合迁移、流程内浏览器测试、长稳测试或专业人工验收。[存档摘要](verification/track-c02-prep/SHA256SUMS)

## 剩余建设

- **C01 / WF-01**。在正式共同验收 HEAD 上实现版本化图编译、类型绑定、确定性分支和汇合。使用旧 v1/v2/v3 历史数据验证读取、版本固定、故障及唯一检查点。
- **C02 / RT-01**。复用 Core-B 接纳与提交机制，将分析调用绑定到当前有效步骤。先完成确定性负例和重启，再安排一次本地真实模型生成，由后继非执行步骤实际消费。
- **C04 / CX-01**。保留已验证的固定来源装配和准确账本。新步骤绑定需证明当前会话、授权版本、实际输入和派生结果保持一致。C04 原有完整验收缺口继续追踪。
- **与 B09 的共同边界**。在正式联合迁移和独立恢复证据封存后，共同确认 API、迁移编号和展示 DTO。先完成图和流程内 Runtime 的两个工程验收，再讨论放宽首批编译及 Profile 范围。

Core-C 综合质量维持未通过，Core-D 正式准入维持暂缓，C01、C02、C04 继续开放。独立专业签收保留待完成。
