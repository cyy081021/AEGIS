# v0.1 → v0.1.1 数据库升级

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
