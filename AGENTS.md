# AEGIS 工程约定

## 工作区和版本

开始前用 `git status --short --branch`、`git log -3 --oneline` 核对实际工作树和基线，在任务指定的分支开发。保留用户已有改动。历史验收和基准文件是当时的原始记录，后续版本通过新的报告解释补测、延期和技术债务。合并、推送和发布遵循当前任务的明确授权。

## 模块边界

- `cmd/aegis` 负责装配和本机部署设置。凭证、数据库连接串、环境变量和本机路径留在服务端。
- `internal/server` 负责 HTTP 方法、版本、输入校验、分页和对外字段。公共列表、历史视图及报告选择必要字段。涉及项目时，在同一事务中用 `platform.Authorize` 校验成员角色并读取数据；该方法会锁定授权行。
- `internal/catalog`、`artifact`、`research` 分别管理项目材料、制品版本和具名研究判断。`workflow` 管理持久化工作单元。`execution` 管理独立授权的本机校验器。`agentconfig`、`agentcap`、`agentruntime` 管理档案配置与快照、能力、会话。界面预览目录只描述数据与展示方式。
- 用稳定 ID 与固定版本引用跨模块对象。写操作沿用业务事务、审计、revision、attempt 或授权代次。新增 API 优先采用加法扩展；需要变更响应的主版本时，先明确旧客户端兼容边界。
- 数据库变更按 `internal/bootstrap/migrations` 增加新迁移，本次 v0.4.1 使用既有 schema 5。更改提示词或来源表示需保留历史快照、有效消息和原有摘要的解释。

## 验证

从仓库根目录，在普通用户的 Linux/WSL 环境运行。Go、PostgreSQL 服务端与客户端、Python、Docker 用于既有短回归。公共契约集成额外使用 Python 的 `jsonschema` 校验真实 HTTP 数据。测试只创建隔离的临时数据库与自制材料。

```sh
go vet ./...
go test -race -count=1 ./...
sh integration/verify_v041.sh
```

`verify_v041.sh` 执行前版短回归与本版新增实库用例。在改动查询、授权或导出时验证正常结果、跨项目、撤权、输入错误、页边界和敏感字段。涉及历史行为的改动从已知旧提交构建程序并读回相同数据。两项 v0.4.0 长稳继续延期；本阶段脚本不启动长稳。提交验收结论时标明代码 SHA、实跑命令、原始输出、未覆盖项与人工签收状态。
