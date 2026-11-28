# AEGIS B07 工程验收

## 工程提交与联合基线

本地分支为 `dev/b07-component-trust`，工作树为 `outputs/AEGIS-B07-Components`。

| 记录 | 提交 |
| --- | --- |
| B06 验收 | `468173b7ac6b2f04b77e00edf1221cfa144eba8a` |
| A08 验收 | `1b82471e4302985d918a2118460c5b45db2abdb9` |
| 上述两线共同祖先 | `ef7640da4115ae537ad2cffeced93314597eae8f` |
| 本地联合基线 | `6d0ee2d6568ff07db930d9d4cfdf36edae1bd537` |
| B07 后端、迁移、工作台和实库测试 | `d5caf66ec8ceb71a12e48aa6f37d5337fa9a5cc6` |
| 历史短回归脚本对齐当前 schema | `7346b5c67365cf2e62bfcd55f2b1abccab08a34b` |
| Agent Console 固定版本展示 | `d1c42beee99cb6824ef293a2a7955caf1b1172b5` |

A09 编译核查使用 `08967e9a4ea21a06ab4056699779022e65abcde2` 试合并树，四个 Go 包定向测试通过。封存时 A09 已更新到验收提交 `2330770de060a4c2f13ac6d530e1dba2c3676471`。将 B07 证据属性移至独立段落后，最新试合并无冲突，Go 源码和依赖文件与已测试的试合并树一致。双方共享 `internal/coreb/bindings.go`。B07 固定装配与准入，A09 负责分段读取与资料交付。联合运行验收留待正式整合。[A09 最终交接](verification/b07/a09-final-handoff.txt) · [A09 试合并编译](verification/b07/a09-combined-check.log) · [公共契约与接口归属](core/COMPONENT_TRUST_B07.md)

## 条款与结果

| 条款 | 已通过 | 部分完成及未完成 |
| --- | --- | --- |
| MF-01 | 固定版本、可选缺失、版本不兼容、循环与冲突；三个普通文档角色共享同一固定领域和只读能力依赖，并在既有 Runtime 中完成确定性调用。追加新版和早先缺失的可选组件后，旧 Manifest 可重建，调用沿用原闭包。项目外读取拒绝。 | Provider、Profile、Prompt、结果 Schema 和部署摘要沿用 v2 校验，工作台显示固定版本。生产多供应商兼容矩阵及工厂规模化 DB 查询测量尚未覆盖。 |
| CAP-01 | 发布、启用、停用、撤回和历史读取；循环、冲突及无授权调用拒绝。依赖停用使独立 grant 失效，重新启用依赖不会复活旧授权。注入审计失败时，发布状态和 grant 变更一同回滚。 | 已有健康探针继续独立显示。外部发行信任链、过期健康组合与规模化准入性能留待专项。 |
| SK-01 | 两个固定 Artifact 版本分别签名，拒绝未知公钥、错误内容摘要、替换签名对象及退役密钥的新导入。证实密钥轮换和退役后撤回。撤回后拒绝当前读取，历史路径复核原始签名和版本。损坏 Blob 读取失败。 | 已实现过期检查，未单独执行计时跨过过期点的实库场景。尚未接入外部 PKI、跨项目发行和自动同步。 |

本轮的 Skill 发行只处理签名资料。导入先校验项目身份及精确 Artifact 版本，再复用 Blob 完整性读取。只有部署名单中的项目 owner 可以管理信任锚。工作台将 Skill 原文显示为纯文本。项目能力版本管理只改本项目的使用条件，实际执行仍走已有 Registry grant 与固定执行路径。模型、生产默认策略、外部执行范围及既有独立复核判据保持原设置。[联合实库原始结果](verification/b07/database.json)

## 迁移、恢复及工作台

- PostgreSQL 18.6 的真实 v9 数据由联合基线服务写入。先恢复独立 v9 配对副本，并用旧服务复读原清单与 Artifact。v10 拒绝旧服务在线时升级。注入 v10 后半段 DDL 冲突后，基础版本留在 9，先创建的 B07 表未残留。成功升级后，v9 服务拒绝进入 v10。
- v10 配对备份包含三个 Blob。独立恢复后复核原 Manifest、两个签名原件和历史状态，恢复读取前后 Invocation 数量相同。篡改已恢复 Blob 的同长度内容时，签名资料读取拒绝交付。错误备份清单未发布数据库对象或 Blob 目标目录。
- Chromium 实测 owner 停用依赖、读取已撤回 Skill 历史、从 Agent Console 查看仍能重建但当前受阻的清单。viewer 可读并且没有状态变更控件。测试环境截屏来自已认证的隔离工作台。[能力版本](verification/b07/capability-release-disabled.png) · [Skill 历史](verification/b07/historical-signed-skill.png) · [Agent Console](verification/b07/assembly-blocked-rebuilt.png)

## 实测命令及原始结果

Windows 11 上通过 WSL2 Ubuntu 运行 Go 1.26.8、PostgreSQL 18.6 和 Node 24。授权与存储测试使用临时项目身份、数据库、测试公钥和 Blob 目录。Provider 回归使用本机 TLS 夹具，A08 复测使用固定本地模型运行条件。外部供应商生成调用为 0 次。

```sh
sh integration/verify_v041.sh
python3 integration/component_trust_b07.py --baseline "$V9_BINARY" --out database.json
python3 integration/browser_b07.py --windows-browser --out browser-b07
python3 integration/agent_config_v040.py
python3 integration/capability_management_b02.py --out b02.json
python3 integration/provider_runtime_b01.py offline --out provider.json
python3 integration/context_history_a08_catalog.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" --out a08-catalog.json
go test -run '^$' -bench 'Benchmark(Resolve|VerifySkill)' -benchmem -benchtime=150ms -count=5 ./internal/componentgraph ./internal/agentcap
(cd frontend && npm run lint && npm test && npm run build)
```

- [历版短回归日志](verification/b07/short.log) 包括 `go vet`、`go test -race` 及历史 HTTP、迁移、恢复和容器验证。首轮发现历史脚本仍硬编码 v9 的报错文本，对齐后整套通过。`migration_v3.py` 和 `migration_v5.py` 的部分通过消息仍沿用 v9 字样，断言核对实际目标版本 10。期望中的故障注入错误作为负例保留。
- [前端日志](verification/b07/frontend.log) 包含 11 项 Vitest、2 项网关测试和生产构建结果。[Chromium 日志](verification/b07/browser.log) 记录认证后操作。
- [B02 原始记录](verification/b07/b02.json) 复验既有固定 Digest、授权事件、项目隔离与进程回收。[Provider 离线日志](verification/b07/provider.log) 记录 13 组既有调用状态。联合 A08 实库读取 8 项目录记录并通过 13 项负例。[A08 原始记录](verification/b07/a08-catalog.json)
- 图解析和验签微基准各测 5 次，机器为 Intel Core i9-14900HX。图解析 1、8、32、64 项的中位数分别为 1.13、8.88、49.92、101.71 微秒。1 KiB、64 KiB、1 MiB 资料的摘要、格式检查和签名验证中位数分别为 53.64、280.87 微秒和 3.62 毫秒。此测量不含 SQL、HTTP 或 Blob I/O。[原始微基准](verification/b07/benchmarks.log)

## 准入

B07 公共组件装配、项目能力版本治理和签名资料分发通过限定范围的工程验收。C03、C05、C06 保留开放，条款归属见 [B07 公共内核矩阵](B07_PUBLIC_CORE_MATRIX.md)。Core-C 综合质量仍未通过，Core-D 正式准入仍暂缓。独立专业签收和延期长稳另行处理。本次仅本地开发和提交。
