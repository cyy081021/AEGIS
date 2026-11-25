# 当前架构 · v0.6 Preview

浏览器使用 React 与 TypeScript。Vite 从同一回环地址提供页面与会话入口。登录时网关用用户提交的 AEGIS 令牌向 Go 服务读取 identity，验证成功后在进程内持有令牌，给浏览器一个 HttpOnly、SameSite=Strict 会话 cookie。会话随网关重启失效，最长八小时。网关固定转发至单一本机 Go 源站，丢弃客户端传入的鉴权头。写请求校验来源和工作台请求头。模型凭据、PG 连接串及执行器启动设置由后端管理。

工作台通过 API Client 读取公共 API v1。URL 保存页面、项目及固定记录版本。项目上下文按身份和项目隔离；事件水位按此二者保存到浏览器会话存储。每次项目读取仍由 Go 在数据库事务内授权。切换项目或失去成员资格时，前端卸载原项目页面。网关和开发服务器面向本机单用户操作系统会话；多用户托管、SSO 和公网发布需要新的部署与身份契约。

Go 模块化单体继续使用 PostgreSQL schema 5。WorkUnit 使用持久化队列和租约；档案 Session 运行一次固定材料处理及一次模型调用。Capability Registry 登记本机受信处理器，真实文件校验由独立的 Execution Manager 管理。会话输出是草稿。研究判断来自用户在 Review Center 显式提交的具名复核。历史基准以随构建发布的测量数据展示。

| 入口 | 代码 |
|---|---|
| 回环网关、静态配置 | [gateway.mjs](../frontend/gateway.mjs)、[vite.config.mjs](../frontend/vite.config.mjs) |
| 身份、项目、事件与导航 | [main.tsx](../frontend/src/main.tsx)、[events.ts](../frontend/src/events.ts)、[API Client](../frontend/src/api.ts) |
| 材料、双图、证据和复核 | [研究页面](../frontend/src/research/index.tsx) |
| 会话、配置、能力、执行和目录 | [运行页面](../frontend/src/archive/index.tsx) |
| 可信运行与持久化架构 | [v0.4.1 架构](ARCHITECTURE.md)、[接口覆盖矩阵](WORKBENCH_API.md) |
