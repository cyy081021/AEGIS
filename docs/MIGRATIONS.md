# 数据库迁移与恢复

## Core-A · schema 5 → 6

停写后使用现有 `ops/blob_backup.py` 保存数据库及 Blob 配对包。独立恢复需要空库、新 Blob 目录和与备份匹配的程序版本。先在恢复副本使用旧程序读取历史 API 和制品字节，再用新程序执行 `aegis migrate`。v6 校验成功后才开放写入。旧 Job 的新增绑定字段均为 NULL。成员初始代次来自旧成员表，历史材料在同一笔事务内建立索引。迁移可重跑。直接启动旧二进制读取 v6 会被版本检查拒绝；旧版恢复需使用升级前配对副本。实际 v5 建库、DDL 最后一步失败、v6 恢复并读取新旧对象的过程见[迁移夹具](../integration/migration_core_a.py)和[原始结果](verification/core-a/final-migration.log)。


## v0.3.0 → v0.4.0

1. 在停写窗口停止服务并核对未完成的历史执行。保留 e846c25 的服务及配置，用下节的 backup 命令给 schema v4 数据库和外置文件库制作同一快照的完整备份。先在独立空库及新目录恢复，并用原服务核对历史复核、执行、制品版本及字节摘要。
2. 运行新版 `aegis migrate`。005a、005b、005c 在同一 PostgreSQL 事务内创建配置版本、能力目录与授权、会话及调用记录，通过完整性检查后提交版本 5。既有业务数据行沿用原标识。服务启动需要当前 schema，并校验可信的内置能力定义。
3. 升级后再制作配对备份。在另一个空库和新文件目录恢复，使用新版程序核对会话快照、草稿、请求重放及旧版制品。若需恢复至升级前状态，切回已恢复的 v4 副本并使用旧服务。切换二进制不会改变数据库版本。快照之后的写入需另行核对。当前支持向前迁移和独立恢复；原地 schema 降级仍延期。

实库演练从 Git 历史编译旧服务，使用旧 HTTP API 生成历史记录，再在 v5 后段注入 DDL 故障。命令为 `python3 integration/migration_v5.py`。[验收记录](VERIFICATION-v0.4.0.md)

## 升级 v0.2.0 → v0.3.0

1. 停止旧服务与写入者。保留 v0.2.0 二进制、配置和身份文件，对 schema v3 数据库执行 `pg_dump -Fc`。在独立空库中恢复并用旧程序核对项目、制品版本、复核和目标验收。
2. 在计划的停写窗口用新版 `aegis migrate`。004a、004b 和 004c 在一个事务中变更并校验，完成后版本为 4。旧 BYTEA 原地保留，历史复核与验收继续可读。服务启动检查 schema 和关键对象，迁移失败可排除原因后重试。
3. 按需设置私有本机 Blob 目录。首次打开会绑定数据库 UUID。将下面命令的 AEGIS_DSN 指向对应阶段的数据库。备份在同一 PostgreSQL 快照下导出数据库和已提交文件清单，并校验每个对象。外置存储启用后同时保留完整 bundle 和受保护的服务配置。

```sh
python3 ops/blob_backup.py backup --blobs "$AEGIS_BLOB_DIR" --bundle "$NEW_BACKUP"
AEGIS_DSN="$EMPTY_RESTORE_DSN" python3 ops/blob_backup.py restore --bundle "$NEW_BACKUP" --blobs "$NEW_RESTORE_BLOBS"
AEGIS_DSN="$EMPTY_RESTORE_DSN" AEGIS_BLOB_DIR="$NEW_RESTORE_BLOBS" aegis blob-check
```

恢复目标必须是独立空库和新目录。数据库与文件库的 UUID、清单、内容长度和摘要需要匹配。恢复提交结果不明时保留独立目标供核对，业务服务继续使用原库。备份只恢复到其快照时点。v0.2.0 旧程序仅连接恢复后的 v3 库，程序回退不能将 v4 转回 v3。原地降级和备份点之后的增量合并仍未实现。[实际历史库迁移与故障保护测试](../integration/migration_v4.py)

## 历史迁移说明

## v0.1.1 → v0.2.0

应用 v0.1.1 对应 schema 2，v0.2.0 对应 schema 3。执行下文相同的停写、备份和独立空库恢复演练，用 v0.2.0 运行 aegis migrate 后检查版本为 3，再启动服务。启动时还会检查研究档案所需表及八个历史保留触发器是否启用。只从旧数据继承项目、成员、材料、证据、任务和审计。首次绑定新研究材料须显式上传制品及建立档案关系。

003a、003b 和 003c 是同一版本的三个有序 SQL 文件，数据库在一个事务内应用所有片段、关键对象检查和版本推进。任一段失败会回滚整次变更。升级前的 v2 备份可恢复至独立数据库并使用旧二进制读取；v3 归档随 PostgreSQL dump 保存文件原始字节、内容摘要、图版本、边、复核和验收记录。恢复到备份之后的新增数据仍需单独核对。原地降级未提供。

复现时使用 integration/migration_v3.py 构建真实旧版 f2e4f13，通过原 API 填充含幂等键和非零 revision 的任务。integration/migration.py 同时覆盖较早的 v1 起点。integration/research_acceptance.py 检查新库备份的历史对象及重启恢复。

## 历史操作记录：v0.1 → v0.1.1

v0.1 对应 schema 1，v0.1.1 对应 schema 2。以下操作适用于单机、由服务账号独占的专用数据库。迁移会锁表、验证已有任务并建立索引，耗时受现有任务数量影响，安排停写窗口。

## 升级步骤

1. 确认目标数据库、schema 和应用版本，停止旧版服务以及其他写入者。保留旧二进制、身份配置和数据库连接信息。
2. 以有访问权限的账号将升级前数据库备份至新的受保护文件。先用 pg_restore --list 检查归档，再在独立空库演练恢复并核查项目、任务和审计。
3. 使用新版二进制运行 aegis migrate，或保留既有脚本使用 aegis init。二者执行相同的编号迁移。空库一次调用顺序应用 001、002，历史 v1 只应用 002。迁移使用事务和数据库事务锁，失败时先处理日志中的原因，再重试。
4. 核对 aegis_version 的单行值为 2，启动 v0.1.1 服务。先以原有角色读取一个历史项目和任务，并比对旧审计记录，再开启需要自动派发的项目。历史 running 任务沿用原租约。

以下为停写窗口中的命令示例。BACKUP 是新备份文件的路径；RESTORE_DSN 指向已单独创建的空库。

```sh
pg_dump --format=custom --file="$BACKUP" "$AEGIS_DSN"
pg_restore --list "$BACKUP"
pg_restore --exit-on-error --dbname="$RESTORE_DSN" "$BACKUP"
aegis migrate
psql "$AEGIS_DSN" -c 'SELECT version FROM aegis_version'
aegis serve
```

## 故障处置与数据边界

同一事务提交 DDL、索引和版本号。服务对过期或未知版本拒绝启动，迁移拒绝未知版本。启动检查覆盖版本行、所需表和若干关键列、索引、约束。完整的 schema 漂移检测和数据完整性审计仍需专门工具。

恢复旧版本时先停止写入，将迁移前归档还原到**独立空库**，核对历史数据，再让旧服务连接恢复库。保留升级库供核对升级后的写入。恢复点是备份时刻，后续新增内容须单独核对和处理。此版本提供向前迁移，原地将 v2 转换为 v1 的降级脚本未提供。

## 可重跑的证据

`integration/migration.py` 从本地 Git 对象 dcb09c4 构建旧程序，在真实 PostgreSQL 上使用旧 API 创建成员、材料、证据与三种状态的任务。之后逐表比对历史字段（含审计、租约、结果、ID），注入后段 DDL 失败，验证重试、继续写入、恢复库和不支持版本的行为。运行需要保留该基线提交的 Git 历史、Go、PostgreSQL 工具和支持 tarfile 的 data 提取过滤器的 Python 3。
# Core-A.1 · schema 6 → 7

`007_context_quality.sql` 在单个事务内为历史材料建立项目内正文摘要索引，并安装新材料的登记触发器。快照策略增加 2、3，候选项新增两个可空字段以保存固定成员及排序说明。历史策略 1 快照沿用原始引用与回执。成员代次、工作流及图关系表沿用 v6 语义。

停写后使用 `ops/blob_backup.py` 制作配对备份。`python3 integration/migration_core_a1.py` 用 `c9d36ba` 编译的程序生成 v6 数据，分别核对两个版本的独立恢复、最终 DDL 注入失败后的 v6 可读性、原快照幂等重放及 v7 恢复后的固定出处页。迁移后的数据库需要支持 schema 7 的二进制；需要返回 v6 时，将升级前的数据库和 Blob 配对备份恢复到独立目录，再由旧程序读取。

## Schema 7 → 8

迁移 008 在同一事务内创建项目分块的词项、单字与标题索引，回填历史分块并安装新分块触发器。原有 v1 全文索引及 v1–v3 快照继续可读。升级前以 v7 服务和配对 Blob 工具备份；程序回退需在独立空库和独立 Blob 目录还原对应备份。v8 扩展准备策略至 5；旧服务拒绝 v8。使用 `python3 integration/migration_core_a2.py` 验证晚期 DDL 失败、旧记录、重放及两版独立恢复。

## Core-A.3 组件迁移

基础版本 8 上独立登记语义组件版本 1。[操作、回滚边界与恢复](core/CORE_A3_SEMANTIC.md) · [历史库实测](verification/core-a3/migration.log)

## Core-B 组件 v1

基础版本 8 上用独立事务安装固定来源会话组件。升级顺序、配对备份与恢复见[会话契约](core/CORE_B_FIXED_SESSIONS.md)，历史库和失败注入证据见[本阶段验收](VERIFICATION-CORE-B.md)。

## Core-C.0 集成迁移

入口为 `aegis migrate`。基础 schema 8、semantic v1、Core-B v1 继续使用既有标记；集成新增 `fixed_context_schema` v1。一个 PostgreSQL 事务依次安装缺少的组件、建立同项目复合外键和保留触发器并校验结构。独立启动的迁移进程串行取得数据库锁；`serve` 只核查结构，缺少组件时需显式执行迁移。

停写后保存数据库与 Blob 的同一配对备份，核对清单及摘要。失败时同一事务内新增的组件全部回滚。要恢复旧服务与旧数据库状态，使用升级前备份恢复至空数据库和独立 Blob 目录，先用相应旧程序核对既有 API 和材料，再切换服务。原地降级未实现。五条升级路径、并发重放与恢复证据见[迁移脚本](../integration/migration_core_c0.py)和[验收矩阵](VERIFICATION-CORE-C0.md)。

## Core-R.1 基础版本 9

在独立数据库维护窗口停止旧服务，暂停其自动重启，并封闭旧客户端的重连入口。先以原版本备份数据库和配对 Blob，在空库和独立目录验证恢复。R.1 的 `aegis migrate` 在 v8 检查其他活动客户端；检查通过后，两个 009 脚本及组件校验同事务提交。连接检查只是当时的快照，维护窗口应一直保持到新服务启动完成。v9 上旧 C.0 服务和旧迁移命令均会拒绝启动。升级后 API 客户端仍可按原 v1 契约读取历史记录。回退使用原备份，运维需单独处置备份点之后的写入。

[历史迁移及恢复矩阵](VERIFICATION-CORE-R1.md#迁移与兼容)列出五条历史路径、已知 C.0 固定来源会话及新版实验结果的恢复证据。当前没有可组合测试的 C.1 版本。

在同一基础版本 9 内，固定输入长度组件通过附加 SQL 安装。它在工作流绑定阶段记录不可变 Artifact 版本的字节长度，读取执行回执时不再等待 Blob 元数据表。已有 v9 绑定仅从其原有外键指向的确切目标读取长度。旧 v9 写者仍会触发同一数据库登记逻辑；C.0 的 v8 程序继续受基础版本围栏约束。[旧 v9 实际执行与失败恢复](verification/core-r1/input-size-migration.json)

## Track-C01 基础版本 11 候选

共同基线 `3587a127` 保持 v10。Track-C01 独立分支的 `011_workflow_context.sql` 扩展 Workflow Definition 版本约束。现有 Core-B 和固定快照结构就绪后，同一事务安装不可变的 run 快照与 Invocation 关联表。v1 单材料、v2 R.1 固定 Artifact 清单及既有 Manifest 无需回填。

升级使用独立测试库执行，旧服务在线时拒绝 v10→v11。升级前按原流程配对备份 PostgreSQL 与 Blob。失败保留 v10。新版能够读取旧 Workflow 及 Manifest，旧二进制拒绝进入 v11。恢复旧程序时配套使用独立恢复的 v10 数据与 Blob。共同分支采用编号前由 B08 与 Track-C 核对迁移顺序。[Track-C01 契约](core/TRACK_C01_WORKFLOW_RUNTIME.md)

## B07 基础版本 10

在 A08、B06 联合基础上，`010a_component_assembly.sql` 与 `010b_skill_trust.sql` 在同一迁移事务中增加组件依赖规则、能力发布事件、项目 Skill 信任键与固定制品签名。已有 Profile、Manifest、Invocation、身份授权和 Artifact 版本沿用各自的原记录。

升级前停止旧服务及其他数据库客户端，配对备份 PostgreSQL 与 Blob。通过新版 `aegis migrate` 执行离线升级。失败保留 v9。v9 服务启动时拒绝对 v10 读写，旧二进制回退需要在独立环境恢复升级前的 v9 配对数据。配对备份还需按部署流程保管信任管理员配置。验证方式见 [B07 验收](VERIFICATION-B07.md)。

## Core-C.1 基础版本 9、固定来源组件 2

C.1 直接继承验收后的 R.1，已有 v9 数据库仅升级固定来源和调用账本的附加组件。先封闭旧服务重连，停止应用及数据库客户端，按 DB 与 Blob 的同一快照配对备份。在独立数据库和目录恢复并用 R.1 验证，再运行新程序的 `aegis migrate`。两个组件及固定来源版本标记在同一事务内提交。新服务启动只读校验；旧 R.1 程序的 serve 与 migrate 遇到组件版本 2 都会拒绝。已运行的旧进程须在切换前退出。切回旧写者需要升级前配对备份，维护方另行处置备份点之后的写入。旧行沿用原值，新建 v2 成员及 Token 证据不回填。两支独立变更的安装顺序测试不适用于这次直接继承。[实库驱动与比较字段](../integration/migration_core_c1.py)

## Core-C.2 数据兼容

基础版本 9，固定上下文组件版本 3。离线升级、配对恢复、旧写进程检查及备份程序兼容边界见[操作说明](core/CORE_C2_API.md)。[真实 C.1 历史库升级和独立恢复](verification/core-c2/migration-and-faults.json)

## 固定上下文组件 v7 → v8

基础 PostgreSQL schema 仍为 9。v8 添加两个可选 Manifest 结果键，并允许分别归档派发前失败和外部回执未知。迁移在现有事务中更换约束并更新组件版本；既有清单、提示词、Invocation、输出摘要和证据链接按原值保留。

升级前停止旧服务和其他数据库客户端，并用 `ops/blob_backup.py` 创建数据库与 Blob 的配对备份。新版 `aegis migrate` 事务性升级，历史约束和标记在失败时一起回滚。新版备份工具识别 v8 的私有 Invocation 输出清单。应在独立数据库和 Blob 目录执行恢复并检查证据摘要。要回到 v7 写服务，使用升级前配对备份及支持 v7 的二进制；组件 v8 按新版服务启动检查。恢复流程与 schema 降级是不同操作。[工程验收](VERIFICATION-CONTROLLED-EXPORT-FEEDBACK.md)
