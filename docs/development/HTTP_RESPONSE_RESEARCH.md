# 实际 HTTP 观察到后继实验

本增量解决 API／身份研究中的具体阻塞：Worker 看见真实响应后，可以选择其中对象标识，用已经授权的操作继续测试。它复用现有研究动作、Workflow、Execution、Artifact、Observation 和 Context；没有新队列或数据库迁移。工程试验采用确定性 Provider，不代表真实模型自主发现。

## 版本化接点

现有 `http-probe`／`authz-matrix` 输入显式增加 `response_body_contract:"http-response-body@1"` 时，输出精确捕获字节 Base64、合法 UTF-8 正文、长度、摘要、截断及完整性。完整的 403 正文仍是完整字节，状态另行记录，不把 HTTP 状态与字节完整性混同。旧输入保持旧输出。

单个 `ToolPlan` 可增加 `response_input:{"contract":"http-response-input@1"}`。其 target Artifact 固定 GET/HEAD、精确 host:port allow、身份及唯一完整路径段 `{resource_id}`。模型沿用 `research-step@1` 的 act，参数严格为 `source_observation:"obs:实际编号"` 和 `json_pointer:"/items/0/id"`。Pointer 相对响应正文 JSON；具体编号和位置取决于真实送达，不是预设测试顺序。

来源和后继工具分别解释：当前只从 `http-probe` 的单响应正文取 ID；拿到 ID 后，目标 control 可以执行 `http-probe` 或 `authz-matrix`。矩阵输出作为研究证据送达，目前不作为下一次 ID 派生的来源。不会把目标能力的允许列表误称为所有来源结构均已支持。

平台在现有授权围栏后，核对当前 Run、状态 revision、成员及 grants、成功 Invocation 和实际模型动作。来源须为本 Run 已观察的单响应 http-probe，且当前调用确实收到完整 stdout 与 Observation、引用至少其一。完整 2xx 正文经精确摘要与严格 JSON 校验，才可取字符串或非负整数 ID。模型不能直接提交替代 ID、URL、方法、Header、凭据或程序。

平台仅替换固定 URL 中的一个路径段，将实际请求登记为新不可变 Artifact。Action 记录来源 Observation/Execution、输出及模板版本和摘要、Pointer、响应摘要与请求摘要。Artifact、审计和动作 checkpoint 同事务提交，随后才按原 WorkUnit→Workflow→Execution 路径执行。同 control 的不同对象可分别检查；完全相同请求不会自动重复。派生动作的 Context 来源 role 包含 action ordinal，防止第二次检查覆盖第一份证据。

## 验证口径

本机自制服务在运行时随机产生对象 ID，Plan 只固定目录和模板。工程验收须对齐接收端 URL、派生请求原件、Action 输入、Execution input members 和下一轮实际消息，并检查非法来源/不完整响应/权限拒绝及恢复零重复。

确定性 Provider 的动作选择是测试脚本，不计自主研究。真实模型应另立首次运行，仅给目标、必要接口材料与能力；按真实观察评价问题生成、实验选择、反证和后继判断。两身份状态码或正文相同不自动证明越权，仍需核对对象归属、公开性、规则和身份有效性。

## 实现边界登记

矩阵新模式同时记录 `same_body_complete`。捕获前缀相同但正文截断时，
`same_body` 不能解释为完整响应相同，须结合完整性和实际内容分析。

| 编号 | 源码及范围 | 原因、影响与后续验收 |
|---|---|---|
| AUTO-HTTP-01 | `r1fixture/testdata/http_probe.go`、`authz_matrix.go`；新模式每响应 1 KiB 正文、URL 1 KiB | 当前小 JSON 研究范围；超长正文明确截断，不用于派生。按实际任务扩大时验证输出和 Context 容量。 |
| AUTO-HTTP-02 | `exportcheck/http_response_input.go`；GET/HEAD、完整 2xx JSON、单路径段、1–128 ASCII ID | 首条观察驱动输入；尚无写操作、编码 ID、多字段请求体或会话更新。按真实研究需求扩展，不能变成平台永久能力定义。 |
| AUTO-HTTP-03 | 既有 target Artifact 与 Context 原输入交付 | 本轮只有合成身份 Header；真实凭据的别名解析与隐藏未实现，不能宣称已有隐藏真实账号凭据的专业路径。 |
| AUTO-HTTP-04 | 同 control 的 request_sha256 去重 | 允许不同对象，尚无同 Run 内带独立复现目的的同请求重试。可另立授权新 Run，unknown 仍不自动重放。 |

上述负责人为自主研究执行适配维护，统一入口为 `PUBLIC_LIMITS_REGISTER.md`。长期不变量仍是授权、固定身份、真实原件和未知结果保护。工具二进制变化继续触发原声明摘要与授权围栏，旧授权不会因源码修改自动获得新声明。

旧 Plan/Action 可选字段缺省保持原义。新 Plan 使用本版本；新旧写进程混合同库未验收。正式部署和历史 Core-C/Core-D 判定不因该增量变化。
