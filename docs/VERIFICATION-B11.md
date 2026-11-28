# B11 联合工程验收与 AUD-004 回执

## 基线与交付

共同开发起点为 `56adcb444a08ad2351430f0f98972a6aea84a65c`，其直接父提交为 `af38e720bdefa05bbc0af03e04fc1002715a45d4`。逐项以 `git merge-base --is-ancestor` 核对 B10 工程 `e2a4c18`、独立验收 `94950a3`、Track-C02 独立验收 `c72c88e`、配对恢复增量 `b81e648` 以及正式 Schema v11 锚点 `17b2e35`。上述对象均实际位于起点历史中。起点的工作树干净，Schema 为 v12。

B11 独立工程接入提交为 `11cfee54857591bbe6d9525156e6f4f95608b8bf`，Gateway 和验收补强为 `33c9ead`。Track-C02.1 权威投影提交为 `05cb3c0e883603f117177ee6cc62cbe7ae4e13ae`，首次合并为 `d7fe701d151eb2695ebc84050071d8edfd14c850`。最终工程基线 `ca63e4a6259eb72845ecab2997ee82ad95c283c3` 已合入 Track-C02.1 独立验收 `eda26279f93669b79c936946d6ff7a8c652c82c9`。相较首次合并，服务端源码保持字节一致。联合工作树分支为 `dev/b11-track-c021-joint`。两线复用 Schema v12，未修改迁移文件。测试使用独立 PostgreSQL、Blob 目录、本机 Gateway 及 Windows Chromium。运行资产及证据均使用自制普通库存和文档。

- B11 负责现有 Workflow 页的权威投影消费、Gateway 响应与缓存、在途安全及浏览器验收。
- Track-C 负责 Run、Step、attempt、Checkpoint 与 Invocation 投影、激活校验和项目事件的公开字段。
- [B11 接缝合同](core/B11_TRACK_C021_HANDOFF.md) · [服务端实际 API](core/WORKFLOW_V4_RECOVERY_API.md) · [公共条款与后续责任](B11_PUBLIC_CORE_MATRIX.md) · [限制登记](core/PUBLIC_LIMITS_REGISTER.md)

## 六类恢复状态

| 状态 | 实测所见 |
| --- | --- |
| 门禁尚未确认 | 发起者从直接 Run 链接恢复两个固定槽，刷新和 Go 服务重启后绑定一致。具名确认仍待，页面无激活入口。 |
| 门禁已确认、尚未接纳 | 由独立 owner 确认。发起者重开后获得显式激活入口，浏览器无需手工提供原快照编号。 |
| 调用已接纳、结果在途 | 确定性接收端扣住已收到的请求。在途页面显示已有调用，工单刷新不重复接纳或发送。 |
| 已有 `unknown` | 第二次明确激活获得 `transport_unknown`，保留实际发送与未知状态。服务重启和浏览器刷新后读取一致，无额外发送。 |
| 已提交结果 | 第一条显式激活取得有效合成回执。后继归档实际使用同一 Invocation 的结果，保留固定快照、尝试、消息序号和两条引用。 |
| 权限失效 | 调用 grant 撤回后，发起者仍可读取原绑定，服务端明确返回 `invocation_access_revoked`，私有调用信息不展示。成员降级、更换代次或本人旧绑定失效时返回 404，非成员请求为 403。 |

浏览器直接比对原 v2 快照与恢复投影的槽、角色、成员序号、来源版本、表示类别、半开字节范围、原件与摘录 SHA-256。页面显示“本次读取未重新校验原件”。既有激活操作继续由服务端进行授权、完整性及容量校验。读取、刷新与恢复窗口内，项目级 Invocation、Provider 请求、Execution、审计条目和运行 revision 的增量均为零。两次明确激活产生两个 Invocation 和两个确定性回执记录，分别为成功和结果未知，零付费云调用。

## 异步权限与间接引用

浏览器拦截一份已由真实 Gateway 取得的 200 响应，在应用切换或获知授权变化后再释放。覆盖项目切换、身份更换、独立调用 grant 撤回、成员代次变化、成员移除并重新授予。五项均无旧状态重显。重新授予从成员代次 3 变为 5，旧绑定仍被拒绝。本轮还检查浏览器应用控制的存储键和固定摘要，持久游标之外无固定输入缓存。历史已合法保存的副本超出应用能够清理的范围。

Gateway 的组件测试在上游已发出响应头、正文尚未返回时轮换会话，确认正文不会交给过期会话。前端单元测试确认已取消的旧 401 不会触发新会话退出。项目查看者可读取公开 Run、Step 和最小 Checkpoint，私有绑定和激活得到 404，私有 Invocation 读取得到 403。两条事件路由实际把固定快照、v4 专属会话及 Invocation 对象 ID 投影为 0，保留公开门禁和可见 Manifest 的事件身份。

初次浏览器运行停在原生 select 的隐藏 option 检查，改为核对实际选值。第二次运行的事件筛选误将公开 Manifest 发布纳入屏蔽断言，已缩小到私有对象并增加公开事件正例。两个原始失败日志分别保存。短回归初次运行遇到 WSL 的 Windows Git 指针解析问题，以本轮显式的 `GIT_DIR` 和 `GIT_WORK_TREE` 重跑，未改历史测试。

## AUD-004 及继承证据

| 条款 | 本轮判定及证据 |
| --- | --- |
| B11-R01 | B10 签名发行与固定原件只读消费按原范围继承，Markdown／JSON 结果 6／7 行，14 项原负例。受信资料进入模型、效果和通用生命周期继续开放。 |
| LIM22-R01 | 六类工作台状态来自实际 Go 接口，具名确认、原绑定恢复、显式激活与后继消费均实测。 |
| LIM22-R02、B11-R02 | 成员、发起者、代次和独立调用 grant 分轴核验。五个浏览器在途竞争、Gateway 会话轮换、旧响应拒绝和合法恢复正例均通过。 |
| LIM22-R03 | 归档的所有浏览器恢复投影带 `not_rechecked`，界面独立表达登记数据和原件校验。完整性损坏负例见 Track-C02.1 权威恢复证据。 |
| B11-R03 | Run、Step、Checkpoint、事件、错误、Gateway 与浏览器状态实测保护。公开项目可访问性保持。 |
| B11-R04 | C01–C09 矩阵继续记录 MF-01、CAP-01、SK-01、MCP-01、MP-01 和 UI-01 的具体剩余证据、责任、启动与验收条件。Provider 原五级口径和原两个合成 HTTPS 结果继续保留。 |
| TC021-R01 至 R03 | Track-C02.1 分别验证纯步骤、异步 Invocation 和 WorkUnit。四种真实 PostgreSQL 接纳竞争、结果提交两序及后继权限有独立证据，可申请补齐 AUD002-RT-09。两个同步纯步骤原跨事务条件当前不适用，未来仍开放。历史 27 项完整、3 项部分不回写。[Track-C02.1 验收](VERIFICATION-TRACK-C02.1.md) |

## 回归与公开限制

- 前端 lint、生产构建、TypeScript 检查、15 项 Vitest 和 3 项 Gateway 测试通过。
- 通用短回归 `integration/verify_v041.sh` 通过，包含 Go vet、竞态、已有授权与迁移验证。
- 旧版 Workflow v1 独立回归、真实 v11 写入的 v2 精确复读、v3 浏览器、现有 17 页与 10,000 节点导航检查通过。后者为既有浏览器回归。
- 所有新增模型响应均来自本机确定性接收端。签名资料真实模型交付、新云组合的生产质量、更多受信协议、完整生产身份与跨浏览器、第二种研究任务的真实反馈继续待验。

在联合工程基线复跑服务端私有输入与浏览器恢复。短回归和历史工作台在本轮相同生产 Go 代码上执行。主要命令如下，环境变量指向本机已有的只读测试程序、模型及 v11 二进制。

```sh
sh integration/verify_v041.sh
python3 integration/core_a_acceptance.py
python3 integration/track_c02_legacy_v2.py --baseline "$AEGIS_V11" --out v2.json
(cd frontend && npm run lint && npm run typecheck && npm test && npm run build)
python3 integration/workbench_browser_v06.py --windows-browser --out workbench
python3 integration/browser_workflow_b09.py --windows-browser --out v3
python3 integration/track_c021_fixed_inputs.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" --out fixed-joint.json
python3 integration/browser_workflow_b11.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" --windows-browser --out final-browser
```

[浏览器逐项证据与计数](verification/b11/browser/recovery-browser.json) · [真实本机请求与确定性回执](verification/b11/browser/provider-receipts.json) · [固定输入 API 联合复测](verification/b11/fixed-joint.json) · [历史短回归](verification/b11/short.log) · [SHA-256 清单](verification/b11/SHA256SUMS)

LIM-22 的工程证据达到提交独立关闭申请的条件。登记状态保持开放，等待监察复核。C01–C09、Core-C、Core-D、人工专业签收和延期的 2／4 小时长稳各自追踪。无提交推送、main 合并、版本发布及长稳启动。
