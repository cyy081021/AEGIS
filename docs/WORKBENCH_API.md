# 研究工作台页面与接口矩阵

前端使用相对 /v1 的路径。P 表示 /projects/{project}，S 表示 P/agent-sessions/{session}。列表的 next_after 为排他游标。所有项目读写在后端再次授权。

| 页面 | 实际数据与操作 | 关键边界 |
|---|---|---|
| Dashboard | /projects，P/materials、jobs、agent-sessions、findings、events | 四项数值来自项目查询，超过所读上限显示加号；活动趋势仅统计最近 100 条审计 |
| Project Workspace | GET/POST /projects | 仅显示成员身份可见项目和该项目角色；允许已认证身份建立项目 |
| Asset Graph | P/graphs/asset/nodes、节点版本及 edges | 组件和文档关系。逐页读取，图和关系表只显示本页中引用所选版本的边。支持逐版本导航 |
| Exploration Graph | P/graphs/exploration/nodes、节点版本及 edges | 目标、观察、假设、结论；记录关系与来源 |
| Material / Artifact Center | P/materials、P/artifacts、artifact-streams、版本追加与固定版本 content | 材料正文按需读。文件流上传、版本追加和原件下载使用真实后端。每个版本可追溯到材料、长度和原字节摘要 |
| Finding / Evidence Center | P/findings、evidence、evidence-links、图节点与 evidence-sets | 绑定证据与观察，区分候选判断和独立复核 |
| Review Center | P/findings/{id} 的 reviews、evidence-sets、acceptances | owner 显式填写独立复核及验收理由；历史记录和当前有效性分别展示 |
| Task Center | P/jobs 与单项、状态操作 | 按材料建立工作单元，状态变更校验当前 revision |
| Agent Console | P/agent-sessions、S、S/context、S/report、项目授权及版本化配置 | 选择工作单元、材料或制品后调用内置档案流程；报告按真实来源导出 |
| Prompt Studio | P/agent-configs 及历史版本、history、diff；/agent-config-contract | 区分实际控制字段、提示词元数据与记录字段 |
| Context Inspector | S/context、P/materials 与制品版本 | 区分准备的来源、实际调用记录、预算省略以及仅有元数据的来源 |
| Capability Center | P/agent-capabilities、health、agent-capability-grants | 将来源/完整性、健康和授权作为不同字段 |
| Execution Center | P/executions、单项、P/execution-environment | 本机文件校验独立于模型会话。个人执行授权由后端在提交时检查，现有 API 不提供该授权的预读 |
| Workflow Catalog | /workflow-catalog 与版本化描述；前端规划条目 | 已实现预设可进入会话配置；规划条目没有执行入口 |
| Event Timeline | P/events/head、P/events，按 action 筛选 | 初始水位、按项目/身份续读、去重、断线退避、撤权清理 |
| Benchmark Center | 构建时读取本地公共查询基准归档 | 按并发与轮次展示真实分位数；页面打开不会发起压测 |
| System Center | /identity、/system/status、/feature-status | 显示后端版本 0.4.1、schema、功能状态和长期验收边界 |

浏览器登录、注销通过本机网关 /workbench/session，服务端以当前身份代理请求。查询基准及展示位置均在 [Benchmark 原始数据](verification/v0.6-preview/public-query-benchmark.json) 中有对应字段。来源与状态完整定义沿用 [v0.4.1 公共接口](FRONTEND_API-v0.4.1.md)。

## Core-C.0 工作台联动

Context Inspector 可从显示的已选入材料中手动勾选摘录、固定来源并进入 Agent Console。Agent Console 支持每轮选择全文或已固定摘录，历史调用可查看快照摘要、实际准备的消息及派发证据。撤销授权、切换项目及私有读取继续由服务端复核。[请求和证据字段](core/CORE_C0_FIXED_CONTEXT.md)
