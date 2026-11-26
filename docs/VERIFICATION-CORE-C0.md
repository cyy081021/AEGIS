# AEGIS Core-C.0 固定来源联调验收

**准入判断：Core-C.1 可在显式固定来源的前提下开发真实 Tokenizer、模型容量契约与动态预算。** 五条旧库路径、固定摘录到模型实收、故障恢复和历史短回归均有本机执行记录。自动选材的质量准入继续交由 Core-C.3 独立评审。C01–C09 保持开放，人工专业签收待完成。

## 基线与变更

| 开发线 | 本地分支 | 工程提交 | 验收 HEAD |
|---|---|---|---|
| Core-A.3 | dev/core-a3-retrieval | 4ef505dc6b69f61a1c8abfa47df1268ac405bcca | 22f576f193c7613bc81f97c2dc2c35715131e5db |
| Core-B | dev/core-b-fixed-conversations | 7d0909e22d26a1ffbdd3857a541c4b4f970c50c9 | e4c1da0c442e2830912f16984b1b8e5c997178db |

共同父提交为 `66d1f49c43fb706676fa4c20cdbfa2976b8c4cf1`，即 Core-A.2 验收提交。独立工作树 `AEGIS-Core-C0` 的分支为 `dev/core-c0-fixed-integration`，双亲集成提交为 `fbd4f9ffd8a30d0c224d3c34c7850f4c5eb1293d`，工程提交为 `7be93af66950ccc70f04f0acd48e5431a5cb3c88`。两条原分支核查时均为干净工作树；集成起点分别核对两个父提交中的 1,832 和 1,815 个验收、基准或迁移 Git 文件对象。Core-B 原有 22 条内嵌 DDL 与历史提交逐字符串一致。原本地 main 位于 `dcb09c431448db5de4b6d18de8ade5804df2d987`。[分支、提交关系和保留范围](verification/core-c0/baseline.json)

| 实际源码 | 本轮职责 |
|---|---|
| [服务入口](../cmd/aegis/main.go)、[基础迁移](../internal/bootstrap/schema.go)、[组件协调](../internal/coreb/c0_schema.go)、[会话 schema](../internal/coreb/schema.go)、[绑定 SQL](../internal/coreb/c0_binding_v1.sql) 与[结构校验](../internal/coreb/bindings_schema.go) | 共享事务与锁、组件版本及保留触发器、同项目的收据与调用外键 |
| [固定来源](../internal/contextmanager/fixed.go)、[项目路由](../internal/server/fixed_context.go)、[会话绑定](../internal/coreb/bindings.go)、[首轮及追加](../internal/coreb/store.go)、[调用详情](../internal/server/core_b_ledger.go) | 人工选集、UTF-8 子区间、原文与摘录摘要、成员代次、接纳原子性、派发证据 |
| [Context Inspector](../frontend/src/SemanticInspector.tsx)、[Agent Console](../frontend/src/DocumentConversation.tsx)、[浏览器验证](../frontend/e2e/fixed-context.mjs) | 显式勾选、查看本轮固定来源、恢复历史调用和有效消息 |
| [ADR 0012](adr/0012-fixed-context-integration.md)、[接口契约](core/CORE_C0_FIXED_CONTEXT.md)、[后续设计](core/CORE_C_IMPLEMENTATION_PLAN.md) | 公共分层、兼容策略、C.1–C.3 的实施依赖和验收分母 |

## 真实旧库迁移矩阵

环境为 WSL2 Ubuntu、Go 1.26.8、Python 3.14.4、PostgreSQL 18.6。旧程序由对应 Git 提交编译。每一行使用独立临时数据库，先由旧 HTTP API 创建项目、材料、制品和成员变更，再由当时已经安装的组件创建自己的记录。双组件路径先用第一版写入，再用第二版迁移和写入。

| 旧库路径 | 升级前的组件业务记录 | 晚期 DDL 回滚 | 两进程并发迁移＋再次重放 | 迁移前、后的 DB 与 Blob 各自恢复 |
|---|---|---|---|---|
| A.2 → C.0 | 基础库，尚无两组件 | 通过 | 通过 | 通过 |
| A.3 → C.0 | 1 条索引、1 条语义查询回执 | 通过 | 通过 | 通过 |
| B → C.0 | 1 份清单、1 个会话、2 条消息、1 次调用 | 通过 | 通过 | 通过 |
| A.3 → B → C.0 | 先检索回执，后会话调用 | 通过 | 通过 | 通过 |
| B → A.3 → C.0 | 先会话调用，后检索回执 | 通过 | 通过 | 通过 |

基础版本始终为 8。语义、Core-B 及固定来源组件各登记版本 1，新增绑定与原有组件由同一事务提交。故障注入后，在再次升级前检查原有组件是否存在、业务行是否逐行一致。历史成员中 viewer 在两次角色变更后仍为第 3 代。旧 Core-B 请求在原程序和集成程序上重放都返回原会话与调用 ID。在三条有历史 Core-B 数据的独立恢复库中，临时隐藏账本来源列，已验证迁移和服务启动都明确拒绝不完整的 Core-B 结构；还原列名后原始记录逐项匹配。每条路径均在新数据库和新 Blob 目录分别还原升级前与升级后备份，再经 HTTP 校验原业务对象及文件。该恢复覆盖同一临时 PostgreSQL 集群内的独立数据库；跨主机灾备与原地 schema 降级未实测。[矩阵脚本](../integration/migration_core_c0.py) · [逐路径结果](verification/core-c0/migration-final.log) · [恢复与兼容说明](verification/core-c0/migration.md)

## 固定来源到模型与故障边界

| 项目 | 实际观察 |
|---|---|
| 候选 → 最终选集 → 显式快照 | G8 回执保留排序、理由与选择。API 只接受本人当前成员代次下、已选入材料中的明确子区间。错误 SHA、越界、切断 UTF-8、未选入材料、跨项目及跨身份读取均被拒绝。 |
| 并发及审计 | 五个并发固化请求返回同一 ID，新增一条快照与一条审计。强制固化或创建会话的审计写入失败时，没有新增业务记录或模型请求。首轮与追加混传旧 refs 和新快照也均被拒绝。 |
| 两轮实收 | 可控 HTTP 接收端保存了两轮请求原文。实际 messages 与对应账本一致，UTF-8 摘要可复算。材料重新标注并重建索引后，原快照与已固定轮次保持原正文、范围和版次。 |
| 真实本地推理 | Qwen2.5-0.5B-Instruct Q4_K_M 经 llama.cpp 回环接口收到普通手册第 1.2 版的字节区间 `[16,58)`。42 字节的摘录进入请求，范围外的标记未出现。草稿回答支持 plain text，引用 `[1]`。模型权重、服务程序、HTTP 请求和响应均有摘要或原始记录。 |
| 在途取消、撤权、重启 | 模型已收件时中止会话或撤销再恢复授权，迟到结果无法写入。杀停主服务后，该在途调用恢复为 unknown，接收端请求数保持 5→5。项目成员移除再加入后不能读取旧检索或旧固定快照。 |
| 有实际调用的集成库恢复 | 单独备份并恢复已成功推理的数据库与 Blob。完整快照、会话和调用详情完全一致，1,620,000 字节制品逐字节一致，接收端总数仍为 1。 |
| 浏览器与旧接口 | 真实 Chrome 完成显式勾选、固定摘录、进入会话、查看草稿、刷新与回读调用。旧档案、旧材料 refs、多轮会话、具名工作流门禁、权限撤销及工作台 17 个页面均走实际服务。 |

`prepared` 表示输入已准备。派发审计只说明本地检查点已提交；实收的证据来自本机 HTTP 记录。模型返回作为会话草稿，Finding 与研究 Acceptance 保留独立流程。[联合脚本与结果](verification/core-c0/joint.md) · [两轮 HTTP 与账本](verification/core-c0/joint-wire.json) · [Qwen 请求、原始答复与配对恢复](verification/core-c0/local-model.json) · [浏览器截图](verification/core-c0/browser/fixed-input.png)

## 可复跑的短回归

从仓库根目录运行，前端命令在 `frontend/` 运行。数据库与模型测试使用各自的临时目录。本次选用项目原有的本地 MiniLM 编码器及 Qwen 权重，真实模型用例的两个参数指定已登记的 llama.cpp 程序及 GGUF 文件。浏览器使用前端生产构建和真实 Go API。

| 已执行命令 | 检查及原始结果 |
|---|---|
| `sh integration/verify_v041.sh` | 含 `go vet ./...`、`go test -race -count=1 ./...`、v0.1–v0.4.1 短回归、历史库、执行、权限与档案接口。[完整日志](verification/core-c0/integrated-short.log) |
| `python3 integration/core_a_acceptance.py`、`python3 integration/workflow_core_a_cases.py`、`python3 integration/context_core_a_cases.py`、`python3 integration/context_core_a1_cases.py` | [工作流](verification/core-c0/core-a-workflow.log)、[失败与恢复](verification/core-c0/workflow-cases.log)、[必要来源与预算](verification/core-c0/core-a-context.log)、[归并来源](verification/core-c0/core-a1.log) |
| `python3 integration/migration_core_a.py`、`migration_core_a1.py`、`migration_core_a2.py`、`migration_core_a3.py`、`migration_core_b.py`（后四项同目录） | [v5 历史库](verification/core-c0/core-a-upgrade.log)、[v6](verification/core-c0/core-a1-upgrade.log)、[v7](verification/core-c0/core-a2-upgrade.log)、[A.3 组件](verification/core-c0/migration-a3-regression.log)、[Core-B 组件](verification/core-c0/migration-b-regression.log) |
| `python3 integration/migration_core_c0.py`、`python3 integration/core_c0_joint.py`、`python3 integration/core_c0_model.py --server "$LLAMA_SERVER" --model "$GGUF"` | [五条迁移路径](verification/core-c0/migration-final.log)、[联合实库故障](verification/core-c0/joint.json)、[本机模型与恢复](verification/core-c0/model-final.log) |
| `python3 integration/core_a3_acceptance.py --out docs/verification/core-c0/a3.json`、`python3 integration/core_b_acceptance.py --out docs/verification/core-c0/core-b-final.json`、`python3 integration/core_b_revocation.py` | [A.3 回归与短采样](verification/core-c0/a3.json)、[多轮会话原始结果](verification/core-c0/core-b-final.json)、[模型调用期间撤权](verification/core-c0/inflight-b.log) |
| `npm run build`、`npm run lint`、`npm test` | [TypeScript 与生产构建](verification/core-c0/frontend-build.log)、[Lint](verification/core-c0/frontend-lint.log)、[3 项前端与 2 项网关测试](verification/core-c0/frontend-test.log) |
| `python3 integration/workbench_browser_v06.py --windows-browser --out docs/verification/core-c0/workbench`、`python3 integration/browser_core_c0.py --windows-browser --history` | [17 页、万节点数据、刷新与撤权](verification/core-c0/browser-history.log)、[Core-A、A.3、B 和 C.0 浏览器回归](verification/core-c0/browser-regression-verified.log) |

联调中保留了两次未通过的运行记录。一次构建遇到迁移协调代码缺少导入，补齐后已通过编译和真实模型恢复测试。一次旧浏览器测试用模糊标签找到了新增的“文档检索问题”输入框；改为精确选择历史表单的“检索问题”后，原有功能断言全部通过。[构建失败记录](verification/core-c0/qwen-restored.log) · [浏览器失败记录](verification/core-c0/browser-final.log)

## 自动检索与 Core-C.1 准入边界

G0–G8 的历史源码、测试集、金标、失败记录和归档保留。B2 按历史逐请求遗漏及金标分母重新汇总，英文 **4/30（13.33%）** 高于 10%，中文 **0/30**。B4 用原始 HTTP 响应重新评分，结果与冻结记录一致。G8 固定来源遗漏 **3/60**，三题均为隐式当前版（该类 **3/36**）；无答案题误选 **8/16**。本轮未进行新的盲测或全规模容量复测。单道真实模型问答仅验证固定输入与有依据的答复能贯通，总体回答正确率仍待独立评价。[复算口径](verification/core-c0/quality-recheck.json) · [B4 重评分](verification/core-c0/b4-rescore.json)

C.1 准入限于显式来源、真实 tokenizer、模型容量契约及动态预算。C.2 负责带出处的历史压缩、大输出归档与跨会话授权读取。C.3 分别评价信息保留、检索与真实回答质量，并复核 B2、B4 和隐式版次。2 小时和 4 小时长稳继续延期，人工专业签收仍待完成，本轮为本地工程验收。[实施设计](core/CORE_C_IMPLEMENTATION_PLAN.md) · [逐模块追踪](REQUIREMENTS_TRACEABILITY.md) · [技术债务](TECHNICAL_DEBT.md)
