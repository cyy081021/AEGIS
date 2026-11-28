
# Track-C02.1 可靠性补验与 AUD-004 回执

共同起点为 `56adcb444a08ad2351430f0f98972a6aea84a65c`，Schema v12。实际 Git 核对确认 `c72c88e4aaa32e79e362c060c13cdb7afed361b8`、`94950a3a0270a1d2da83f457c78a2742add86b3f`、`e2a4c18dbf82ab02dbff768cd2da9c52fe00847b` 和恢复兼容增量 `b81e6485494d6998767059a0c529c5c2bed24c01` 均为共同起点的祖先。初始工作树干净，Track-C 使用 `dev/track-c02-1-runtime-recovery` 的独立工作树和隔离 PostgreSQL／Blob 环境。

本轮服务端工程提交 `05cb3c0e883603f117177ee6cc62cbe7ae4e13ae`。新增私有投影和公开事件标识掩码，继续用既有有效 attempt、授权代次和 Core-B 围栏。无数据库、Context 模块或执行能力的新增变更。B11 确认并在共同分支接入。[实际 API 与交接合同](core/WORKFLOW_V4_RECOVERY_API.md)

## 原 3 项部分验证的适用性

| 原编号 | 本轮核定和证据 | 后续 |
| --- | --- | --- |
| WF-02-checkpoint-rollback | [既有 Run 锁](../internal/workflow/core_runner.go#L178)和[同步纯执行](../internal/workflow/typed_runner.go#L114)共用事务，尝试、输出检查点和审计一起提交。实库触发器确认审计失败实际发生，尝试和检查点均为 0。服务与 PostgreSQL 重启后得到恰好 3 项有效纯步骤检查点，每项仅尝试 1。 | 当前 v4 同步纯步骤没有独立过期租约，原过期租约替换条件未验证。异步纯步骤如将来引入，由 Track-C 重新验证。 |
| WF-02-late-finish | 真实纯步骤事务在审计处暂停，取消事务经 PostgreSQL 观察确实等待该持锁事务。检查点先提交，取消随后生效，取消后新增检查点为 0，旧 revision 得到 409。 | 当前同步纯步骤没有可暂停后跨事务完成的窗口。异步 Invocation 的迟到回执单列验证；将来改变纯步骤模型须验证原迟到条件。 |
| AUD002-RT-09 | 实际复现了接纳／取消与接纳／撤权的两种提交顺序。另在结果提交边界验证取消先、结果先、当前授权消费者和撤权消费者。详见下表。 | 本轮证据支持向独立监察申请补齐 RT-09。历史原分母保留 **27 项完整、3 项部分**，两个跨事务纯步骤项仍保留适用范围。 |

[同步纯步骤原始证据](verification/track-c021/atomic-02.json) · [WorkUnit 原有领取及租约独立回归](verification/track-c021/workunit.log)

## TC021-R02 真实事务竞争

竞争使用一次性测试触发器、独立 PostgreSQL 会话和实际 `pg_blocking_pids`。记录持锁语句、等待方、实际提交顺序及 Run、Step、尝试、成员和 grant 代次、审计、实际接收数。Provider 端使用现有确定性 loopback 接收端，原 tokenizer 只服务容量验证。

| 生命周期 | 实际结果 | 派发 |
| --- | --- | --- |
| 接纳提交前，取消先或接纳先 | 取消先提交得到 200，激活等待后返回 409，无 Invocation。接纳先提交得到 201，同一旧 revision 的取消等待后返回 409。随后使用当前 revision 的取消成功。 | 竞争测试预先持有派发锁，分别为 0。 |
| 接纳提交前，撤权先或接纳先 | 撤权先提交得到 204，激活在成员行释放后返回 403。接纳先提交得到 201，撤权等待后得到 204。重启恢复接纳时按当前围栏停在 revoked。 | 两种受阻场景均为 0。 |
| 接纳后、派发前 | LIM-22 测试在已提交 accepted、派发锁仍持有时反复读回。释放锁并重启后，现有调用经围栏只发送一次。上述取消和撤权病例重启后仍然禁止首次派发。 | 合法接受 1，取消或撤权 0，复读新增 0。 |
| 已派发且等待结果 | 接收端已收到请求时终止服务。重启后原 Invocation 为 unknown，后继无有效产物。 | 初次 1，重启新增 0。 |
| 结果提交前，取消先 | 实际已收到请求。回执事务等待取消持有的 Run 围栏。取消提交后记录迟到回执且 Invocation 为 cancelled，无有效结果和下游检查点。 | 初次 1，重启新增 0。 |
| 结果提交前，结果先 | 结果事务持 Run 共享锁，取消等待。结果先提交保留原成功回执，取消随后使该尝试不再能释放后继。 | 初次 1，重启新增 0。 |
| 结果提交之后，消费者重新验证 | 原结果均已成功提交。当前授权下恢复并消费一个检查点；撤权后保持原成功结果供审计，后继阻断。旧绑定、错误 Schema 和错误消息关联继续由 Track-C02 工程回归覆盖。 | 每案初次 1，恢复和复读各 0。 |

[四种接纳提交顺序与 PostgreSQL 阻塞轨迹](verification/track-c021/transaction-orders.json) · [结果竞争、实际回执和重启轨迹](verification/track-c021/lifecycle-01.json) · [前版工程回归](verification/track-c021/c02-regression.json)

## LIM-22 服务端与权限

实库验证了等待确认、确认后待激活、已 accepted／running、unknown、正式结果及 unavailable。无响应的已接纳调用按原状态返回。首次接纳可省略原快照 ID；显式换为另一 ID 返回 409。同一键省略或填原 ID 对应同一 Invocation。

| 主体或变化 | 公共状态 | 私有固定绑定 | 私有 Invocation 与激活 |
| --- | --- | --- | --- |
| 原发起人且原成员代次有效 | 200 | 200，重启后同一固定成员与摘要 | 既有独立授权与参与条件成立时允许。 |
| 同项目的其他成员，包括 owner | 200，原公开 Artifact 权限保留 | 404 | 既有私有访问规则继续生效。 |
| 无该项目访问权限 | 403 | 403 | 无项目权限。 |
| 当前发起人只失去独立模型 grant | 200 | 仍为 200，已有调用状态改为访问失效 | 私有调用 404，新激活 403。同一 grant 重新发放不复活旧调用授权。 |
| 原发起人角色变化、移除或重新加入 | 角色允许时仍读公共状态。移除后 403 | 已改变代次的旧绑定 404；成员移除时 403；重新加入后新代次可建立并读新绑定 | 旧输入、旧私有调用及旧权限仍遵循各自代次约束。 |
| 固定登记损坏 | 权威公共状态继续独立 | 409，只有错误代码及安全原因 | 拒绝提供替代输入。 |

成功和 401／403／404／409 等 HTTP 错误均实测 `Cache-Control: no-store`。复读范围包含各槽成员的顺序、类型、版本、半开区间、摘要和原登记的表示。移开原 Blob 或损坏真实原件时，登记元数据仍按 `not_rechecked` 返回，显式激活经过原件检查被拒绝，新增派发为 0。复读、重启和各阶段重复读取对业务行数、revision、审计、执行、Invocation、派发的增量为 0。

公开 Run、Step、Checkpoint、分页列表和两条项目事件路由均做泄露核查。项目事件保留游标和公共 Run 标识，将私有快照和 v4 Core-B 调用／会话标识掩码为 0。可追溯的原始对象身份保留在内部审计。 [服务端六阶段及隐私实测](verification/track-c021/fixed-04.json)

## AUD-004 与三类恢复分别结论

| 要求 | 本线结果 |
| --- | --- |
| TC021-R01 | 同步纯步骤的实库原子性、回滚和重新启动通过。两项旧跨事务条件在当前运行模式不适用，原条款留待需求成立时实施。 |
| TC021-R02 | 真实接纳竞争、派发前围栏、派发后 unknown、结果提交两序及投递后授权全部取得独立新证据。 |
| TC021-R03 | 同步纯步骤使用当前事务的检查点；异步 Invocation 使用派发记录和当前有效关联；既有 WorkUnit 的领取、过期重领、陈旧 attempt 与服务和数据库重启由独立短回归验证。 |
| LIM22-R01 | 六阶段服务端实测。无接纳和已有 accepted/running 由实际持久化记录区分。 |
| LIM22-R02 | 权限矩阵、成员代次、独立 grant、旧私有调用及公开旁路实测通过。B11 负责同一联合版本的 Gateway 和浏览器异步竞争。 |
| LIM22-R03 | 只读元数据报告未重新检查原件；实际分析显式激活仍校验源字节、固定身份、权限及计量。 |
| B11-R01–R04 | B11 保持组件事实分级，负责 Gateway、异步权限竞争、公共投影联合验收及限制登记。 |

## 重跑与记录

```sh
go vet ./...
go test -race -count=1 ./...
python3 integration/acceptance.py
python3 integration/track_c021_atomic.py --out atomic.json
python3 integration/track_c021_transactions.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" --out transaction-orders.json
python3 integration/track_c021_lifecycle.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" --out lifecycle.json
python3 integration/track_c021_fixed_inputs.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" --out fixed-inputs.json
python3 integration/track_c02.py --phase engineering --server "$LLAMA_SERVER" --model "$QWEN_GGUF" --out c02-regression.json
```

本轮 Go 静态和竞态检查通过。启动脚本使用 WSL Ubuntu 的既有 Go 与 PostgreSQL 环境，模型文件只供复用原 tokenizer，所有生成回执均为确定性测试。未重复既有真实模型样例，外部及付费调用 0。首轮私有读测试的 Artifact 测试 URI 是错误的，修正后用原有版本 range API 验证公开资料仍可读。事务夹具的早期试运行修正尚未调用过的序列起点及观察的阻塞语句，早期输出已由试运行工具覆盖，归档为最终通过记录。[证据摘要清单](verification/track-c021/SHA256SUMS)

[本轮 C01、C02、C04 差距复核](TRACK_C021_PUBLIC_GAPS.md) · [原阶段验收和冻结统计](VERIFICATION-TRACK-C02.md)

LIM-22 的服务端证据进入联合验收。关闭决议由独立监察作出。C01–C09、Core-C、Core-D 状态、独立专业签收和延期长稳继续按历史记录。
