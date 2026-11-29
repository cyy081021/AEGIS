# 当前电脑的 Harness 入口

Windows 安装记录显示 DeepSeek Harness `0.2.2-rc.5`。可在桌面 Harness 中选取下面的独立项目目录，第一条消息取自同仓 `HARNESS-BRIEF.md`。

```text
C:\Users\11279\Documents\Codex\2026-11-25\referenced-chatgpt-conversation-this-is-an\outputs\AEGIS-Harness-Workspace
```

本次还核对了可用的本地命令行入口。使用已安装的 EXE 和现版本 CLI 做 `--profile headless --help`，返回 0，帮助含 `--json`。整个检查没有提交作业或调用模型，也没有验证 Harness 账户认证。

| 对象 | 实际状态 |
| --- | --- |
| 桌面程序 | `D:\新建文件夹 (2)\DeepSeek Harness.exe`，文件存在 |
| 可用 CLI 文件 | `D:\新建文件夹 (2)\resources\app\dsh\node_modules\@deepseek-ai\dsh-desktop-host\lib\cli.js` |
| 旧 Codex 协作桥 | 已配置的路径指向 `resources\app.asar\dsh\…\lib\cli.js`，该文件不存在，桥的自检返回 unavailable。它报告的合并错误也列出 EXE，实际缺件是 CLI 路径 |
| 对接方式 | 用户直接使用 Harness 桌面项目或上面的本机 CLI 即可开始。若另行恢复 Codex 桥协作，应让桥引用本机当前的实际 CLI 入口并复验。全局安装和桥配置保留原值 |

在 PowerShell 中复核本机 CLI 的帮助，无须模型密钥：

```powershell
$installDir = 'D:\新建文件夹 (2)'
$desktopExe = Join-Path $installDir 'DeepSeek Harness.exe'
$entry = Join-Path $installDir 'resources\app\dsh\node_modules\@deepseek-ai\dsh-desktop-host\lib\cli.js'
$env:ELECTRON_RUN_AS_NODE = '1'
$env:DSH_DESKTOP_NODE_EXECUTABLE = $desktopExe
$env:PATH = (Join-Path $installDir 'resources\runtime\bin') + [IO.Path]::PathSeparator + $env:PATH
& $desktopExe $entry --profile headless --help
```

以上变量只用于当前终端的 CLI 进程。若从桌面正常打开应用，使用平时的桌面启动方式。模型服务和凭据由接手环境按实际任务配置。
