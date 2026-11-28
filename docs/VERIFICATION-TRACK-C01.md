# Track-C01 工程验收

## 联合基线与提交

- 共同验收 `3587a127e2bacee2d6f376bf21ed6ef6f1449ae6`，联合代码 `885a340c9f332197bb0cfa4ee1604eb60e2ed8cc`。共同验收包含 B07 `989c1274dcc1954d8e3a1cb037b459ef06c400fe` 与 A09 `2330770de060a4c2f13ac6d530e1dba2c3676471`。
- Track-C01 独立工作树 `outputs/AEGIS-Track-C01`，分支 `dev/track-c01-workflow-runtime`。工程提交 `26b02a4ea561d77c51e1386bbc6915c3e7b3e16a`，追加原始请求与撤权试验的测试提交 `b7b924a505a559d4b82fc803665e87cd5f3213be`。
- B08 核查提交 `220f46d566576cb99e02dca9ad4841d4061c1af7`。双方从同一 v10 基线独立推进。试合并无冲突，B08 当时的已提交范围没有基础迁移文件。试合并树的 Workflow、Core-B、Capability 和 HTTP 四包测试通过。共用入口及迁移顺序见交接契约。B08 工作树中正在改动的文件由原线继续维护。[B08 试合并](verification/track-c01/b08-trial.txt) · [编译与测试](verification/track-c01/b08-trial.log) · [接口归属](core/TRACK_C01_WORKFLOW_RUNTIME.md)

## 流程与证据

| 对象和场景 | 实际验证结果 |
| --- | --- |
| 单输入、混合输入和历史兼容 | 同一个 v3 定义接纳一个文档的快照以及包含文档、合成 Artifact 的混合快照。受损 Blob 被拒绝。真实 v10 服务写入的 v1 Workflow 历史和旧 Manifest 在 v11 原样读回，旧 R.1 Artifact 清单入口继续保留。 |
| 并发准入 | 16 次同键启动只创建一个 Run，同键换快照返回 409。16 次同键提交草稿只创建一个 Invocation，接收端观察到一次正文发送。变更草稿键后，同一 run 再申请返回 409。 |
| 事务失败与重启 | 分别对 run.start、workflow.checkpoint、workflow.draft.link 注入审计失败。启动失败没有快照关联。检查点失败保留未提交状态，过期尝试经服务重启以新 attempt 提交唯一检查点。草稿链接失败没有 Invocation 或出站请求。 |
| 具名门禁与权限 | 测试账号执行确认、退回、恢复和取消。viewer 决定、跨项目 Evidence、替换快照及迟到门禁被拒。发起人成员角色变化后，等候门禁的 run 被阻断，重新授权不恢复旧私有入口。 |
| 独立调用和实际送达 | 正常文档和合成清单都出现在接收端对应请求正文中，请求摘要一致。会话记录了 user 与 assistant 消息。用户选择的既有 Evidence 以独立引用关联。实库中的 Execution、Finding 和目标 Acceptance 数量保持为零。 |
| 调用故障与恢复 | 事务已提交且从未发送的 accepted 重启后只派发一次。无效结果与服务商错误分别进入 `invalid_output`、`provider_error`。已经发出的调用在停止或进程终止之后保留 `unknown`，没有重派或迟到草稿。运行中撤销模型 grant 得到 `revoked`，没有助手草稿。 |
| 迁移和配对恢复 | 用共同验收提交的真实 v10 二进制登记历史数据。拒绝在线升级，向后置关联 DDL 注入失败后版本和表一起回滚。成功升级到 v11 后，旧程序拒绝启动。独立恢复配对的数据库与一个文件 Blob，复核检查点、关联和两条 unknown，附加发送为零。 |

两次初始测试修正了夹具问题。新 Workflow 入口的快照 ID 须沿用十进制字符串，另一次碰到测试脚本复用同键但更换输入的 409。实际最终运行、原始确定性请求正文、会话消息、回执、恢复配对摘要与失败日志分别归档。[最终运行证据](verification/track-c01/runs.json)

## 命令与结果

测试使用 WSL2 Ubuntu、Go 1.26.8、PostgreSQL 18.6。Track-C01、B07 和 A09 回归各建独立临时 PostgreSQL 数据库和 Blob 目录。

```sh
go vet ./...
go test -race -count=1 ./...
sh integration/verify_v041.sh
python3 integration/track_c01.py --baseline "$JOINT_V10_BINARY" --out runs.json
python3 integration/component_trust_b07.py --baseline "$V9_BINARY" --target-schema 11 --out b07.json
python3 integration/context_progressive_a09.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" --out a09.json
```

- 短回归通过，覆盖旧 HTTP、授权、生命周期、历史库升级和本地容器隔离。[短回归原始日志](verification/track-c01/short.log)
- B07 的 v9→v11 回归通过组件装配、能力治理、签名 Skill 和独立配对恢复。A09 的确认式读取通过 **2 次实测读取和 20 项拒绝**。[B07 记录](verification/track-c01/b07.json) · [A09 记录](verification/track-c01/a09.json)
- Track-C01 最终试验的接收端为本机确定性 TLS 夹具，共观察 7 次发送。真实外部模型生成与独立自然人签收均为 0。此轮新增入口通过 HTTP 实库验证。没有新加前端，未重跑浏览器自动化。

## 余项与下一阶段优先级

| 判据 | 本次工程边界与后续依赖 |
| --- | --- |
| C01 / WF-01 | v3 覆盖固定输入、一步检查点和具名确认。后续优先冻结普通资料任务的可复用多步接缝与人工决定。多种 WorkUnit 组合、分支与负载测试仍开放。 |
| C02 / RT-01 | 当前关联一次既有首轮调用，Workflow 和 Invocation 分别保留终态。后续与 B 线固定 Provider、Policy 与 Manifest 兼容面，明确多轮关联和恢复边界，分别验证真实模型判断。 |
| C04 / CX-01 | 使用冻结 Context 快照和当前输入账本。若日后发现装配缺陷，以可复现样例交 A 线专项维护。动态选材质量、通用预算和长期可靠性沿原验收追踪。 |

建议先以 B08 最终提交重做本地共同编译和配对迁移回归，再推进下一条普通资料任务。Track-C01 属于工程验收。Core-C 综合质量维持未通过，Core-D 正式准入维持暂缓，专业签收及延期长稳继续独立追踪。
