# AEGIS B08 工程验收与交接

## 基线和范围

| 记录 | 提交或版本 |
| --- | --- |
| 共同验收 HEAD | `3587a127e2bacee2d6f376bf21ed6ef6f1449ae6` |
| 联合代码 | `885a340c9f332197bb0cfa4ee1604eb60e2ed8cc` |
| 已纳入的 B07 | `989c1274dcc1954d8e3a1cb037b459ef06c400fe` |
| 已纳入的 A09 | `2330770de060a4c2f13ac6d530e1dba2c3676471` |
| 已纳入并正式验收的 A09.1 | `bca8c6faffe79e5d2349097aaa965a4a77801be9` |
| B08 工程提交 | `220f46d566576cb99e02dca9ad4841d4061c1af7` |
| 数据库 | PostgreSQL schema 10 |

B08 在 `dev/b08-trusted-protocols` 和 `outputs/AEGIS-B08-Protocols` 中完成。共同基线与 Track-C01 启动 HEAD 一致，源分支和已有验收保留。B08 测试使用独立数据库、目录与测试身份。Context Manager 第一阶段基础工程继续冻结。Workflow、Scheduler 与 Runtime 生命周期归 Track-C。B08 的共享代码改动只涉及 Skill 发布端的时间复核，未增加迁移。[Git 核查记录](verification/b08/baseline.txt) · [公共接口版本、兼容矩阵和文件分工](core/TRUSTED_PROTOCOLS_B08.md)

封存前核查的 Track-C01 HEAD 为 `b7b924a505a559d4b82fc803665e87cd5f3213be`。与 B08 试合并无冲突，试合并 Go 包验证见成品记录。Track-C01 的 `011_workflow_context.sql` 留在独立分支。后续正式整合需单独验证 v10→v11 联合迁移、运行准入与配对恢复。[试合并验证](verification/b08/track-c01-trial.log)

## 联合运行

- A09.1 与 B07 的正式联合实库浏览器验收已经由 `3587a12` 封存。B08 在该联合代码基础上复跑 A09 的真实 Go 服务与 PostgreSQL 用例。两次确认读取、20 项拒绝与 8 次确定性接收通过。真实本地 Tokenizer 参与计量，实际生成和工具执行均为零。[既有联合验收](VERIFICATION-CONTEXT-A09.1-B07-JOINT.md) · [B08 联合运行记录](verification/b08/a09-joint.json)
- B07 的实库功能、旧 v9 实例升级、失败回滚和 schema 10 配对恢复通过。历史 Manifest、签名原件与授权边界保留。B02 能力接口、只读 Digest、项目隔离、审计与子进程清理回归通过。[B07 实库结果](verification/b08/b07.json) · [B02 回归](verification/b08/b02.json)

## MCP-01

`internal/agentcap/run.go` 现校验固定协议版本和二进制身份、工具声明及实际目录中的输入 Schema。在请求固定摘要 Skill 前还校验资源声明。真实嵌入式子进程仍提供既有三类只读操作。32 KiB 行缓冲继续限制接收边界。畸形 JSON 统一归为不可用，截断保持断线语义。

- 合成子进程用例拒绝了错误协议、缺工具声明、缺资源声明、不兼容 Schema、畸形 JSON、超长帧、截断帧和篡改资源。断线、超时、取消均核对子进程已等待回收。[协议负例与竞态日志](verification/b08/mcp-race.log)
- 实库用既有 Digest 能力完成真实固定操作。发布后、启用但未重新授权时及撤回后均返回 403。重新授予独立 grant 时固定能力再次成功，拒绝请求未创建工具执行。版本 2 只作描述，未产生执行绑定。[实库状态和执行计数](verification/b08/components.json)
- 冷启动包含启动、握手、目录、一次工具调用与退出等待。热调用使用基准中同一已握手会话，生产调用仍按现有短生命周期运行。取消计时从取消到等待子进程结束。每组五次运行、每次 12 个样本，五组均值的中位数约为 **12.94 ms、0.104 ms、0.503 ms**。环境为 WSL2 Linux、Intel Core i9-14900HX。所测工具为既有本地词数能力，计时不含数据库或 HTTP。[MCP 测量原始输出](verification/b08/mcp-benchmark.log)

## MP-01

复用既有 Provider 接口、容量判定与 v2 Manifest。OpenAI 和 DeepSeek 分别在本地受控 HTTPS 接收者上执行 7 次，同一固定资料、问题及 `document-review` 结果契约。出站 JSON 的模型、上限、推理设置、禁流、JSON Object 与 SHA-256 逐项对账。

| 证据 | 实际结果 |
| --- | --- |
| 协议与部署 | 两条路径均拒绝新清单配置不兼容协议、既有清单更改协议、已固定的部署摘要变动。被拒请求没有到达本地接收端。 |
| 计量 | 两条云路径检查有效消息 UTF-8 字节，预留与实报输出分别记录。OpenAI 合成输入 100，命中 20、写入 30、未缓存 50。DeepSeek 合成输入 100，命中 20、未命中 80，未报告的缓存写入与推理保留空值。 |
| 结果状态 | 成功、缺用量、用量无效、结构错误、拒绝、429、断线未知分别断言。重用请求键未重复发出调用。 |
| 生命周期 | 既有 B01 夹具复跑 13 个场景，覆盖派发前和在途取消、超时、撤权、重启、迟到结果与受限读取。取消前尚未派发和在途未知保持原语义。 |
| 配对恢复 | schema 10 独立恢复复核原请求摘要、回执和 70,372 字节响应 Blob。缺量保持空值，坏 Blob 拒绝后没有发布数据库对象或目标目录。 |

首次运行 I01 配对脚本发现测试仍硬编码 schema 9，改为核对真实源数据库、备份清单与恢复库的版本一致性后通过。该调整仅涉及测试。历史 B01 的三份真实供应商回执原样保留。B08 外部 Provider 生成调用为 **0 次**。[双协议原始结果](verification/b08/providers.json) · [生命周期复跑](verification/b08/provider-lifecycle.json) · [配对恢复结果](verification/b08/provider-restore.json) · [B01 真实回执索引](VERIFICATION-PLATFORM-PROVIDER-B01.md)

## B07 补充条款

密钥有效期由真实 PostgreSQL 测试复核。锁住制品表使两个请求在有效期内进入读取并等待，跨过过期点后释放。修复前当前读取与发布分别返回 200 和 201。现在服务完成 Blob 校验后复核当前读取，提交发布及审计前再次复核有效期。两个在途请求均返回 409，过期请求未返回内容且未新增发布，历史签名仍可验真。[修复前失败](verification/b08/component-before.log) · [修复后原始记录](verification/b08/components.json)

在同一隔离 PostgreSQL 上，对线性依赖图预览和历史重建各测 15 次。保留每次 HTTP 时延与 `pg_stat_statements` 增量。计数包含事务、授权和配置查询。

| 固定组件数 | 每次 SQL 语句数，预览 / 重建 | P50 预览 | P50 重建 |
| ---: | ---: | ---: | ---: |
| 1 | 6 / 6 | 7.14 ms | 7.00 ms |
| 8 | 13 / 13 | 9.25 ms | 9.37 ms |
| 32 | 37 / 37 | 16.62 ms | 17.16 ms |
| 64 | 69 / 69 | 25.19 ms | 27.10 ms |

65 项返回 `component_limit`，固定版本不兼容返回 `component_version_incompatible`，预览和重建未授予 grant。64 项、1 MiB 和项目本地信任锚保持为明确实现边界，本轮测量不外推到高并发生产部署。

## 命令与验收边界

```sh
sh integration/verify_v041.sh
go test -race -v ./internal/agentcap -run 'TestWithMCP|TestReadResponseFrame|TestListedTool' -count=1
go test ./internal/agentcap -run '^$' -bench '^BenchmarkMCPFixedWords$' -benchtime=12x -count=5 -benchmem
python3 integration/context_progressive_a09.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" --out a09-joint.json
python3 integration/capability_management_b02.py --out b02.json
python3 integration/component_trust_b07.py --baseline "$V9_BINARY" --out b07.json
python3 integration/component_compatibility_b08.py --out components.json
python3 integration/provider_compatibility_b08.py --out providers.json
python3 integration/provider_runtime_b01.py offline --out provider-lifecycle.json
python3 integration/provider_pair_restore_i01.py --out provider-restore.json
```

Go vet、全量竞态测试、历史短回归及上述实库测试通过。B08 没有修改前端，浏览器验收引用正式共同基线的记录。多适配器、多传输协议、生产供应商当前可用性、模型质量和规模化部署继续单独验收。C04、Core-C、Core-D 的正式判定、独立专业签收与两项延期长稳都按原标准追踪。[历史短回归](verification/b08/short.log) · [C01–C09 矩阵](B08_PUBLIC_CORE_MATRIX.md) · [证据校验](verification/b08/SHA256SUMS)
