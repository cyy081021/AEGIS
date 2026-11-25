# v0.6 Preview 需求追踪

| 需求 | 对应实现与设计 | 验证入口 |
|---|---|---|
| 1 分支、基线和历史 | 基线 51a0142 → ff6c503，前端单独分支 | 验收报告列工程提交、历史记录差异与未签收项目 |
| 2 前端基础 | React、TypeScript、Vite、同源网关、共享读取与分页、中文桌面及小窗布局 | [运行与设计约定](../frontend/README.md)、[客户端测试](../frontend/src/core.test.ts)、[网关测试](../frontend/gateway.test.mjs) |
| 3 公共平台 17 页 | 每页映射真实接口或离线测量归档 | [覆盖矩阵](WORKBENCH_API.md)、[浏览器用例](../frontend/e2e/browser.mjs) |
| 4 双图与证据 | 按图类型、版本和项目读取，证据集合、具名复核及目标验收 | 实库来源与两类有向边、独立复核、目标验收、分页测量 |
| 5 会话与上下文 | 固定预设、模型与工具状态、来源披露、历史配置和草稿报告 | 实库内置档案会话、固定来源、草稿下载、与 Job / Finding 状态独立 |
| 6 工作流与未来领域 | 后端正式预设与描述项，前端规划条目 | 浏览器检查四个预设入口，未实现条目无启动动作 |
| 7 实时与授权 | 回环网关、项目隔离、会话 cookie、事件游标、缓存移除 | 真实身份、刷新、撤权、跨项目拒绝、断线恢复及网关单测 |
| 8 Core Completion | [目标](ARCHITECTURE_TARGET.md)、[当前](ARCHITECTURE_CURRENT.md)、[差距](ARCHITECTURE_GAP_ANALYSIS.md)、[补全计划](CORE_COMPLETION_PLAN.md)、本表、[技术债](TECHNICAL_DEBT.md) | C01–C09 保持开放，人工专业签收独立记录 |
| 9 工程验证 | [浏览器与数据库夹具](../integration/workbench_browser_v06.py)、[公共查询基准](../integration/public_query_benchmark_v06.py)、历版短回归 | 使用实际提交的输出，验收状态以[本版报告](VERIFICATION-v0.6-PREVIEW.md)为准 |
| 10 交付及双线准入 | 启动说明、截图、原始日志、版本路线图和本地提交 | [路线图](ROADMAP.md)，正式发布与前端工程准入分别决定 |
