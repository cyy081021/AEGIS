# B10 与 Track-C02 联合验收

本轮由 B 线维护正式联合树 `dev/b10-track-c02-joint`。产品定位延续独立、红队导向、AI Agent 驱动、目标驱动与多领域授权安全研究。合成库存、文档和签名资料用于当前验证。

| Git 与数据库 | 依据 |
| --- | --- |
| 双线共同起点 | `01dfe655550bfb564074b6b1d1ced361442a1fe4`，含 v11 正式验收锚点 `17b2e35a5cd096393ecb3c4b0ed74e07a895a794` |
| B10 组件工程／独立验收 | `e2a4c18dbf82ab02dbff768cd2da9c52fe00847b`／`94950a3a0270a1d2da83f457c78a2742add86b3f` |
| Track-C 工程／配对恢复兼容 | `a202fdcb6b0fd3e34ba9267733cf9bb89c21e788`／`b81e6485494d6998767059a0c529c5c2bed24c01` |
| Track-C 独立验收 | `c72c88e4aaa32e79e362c060c13cdb7afed361b8` 的工程、真实模型及监察原始材料合入本地 `af38e720bdefa05bbc0af03e04fc1002715a45d4`。[独立报告](VERIFICATION-TRACK-C02.md) |
| 首次工程合并 | `f8e6ac22c0731f924f8b8c97834820448d0a0101`，双亲为 B10 UI `06e09ea` 和 Track-C 工程提交 |
| 实验与测试代码 | Schema v12 配对兼容合并 `624b52b6ca2ce3a02b1f733de70aee33febe094b` 记录联合后端实测。工作台产品实现为 `f996c01e297656fe893b77cafc36aa4f09edd444`，浏览器及历版短回归最终脚本为 `4f4872fabbcdd76001286d3932ed65fc7d8a75b7` |

## v11→v12 与恢复

用精确 B09 程序写入 v11 历史。包含旧 Workflow、具名确认的 v3、有效检查点、装配 Manifest、签名原件和已落账 Provider 调用。在线迁移被围栏拒绝。向晚期 `workflow_step_results` 注入冲突后，迁移失败，schema 仍为 11，前序 `workflow_typed_inputs` 回滚，旧程序继续读回原历史。修除冲突后，两次迁移成功，v11 程序拒绝以旧写者启动 v12。v3 的模型草稿和固定来源保持可读。迁移兼容采用停写、单写者及独立配对备份。

在迁移后的同一测试库执行两条 v4 流程。真实本地 Qwen 用固定两源生成 12／9 的受校验草稿，后继归档保存当次 attempt、助手消息、两条引用及出处。另一条刻意返回 `unknown`，后继无检查点。独立恢复 v12 数据库及 **5 个 Blob** 后，旧和新的 **2 条 `unknown`** 均保留，v4 有效 attempt 和产物引用逐项读回。重启与恢复均为 **0 次额外发送**。另用同一精确 v11 二进制生成 v2 流程，在 v12 复读已固定成员与原检查点。[迁移、模型回执与恢复原始记录](verification/b10/joint/v11-v12.json) · [历史 v2 复读](verification/b10/joint/legacy-v2.json)

初次 DDL 故障试验观察到 extension 完整性错误，测试原先期望表名，按实际错误及事务状态复核后通过。Track-C 的独立增量为配对工具添加 v12 识别，归档格式与前版保留。[故障初始原始日志](verification/b10/joint/migration-initial.log) · [兼容增量](../ops/blob_backup.py)

## Runtime 与工作台

- **独立工程证据。** 在联合代码分支运行 Track-C 的工程套件，覆盖两条分支、未选步骤、同键幂等、审计原子性、失效版本和来源、无效结构、容量拒绝、重启、取消、撤权和 unknown。分析步骤在运行中使用现有 Manifest、Context、Core-B Invocation 与 Provider，并由后继消费受校验结果。真实本地模型的质量单独以同一普通库存样本的回执及引用核对。[合成故障与实际账本](verification/b10/joint/engineering.json) · [本地真实调用及回执](verification/b10/joint/v11-v12.json)
- **工作台。** v4 浏览器从正式显式 `contract_version` 进入固定槽表单，经具名确认和显式分析，刷新后验证实际选路、跳过、版本化端口、有效 attempt、已消费结果和 Context Inspector。私有结果或快照只由具备访问条件的请求读取。viewer 真实 API 读取合法项目状态为 200，私有 Step Invocation 和变更为 403。[浏览器轨迹](verification/b10/joint/browser-v4.json) · [Workflow v4 截图](verification/b10/joint/workflow-v4.png) · [实际调用检查器](verification/b10/joint/workflow-v4-inspector.png)
- **历史回归。** 现有 v3 保留具名确认、后置 Invocation、刷新及权限行为。17 页工作台、隔离、撤权和事件恢复在联合前端复验。适配五个历史短回归脚本的当前 Schema 断言，与原先 v11 记录分别保存。[历版短回归](verification/b10/joint/short.log) · [完整前端构建与测试](verification/b10/joint/frontend.log) · [v3 复跑](verification/b10/joint/legacy-v3.log) · [17 页复跑](verification/b10/joint/workbench.log)
- **组件与 Context 联合复跑。** 签名资料消费在 schema v12 重验两份原件、14 个负例、审计记录与独立恢复。B07 浏览器的签名版本、组件阻断及授权视图和 A09.1 渐进读取浏览器回归通过。[消费与恢复](verification/b10/joint/signed-use-v12.json) · [B07](verification/b10/joint/b07.log) · [A09.1](verification/b10/joint/context.log)

浏览器测试使用一次确定性本机 Provider 回执和真实 tokenizer。首次测试异步等待未核实归档已提交，最终版轮询真实运行终态和归档回执后刷新。联合迁移中的普通资料样本独立使用真实本地生成。外部付费调用为 0。当前 v4 的私有运行恢复还有一项接口缺口。在首次分析完成前，从深链重开时发起者需要提供原已绑定快照 ID，服务端会核验身份、代次及绑定。完成后的固定来源通过真实结果引用和快照摘要核对。[旧失败记录](verification/b10/joint/browser-initial.log) · [接口责任](core/TRACK_C02_B10_HANDOFF.md)

## AUD-002 与 AUD-003 补充回执

| 项目 | 联合结果与剩余条件 |
| --- | --- |
| AUD-002 I／III／IV | 显式版本和有版本结果引用保持公共契约通用。程序状态、模型结果、人工决定与研究验收分别保存，Context 继续沿既有实物按需联接。当前有限 Profile、部署及保密投影在统一限制登记 |
| AUD-002 II | v4 流程内 Runtime 对同一任务实测。模型回执经结果校验后有有效尝试，后继消费产物，unknown 的恢复无重派。确定性故障工程与真实单样本模型判断有各自记录 |
| AUD-002 V／VI／VII | 留用独立 B10 组件验收，新增限制和当前方案按共同源码更新。统一记录历史、独立工程与联合工程，不改变冻结的完整公共标准 |
| B10-R01–R04 | 按[独立阶段验收](VERIFICATION-B10.md)及五级矩阵接纳证据；生产云互操作、完整技能发行及其他传输继续独立安排 |
| B10-R05 | 旧 v3 与 v4 的项目状态、私有调用、状态变更通过真实 Gateway/API 的角色负例，v4 另有恢复前首次激活的读取缺口 |
| B10-R06 | [C01–C09](B10_PUBLIC_CORE_MATRIX.md) 保留开放。公共契约、兼容扩展、跨浏览器与生产评估分别标明后续责任、条件及证据 |

## 重跑

```sh
sh integration/verify_v041.sh
python3 integration/joint_migration_b10.py --baseline "$aegis_v11" --target-schema 12 \
  --collision workflow_step_results --collision-marker "typed workflow invocation extension is incomplete" \
  --first-relation workflow_typed_inputs --server "$llama_server" --model "$gguf" --out joint-v12.json
python3 integration/track_c02.py --phase engineering --server "$llama_server" --model "$gguf" --out joint-engineering.json
python3 integration/track_c02_legacy_v2.py --baseline "$aegis_v11" --out legacy-v2.json
python3 integration/component_use_b10.py --target-schema 12 --out signed-use-v12.json
(cd frontend && npm run lint && npm test && npm run build)
python3 integration/browser_workflow_b10.py --server "$llama_server" --model "$gguf" --windows-browser --out v4-browser
python3 integration/workbench_browser_v06.py --windows-browser --out joint-workbench
python3 integration/browser_workflow_b09.py --windows-browser --out joint-v3
(cd docs/verification/b10 && sha256sum -c SHA256SUMS)
```

联合工程通过后可把本树交协调侧和独立架构监察复审。Core-C 综合质量仍未通过，Core-D 正式准入仍暂缓。第二种研究任务真实 Runtime 反馈、专业签收及延期长稳继续以各自标准追踪。
