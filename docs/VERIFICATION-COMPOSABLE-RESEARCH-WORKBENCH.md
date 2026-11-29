# AEGIS 可组合研究工作台共同候选验收

共同候选提供普通固定研究的运行发现、证据消费和人工复核入口。在同一候选代码上验证真实 Go 服务、隔离 PostgreSQL、固定工具原件及 Chromium。当前属于限定工程交付。

## 已受测身份

| 对象 | 提交 |
| --- | --- |
| 开发基线 | `70b9d54cf5743884e4dbe602d9355a05ac8b4332`，直接父提交 `71da7587310d8f8910c1ea9e9c3f3636ae9615aa` |
| Track-C 权威运行读取 | `3eeb4801a670c2fdd1d235030b0f3835f1fdeb40` |
| A 线实际证据投影 | `7e231dd5695fc527786184e1bdb1e01f031df1f9` |
| B 线工作台及最终读接线 | `d2ac6ae796c1e580144a3c123b76ae9818959934`、`7b663bd0ecbe2a1d06e91e78264a7fe7a3e0f1c0` |
| 最终受测应用 | `aa0a0928794095cb81e84e626e862924f58af376`，独立分支 `dev/composable-research-workbench-candidate`，Schema v14 |

共同分支合入 A、Track-C、B 的已提交成果。仅公共限制登记有文本冲突，合并保留双方条目及原编号。后端验证二进制 SHA-256 `2e86f3b52664de268ed1b22f0c057221b6c2329f05578030eae779447f8d1b0d`。二阶段 B 接线只改变前端、Gateway 和验收文件，最终 Go 源码与首个联合候选 `897c235d35c399e7666418595394df3e687d5116` 一致。

## 联合结果

| 路径 | 实际证据 |
| --- | --- |
| 普通资料与固定执行 | Chromium 读取固定普通文档，浏览实际本机计数的输出、空 stderr 和收据，沿固定 Observation 到候选 Finding 与独立复核。非成员拒绝，390 px 移动宽度通过。该浏览器夹具产生一次固定计数执行，Invocation 为 0。 |
| 研究运行及复核草稿 | 实际 API 和 Chromium 从私有运行列表进入已受理的草稿和真实 stdout 引用。引用预览的范围与摘要匹配原件。两次已有固定能力形成实际原件，四个确定性回复包含发现证据不足的路径。浏览器读取额外派发和执行为 0。 |
| 状态及权限 | 同项目非发起编辑者无法发现运行，直读返回 404。只读成员访问列表返回 403。证据不足返回无草稿。会话修订失配返回 409 并清除界面旧草稿。Gateway 回归覆盖在途私有响应遇会话更替的丢弃。Finding 保持 `candidate`。 |
| 短回归 | Go 静态检查和并发短测，前端类型检查、Lint、生产构建均通过。最终前端单元测试 23 项，Gateway 测试 6 项，均通过。 |

当前证据目录在工作区 `work/track-c-composable`。最终受测二进制、两条浏览器流程的原件与截图摘要均可核对。 [最终共同证据](verification/composable-research-workbench/final-joint.json) · [首次共同证据](verification/composable-research-workbench/initial-joint.json)

[Track-C 权威接口](core/TRACK_C_RESEARCH_WORKBENCH.md) · [A 线证据交付](VERIFICATION-COMPOSABLE-RESEARCH-CONTEXT.md) · [B 线界面接线](VERIFICATION-RESEARCH-WORKBENCH-B-READS.md) · [统一限制登记](core/PUBLIC_LIMITS_REGISTER.md)

## 尚未验收

通用任务创建、跨 Profile 的参数化能力组合启动和正式专业签收仍开放。上述两条浏览器工程路径分别证明现有固定资料、执行证据与候选复核的消费，尚未证明两个不同研究任务均能在通用 Runtime 下进行模型驱动编排。自动跨主体访问探测及漏洞复现未实施。未产生真实模型推理或付费请求，确定性结果单独登记。历史 Workflow v4、C01–C09、LIM-18、Core-C／Core-D、延期长稳、正式部署和签名消费按原记录。
