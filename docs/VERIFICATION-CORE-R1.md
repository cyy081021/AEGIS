# Core-R.1 工程验收

**两条固定本地研究切片通过工程验收，可以进入 Core-C.1 的固定来源接口协调与开发。** 本轮在同一个工作流、Execution Manager 和 Research Store 上跑通 11 次执行。工程判定、测试账号的复核操作、独立自然人签收分别计数。独立人员签收为 **0**。实际 C.1 提交尚未出现在本地分支和工作树，组合升级及真实模型的新版 Profile 派发仍待验收。

| 记录 | Git 提交或位置 |
|---|---|
| Core-C.0 验收基线 | `39e492dfdaba4f2132880aa32613166e118f85b2` |
| ACR-01 复审与 R.1 分支起点 | `a1666badfc0795b4dd67adb71ee40b27b409f2df` |
| ADR 签批和共享接口差异 | `6b987a987457e0057f76e2542782979d29b45b2b` |
| 首次工程实现，可归档构建的旧 v9 写者 | `4c9114b92b956e04f6652c82d51860ad3f62b2f2` |
| **最终工程提交** | **`9a5b32f81c50a912af5ae5a6cffea1f0ccf4c7b6`**，分支 `dev/core-r1-research-contracts` |
| 工程变更与证据 | [相对 ACR-01 的 67 个路径](verification/core-r1/changes.txt) · [证据文件 SHA-256 清单](verification/core-r1/SHA256SUMS) |

## 六组公共契约

| 契约 | 本轮实际交付 | 验收边界 |
|---|---|---|
| 工作流与输入 | 既有 Scheduler 接受 v2 有序 Artifact 绑定；固定项目、角色、版次、SHA、输入数和顺序。已接纳的集合拒绝追加成员。v1 的单材料请求与幂等语义保留。 | 已验证真实工作流。通用步骤及槽清单冻结为设计 Schema，当前 v2 部署登记了一个纯绑定步骤。工具执行需要另行提交。 |
| 公共 Policy 与业务 Profile | Manifest 分别固定 policy、profile、provider protocol、result schema 的身份和摘要。 | 设计通过正反例校验。档案 v1 的现有配置、提示词和结果继续按原版读取。新版配置尚未接入实际模型派发。 |
| Provider 与结果 | 传输中区分成功、拒绝、服务错误、无效结果、超时、取消、未知及不支持的契约。成功负载再按固定的业务 Schema 验证。 | 档案与实验样例均可使用同一回执格式；交叉套用结果 Schema 和错误摘要被拒绝。旧会话真实 HTTP 接线使用可控模型服务回归。 |
| 固定来源与输入账本 | Context Manager 核对同项目不可变 Artifact；工作流保存实验绑定，已有 Core-B Invocation 保管真正发送的模型消息。 | 两条切片模型调用数为 0。另行对照 Core-C.0 控制接收端与账本字节。新版会话来源绑定、Tokenizer 与动态预算仍待 C.1。 |
| Execution、Artifact 与研究依据 | 短事务接纳、事务外运行、终态事务复核授权并登记输入、原始流、解析制品、直接父项和审计。Evidence 绑定到输出角色/序号、Observation 版本和半开字节区间。 | 两个项目实测，含变更权限、无结果恢复及终态写入失败。旧执行的缺失出处保留未记录状态。 |
| 修复、复测与独立人员 | 固定原程序、修订程序、同一协议与其他输入，比较执行条件并保存条件化判定及理由。人工 Review 和 Acceptance 仍走原入口。 | 复测写入后 Finding 仍为 candidate。不同测试账号显式复核后，证据集换版使先前 Acceptance 失效。自然人独立签收待办。 |

[正式 ADR 0013](adr/0013-research-profile-boundaries.md) · [新旧契约对照](core/CORE_R1_CONTRACTS.md) · [接口、共享账本和版本设计](core/CORE_R1_SHARED_INPUT.md) · [JSON Schema](core/contracts/core-r1.v2.schema.json) · [19 个形状例和 4 个结果选择例](verification/core-r1/contracts.log)

## 实验、资源与复核

| 切片 | 可复算结果 |
|---|---|
| A · 自制 JSON 导出器，5 次执行 | 原版与修订版使用相同的协议、测试制品 ID 和版次。两者退出码均为 0。原版输出了内部字段和标记，修订版在配对样本上保留全部公开字段并去除了内部字段。缺失公开 ID 的输入仍得到退出码 0，属性判定拒绝通过。另保存四个直接送入判定器的错误输出。 |
| B · 自制无符号计数程序，6 次执行 | 同一固定制品分别接受 1 次结构读取和 5 次行为测试。结构读取器在已施加资源限制的子进程内从同一只读文件描述符解析，结果与运行前封存的 readelf 参考一致。普通、重排及空输入符合预期，无效颜色退出 2，有原始输出、无成功解析结果。内部算法未判定。 |
| 证据与恢复 | 11 份回执，32 项输入、32 项输出、76 条直接派生关系、4 条精确输出证据和 1 条条件化复测。独立恢复后逐项读取，核对字节数和 SHA-256；精确证据链接、完整复测行和失效的旧 Acceptance 亦能复读。 |

实验原始输入和输出可离线复算。对象包有 **28 个**按 SHA-256 寻址的对象，大小 **3,029,947 字节**，包 SHA-256 为 `3a5bb6536a58a370a3c72767dda55eed8c439e431e76caa91bb8c010c8a6cb61`。B 的程序制品在包内，复核方可直接检查固定二进制。结构样本的原始 stdout 和再次编码的结构化输出各自归档。[逐例矩阵与复核代码](verification/core-r1/SLICE_RESULTS.md) · [运行、来源、环境与复测行](verification/core-r1/slices.json) · [固定原件 ZIP](verification/core-r1/fixture-objects.zip) · [逐件校验结果](verification/core-r1/evidence-check.txt) · [预存结构参考](verification/core-r1/elf-reference.json)

使用现有 Go 标准库和 PostgreSQL 驱动，生产依赖清单沿用原版。可执行夹具的限额和防护实测环境为 Linux amd64。CPU 上限 2 秒，地址空间按启动占用再加最多 64 MiB，文件描述符上限 8；禁止创建 socket、再次 exec 和建立 io_uring，包含实际内核拒绝和子进程回收检查。原归档 MCP 客户端以 32 KiB 行帧上限读取并在解码前拒绝超限帧。新外部 SDK、任意第三方程序及其他操作系统的隔离能力仍需单独评估。[环境](verification/core-r1/environment.txt) · [子进程、异常输入与资源实测](verification/core-r1/fixture-process.log) · [归档 IPC 测试](verification/core-r1/mcp-frame.log)

## 迁移与兼容

使用临时 PostgreSQL 18.6 实库。五条历史路径先由相应归档程序写入，在原 C.0 上完成组件安装、记录核对与配对备份恢复，再以 R.1 读取恢复后的历史库。表中的“旧写者”分别区分基础 v8 与早期 v9 工程程序。

| 起点与路径 | 实际断言和结果 |
|---|---|
| A.2 → C.0 → R.1 | 基础库到 9，成员代次、历史材料、旧 Blob 字节一致。 |
| A.3 → C.0 → R.1 | 语义索引、原有检索记录、固定制品及成员代次保留。 |
| Core-B → C.0 → R.1 | 会话、Manifest、消息与 Invocation 历史一致，旧接口可读。 |
| A.3 → Core-B → C.0 → R.1 | 双组件历史与行摘要保留，R.1 复读两类接口。 |
| Core-B → A.3 → C.0 → R.1 | 反向组件顺序亦通过，恢复后读取同一制品原字节。 |
| 归档 C.0 v8 → R.1 v9 | 旧程序实际写入固定快照、一次可控模型调用和流式 Blob。活动 v8 客户端阻止升级。晚期 DDL 失败整体回滚；升级前后分别恢复 DB 与 Blob，历史 HTTP 投影、有效输入摘要一致。升级后旧 v8 serve 和 migrate 拒绝运行。 |
| 早期 R.1 v9 → 最终 R.1 v9 | 真实旧程序创建一个含 inline 和文件 Blob 的三输入执行。注入组件末端 DDL 失败后整项回滚。安装及重复迁移保留原回执，再以旧 v9 程序写入第二个三输入执行，六行长度均能按原项目、运行及序号复核，新旧接口结果一致。 |
| R.1 新数据的配对恢复 | 11 个执行的程序、输入、协议、输出、直接父项、证据与复测在独立数据库和 Blob 目录实测回读。 |
| 实际 Core-C.1 ↔ Core-R.1 | **未验证**。本地无可核实的 C.1 提交；组件顺序、共享快照、真实调用及回退须待实际版本到位。 |

v8 升级在封闭重连的停写窗口运行。程序换回旧版本与数据库恢复分别处理。恢复 v8 使用升级前的配对备份，维护方需处置备份点之后的新增写入。[五条历史路径逐项结果](verification/core-r1/all-upgrades.json) · [C.0 有数据升级及恢复](verification/core-r1/migration.json) · [v9 写者与长度组件](verification/core-r1/input-size-migration.json) · [新版实验的独立恢复](verification/core-r1/slices.log) · [迁移操作说明](MIGRATIONS.md)

## 实际命令与故障记录

命令在仓库根目录运行。使用 Go 1.26.8、PostgreSQL 18.6 和本地工具链；浏览器由 Windows Chrome 访问 WSL 服务。每套数据库测试使用独立临时库。Windows 链接工作树下在 WSL 运行归档测试时，须将 Git 指向包含这些历史提交的实际对象库。

| 命令 | 核对结果 |
|---|---|
| `go vet ./...`、`go test -race -count=1 ./...` | 静态检查及竞态测试通过。[vet](verification/core-r1/go-vet.log) · [race](verification/core-r1/go-race.log) |
| `python3 integration/core_r1_contracts.py`、`go test -v -count=1 ./internal/r1fixture ./internal/agentcap`（两包分别执行） | 设计 Schema、固定入口、损坏 ELF、工具/程序摘要不符、超时及 IPC 异常通过。[契约](verification/core-r1/contracts.log) · [进程](verification/core-r1/fixture-process.log) · [IPC](verification/core-r1/mcp-frame.log) |
| `python3 integration/core_r1_slices.py --out docs/verification/core-r1`、`python3 integration/r1_research_lineage.py` | 11 次真实执行，精确出处、范围、版本、项目隔离、原版失败可作负对照、修订版失败不得记 conforms、成员移除重加均通过。[切片](verification/core-r1/slices.log) · [数据库负例](verification/core-r1/research-lineage.log) |
| `python3 integration/core_r1_faults.py` | 运行记录在等待 Blob 时取消、撤权后重授、超时及服务被强制退出均有对应终态。重放同一键得到原 ID 和 interrupted 状态，新增产物为 0。另在本应成功的执行上拒绝终态审计，制品、版本、输出成员、Evidence、工程凭据、派生关系同时回滚。[故障原始记录](verification/core-r1/fixture-faults.log) |
| `python3 integration/migration_core_c0.py --through-r1`、`python3 integration/migration_core_r1.py`、`python3 integration/migration_r1_input_sizes.py` | 五条路径、旧写者边界、独立恢复和两类晚期 DDL 失败注入通过。[历史路径](verification/core-r1/all-upgrades.json) · [v8](verification/core-r1/migration.log) · [v9](verification/core-r1/input-size-migration.log) |
| `sh integration/verify_v041.sh` | 历史短套件覆盖权限、审计回滚、工作单元、本地执行、流式存储、复核失效、容器、档案会话和公共 API。[完整命令及输出](verification/core-r1/historical-short.log) |
| `python3 integration/<suite>.py`；suite 为 core_a_acceptance、workflow_core_a_cases、context_core_a_cases、context_core_a1_cases、migration_core_a、migration_core_a1、migration_core_a2、migration_core_a3、migration_core_b | Core-A 的工作流与上下文约束、成员代次及旧库短回归通过。另测 A.3 的受权 HTTP 检索和 B 的三轮会话及撤权。[短套件](verification/core-r1/core-history.log) · [A.3](verification/core-r1/a3-http.json) · [B](verification/core-r1/core-b.json) · [B 撤权](verification/core-r1/core-b-revocation.log) |
| `python3 integration/core_c0_joint.py --out docs/verification/core-r1/joint.json` | G8 候选、显式子区间、固定快照、账本消息与本地可控 HTTP 接收端逐字节对照。派发后重启保留 unknown；恢复额外派发为 0。[联调](verification/core-r1/joint.json) · [接收端记录](verification/core-r1/joint-wire.json) |
| `npm --prefix frontend run build`、`python3 integration/workbench_browser_v06.py --windows-browser --out docs/verification/core-r1/browser`、`python3 integration/browser_core_c0.py --windows-browser --history --out docs/verification/core-r1/c0-workbench` | 生产前端、17 个页面、旧深链和撤权清理通过。固定输入、人工门禁、语义准备和多轮会话刷新恢复均经真实浏览器检查。[生产构建](verification/core-r1/frontend-build.log) · [17 页与大图](verification/core-r1/browser.log) · [旧工作台流程](verification/core-r1/c0-browser.log) |

将真实失败保留为过程证据。初次环境准备使用不合要求的 Blob 目录权限；第一次独立恢复暴露备份程序仍只接受 v8。随后回读暴露输入缺少长度。补入长度的首次方案在 Blob 元数据锁期间使执行回执返回 HTTP 500，最终改为在固定绑定阶段持久化长度，同一故障用例通过。历史套件还遇到 Windows/WSL Git 路径和历史断言仍预期 schema 8，两者修正后再跑。相关原始日志分别保留。[目录权限](verification/core-r1/slices-setup-failure.log) · [备份版本](verification/core-r1/slices-backup-failure.log) · [长度缺失](verification/core-r1/slices-input-length-failure.log) · [锁等待 HTTP 500](verification/core-r1/fixture-receipt-lock-failure.log) · [Git 路径](verification/core-r1/historical-wsl-git-error.log) · [版本断言](verification/core-r1/historical-status-contract-failure.log)

一次浏览器历史回归在切换到最后一套预览服务时遇到 Windows 回环端口尚不可达。此前三项已通过；用相同命令重新运行整组后，四项全部通过。[首次失败](verification/core-r1/c0-browser-loopback-failure.log) · [整组重跑](verification/core-r1/c0-browser.log)

## 下一阶段准入

可以推进 Core-C.1 的真实 Tokenizer、容量、动态预算和同一实际输入账本的接线。首先核对真实 C.1 的组件迁移、来源命名空间和回执，再组织交叉升级与恢复测试。C01–C09 保持开放。自动检索保留 Recall@5 ≥ 0.85、总体和各语言必要来源遗漏率 ≤ 10%、来源正确率 100%、权限泄漏与预算违规均为零的原门槛。B2 英文、B4 无答案、隐式当前版本与生成答案质量继续在 C.3 验收；本轮未重测这些质量指标。两条切片的独立自然人复跑、专业签收以及整体产品能力验收仍待完成。延期的 2 小时和 4 小时长稳继续列为未验收。[后续建设项](TECHNICAL_DEBT.md) · [C.3 质量基线](reviews/acr-01/REVISED_CORE_ROADMAP.md)
