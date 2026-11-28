# A09.1 与 B07 联合工作台验收

联合代码 `885a340c9f332197bb0cfa4ee1604eb60e2ed8cc` 以 A09.1 验收 `bca8c6faffe79e5d2349097aaa965a4a77801be9` 和 B07 交接 `989c1274dcc1954d8e3a1cb037b459ef06c400fe` 为父提交。B07 验收为 `11003e44866c012d9a26415692dd6c5dbb000f21`。两个来源分支继续独立保留。[A09.1 独立验收](VERIFICATION-CONTEXT-A09.1.md) · [B07 独立验收](VERIFICATION-B07.md)

B07 的后续属性文件调整消除了原试合并中的证据换行规则冲突。联合提交仅手动处理 `frontend/src/DocumentConversation.tsx` 的内容冲突。保留同一个私有 Manifest 读取、B07 装配就绪度，以及 A09.1 渐进模式所需的目录和结果契约校验。工作台续用会话读取的附加反馈元数据、`confirm_read`、Invocation 和容量契约。

```sh
cd frontend
npm run typecheck
npm run lint
npm test
npm run build
cd ..
go vet ./...
go test -race -count=1 ./internal/coreb ./internal/contextmanager ./internal/server ./internal/agentcap
python3 integration/browser_progressive_a091.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" \
  --windows-browser --out /tmp/a091-b07-progressive
python3 integration/browser_b07.py --windows-browser --out /tmp/a091-b07-component
```

| 复验 | 结果 |
| --- | --- |
| 前端构建 | 类型检查、Lint、14 项 Vitest、2 项 Gateway 测试和生产构建通过。 |
| Go 检查 | `go vet ./...` 通过，Core-B、Context Manager、HTTP 服务和能力包竞态测试通过。 |
| A09.1 渐进读取 | Windows Chrome 连续两次既有 `confirm_read` 审批。取消、幂等、旧修订、过期、撤权、容量以及 Go 服务同端口重启均通过。实际浏览器提交、有效输入、确定性接收端和账本保存在原始证据。 |
| B07 工作台 | Windows Chrome 验证项目能力版本状态、历史签名 Skill、不可运行但仍可重建的固定 Manifest，以及查看者只有读权限。 |

联合启动使用两个独立的当前 schema 10 测试库。历史迁移、配对恢复及旧写进程测试以双方已封存的证据为准。A09.1 联合复跑共 15 次确定性接收，真实模型生成数为零。当前 Context 基础工程在该联合代码上冻结，C04 质量结论和正式准入保持各自状态。[A09.1 联合记录](verification/context-progressive-a091/joint/browser-progressive-a091.json) · [A09.1 浏览器日志](verification/context-progressive-a091/joint/progressive.log) · [B07 浏览器日志](verification/context-progressive-a091/joint/components.log) · [校验清单](verification/context-progressive-a091/joint/SHA256SUMS)
