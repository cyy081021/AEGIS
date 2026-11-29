# 研究运行工作台 · B 线候选验证

## 共同候选基线与实际接线

- 开发基线 70b9d54cf5743884e4dbe602d9355a05ac8b4332，直接承接 71da7587310d8f8910c1ea9e9c3f3636ae9615aa。B12 的 Quartz 验收提交在独立历史中保留。工作树分支为 dev/b-research-workbench。
- 新增项目级工作台页 #/research-workbench。现有 Gateway 会话、同源和服务端项目权限仍是读写边界。页面复用现有 API、数据库和执行器。
- 工作台显示既有固定运行的目标及 Manifest 版本、预算、服务状态、模型状态、提议、判断条件、引用和未验证事项。执行动作可定位到现有收据及观察。
- 制品预览保留版本、起止字节、原始或转换表示、原件与片段摘要。空正文与不能完整解码的字节范围有各自的状态提示。可下载原件或通过现有独立授权发起固定摘要校验。
- 可按明确选择的 Finding 进入现有证据和独立复核页面。说明及引用继续来自权威对象。关联到同一浏览器页面的对象没有新增持久化关系。

## 实际验收

| 项目 | 结果 |
| --- | --- |
| 前端生产构建及 Lint | 通过 |
| Vitest | 19/19 |
| Gateway Node 测试 | 3/3 |
| 真实浏览器及 API | 隔离 PostgreSQL、Go 服务及 Chrome 通过。固定版普通文档读取、有真实输出的本机执行、空 stderr、执行观察、候选复核跳转、非成员读取拒绝、390 px 无横向溢出。 |
| 固定程序与证据 | 最终工程验证运行实际执行一次原有 b-counter。输入 red/blue/blue 固定到版本。stdout 解析为 blue=2、red=1，stderr 为空，退出码 0。原始输出摘要与收据核对一致，并记录固定范围 Observation 与候选证据集合。 |
| 模型与部署 | 工程验证使用手工固定程序任务。最终隔离运行检查模型 Invocation 为 0。无外部目标、付费调用、数据库迁移改动或生产变更。 |

初次前端构建发现旧档案组件的参数解构遗漏，已修正。首轮浏览器进入复核时，测试断言误用了导航名，已改为复核页实际标题，保留首轮日志。前端最终回归在 WSL 原生文件系统构建，减少挂载目录中依赖遍历时间。

[前端最终日志](../../../work/research-workbench-b/frontend-final.log) · [首次浏览器断言日志](../../../work/research-workbench-b/run-03.log) · [最终浏览器日志](../../../work/research-workbench-b/run-06.log) · [本机固定程序实际收据及观察](../../../work/research-workbench-b/run-06/fixed-counter-receipt.json) · [桌面](../../../work/research-workbench-b/run-06/research-workbench-desktop.png) · [移动](../../../work/research-workbench-b/run-06/research-workbench-mobile.png)

验收入口为 integration/workbench_research_b.py，复用隔离数据库、既有 b-counter 注册和测试夹具，支持 --windows-browser。前端脚本位于 frontend/e2e/research-workbench.mjs。

## 联合验收尚未覆盖

通用任务创建和组合启动、跨轮的权威新观察投影及自动关联到候选结论仍没有本次联合验收结论。此次通过的两条场景覆盖普通文档的固定读取和本机程序证据复核。模型自主选择并执行访问控制漏洞复现未实施。新 HTTP 实验能力和通用 Registry/Manifest 装配不计入当前交付。真实模型质量、取消及未知状态的本轮联合定向验收、独立专业签收均未计为通过。

受测用途、已保留的既有限制和后续责任记录在 [公共限制登记](core/PUBLIC_LIMITS_REGISTER.md)。Core-C、Core-D、LIM-18、Quartz 及原历史成绩按既有判定记录。
