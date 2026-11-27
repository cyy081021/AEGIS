# AEGIS B02 公共能力管理验收

| 项目 | 实际值 |
| --- | --- |
| I01 验收基线 | `33ebc0cc78724d8339e17f4c612969467d8c48e7` |
| B02 工程 | `2214aff6278089748599c7be610e90a6aae6a3d2` |
| 分支与工作树 | `dev/capability-management-b02`，`outputs/AEGIS-Capability-B02` |
| 环境 | WSL Ubuntu、Go 1.26.8、PostgreSQL 18.6、固定本机 stdio MCP；浏览器使用 Windows Chrome。 |

B02 复用 I01 的项目边界、原 Capability Registry、固定 Skills、MCP 适配器及授权事件。继续使用现有 PostgreSQL schema 9 和原表，无 DDL、历史回填、运行授权扩权或 Provider 计量变化。

## 公共接口

| 接口 | B02 交付 |
| --- | --- |
| `GET /v1/projects/{project}/agent-capabilities` | 沿用已固定的能力 key、version、source、实现、内容摘要、配置 Schema、依赖、资源和权限定义。描述在原注册表中固定，当前配置失效时仍保留定义。 |
| `GET /v1/projects/{project}/agent-capabilities/health` | 保留原 `state`、`local_provider` 和 `deployment_providers`。每行增量返回 `installation_status`、`configuration_status`、`connection_status`、`health_status`、`probe_stage`、`resource_status`、`verification_scope`。内置能力显示 `embedded`。连接通过只说明受信进程身份握手通过，健康通过还需要固定操作结果和成功回收。检查为一次性观察，成功后进程正常关闭。模型默认健康范围显示 `mock_only`，本机部署状态和云端配置单独显示。 |
| `GET /v1/projects/{project}/agent-capabilities/digest@1/skill` | 经项目成员代次校验，用同一本机 MCP 会话读唯一固定资源，返回 URI、MIME、protocol、正文和 SHA-256。正文去向是只读界面，调用路径只查询固定目录和资源。禁用后返回 409、`reason=capability_disabled`。未知能力的资源路由 404。 |
| `GET /v1/projects/{project}/agent-capabilities/grant-history` | 读原授权事件，分页延续现有 `sort=id` / `-id`、`after`、`limit` 和 `next_after`。所有者可读本项目事件，其他当前成员只可读自己的，非成员拒绝。原授权、代次、变更人和时间保留，当前读侧分为 `active`、`superseded`、`revoked`、`disabled`。原独立写入授权和同事务审计不变。 |

现有固定生产命令仍由程序选择。MCP 子进程无继承凭据，关闭管道后等待退出，超时和取消强制回收。管理检查不接收目标、命令、动态 MCP 端点或项目正文。工作台内置健康检测使用固定的短文本和结果断言。技能读取仅传递固定 URI。任务和工具执行继续遵循原授权路径。

## 工程验证

- Go 与真实 PostgreSQL 验证三项内置 MCP 功能、握手、适配器定义和 Digest 资源完整性。技能返回正文的 SHA 与注册表一致。多项目隔离、未知技能、禁用、分页、成员降级的授权代次、审计失败回滚和服务重启复读通过。成功后检查服务没有残留 MCP 子进程；业务 Execution、Invocation 和外部调用均为零。[实库证据](verification/capability-management-b02/management.json)
- 本机受控 stdio 子进程故障夹具验证握手后断连、取消、超时和伪称正确摘要的改动正文。断连分类、超时及取消语义符合预期，子进程全部已等待收尾。[故障日志](verification/capability-management-b02/mcp-lifecycle.log)
- I01 的本地 TLS 联合投影和 Provider 派发重跑通过。未向真实供应商新增 B02 请求。[联合台账回归](verification/capability-management-b02/projected-provider.json)
- 最终 Chrome 构建通过真实登录验证。能力中心展示分列状态、旧授权失效和已校验 Digest；切换项目不预读技能。系统中心显示当前项目的同一健康状态与模型 mock 范围。[能力中心截图](verification/capability-management-b02/capability-center.png) · [系统中心截图](verification/capability-management-b02/system-center.png) · [浏览器日志](verification/capability-management-b02/browser.log)
- 最终前端 `npm run lint`、`npm run build` 和 `npm test` 均通过，包含 TypeScript、Vitest 7 项和网关 2 项。能力页复用单次健康查询，授权事件沿用私有读取失效机制。[生产构建](verification/capability-management-b02/frontend-build.log) · [前端测试](verification/capability-management-b02/frontend-test.log)

| 命令 | 结果 |
| --- | --- |
| `python3 integration/capability_management_b02.py --out <json>` | 通过，主要能力状态、来源、项目权限、历史、审计、重启和回收。 |
| `go test -race -v ./internal/agentcap -run TestWithMCP -count=1` | 4 项通过。 |
| `python3 integration/provider_projection_i01.py --out <json>` | 通过，同一 Provider／Context 交接。 |
| `sh integration/verify_v041.sh` | 通过，Go vet、全量 race、历版迁移／短回归。 |
| `python3 integration/browser_capabilities_b02.py --windows-browser --out <dir>` | 通过。登录后状态、授权历史、按需读技能、项目切换及系统中心。 |

## 交接与边界

B02 以 I01 的验收 HEAD 为独立分支基线。A 线不需要修改 Capacity、Context、Invocation 或读取权限协议。工作台可直接消费项目作用域的健康、固定技能及授权历史新字段。固化的能力定义与既有事件可复读。后续动态安装、任意扩展来源管理、远端 MCP、当前环境之外的验证需要单独契约和验收。

当前证据分别覆盖注册表、安装归属、配置、局部握手、固定夹具和只读资源完整性。专业执行能力与人工签收未验收。保持历史成绩、生产默认、Core-C 未通过、Core-D 暂缓及延期长稳记录。只在本地分支提交。

[证据清单](verification/capability-management-b02/SHA256SUMS) · [I01 验收报告](VERIFICATION-INTEGRATION-A01-B01.md)
