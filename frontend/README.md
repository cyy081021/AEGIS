# 运行 AEGIS 研究工作台 Preview

使用已有的本机 AEGIS v0.4.1 服务（API v1、schema 5）与已登记的项目身份。后台的数据库和身份准备步骤见[仓库 README](../README.md)。前端是独立的 Preview 工程。

## 启动

从仓库根目录打开终端，使用 Node.js 22.13+（本轮使用 Node.js 24）与 npm，执行以下命令。依赖版本固定在 package-lock.json。

```sh
cd frontend
npm ci
npm run dev
```

在浏览器打开终端打印的本机地址，通常是 `http://127.0.0.1:5173`。输入自己的 AEGIS 访问令牌，选择项目或建立新项目。Go 服务默认在 `http://127.0.0.1:8701`。后端使用其他本机端口时，在启动前设置 `AEGIS_API_ORIGIN`。Vite 插件在服务端读取该变量；凭据和模型设置留在后端。

查看生产构建：

```sh
npm run build
npm run preview
```

通常在 `http://127.0.0.1:4173` 打开。开发与预览均使用同源网关；仅用通用静态文件服务器打开 dist 缺少登录和 API 转发。成功登录后浏览器使用 HttpOnly cookie，页面刷新可继续工作，断开连接或网关重启后需要再次登录。按项目查看档案所需的角色、模型/工具独立授权见[档案会话契约](../docs/AGENT_RUNTIME.md)。

## 验证

```sh
npm run typecheck
npm run lint
npm test
npm run build
# 从前端目录运行；Go、PostgreSQL、Python 和 Node 需在 PATH 中
npx playwright install chromium
npm run e2e
```

浏览器验收脚本为自己建立临时数据库、Go 服务、两个初始项目和测试身份。它运行生产构建，输出到 frontend/test-results。WSL 用户已安装 Windows Chrome 及 Windows Node 且互操作已启用时，可使用 `npm run e2e -- --windows-browser`。Linux 服务端使用 PostgreSQL 的 initdb、pg_ctl、psql，可通过 PGBIN 选择安装目录。测试应在普通用户会话中运行。历版短回归及测量命令见[验收记录](../docs/VERIFICATION-v0.6-PREVIEW.md)。

## 界面约定

导航按工作空间、研究档案、运行与配置和系统观测组织。桌面使用侧栏，小窗使用可收起导航。颜色和间距定义于 [style.css](src/style.css)，身份、状态、错误和读写权限同时使用文字。中文页面名与英文技术术语集中在[导航表](src/navigation.ts)，组件文案当前仅提供中文。公共面板、数据读取、游标翻页和状态标签见[共享组件](src/shared.tsx)。[页面与接口矩阵](../docs/WORKBENCH_API.md)
