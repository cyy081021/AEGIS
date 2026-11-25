# v0.1.1 模拟任务与恢复

每个任务绑定同项目中的一份不可变材料。默认执行器对 UTF-8 正文字节计算 SHA-256，输出前缀为 `sha256:`。GET 任务返回 state、attempt、revision 和 result。只有 succeeded 存有结果。

| 请求 | 允许的起始状态 | 提交后 |
| --- | --- | --- |
| enqueue | 已登记材料 | queued，attempt=0，revision=0 |
| claim 或后台领取 | queued，或租约已过期的 running | running，attempt 加一，数据库时钟签发 60 秒租约 |
| complete | 持有效 attempt 的 running | succeeded，清空租约并保存摘要 |
| fail 或模拟计算错误 | 持有效 attempt 的 running | failed，清空租约，待编辑者决定是否重试 |
| retry | failed | queued，等待新领取 |
| block | queued、running | blocked，清除租约，等待人工解除 |
| resume | blocked | queued，等待新领取 |
| cancel | queued、running、blocked、failed | cancelled，停止派发 |

每次实际变更都让 revision 加一。block、resume、retry、cancel 的请求体为 `{"revision":n}`，n 来自上一次 GET。修订过期或起始状态不合法返回 409。重放操作员命令时，先 GET 核对已提交状态。succeeded 与 cancelled 为终态。重试失败任务沿用任务 ID，下次领取获得新的 attempt。已迁移任务从 revision=0 起步，保留原 attempt、状态与租约。

complete 和 fail 接收 `{"attempt":n}`。当前成功尝试重放 complete、当前失败尝试重放 fail 均返回 204，只写一次审计。旧 attempt、过期租约、方向相反的终态报告返回 409。取消或阻塞在计算期间生效时，纯计算可自然结束，提交结果会被拒绝。进程退出、上下文取消和数据库错误会留待查询及租约恢复。

## 恢复丢失的响应

提交新任务可附带 `Idempotency-Key`，取 1–128 个可打印非空格 ASCII 字符。同一项目、actor、键和材料的重复请求返回相同 ID 和 201，同键换材料返回 409。没有键时每个 POST 仍会创建新任务。请求键随任务持久化。按项目查询审计可从 workflow.enqueue 的 object_id 找回任务。

## 启用自动派发

启动服务前设置 `AEGIS_WORKERS=4`。允许 0–8 个槽位，默认 0 保留旧客户端的手动领取流程。项目 owner 调用成员接口，以 `{"member":"@aegis.scheduler","role":"editor"}` 单独启用该项目。改为 viewer 后停止该项目的自动领取，进行中的提交也再次核查权限。该内部身份无 HTTP 登录令牌。

后台扫描使 queued 和租约过期的 running 自动进入领取流程，blocked、failed、cancelled、succeeded 都会跳过。单机重启后重启相同配置即可恢复。手动领取可与后台领取并用，冲突时只有一个请求获得本次租约。设定单个服务进程，进程内槽位限制只涵盖后台派发。
