# ACR-01 非侵入式验证记录

复核源码为 `39e492dfdaba4f2132880aa32613166e118f85b2`，Ubuntu/WSL，本地 review 工作树。从工作树根目录执行以下命令。三个进程退出码均为 0。下方保留应用输出，省略 WSL 自身的 localhost 代理提示。没有启动数据库、模型服务或长稳测试。

## 本次执行

```text
wsl -d Ubuntu --exec bash ../../work/dual-env.sh go test -count=1 ./internal/workflow ./internal/contextmanager ./internal/coreb ./internal/agentconfig ./internal/agentruntime ./internal/agentcap ./internal/checktool ./internal/research
ok  	github.com/cyy081021/AEGIS/internal/workflow	0.007s
ok  	github.com/cyy081021/AEGIS/internal/contextmanager	0.006s
ok  	github.com/cyy081021/AEGIS/internal/coreb	0.008s
ok  	github.com/cyy081021/AEGIS/internal/agentconfig	0.008s
ok  	github.com/cyy081021/AEGIS/internal/agentruntime	0.013s
ok  	github.com/cyy081021/AEGIS/internal/agentcap	0.013s
ok  	github.com/cyy081021/AEGIS/internal/checktool	0.818s
?   	github.com/cyy081021/AEGIS/internal/research	[no test files]
```

```text
wsl -d Ubuntu --exec bash ../../work/dual-env.sh python3 -B docs/core/contracts/check_examples.py --schema
PASS Draft 2020-12 schema and 15 route-specific wire examples
PASS document workflow: four deterministic layers, six invalid definitions rejected
PASS prepared context: 53 fixture tokens, isolation, evidence and exact budget boundary
Design examples only. No runtime, retrieval benchmark or database acceptance executed.
```

```text
wsl -d Ubuntu --exec bash ../../work/dual-env.sh python3 -B docs/reviews/acr-01/check_contracts.py
v1 single material: accepted
two fixed versions: rejected $:additionalProperties $:required
v1 document steps: accepted
additional fixture step: rejected $.steps[0].kind:enum
accepted purpose: accepted
property retest purpose: rejected $.purpose:enum
archived receiver/ledger messages identical; archive_draft; 95591154a9d8e76bea20e42460d443ab52bcc503a4807aa066d3a8e58a00357c
```

如果在已配置 Go 和 Python/jsonschema 的 Linux 环境，从仓库根目录直接运行上述 go test、python3 子命令即可。[本轮对照脚本](check_contracts.py)只读取冻结定义与归档的实际 HTTP 记录。三对正反例复核了路由的输入形状、步骤类型枚举及用途枚举。拒绝测试的通过，表示现有 v1 接口确实拒绝该输入。最后一次复算对比历史接收 JSON 的 messages 和账本原始 UTF-8 字节的 SHA-256，亦校验了该次响应格式。它只证明这一条原始记录自洽。

## 历史证据的使用范围

| 基线已有实测 | 使用方式 |
|---|---|
| 工作单元、研究状态、执行权限与复核 | [集成短回归](../../verification/core-c0/integrated-short.log#L38)和[工作流恢复](../../verification/core-c0/workflow-cases.log)用于查阅当时运行的行为。internal/research 本次没有包内测试。 |
| 双分支数据库兼容及配对备份 | [五条路径](../../verification/core-c0/migration-final.log)与[C.0 验收表](../../VERIFICATION-CORE-C0.md#L25)。历史迁移结果不覆盖草案的新关联表。 |
| 模型实收、撤权与故障恢复 | [两轮报文](../../verification/core-c0/joint-wire.json)、[联合实库](../../verification/core-c0/joint.json)、[本地模型](../../verification/core-c0/local-model.json)。本轮没有生成新推理样本。 |
| 浏览器 | [历史工作台回归](../../verification/core-c0/browser-regression-verified.log)。本轮不改页面，无新浏览器结论。 |

本轮没有执行新工具协议互操作、两条实验切片、未来迁移或独立人员签收；它们是架构评审后的验收项。
