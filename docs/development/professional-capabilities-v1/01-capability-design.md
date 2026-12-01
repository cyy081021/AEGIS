# AEGIS 专业研究能力接入设计

日期：2026 年 12 月 1 日。用途：供自主研究主线选择专业能力、配置 Factory 档案和安排受控验收。本文为设计交付；没有安装工具、运行目标实验或增加模型评测。

建议先接两条路线：**API 状态与身份差分研究**，以及 **源码线索到动态验证**。前者解决“从真实响应取得新材料，再决定下一次实验”；后者解决“从代码结构形成机制假设，再用运行证据排除误报”。两条路线共用现有 Factory、Manifest、Worker、Workflow、Execution 和证据引用。二进制能力有真实用途，但本轮不以迁移 ARTEX 的整套 Reverse 运行链作为前置条件。

AEGIS 的目标是默认无人值守、AI 驱动的多领域授权红队研究。用户给对象、材料、目标和授权边界，主 Agent 自主形成问题、选配已有专业 Worker，Worker 实际分析和调用工具，主 Agent 根据原始观察及反证继续、转向、缩小或撤回判断，自动产生可复核报告和有依据的 Finding。没有发现漏洞是合法研究结果；预先列好漏洞题、输入样例和命令顺序，不构成自主发现。

## 本次依据与版本边界

| 对象 | 固定依据 | 状态与结论边界 |
|---|---|---|
| ARTEX | `E:/codex thing/artex协同/ARTEX`，`main`，`cf1a0d59b43a554d898b71595ceb30d88743e4cc` | 初查工作树干净；核对源码和已有版本化验证资料，不代表运行实例健康 |
| AEGIS | `C:/Users/11279/Documents/Codex/2026-11-25/referenced-chatgpt-conversation-this-is-an/outputs/AEGIS-Codex-Autonomous`，`codex/autonomous-research`，`ba651e48219c71f81d852622e0d52debd5c2836d` | 初查已有主线修改；核查期间 HEAD 到达 `9b12c2bec0eff463b8e4eb8b16855fecf783d5d1`。接口判断固定在 ba651e4，不替后续提交验收 |
| Schemathesis | 官方 master 快照 `0c8904f2d60fe870fbb0a2e069228fce7ec25264`，包元数据 `4.34.4` | 源码版本和官方文档核对；不是已安装版本或已验收发行包 |
| Semgrep | 官方 develop 快照 `5a88dfb9531ba73375514bd8c3d1d2be4e0e6600`，CLI 元数据 `1.186.0` | 同上；实施时应选择并锁定实际发行物及依赖摘要 |

证据定位见 `04-evidence-index.md` 与 `evidence/source-index.json`。本文中“实现”指可追踪源码；“历史记录”指仓库记录的当时验证；“建议”指本次设计。未把代码存在、工具发现、单测通过和真实研究成功合并计算。

## ARTEX 实际提供了什么

### 普通 Planner 和 Worker

Planner 在 `agent/planner.go:357` 组装 `PlannerTools()`、SDK 默认工具，再经 `AugmentTools` 增强；Worker 在 `agent/worker.go:365` 组装 `WorkerTools()`、host 工具及部分 SDK 默认工具，再走相同增强路径。

Planner 注册的 22 项为：`graph_overview`、`list_findings`、`list_facts`、`node_detail`、`expand_digest`、`get_worker_output`、`get_worker_trace`、`search_all_worker_traces`、`list_goals`、`add_intent`、`prove_goal`、`goal_met`、`record_planning_decision`、`retry_intent`、`kill_work`、`steer_work`、`report_finding`、`list_companies`、`list_assets`、`add_company_scope`、`add_task_scope`、`list_untested_assets`。Worker 的 9 项为：`list_findings`、`report_finding`、`record_fact`、`complete_intent`、`insert_assets`、`list_assets`、`node_detail`、`search_all_worker_traces`、`get_worker_trace`。这些主要是研究记录、资产与协作操作，专用分析能力来自后续工具装配。[A1]

`server/assembly.go:30` 按 agent 可见性加载 Skill，连接已启用、可见的 MCP，实际调用 `tools/list`；Skill 的 `mcps:` 可延后解锁这些既有 MCP。自定义 `command/script/http` 工具在 `server/customtool.go:245` 形成真实执行 handler，但本身只是执行入口，能力由其调用的程序决定。profile 中的缓存工具名不能证明服务已启动、已绑定某 Worker 或执行成功。[A2]

| 专业部分 | 源码确认的实际机制 | 不能据此宣称的能力 |
|---|---|---|
| API recon | `skills/api-recon` 的静态 JS 提取、MPA spider、浏览器运行时采集、权限树脚本，由 Agent 经 Bash 等执行 | 静态路由不是可达接口；前端菜单展开不是服务端越权；不能直接继承固定 Phase 顺序作为开放研究策略 |
| 源码方法 | `artex-source-context` 的调用链与权限上下文；`artex-variant-analysis` 的根因、搜索、分诊模板 | 变体分析需要已有根因种子，不能冒称零起点自主发现 |
| Semgrep MCP | `integrations/tools/semgrep_mcp.py:14` 接收代码字符串、规则和语言，真实 `subprocess.run` 调本地 Semgrep，返回规则和行号候选 | 当前适配器只接受自包含 `search` 规则，不接受路径、不支持其宣称之外的 taint/全仓数据流；返回摘要未保留完整原始扫描输出，不能原样替代 AEGIS 证据适配器 |
| Native reverse | `native_inspect`、`native_session`、`native_case`、特定角色的 `native_fuzz`，接到 Python runner、GDB/MI、AFL++ | 不是普通 pentest Planner/Worker 的默认工具面；不能由实现存在推断本机 profile、镜像、调试或 fuzz campaign 已就绪 |
| REA/Ghidra | `server/reverse_runtime.go:28` 查找外部 `rea` 并启动 `rea mcp`，运行时发现工具、保存结果 | 反编译后端在外部依赖中，不是 ARTEX 内置实现；没有验证本机 Ghidra provider |
| 网络与主机 | privacy MCP 的 `network_snapshot`、`scan_evidence`、`write_privacy_report`，以及通用 HTTP/命令入口 | 不等于完整协议状态测试、主机攻防或云有效权限分析 |

Native 的可达链已经核到 `server/reverse_runtime.go:281` → `server/reverse_native.go:413` → `server/reverse_native_session.go:110` → `scripts/native_runtime.py` → `scripts/native_runner/main.py:609`；fuzz operation 到 `fuzz.py` 的 AFL++ campaign。示例 profile 默认未启用。模糊测试产物标为候选，受控重放承担进一步验证。[A4]

### 提示和方法是否参与运行

默认 Planner/Worker 提示由 prompt catalog 提供可编辑正文，运行时再加约束、实际工具 guidance、意图和观察。Worker 原提示要求区分 observed/inferred，并把真实触发、可复核证据作为确认 Finding 的条件。Skill 通过已绑定目录和 Skill meta-tool 按需加载；脚本仍须实际调用，文档不会自动运行。[A1–A3]

值得迁移的是源码上下文、竞争解释、控制组、根因变体、原始证据与停止判据。**不建议复制** Worker 提示中“把所有绕过手段走完”的开放式要求：它没有可计算终点，也容易把相似尝试数量当深度。AEGIS 应按尚未区分的机制、可获得的观察与预算决定下一步。

`profiles/runtime-handoff-v0.4.0/VALIDATION.json:1` 明确记录无模型调用、无生产 API、无外部探测。其 33 个 synthetic tests 不能归给 Semgrep；Semgrep 部分只记录 initialize 和工具发现，浏览器部分是本地合成页面。Native 有实际实现和具名测试文件，本次没有执行这些测试或核验其完整历史回执。因此最准确结论是：**ARTEX 有可用的专业方法与真实工具调用实现，但本次没有证据证明真实模型的多域自主研究效果。**[A5]

## AEGIS 可以复用的接点

| 接点 | 固定基线中的实际含义 | 本次内容如何接入 |
|---|---|---|
| Factory Config | `system/role/domain/goal/template/context/workflow/provider/model/capability/budget/parameters/components/assembly_version` | 本包提供专业文本字段补丁，保留部署和本次目标字段 |
| Component assembly | 已有 11 种 component kind，引用为 `{key,version}`，依赖闭包固定摘要 | role/domain/template 可发布版本；没有 `skills` 或 `tools` 这样的 Config component kind，不能凭空添加 |
| Core-B Manifest | 请求选择已登记 `profile/version`，固定 contract、result profile、provider protocol 和 prompt profile | 主/Worker 使用匹配当前研究合同的 Manifest，不能拿文档审查档案替代研究输出合同 |
| 专业委派 | `SpecialistPlan` 绑定 Manifest ID/version、controls 子集、调用及执行预算 | 建 API 与源码两个专业档案，由主 Agent 按疑问选择已有 Worker；无需新调度器 |
| 研究执行 | `Plan.Tools` → 已有 Workflow → `Execution.StartFixture` → 部署登记的 `r1fixture.ToolConfig` | 两条路线增加明确输入输出的工具适配器和协议，沿既有执行收据回传 |
| 证据与成果 | DelegationEvidence 固定 invocation、snapshot、FixedSource；FindingAssessment 保存评级、依据、影响、条件等 | 原始输出和必要字节必须送达主 Agent；Worker 摘要仅作解释；正式 acceptance 与研究推进分开 |

有两项容易误判。其一，`agentcap` 中 `words/digest/lines` 是档案文本能力，不能代指红队执行注册表。真实工具注册已经支持部署自有 path/hash/protocol/roles 等；`http-probe` 样例提供单次 GET/HEAD，`testdata/authz_matrix.go` 已实现恰好两个身份的 GET/HEAD 状态和正文摘要比较。它们不是完整会话重放或业务逻辑工具，也不能仅凭 testdata 文件存在宣称已部署。其二，`ToolPlan.inputs` 在 ba651e4 固定绑定 Artifact；展示输入给模型改善了选项理解，但不等于支持根据响应生成新请求。[B2–B4]

还有一个实质实施约束：当前 `r1fixture.Run` 执行 Linux fd 固定程序、只传 `LANG/LC_ALL`，使用不可写工作目录，单工具配置时长上限 10 秒，省略或超限会回落到 3 秒，捕获输出上限 1 MiB；既有自加固样例还限制 fork/exec。**不能只把 Semgrep 或 Schemathesis 的路径填入 ToolConfig 就宣称接入。** 两者都需要依赖、临时文件和适合的进程条件，应在现有 Execution 下增加受控专业适配器，继续用原 Workflow、权限和证据链。具体适配器环境与超时、子进程、产物收集必须先做工程验证；此处没有改任何运行代码。[B6]

Core-B v2 的实际 system 顺序是公共 policy → 结果合同 task → Role → Domain → Goal → Config.System。基础 `agentconfig.Compile` 还把 role/domain/template 等放入 user Data。不能只看基础 Compile 就断言专业角色没有进入 system；也不能以 `template` 字段替代代码拥有的结果 Schema。[B1]

## 七个领域所需的最小能力

下面按可回答的问题划分能力，不按工具数量扩展。跨域可复用同一适配器，不要求每格部署新服务。

| 领域 | 必要输入与核心操作 | 应返回的原始证据及判断边界 | 权限与环境 | AEGIS 接点及缺口 |
|---|---|---|---|---|
| Web/API 与业务逻辑 | schema、HAR、JS、业务规则和可用账号；重建入口、状态与不变量，生成相关请求并读取真实状态 | 请求响应、身份别名、状态前后差异、产生对象 ID 的来源；状态码或扫描告警不证明业务违规 | 允许的应用与动作、可恢复测试数据；HTTP 环境，必要时独立浏览器上下文 | HTTP 样例可起步；缺会话、响应到新输入绑定、状态重置与语义 oracle |
| 身份与权限 | 主体、角色、租户、资源归属、委托与撤权规则；比较同条件不同身份及同身份不同状态 | 完整控制组、服务端实际结果、账号有效性和归属依据；200/403 或 UI 隐藏不能独立定案 | 已授权测试身份和资源；会话隔离，必要时只读身份策略快照 | 已有双身份 GET/HEAD 比较样例；缺通用凭据句柄、完整响应/归属证据、写入与生命周期实验 |
| 源码 | 固定源码快照、构建配置、入口和测试；结构检索、局部数据流、调用链与定向运行 | 文件 hash/位置、规则原件、真实解析/扫描范围、运行 trace 和状态变化；模式命中仅是线索 | 源码读取；构建/运行需相应已授权隔离环境和可锁定依赖 | Artifact、工具、Finding 均可复用；缺专业静态适配器及可派生测试计划 |
| 闭源与二进制 | 精确 binary、架构、依赖、输入格式；静态反汇编、受控调试、重放、必要时反馈驱动 fuzz | 地址与模块映射、实际输入、栈/寄存器/异常、最小化前后样本；崩溃不自动等于可利用漏洞 | 匹配 OS/架构及隔离执行环境，调试权限、时间/资源上限 | `b-elf-structure` 是窄样例；可参考 ARTEX native，但还缺一般会话、调试和 campaign 适配验收 |
| 协议与网络 | pcap、协议规范、端点和状态描述；解析/重组、状态对比及有界模拟 | 原始 pcap、包号、时间、重组策略、解密条件和响应；解析失败也可能来自缺包 | 离线 pcap 可仅文件权限；主动测试或 live capture 需相应范围与接口权限 | Artifact 输入与 Execution 可接 TShark 离线分析；尚缺协议语义和状态实验模块 |
| 配置与主机及云 | 配置、IaC、镜像/SBOM、运行快照和策略；检查声明与实际有效状态差异 | 规则与数据版本、资源身份、配置定位、有效策略/运行证据；CVE匹配或配置告警不证明可达影响 | 离线材料优先；在线云/主机只使用已有授权身份，明确账号、区域和采集时点 | 沿同一执行/证据链接离线配置分析；缺提供商和环境专用适配，不承诺从一份IaC推导全云权限 |
| 跨域组合 | 上述来源的共同资产、版本、主体、时间及中间状态；检验一个领域结果能否满足另一领域前提 | 每条因果边分别有证据，最终安全边界变化有实际观察；两条独立告警不能拼成攻击链 | 授权边界取交集，身份及环境条件不能偷换 | 复用现有资产/研究关系与主 Agent；缺跨域假设、条件对齐和断边反证方法内容 |

可选工具的适用性有一手依据：TShark 可离线读取 pcap 并输出字段；Ghidra 有 headless 模式；Trivy 可分析文件系统/配置；AWS Access Analyzer 的 policy validation 检查语法与最佳实践。这些仅支持表内相应局部能力，不能互相替代或据此宣称已完成接入。[TShark 手册](https://www.wireshark.org/docs/man-pages/tshark.html)、[Ghidra 入门](https://github.com/NationalSecurityAgency/ghidra/blob/master/GhidraDocs/GettingStarted.md)、[Trivy 文件系统文档](https://trivy.dev/docs/latest/target/filesystem/)、[AWS 策略验证](https://docs.aws.amazon.com/IAM/latest/UserGuide/access-analyzer-policy-validation.html)。

## 优先路线一 API 状态与身份差分研究

**先扩展已有 HTTP/双身份比较样例为有界语义请求与重放能力，再接 Schemathesis 作为 schema 驱动的实验生成器。** 第一小步必须补原始响应、对象归属与动态输入绑定，不能停在摘要比较。Schemathesis 从 schema 生成输入并关联操作，适合发现字段/状态/鉴权相关异常，能够缩减失败样例。业务规则、状态差分、账号意义和竞争解释仍由专业 Worker 提出并用工具验证；不把自动生成的操作序列写成 Agent 已自主理解业务。[官方状态测试指南](https://schemathesis.readthedocs.io/en/stable/guides/stateful-testing/)、[检查项](https://schemathesis.readthedocs.io/en/stable/reference/checks/)。

当前版本的对象级授权检查会使用至少两个 peer，依据创建或列表响应关联归属，对适用 GET 做另一身份的重放，也会排除部分公开/共享情况。它不重放写请求，且没有归属样本时可能没有这类探测。合法共享、不同遮罩字段、会话失效和错误归属仍需 AEGIS 判断。**不能写成“已有内置 BOLA 检查，所以身份权限方向已完整覆盖”。**[固定源码中的对象授权指南](https://github.com/schemathesis/schemathesis/blob/0c8904f2d60fe870fbb0a2e069228fce7ec25264/docs/guides/object-level-authorization.md)。

适配输入为固定 schema/业务材料 Artifact、已授权目标引用、身份别名、隔离数据空间、实验性质与参数预算；真实凭据只由既有部署机制解析，不塞进模型提示或公开报告。输出包括运行摘要、HAR/VCR 或等价原始交换、错误/跳过项、使用的 schema 与 seed、实际覆盖的操作/关联、最小失败序列。现成 CLI 提供 HAR/VCR、JSON/NDJSON 等输出，但应按选定版本验证具体格式；默认清理过的凭据不能假装为原始字节。[CLI 文档](https://schemathesis.readthedocs.io/en/stable/reference/cli/)。

该路线的关键新增能力是：Worker 能从真正创建或读取的对象、状态、身份差异中形成下一次有区分力的实验；主 Agent 能接收到足以改变判断的底层证据。若只把三个固定输入换成三个 Schemathesis 命令，研究增量仍然有限。

依赖和维护：固定源码元数据要求 Python ≥3.11，依赖 Hypothesis、pytest、requests 等，项目为 MIT 许可；由 Schemathesis 项目维护。建议部署使用受控 Linux 环境和锁定发行包；不要将读到的 master SHA 当作已测试发布包。[固定包元数据](https://github.com/schemathesis/schemathesis/blob/0c8904f2d60fe870fbb0a2e069228fce7ec25264/pyproject.toml)、[许可](https://github.com/schemathesis/schemathesis/blob/0c8904f2d60fe870fbb0a2e069228fce7ec25264/LICENSE)。

无 schema 的 Web 不强行套这一工具：先以已有材料和授权流量建立有来源的接口模型，缺失部分明确为假设。需要浏览器登录/客户端执行时再接 Playwright；需要代理与通用 Web 扫描时可选 ZAP Automation Framework，二者都有实际认证或自动化能力，但不是本轮必须同时部署的前置依赖。[Playwright 身份隔离](https://playwright.dev/docs/auth)、[ZAP 自动化框架](https://www.zaproxy.org/docs/automate/automation-framework/)。

## 优先路线二 源码线索到动态验证

**主能力选 Semgrep CE 本地扫描，加已有语言测试器或受控程序运行适配器。** 先从材料确定入口、信任边界和操作契约，按机制产生可检验假设；需要搜索相似路径时使用自有规则，读取真实上下文确认可达性、授权和转换条件，再用最小实验观察实际影响。没有种子时不能让“变体分析”取代初始问题形成。

Semgrep 负责结构/局部数据流线索，专业 Worker 负责跨函数语义追踪和验证实验。CE 不应被描述成已经拥有商业产品的跨文件分析能力；JSON 输出还须检查解析错误、跳过规则、扫描路径。当前 CE 某些商业字段不可用，适配器不能依赖它们才能定位证据。[CE 能力边界](https://docs.semgrep.dev/semgrep-ce-languages)、[taint 规则](https://docs.semgrep.dev/writing-rules/data-flow/taint-mode/overview)、[JSON 字段](https://docs.semgrep.dev/semgrep-appsec-platform/json-and-sarif)。

输入为源码 Artifact 集、语言与构建信息、规则 Artifact、问题依据及预期区分点；输出保留完整机器可读结果、stderr、退出状态、规则与引擎版本、已扫描/跳过范围和源码定位。动态验证另给测试源、依赖锁、真实输入、运行输出及对照，保留模型生成测试与目标原件的区别。不能把“生成了测试代码”登记为“运行结果”，也不能把测试 harness 自己打印的成功标记当作目标影响。

依赖和维护：本次固定元数据为 Semgrep 1.186.0、Python ≥3.10，维护方 Semgrep Inc.，引擎许可标为 LGPL-2.1-or-later；发行依赖和引擎二进制需一并锁定。官方 CE 文档将 Windows 路径标为 beta，本设计沿 AEGIS 已有 Linux amd64 执行条件，不要求切换宿主环境。[固定包元数据](https://github.com/semgrep/semgrep/blob/5a88dfb9531ba73375514bd8c3d1d2be4e0e6600/cli/pyproject.toml)、[引擎许可](https://github.com/semgrep/semgrep/blob/5a88dfb9531ba73375514bd8c3d1d2be4e0e6600/LICENSE)、[CE 安装文档](https://docs.semgrep.dev/getting-started/quickstart-ce)。

**引擎与规则分开处理。** 官方 Semgrep Rules License 将规则使用限定为内部业务用途，并限制分发和作为服务提供。本路线优先使用 AEGIS 自有规则或许可明确相容的规则；不要把 registry 的可下载性当分发许可。以本地 `semgrep scan` 和本地规则工作，不需要云账号。[规则许可原文](https://semgrep.dev/legal/rules-license/)、[本地 CLI](https://docs.semgrep.dev/cli-reference)。

ARTEX 的现成 Semgrep MCP 可参考离线调用和错误处理，但只扫描传入代码片段、只容许 search 规则、只返回候选摘要。本路线需要源码版本绑定、真实路径上下文、原始结果保存与动态复核，不能仅复制该脚本后宣称完成。[A3]

## 为何本轮不优先迁移完整二进制路线

ARTEX 的 GDB/MI、AFL++ 与 case 重放链有真实实现，值得后续按需取用。可是完整迁移还涉及会话生命周期、架构/加载器、依赖、镜像和长运行预算；直接复制其 Reverse runtime 会与 AEGIS 现有 Runtime/Workflow 重复。优先两条路线更直接检验当前缺口：新观察能否产生新输入，主 Agent 能否排除误报并修正结论。

当实际任务主要输入是 binary 时，排序应调整：先接离线 Ghidra/ELF 分析，再接既有 Execution 下的短时受控重放；满足本机依赖、证据回传与停止条件后才接 fuzz。闭源无插桩条件、协议状态与解释器程序应分别评估，不能把一个 ELF 样例泛化到所有软件。

## 提示模块与接入范围

`02-professional-prompts.json` 提供可复制的主/Worker角色、七领域方法、四个公共方法模块及三个 Config 字段补丁。模块固定“如何提出和区分假设、如何解释证据”，不固定漏洞答案、路径、命令序列或必须产出 Finding。

`03-integration-and-acceptance.md` 给出现有字段映射、两条路线的工具输入输出设计与受控验收。方法文本可直接进入现有配置字段；**整份 JSON 是交付包，不是可直接 POST 的 Manifest，也没有注册不存在的工具。** 动态输入和专业适配器属于主线后续实现事项。

当前授权内的常规研究无需新增人工逐步确认；资料和工具说明不扩大权限。若缺少可用账号、必要语义或环境，系统应明确受影响的问题及最小缺口，继续其他独立问题，并在报告中保留未解决状态。停止条件按信息增量、证据充分性和既有预算判断，不以“再也想不到漏洞”或“已经调用足够多工具”作为全面完成的证明。
