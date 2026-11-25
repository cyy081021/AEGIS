# v0.4.1 公共接口工程验收

2026-11-25 在独立开发分支 `dev/v0.4.1-platform-contracts` 验证工程提交 `51a0142bc1d53d8c5eef70a451407e817ce526fe`。基线为 v0.4.0 工程提交 `5eef989` 及其验收提交 `831421e`。本轮公共接口短回归通过。前端可以据此开发项目导航、档案与运行记录页面；v0.4.0 正式验收仍有两项长期测试延期，人工专业签收待完成。

## 已实现与已验证

| 项目 | 实际验证与证据 |
|---|---|
| 五类公共列表 | 项目按本人当前成员关系可见；材料、Job、会话、Execution 按项目读取。覆盖空页、排他游标、正反向排序、筛选、非法/重复参数。通过原有操作接口实际生成 blocked、cancelled、failed 状态再筛选。会话与 Execution 的分页边界另用隔离数据库中的固定记录测试。[列表契约](PUBLIC_LISTS.md) · [用例](../integration/public_lists_v041.py) |
| 身份、系统、功能和工作流 | HTTP 检查了当前 actor、版本头、缓存策略、schema 5、缺少版本表时返回 503，以及 401/404/405 等结构化错误。四个内置目录条目逐项与实际配置匹配；两项预览可查询，不能以其目录名称启动会话。实现、测试、模式及部署可用性分别取值。[端点与目录](../internal/server/discovery.go) |
| 隔离、角色和信息最小化 | 双项目下交叉读取材料、报告及事件，验证角色变更、移除成员后项目消失及四类项目列表拒绝访问。报告/来源披露经许可读取，清单省略正文、提示词及工具输出；来源视图和错误响应核查敏感字段。撤销成员关系在隔离测试库中注入。[撤权补测原始结果](verification/v0.4.1/list-revocation.txt) |
| 配置与来源契约 | 分别描述运行控制、提示词中的元数据、组件解析、追溯字段和预留字段。真实调用覆盖材料正文、证据注记、预算导致仅有元数据、图节点、含无效 UTF-8 的制品及原字节 SHA-256；工具出错跳过模型时保留已准备来源，实际调用输入标为未知。Go 测试覆盖不完整快照、大于 2⁵³ 的来源/证据 ID 及嵌套字段筛选。[来源表](AGENT_CONFIG.md) · [HTTP 用例](../integration/context_contract_v041.py) · [Go 用例](../internal/server/context_contract_test.go) |
| 事件、恢复、草稿导出 | 先读项目水位再产生不同项目事件，验证增量读取、按 action 筛选和重启后续读。成功会话的 JSON 报告保留固定来源、模型及提示词摘要，拒绝会话的导出返回 409。用 Draft 2020-12 校验真实请求、草稿和导出报告；引用与旧会话逐项比对。[历史兼容与接口用例](../integration/platform_contracts_v041.py) |
| 状态语义 | WorkUnit、Session、Model Invocation、Tool Execution、Finding 和 Acceptance 分别显示。前版实库回归覆盖成功会话后工作单元和候选 Finding 保留各自状态、具名复核及验收失效；新导出仅表达档案草稿。[领域模型](DOMAIN_MODEL.md) · [前端页面矩阵](FRONTEND_API-v0.4.1.md) |
| 历史兼容和故障恢复 | 从 Git 提交 5eef989 构建旧程序并通过旧接口产生真实会话，新程序直接打开该 schema 5 库。旧详情、提示词摘要、草稿和固定引用一致，重启后仍可读。既有迁移、备份/恢复、授权回滚、进程清理、容器及 64 MiB 制品短回归全部通过。本版未增加迁移。[短回归原始输出](verification/v0.4.1/short-regression.txt) |

## 复测

环境为 WSL Ubuntu、linux/amd64、Go 1.26.8、PostgreSQL 18.6、Python 3.14.4。使用本机 Docker 和 Python 的 jsonschema。下列命令在仓库根目录执行，数据库、测试身份、文件和服务均由各用例独立创建。

```sh
sh integration/verify_v041.sh
python3 integration/public_lists_v041.py
```

两次执行退出码均为 0。第一条包含 `go mod verify`、`go vet ./...`、`go vet -tags integration ./integration`、`go test -race -count=1 ./...`、前版短回归及三项新增 PostgreSQL/HTTP 集成。第二条在补齐四类项目列表的逐项撤权断言后运行。原始日志中库存不匹配的 PostgreSQL 错误来自故意损坏备份的恢复测试，用例随后验证拒绝恢复。开发中曾在源文件编辑期间遇到 Go 导入编译错误，固定代码后的完整运行通过。

| 原始输出 | SHA-256 |
|---|---|
| [完整短回归](verification/v0.4.1/short-regression.txt) | `0eafd65b7b4454cbad7d319bf4f8021068a3f2b680d9b99566e2bba0867c1301` |
| [最终列表隔离用例](verification/v0.4.1/list-revocation.txt) | `790b6e314dde52f2f6b66448d0036892613c57880814bb9576453ee0d5ce4cfb` |

## 延期、未验证与下一阶段

- v0.4.0 的 2 小时与 4 小时长稳均为**延期、未验收**。本轮未启动长稳，保留原始停测记录和当时的基准数据。[原版验收](VERIFICATION-v0.4.0.md)
- 真实本地模型的既有验收及历史性能见原报告。本轮新增接口使用确定性模型验证，没有新增模型质量或性能结论。用户界面实际渲染、浏览器身份集成及端到端交互尚未验收。
- v0.6 前端可以接入当前 HTTP 契约。通用 Agent 运行循环、多步骤流程、推送事件和专业领域执行待后续设计。两个预览条目只描述展示数据；执行权限仍由原有项目授权管理。[架构决策](adr/0006-platform-contracts.md)
- 本轮通过独立接口工程验收。v0.5 的正式准入仍需依据 v0.4.0 未完成的验收项与人工决定。[路线图](ROADMAP.md)
