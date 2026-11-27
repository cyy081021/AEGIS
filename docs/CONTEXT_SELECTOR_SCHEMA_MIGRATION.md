# Context Selector 组件迁移验证

本次升级将 `fixed_context_schema` 从 5 升至 6。平台主库版本 `aegis_version` 保持为 9。版本 5 的试验库由提交 `41dcf6132bad0a6d192f14dfb05735446feba135` 构建的旧程序通过 HTTP 创建。升级与恢复实测使用 WSL Ubuntu 和 PostgreSQL 18.6。 [结构化实测记录](verification/context-selector/migration.json) · [通过日志](verification/context-selector/migration.log)

## 兼容范围与停机边界

- 旧服务保持 PostgreSQL 连接时，升级命令拒绝执行。运维需先停写并断开目标数据库上的其他客户端连接，再运行迁移。成功升级后，旧程序的 `serve` 和 `migrate` 都拒绝版本 6，恢复版本 5 应使用独立恢复库和配套 Blob 目录。
- 在迁移末尾注入 DDL 失败后，组件标记返回 5，新增选材发布表未留存，原 manifest 限制、无来源调用触发器和 15 张历史表均与失败前一致。随后移除故障注入，连续运行两次迁移成功。此次恢复验证采用版本匹配的备份和程序，原地降级超出本次范围。
- 15 张表共 99 条历史记录在成功升级及两次独立恢复后按行数和 SHA-256 复核。17 份旧接口结构化回执通过精确比较，覆盖 G8 检索、固定快照、普通对话、档案补读、发现复核和验收。旧档案补读记录来自确定性本机测试响应，容量检查使用既有原生计数。升级后选材发布表为空，历史记录继续由原有契约解释。
- 升级前和升级后分别打包 PostgreSQL 与 Blob Store，各恢复到同一临时集群中的新数据库和隔离 Blob 目录。两份包均包含一个文件对象，旧制品完整内容及固定的 512 字节片段通过读回核验。本次迁移跑测覆盖历史数据保留，新策略的发布和故障路径另由工程试验验证。 [迁移脚本](../integration/context_selection_migration.py) · [对账详情](verification/context-selector/migration.json)

## 首轮失败与修复

首轮通过停写保护、升级前恢复及迁移事务回滚，随后在升级后备份处退出。备份工具原先只接受 `fixed_context_schema` 0–5，拒绝了版本 6。备份和恢复两处版本验证现均接纳 6，并继续要求私有调用输出表和完整 Blob 清单。完整复跑通过。首轮失败退出前的 PostgreSQL `injected selection DDL failure` 是预期注入，导致该轮最终退出的异常是备份工具的 `incomplete private blob inventory`。 [首轮失败日志](verification/context-selector/migration-first.log) · [备份与恢复实现](../ops/blob_backup.py)

## 复现

从 `AEGIS-Core-C3` 工作树执行。下列命令保留实际运行的环境与参数，示例中的证据目录使用新位置，避免覆盖归档结果。

```powershell
wsl -d Ubuntu --exec bash ../../work/dual-env.sh env -u DEEPSEEK_API_KEY -u AEGIS_EMBEDDING_URL GOFLAGS=-buildvcs=false GOPROXY=off GOSUMDB=off bash -c 'set -euo pipefail; d=docs/verification/context-selector-replay; mkdir -p "$d"; rt=../../work/v040-inference; bin=$rt/runtime/llama-b12681; export LD_LIBRARY_PATH="$bin${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"; python3 -u integration/context_selection_migration.py --server "$bin/llama-server" --model "$rt/qwen2.5-0.5b-instruct-q4_k_m.gguf" --out "$d/migration.json" 2>&1 | tee "$d/migration.log"'
```

原始通过记录为 `docs/verification/context-selector/migration.json` 和 `migration.log`。全程使用临时数据库、本机模型计数器与测试响应。
