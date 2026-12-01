# 专业能力设计证据索引

本索引给主构建线程复核设计用。源码原件保留在原仓库；本任务未修改两个仓库。`evidence/source-index.json` 保存固定提交的文件 Git blob ID、SHA256、字节数和行数，便于复制报告后继续核对。代码锚点指固定提交的行号，不能直接套用后续工作树的行号。

## 本地源码原件

ARTEX 根目录：`E:/codex thing/artex协同/ARTEX`。固定提交：`cf1a0d59b43a554d898b71595ceb30d88743e4cc`。

| 编号 | 原件位置与关键行 | 直接支持什么 |
|---|---|---|
| A1 | `agent/planner.go:357–439`；`agent/worker.go:230–298,365–389`；`agent/tools.go:2005–2026`；`agent/tools_insert.go:644–660` | 普通 Planner/Worker 工具装配；默认角色；22/9项平台工具集合 |
| A2 | `agent/assembly.go:37–85`；`server/assembly.go:30–197`；`server/mcpdiscover.go:23–66`；`server/customtool.go:245–293,331–455` | 可见性、Skill/MCP加载和真实连接；command/script/http执行入口 |
| A3 | `skills/api-recon/SKILL.md:40–130`；`skills/api-recon/reference.md:5–19`；`profiles/runtime-handoff-v0.4.0/skills/artex-source-context/SKILL.md`；同目录 `artex-variant-analysis/SKILL.md`、`artex-worker-execution/SKILL.md`；`profiles/runtime-handoff-v0.4.0/integrations/tools/semgrep_mcp.py:14–47` | 方法内容与离线Semgrep真实CLI调用；search-only/代码片段/摘要输出限制 |
| A4 | `server/reverse_runtime.go:28–64,281–318,519`；`server/reverse_native.go:171–180,413–441`；`server/reverse_native_session.go:110–240,322–359`；`scripts/native_runtime.py`；`scripts/native_runner/main.py:609–625,882–955`；`scripts/native_runner/fuzz.py:1049–1074`；`scripts/native-runtime-profiles.example.json:1–21` | Reverse专用native注册、GDB/MI与AFL++调用链；可选REA外部后端；配置就绪不等于运行验证 |
| A5 | `profiles/runtime-handoff-v0.4.0/VALIDATION.json:1–92` | 历史本地合成验证；Semgrep仅initialize/tools-list；明确无模型、生产API和外部探测 |

AEGIS 根目录：`C:/Users/11279/Documents/Codex/2026-11-25/referenced-chatgpt-conversation-this-is-an/outputs/AEGIS-Codex-Autonomous`。固定提交：`ba651e48219c71f81d852622e0d52debd5c2836d`。

| 编号 | 原件位置与关键行 | 直接支持什么 |
|---|---|---|
| B1 | `internal/agentconfig/agentconfig.go:41–59,124–156,236–278,448–455`；`internal/agentconfig/assembly.go:22`；`internal/coreb/store.go:40–58`；`internal/coreb/contract.go:134–166,230–231`；`internal/coreb/bindings.go:43` | Config、组件种类、Manifest请求和真正v2系统提示顺序；不是只有基础Compile |
| B2 | `internal/exportcheck/store.go:76–82`；`internal/exportcheck/delegation.go:21–27,64–73,86`；`internal/exportcheck/advance.go:461,611`；`internal/exportcheck/finding.go:24–34,69–89` | 固定工具计划、已有Manifest委派、Execution接线、固定来源和Finding字段 |
| B3 | `internal/execution/fixtures.go:96–130,224–231`；`internal/r1fixture/fixture.go:23–30,45–81,137–147` | 部署工具声明与嵌入协议、Linux amd64运行条件；区别于文本agentcap |
| B4 | `internal/execution/protocols/http-probe.json`；`internal/r1fixture/testdata/http_probe.go`；`internal/r1fixture/testdata/authz_matrix.go:25–142`；`internal/exportcheck/profile.go` | 已有HTTP与双身份GET/HEAD样例，固定输入和观察上限；testdata存在不代表生产部署 |
| B5 | `docs/VERIFICATION-CODEX-AUTONOMOUS-RESEARCH.md`；`docs/verification/b10/factory.json` | 旧提交记录的实测边界与可参照Factory产物形状；不等于本任务重跑验证 |
| B6 | `internal/r1fixture/fixture.go:358–407`；`internal/r1fixture/sandbox_linux_amd64.go:35–44`；`internal/execution/fixtures.go:224–231` | 工具3秒默认/10秒配置上限、不可写目录、稀疏环境、fd固定；样例HardenSelf的限制；外层请求30秒上限不能覆盖内层10秒上限 |

复核形式：`git -C <对应仓库> show <固定提交>:<相对路径>`。文件摘要按 Git 原始 blob 字节计算，与 Windows 工作树换行转换后的文件摘要可能不同。

## 官方工具与方法来源

访问日期均为 2026 年 12 月 1 日。滚动文档用于确认能力和限制；两个优先工具另核对不可变源码。没有从博客营销或第三方榜单推导实际能力。

| 来源 | 已核对内容 | 版本与限制 |
|---|---|---|
| [Schemathesis 固定 pyproject](https://github.com/schemathesis/schemathesis/blob/0c8904f2d60fe870fbb0a2e069228fce7ec25264/pyproject.toml) | 4.34.4、Python≥3.11、依赖与维护者 | 这是master源码快照，不保证对应已验收发行物 |
| [Schemathesis 固定 LICENSE](https://github.com/schemathesis/schemathesis/blob/0c8904f2d60fe870fbb0a2e069228fce7ec25264/LICENSE) | MIT声明 | 部署仍需保存依赖许可 |
| [Schemathesis 固定对象授权指南](https://github.com/schemathesis/schemathesis/blob/0c8904f2d60fe870fbb0a2e069228fce7ec25264/docs/guides/object-level-authorization.md) | peers、归属条件、只重放读取、无结果含义 | 不能覆盖所有共享语义、写入或权限生命周期 |
| [状态测试指南](https://schemathesis.readthedocs.io/en/stable/guides/stateful-testing/) | 操作关联、state machine和前置数据 | 滚动stable；模型理解业务不由工具功能证明 |
| [Schemathesis检查项](https://schemathesis.readthedocs.io/en/stable/reference/checks/) | 内置性质与触发前提 | 内置检查不等于完整安全oracle |
| [Schemathesis CLI](https://schemathesis.readthedocs.io/en/stable/reference/cli/) | HAR/VCR、结构化报告、seed、上限和导出语义 | 实施时按实际锁定版本核对参数 |
| [Semgrep 固定 pyproject](https://github.com/semgrep/semgrep/blob/5a88dfb9531ba73375514bd8c3d1d2be4e0e6600/cli/pyproject.toml) | 1.186.0、Python≥3.10、维护者、LGPL-2.1-or-later | develop源码快照；依赖和平台需单独验收 |
| [Semgrep 固定 LICENSE](https://github.com/semgrep/semgrep/blob/5a88dfb9531ba73375514bd8c3d1d2be4e0e6600/LICENSE) | 引擎许可原文 | 不能外推到所有规则和商业分析 |
| [CE能力边界](https://docs.semgrep.dev/semgrep-ce-languages) | CE与商业跨文件/框架能力区别 | 不将商业能力归给本地CE |
| [taint规则](https://docs.semgrep.dev/writing-rules/data-flow/taint-mode/overview) | source、propagator、sanitizer、sink方法 | 语言/引擎具体能力须对应版本核实 |
| [JSON字段](https://docs.semgrep.dev/semgrep-appsec-platform/json-and-sarif) | CE和平台输出字段区别 | adapter不应强依赖商业字段 |
| [本地CLI](https://docs.semgrep.dev/cli-reference) | scan可本地使用、输出/退出码和本地规则 | 退出成功不等于未发现问题 |
| [规则许可](https://semgrep.dev/legal/rules-license/) | 内部用途、分发和服务限制 | 与引擎许可分开；本设计选择自有/相容规则 |
| [CE安装说明](https://docs.semgrep.dev/getting-started/quickstart-ce) | 平台路径，Windows beta | 本次未安装或检查本机可用性 |
| [OWASP WSTG v4.2业务逻辑](https://wstg.owasp.org/v4.2/4-Web_Application_Security_Testing/10-Business_Logic_Testing/00-Introduction_to_Business_Logic/) | 理解业务规则、状态和误用情境的重要性 | 旧文档关于自动化“不可能”的绝对表述不作为现代Agent能力定论 |
| [WSTG v4.2对象引用](https://wstg.owasp.org/v4.2/4-Web_Application_Security_Testing/05-Authorization_Testing/04-Testing_for_Insecure_Direct_Object_References/) | 身份/对象关系与差分测试方法背景 | 用于方法，不作为固定漏洞清单 |
| [Playwright身份文档](https://playwright.dev/docs/auth) | 隔离context、认证状态复用与多身份条件 | 可选浏览器能力，未要求本轮部署 |
| [ZAP Automation Framework](https://www.zaproxy.org/docs/automate/automation-framework/) | YAML计划、认证、请求/扫描/导出等实际入口 | 可选工具，扫描告警仍须独立分诊 |
| [Ghidra GettingStarted](https://github.com/NationalSecurityAgency/ghidra/blob/master/GhidraDocs/GettingStarted.md) | headless入口 | 未核验本机环境，未宣称任何样本分析成功 |
| [TShark 手册](https://www.wireshark.org/docs/man-pages/tshark.html) | pcap读取、过滤和结构化字段输出 | 离线分析与主动网络实验分开 |
| [Trivy文件系统](https://trivy.dev/docs/latest/target/filesystem/) | 文件系统/配置等扫描面 | 未推导运行时可达性或漏洞影响 |
| [AWS Access Analyzer](https://docs.aws.amazon.com/IAM/latest/UserGuide/access-analyzer-policy-validation.html) | 策略语法/最佳实践检查范围 | 不是任意有效权限或实际可利用性的证明 |

本次 GitHub 连接器未连接，公开 API 的 latest release 请求遭限流，未继续请求登录或密钥。工具源码身份用公开 `git ls-remote` 固定，再读取对应 raw 文件；因此没有声称核定“最新发布版”。

## 原件与设计文件的区别

- 原件：上述仓库固定提交文件、官方工具源码和文档。摘要索引记录原件定位，不修改原件。
- 设计：`01-capability-design.md`、`02-professional-prompts.json`、`03-integration-and-acceptance.md` 为本次原创整理；其中方法内容可配置，工具契约/验收是待实施建议。
- 历史验证：ARTEX VALIDATION 与AEGIS既有报告只证明原记录的范围。本任务未重新验证其全部历史原始回执。
- 主线更新：主构建线程另告知当前 `9b12c2b` 有主Agent 2次、Worker 3次真实调用、Worker两次实验，后续请求因38380/33445字节超过32768被拒收。本条为主线提供的状态，未在本任务独立复算，不计作两条新路线的成绩。它提示必须检查最终请求大小，不能只统计模板本身。

## 尚缺的能力证据

两条路线还需要：专业适配器在现有Execution内的实际运行；动态输入来源链与范围限制；主Agent确实收到必要原始片段；真实模型面对未知对象、合法对照和反证时的判断；结论重放与覆盖/深度记录。没有这些证据时可以交付接入设计，不能宣布多域无人值守研究能力已验收。
