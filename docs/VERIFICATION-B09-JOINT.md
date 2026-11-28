# B09 联合验收与 Track-C 交接

Schema v11 联合工程验收通过。Track-C 可以使用本提交固定的 `dev/b09-v11-joint-accepted` 作为共同基线。

| Git 项目 | 实际 SHA |
| --- | --- |
| B08 验收 | `f095986ce1ff903fdcb4cc82dda5462c2dc7792f` |
| Track-C01 验收 | `868ec3038e3105ee2d3641c480a8b43d0d0509c6` |
| 共同祖先 | `3587a127e2bacee2d6f376bf21ed6ef6f1449ae6` |
| 双亲合并提交 | `061c096671800a0d4d04e50a3cae66e1646c66b1` |

合并保留两条证据分支的历史，唯一冲突位于 `.gitattributes`，双方的归档规则均已保留。生产代码使用 Track-C01 既有 v11 DDL，B08 的协议与组件实现原样进入联合版本。

| 验收项 | 实际结果 | 原始证据 |
| --- | --- | --- |
| 有历史数据的 10→11 停写迁移 | 用 B08 精确提交构建并运行 v10 服务，写入 Workflow、装配 Manifest、两个签名 Skill 版本、材料证据、Provider 调用及 Blob。在线升级和旧程序启动新库均被拒绝。停写升级成功，二次迁移成功 | [实库记录](verification/b09-joint/joint-migration.json) |
| DDL 失败保护 | 注入同名表，v11 迁移失败，schema 仍为 10，前序 DDL 回滚，旧程序可读历史 | [实库记录](verification/b09-joint/joint-migration.json) |
| 配对备份和独立恢复 | v10 与 v11 各恢复至独立数据库及 Blob 目录，分别校验 3 个 Blob，核对其中文档和 70,320 字节 Provider 回执。每次恢复保留 1 条 `unknown`，新增 Provider 请求 0 | [恢复记录](verification/b09-joint/joint-migration.json) |
| Track-C01 回归 | v3 固定输入和具名门禁、检查点、取消、拒绝与恢复、快照和关联 Invocation 通过实库验证 | [Track-C01 记录](verification/b09-joint/track-c01.json) |
| Provider | schema v11 上两套本地 HTTPS 接收端共收到 14 次确定性请求。请求摘要、预算、正常回执、异常分类、用量缺失及拒绝负例通过。云端 `document-feedback` 部署在传输前明确拒绝 | [协议记录](verification/b09-joint/provider-final.json) |
| MCP 和信任生命周期 | 固定本地能力授权、停用、撤回和重授通过；过期读和过期发布返回 409，历史签名可验证 | [实库记录](verification/b09-joint/joint-migration.json) |
| A09.1 和 B07 产品回归 | Chromium 实测确认、幂等、过期提议、容量拒绝、撤权与重启，以及签名 Skill、组件兼容、只读 viewer 和能力变更 | [A09.1 记录](verification/b09-joint/browser-progressive-a091.json) · [B07 记录](verification/b09-joint/b07-browser.log) |
| 历史短回归 | `go vet`、带 race detector 的 Go 测试和 `verify_v041.sh` 组织的历史短回归通过；联合前端 Lint、单测、类型检查与构建通过 | [后端日志](verification/b09-joint/short.log) · [前端日志](verification/b09-joint/joint-frontend.log) |

关键复算命令在有 Go、PostgreSQL 18、前端依赖和浏览器的测试环境执行。先将 B08 提交检出到独立目录并构建为 `$v10`，另给 A09.1 提供现成的本地 tokenizer 测试环境。

```sh
sh integration/verify_v041.sh
python3 integration/joint_migration_b09.py --baseline "$v10" --out joint-migration.json
python3 integration/track_c01.py --baseline "$v10" --out track-c01.json
python3 integration/provider_compatibility_b08.py --target-schema 11 --out provider-final.json
(cd frontend && npm run lint && npm test && npm run build)
python3 integration/browser_progressive_a091.py --server "$llama_server" --model "$fixture_gguf" --windows-browser --out a091-browser
python3 integration/browser_b07.py --windows-browser --out b07-browser
(cd docs/verification/b09-joint && sha256sum -c SHA256SUMS)
```

本机 Windows 和 WSL 的预览连接改用测试专用回环转发，维持浏览器 Origin 和 Host。保留迁移夹具第一次取错证据字段的[日志](verification/b09-joint/joint-migration-initial.log)、[预览连接失败](verification/b09-joint/a091-browser.log)和[使用 IP 访问时网关正确拒绝](verification/b09-joint/a091-browser-local.log)。

联合验收适用于停写迁移和单写者部署。C01 v3 可以在有效门禁后绑定 Invocation。Track-C02 负责 AUD-002 的独立 Runtime 验收，包括模型作为工作流步骤、后续步骤实际消费及真实模型结果。当前数据只证明确定性协议、持久化和工程运行。真实云端新增请求为 0。Core-C、Core-D、独立签收、延期长稳与开放需求继续按原判定记录。
