
# Track-C02 工程验收与架构监察回执

监察依据为 AUD-001、AUD-002 与 AUD-003 `d6ca7c56-1ece-470f-aa79-4c20174df263`。本轮验收限定普通文档和合成库存的类型化编排及流程内分析。平台的长期目标保留为独立、红队导向、AI Agent 驱动、目标驱动及面向多领域授权安全研究。授权、独立复核和实际执行范围由既有合同约束。

| 基线与提交 | 核对结果 |
| --- | --- |
| 正式共同起点 | B09 最终验收 `01dfe655550bfb564074b6b1d1ced361442a1fe4`，包含 v11 联合验收 `17b2e35a5cd096393ecb3c4b0ed74e07a895a794`、B08 与 Track-C01。 |
| 原准备证据 | `c3406c6f139ceef4c8f34860aa746dca98b3aae2`，在独立分支 `dev/track-c02-typed-workflow` 有控制地拾取为 `1f82a59`。 |
| 工程与兼容增量 | `a202fdcb6b0fd3e34ba9267733cf9bb89c21e788`，配对工具和夹具增量 `b81e6485494d6998767059a0c529c5c2bed24c01`。B10 的联合树包含这两项。 |
| 数据库 | 业务契约 v4。协调编号 `012_workflow_typed.sql` 将数据库迁移至 Schema v12，跨组件约束在同一事务内按既有安装顺序创建。 |
| 目录隔离 | Track-C、B10 和联合验证使用独立工作树。各次试验使用临时 PostgreSQL 与 Blob 目录。 |

## 验收结果

| 类别 | 实际执行及结论 |
| --- | --- |
| Workflow 工程 | 固定来源、类型端口、两种选择与汇合、有意跳过、有效检查点、作废判据、授权和取消的限定切片通过。原 30 项的细分范围见下。 |
| Runtime 工程 | 两种不同的已校验分析稿分别成为下游输出。拒绝、无效结构、容量拒绝、取消、两种授权撤回、unknown、旧代次、错误 Schema 与错误消息关联均未交付下游。已提交结果在重启后补齐唯一检查点。 |
| 真实模型质量 | Track-C 进行 1 次真实本地生成。Qwen2.5-0.5B 正确区分预期 12 和观察 9，引用位置 1、2 完整，结果通过 archive-draft@1 校验。归档步骤实际读取并保存同一稿及引用。实际输入 622 Token、生成 32 Token，结束原因 stop，窗口 4096。独立复核了两个固定 v1 来源的实际字节、范围、摘要、线上正文及下游检查点。 |
| 独立恢复 | 在本线将 v12 数据库与 2 个 Blob 备份并恢复至独立目录和数据库。复读成功分支、有效尝试、私有消费以及原 unknown，新增发送 0。Schema v11 实际写入的 v2 固定制品运行在 v12 原样复读。 |
| 联合迁移 | B10 在联合树使用真实 v11 历史验证停写升级、后置 DDL 回滚、旧写者拒绝、旧 v1/v3 和 Manifest 复读、v4 的真实本地结果及检查点。独立配对恢复包括 5 个 Blob 和 2 条 unknown，新增发送 0。 |
| 联合工作台 | B10 在联合树验证 17 页回归、旧 v3 路径、v4 显式版本、确认、刷新、真实结果消费及服务端权限。v4 浏览器使用确定性回复，联合迁移中的 Qwen 是另一次真实本地生成。私有首次激活页面通过深链重开后仍需发起人提供原固定快照 ID，由服务端核验。 |

[独立工程轨迹](verification/track-c02/engineering-09.json) · [真实模型原始回执及消费](verification/track-c02/real.json) · [字节与账本独立复算](verification/track-c02/receipt-check.json) · [v2 历史复读](verification/track-c02/legacy-v2.json)

## 30 项原验收场景

| 原项 | 状态与限制 |
| --- | --- |
| WF-02-match、WF-02-differs | 通过。实际 PostgreSQL 各选一个分支，另一分支未产生 attempt 或检查点，汇合及后继均完成。两组合规模型夹具实际写出不同文本和各自来源。 |
| WF-02 的 10 个定义变更 | 编译器全部拒绝。缺端口、类型错误、循环、不可达、未知来源、案例不齐、交叉汇合、判据重复、缺少批准和任意命令字段分别验证。 |
| WF-02-multi-input、WF-02-concurrent-create | 通过。两种固定角色绑定同名上游输出。16 路同键返回一个 Run，仅一条启动审计，修改来源重放返回 idempotency_conflict。 |
| WF-02-checkpoint-rollback | 同一事务故障和恢复通过。注入审计拒绝后检查点及 attempt 均未提交，去除故障后恢复。v4 纯步骤同步提交，原计划中的过期租约替换未在 v4 验证。 |
| WF-02-race-branches | 通过。用同拓扑的另一版定义反转两个来源步骤的确定性就绪顺序。实库记录了相反完成次序，同一数据的选路及汇合输出摘要一致。 |
| WF-02-late-finish | Runtime 迟到结果围栏通过。原计划要求的纯步骤跨事务暂停未执行，当前纯步骤在同一锁定事务提交。 |
| WF-02-history、WF-02-recovery-pair | 通过。联合恢复覆盖 v1/v3 与新 v4，Track-C 另外验证正式 v11 写入的 v2。保留旧 API 字段、运行摘要、检查点和 Manifest。 |
| WF-02-missing-predicate-value | 通过。隔离数据库注入缺失布尔判据后，恢复停在 predicate_invalid，未生成选择或汇合检查点。 |
| AUD002-RT-01 | 通过。具名确认后显式激活真实样本；现有 Provider、Manifest、Context 与 Core-B 校验沿途保留。 |
| AUD002-RT-02 | 通过。8 路同键激活得到一个 Invocation 与一次发送。同一启动键换来源冲突，同一调用键换另一个有效 Manifest 返回 409，新增发送 0。 |
| AUD002-RT-03–08 | 通过。结构失败、超窗、取消前后、独立授权变化、接纳后重启一次发送、发送后进程终止保留 unknown 以及已提交结果重启消费，均有对应轨迹。 |
| AUD002-RT-09 | 部分通过。实际并发取消先提交，激活返回 409。另一场景激活先提交、撤权随后成功。两者均零派发。另有非并发的相反取消顺序和在途撤权验证。未控制每一组并发操作的两个提交顺序。 |
| AUD002-RT-10 | 通过。早已提交的真实夹具结果在旧 attempt 失效后保留，新的后继拒绝读取。另有迟到回执、错误版本和错误消息关联对照。 |

原 30 项计 **27 项按原要点验证、3 项有上述细分边界**。工程夹具的发送计 14 次。失败日志和范围与真实模型单样本独立记录。

## AUD-002 与 AUD-003

| 监察项 | 实现及证据 | 剩余 |
| --- | --- | --- |
| AUD-002 一、TC02-R01 | `typed_definition.go` 独立版本化端口、输入槽和按结构判断的分支，库存解释在 `typed_handlers.go`。定义强调合同版本，UI 依据后端版本。 | 多组、嵌套、子流程和运行中修订继续开放。 |
| AUD-002 二、TC02-R02 | 具名确认通过后，由原发起者明确激活。审计分别记录确认、独立调用授权、接纳、真实派发和版本化结果提交。以 step/run revision、成员和 grant 代次及 attempt 围栏保护。 | 显式激活是本轮 Profile 范围，其他激活模式另验。 |
| AUD-002 三、TC02-R03 | 公共步骤保存 `analysis.accepted_result_ref@1`，引用 schema 版本、有效 attempt、已提交结果与实际输入出处。归档档案消费者解释 summary、citations。Finding、Review、Acceptance 沿原路径独立维护。 | 更多结果类型、专业判断和长期 Runtime 标准仍开放。 |
| TC02-R04 | 两份不同的合规分析稿精确进入后继检查点。结构错误、过期尝试、错误版本及错误关联的确定性负例均被拒绝。 | 错误边界按本次合同与冻结夹具解释。 |
| TC02-R05 | 相同和不相同均选择明确 case，正常跳过单独记录。缺失输入、缺失判据、步骤故障、阻断和取消各保留结构化原因。 | 原范围中的状态时序细分见 30 项表。 |
| TC02-R06 | Track-C 的真实链路只生成一次，实际请求、两项事实、引用和下游消费一致。B10 联合环境有独立真实轨迹。 | 尚待其他 Profile、模型和独立专业质量验收。 |
| AUD-002 四、TC02-R07 | Context 基础设施原样复用。无新增改变 Context 合同。专项入口要求复现、影响范围、兼容和独立验收。 | Context 完整需求仍开放。 |
| AUD-002 五、六、七 | 本轮 B10 组件归属独立，LIM-16–LIM-19 映射和变化依据详见 [限制和监察映射](reviews/aud-002/TRACK_C02_LIMITS_RUNTIME.md)。 | 原始 T35、T36 限制仍适用于历史 Profile，T38、T39 按原监察口径分别解释。 |

## 验证命令及原始结果

```sh
go vet ./...
go test -race -count=1 ./...
sh integration/verify_v041.sh
python3 integration/track_c02.py --phase engineering --server "$LLAMA_SERVER" --model "$QWEN_GGUF" --out engineering.json
python3 integration/track_c02.py --phase real --server "$LLAMA_SERVER" --model "$QWEN_GGUF" --out real.json
python3 integration/track_c02_verify_receipt.py real.json
python3 integration/track_c02_legacy_v2.py --baseline "$AEGIS_B09_BINARY" --out legacy-v2.json
```

Go 静态检查与竞态测试通过。Track-C 历史短回归初次遇到 Git 工作树路径的 Windows 与 WSL 表达差异。重跑后执行到旧迁移脚本固定预期 schema 11。B10 在联合树调整当前终点为 12，保持历史基线、数据及旧备份的断言，并执行联合短回归。原失败保留。[Track-C 旧短回归输出](verification/track-c02/short-final.log)

早期工程试验记录了本地 GGUF 路径认定失败、隐私断言误把结果类型名当成字段、在 Windows 共享目录重启时的准备超时，以及配对工具此前只支持到 v11。已分别修正夹具绝对路径、检查对象字段、隔离复制模型和 v12 配对检查。所有试验留存；命令和真实回执均无云密钥。[证据 SHA-256](verification/track-c02/SHA256SUMS)

[公共 API](core/WORKFLOW_V4_API.md) · [C01、C02、C04 差距](TRACK_C02_PUBLIC_GAPS.md)

C01–C09 未完成条款继续开放。Core-C 综合质量维持未通过，Core-D 正式准入维持暂缓。第二种研究任务真实 Runtime 反馈、独立专业签收及延期长稳仍分别追踪。
