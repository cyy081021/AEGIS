# AEGIS 测试地图

**跑通不等于研究结论成立。** 固定计数器可以证明某个版本确实执行了两次、产生了哪些收据，以及恢复后有没有重新执行。模型能否从观察得到正确结论，需要另有真实生成和独立评分。

本地图对应 Harness 的 Schema v15 工作源码。历史报告保留各自的 Git 身份、数据库版本和参数。本轮逐命令结果见[执行记录](VERIFICATION-TEST-INFRA.md)。每个集成入口、运行条件和历史证据见[集成脚本索引](INTEGRATION-INDEX.md)。

## 怎样运行

在仓库根目录、Linux/WSL 普通用户下执行。Go race 使用 CGO 和 C 编译器。本次使用已缓存的 Go 模块与 npm 锁文件依赖。

```sh
go vet ./...
go test -race -count=1 ./...
python3 integration/verify_research_wiring.py
sh integration/verify_v041.sh
(cd frontend && npm run typecheck && npm run lint && npm test)
bash integration/frontend_read_regression.sh
```

默认短回归逐级执行 v0.3、v0.4 和 v0.4.1，依赖本机 PostgreSQL 的服务端和客户端、Docker、Python 的 jsonschema 及历史 Git 对象。每个实库脚本在唯一临时目录启动 PostgreSQL 并回收实例。默认入口遇错即停。

研究子套件读取宿主提供的 llama-server 与 GGUF。两者须与仓库 v0.4.0 分词夹具的 SHA-256 匹配。三个测试在本机使用真实模板、分词器和确定性 Provider 回执。设置以下变量后，打开研究开关即可连同历史回归一起运行。

```sh
export AEGIS_RESEARCH_SERVER=/path/to/pinned/llama-server
export AEGIS_RESEARCH_MODEL=/path/to/pinned/model.gguf
# 动态链接的发行包还需要把其共享库加入 LD_LIBRARY_PATH。
AEGIS_VERIFY_RESEARCH=1 sh integration/verify_v041.sh
```

可单独执行 `sh integration/verify_research_short.sh` 诊断研究套件。每次运行创建独立的 `aegis-research.XXXXXXXX` 报告目录。默认父目录为系统临时目录，可用 `AEGIS_RESEARCH_REPORT_DIR` 指定已有的私有目录。任一套件非零退出会打印名字并返回原退出码。套件成功但未留下非空报告同样会报错。

## Go 包与测试边界

下表覆盖 `go list ./...` 的 22 个包，另列 `integration` 的带标签测试。表中列出的包可用 `go test -race -count=1 ./包路径` 单独运行。命令入口、带标签测试和性能助手的运行方法另列。

| 包路径 | 测什么 | 还需要什么证据 |
|---|---|---|
| `cmd/aegis` | 实库套件构建真实服务并执行 init、migrate、serve 和重启 | 此包没有独立单测。目标主机的部署身份和 ACL 另验 |
| `cmd/aegis-checksum` | `checktool` 和容器短回归用固定文件核对真实进程收据 | 命令入口没有独立单测，宿主隔离依赖实际 Linux 环境 |
| `integration/agentbench` | 归档代理基准的 Go 辅助程序 | 无独立测试；资源与耗时需要指定数据和部署 |
| `integration/container_probe` | `container_v030.py` 在无网络容器内核对实际限制 | 无独立单测，Docker、cgroup 和内核条件由实跑验证 |
| `internal/agentcap` | 能力标识、资源签名、协议帧和本地会话收发 | 真实授权变更、信任表及重启需要数据库/受控进程 |
| `internal/agentconfig` | 配置继承、组件身份和固定快照 | 同库并发发布、数据库 CAS 和历史还原依赖事务 |
| `internal/agentruntime` | Provider、结果解码、拒绝/未知分类和文档/研究 Profile 契约 | 协议夹具只能证明处理行为；供应商和任务质量各需对应实测 |
| `internal/artifact` | 临时 Blob 文件的写入、摘要及截断读取 | DB 与 Blob 的独立配对恢复要用真实资料版本 |
| `internal/bootstrap` | 固定 v1–v15 已发布迁移顺序、各文件的嵌入、唯一性及当前版本 | 未编号的组件迁移在各自安装路径。DDL 故障回滚、锁和旧端拒绝需实库 |
| `internal/catalog` | 修剪后的文本字节上限和 Unicode 成员名字符集 | 成员和材料的事务持久化依赖数据库；公开分页的实现及单测在 server |
| `internal/checktool` | 校验和匹配/不匹配、输入识别、取消及进程回收 | 操作系统行为仅在匹配平台上验证 |
| `internal/componentgraph` | 组件依赖与冲突解析，循环和规模边界 | 发布与装配后的真实项目授权需实库核对 |
| `internal/contextmanager` | 固定来源、范围、研究快照、紧凑表示与历史交接 | 实际模型使用、权限变更及持久恢复不能由组装单测证明 |
| `internal/coreb` | 准入、消息组装、结果契约、签名回执与发布资格 | 事务原子性和供应商实收另验。本次完整包结果见执行记录 |
| `internal/execution` | 校验和请求边界、嵌入协议、前端无法提交的内部授权字段、限长输入拒绝的原子性、容量错误分类 | `FixtureFence` 实库读当前代次、进程执行及运行中撤权需要活服务；声明和角色摘要单测在 r1fixture |
| `internal/exportcheck` | 既有计划解码、控制选择；新增固定来源顺序、去重、版本、范围、输出出处及旧检查点围栏优先级 | `Start`、执行期间权限与数据库终态由三条研究套件覆盖其固定场景。收据不能自动确认 Finding |
| `internal/modelcapacity` | 固定部署、容量边界和消息合法性 | 原生精确计数对照需要指定 tokenizer/权重；纯测试不报告模型质量或收费 |
| `internal/platform` | 标准库 SQL 行替身验证项目/主体绑定、角色顺序与无成员行拒绝；Reason 分类链及十进制 ID 边界 | 行锁、真实成员代次和审计提交顺序需要 PostgreSQL 并发事务 |
| `internal/r1fixture` | 已有声明解析、固定角色、字节摘要、输入和进程收据的测试 | 部分既有测试使用 Linux、子进程和本机回环。新增纯单测没有这些依赖 |
| `internal/research` | 证据集合顺序无关、边关联敏感、重复拒绝、评审理由长度、范围与复测前置条件 | 证据版本递增、CAS、具名复核和终态回滚由 `research_acceptance.py`、`multireview_v030.py` 实库验证 |
| `internal/server` | 已有 Context/排序测试；新增公共列表参数白名单、游标排他、升降序、尾页和源列表顺序 | 真实 HTTP 项目隔离、授权和列表结果见 `public_lists_v041.py` |
| `internal/workflow` | 步骤定义、图和调度的确定性规则 | 启动恢复、当前 attempt 和工作单元提交顺序需要服务与数据库 |
| `integration`（build tag） | 审计回滚、执行接纳和研究出处等跨包用例 | 使用 `integration/acceptance.py` 或 `integration/r1_research_lineage.py` 创建相应的隔离数据库后再运行 |

## 研究运行与前端

| 入口 | 用什么判断通过 | 不能从中得出的结论 |
|---|---|---|
| `track_c_research_review_brief.py` | 实际草稿、Invocation 引用、无资料无草稿、他人及旧代次拒绝、读取零派发 | 草稿的专业可信度 |
| `counter_research_b04.py --a06 --context-window 12288` | 两次固定执行、正常和空 stderr、实际来源、独立配对恢复后零新增调用和执行 | 真实模型的发现能力 |
| `export_check_faults_b03.py` | 检查取消、撤权、未知、重复、预算和重启后的账本、收据与次数 | 外部操作天然只执行一次 |
| `verify_research_wiring.py` | 临时命令替身核对默认关闭、显式开启、缺件拒绝、失败即停及报告相互隔离 | 该脚本自身不会运行研究服务 |
| 前端 `npm test` | 既有 Vitest 和 Gateway 的 Node 测试 | 浏览器渲染和服务端的最终授权 |
| `frontend_read_regression.sh` | 直接调用生产 ApiClient、useRead、Pager。内存 fetch 与受控 Hook 生命周期使撤权、迟到和重新授权的顺序可复算 | 没有模拟浏览器渲染调度。真实跨账号界面验证仍由既有浏览器入口承担 |

前端新增用例由允许交付的 Shell 文件运行，临时 spec 和配置只出现在 Git 忽略的 `frontend/test-results/` 子目录，退出后清理。常规 `npm test` 可以独立运行。
