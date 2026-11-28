# AEGIS A07 跨会话资料复用工程验收

A07 以 A06 验收提交 `6f37e778125d89a21f6dcfe049415bb172b7254d` 为基线，工程提交为 `fc48cfa6a634f3e22d304e176277358a88467d86`，分支为 `dev/context-history-reuse-a07`。

在真实 Go 服务、隔离 PostgreSQL 与外置 Blob 中，使用合成库存文档和确定性接收端测量。`history-source-selection@1` 复用 C.2 授权，选入的正文和固定出处进入新会话的有效消息。旧 C.2 整份摘要导入和 A06 只读交接仍可用。新增选择按需派发，没有数据库迁移。[接口契约](core/CONTEXT_HISTORY_REUSE_A07.md)

## 实际引用与消息

| 来源 | 新引用 | 实际交付 |
| --- | --- | --- |
| 当前快照材料 v1 | #1 | 字节 `[0,47)`，由目标会话原有快照提供 |
| Invocation 1 的历史 #1，制品 2 v1 | #2 | 字节 `[17,49)`，UTF-8 子范围，`exact_range` |
| Invocation 2 的历史 #1，制品 2 v2 | #3 | 字节 `[0,85)`，`full_text` |
| Invocation 1 的历史 #2 | 无新编号 | `reference_only`，保留定位且不提供正文 |

逐项核对了原件与片段摘要、历史 Invocation、历史引用、源快照、版本和实际发送区间。Provider 接收的有效消息与 Invocation 账本完全一致，独立复算输入摘要、HTTP 请求摘要及 Token 数。目标会话保留自己的 Manifest 目标。源会话旧目标、未复核草稿、unknown 内容及未选中的保留片段均没有进入该次选择请求。后续未重选的轮次没有再次装配 A07 正文，已有授权依赖持续生效。新会话判断和历史模型草稿仍按原有角色保存。[原始请求、账本和逐项数据](verification/context-history-a07/e2e.json)

## 授权和恢复

22 项 HTTP 负例通过，包括跨项目、其他所有者或目标、版本或摘要错误、缺少边界、范围越界、拆开 UTF-8、显式 null 和空选择、unknown 或不存在的引用，以及授权撤销、传递依赖失效和成员代次变化。原件缺失和损坏分别得到 409 `history_source_original_missing` 与 409 `history_source_integrity`，无正文和 Provider 调用。还原正确字节后，所选来源恢复可用。

另用真实 PostgreSQL 所有者锁把已接纳的 Invocation 保留在派发前，停服后暂移原件。重启后，同一 Invocation 的派发前校验将其记为 `input_rejected / input_changed`，接收端新增请求数为 0。在已派发的另一例中撤权，迟到结果由原有机制丢弃，终态为 `revoked`。

## 容量和回归

| 场景 | 实际输入 Token | 可用输入 Token | 派发结果 |
| --- | ---: | ---: | --- |
| A07 双版本选择 | 2,306 | 3,332 | 通过，余量 1,026 |
| A07 扩大用户输入 | 6,472 | 3,332 | `input_rejected / budget_exceeded`，0 次派发 |

确定性接收端共记录 14 次产品请求，包括历史和授权准备。真实模型生成 0 次。A07 夹具没有执行工具。计量使用固定 Qwen GGUF 的本地精确 Tokenizer，窗口 4,096，预留输出 700、额外余量 64。A06 另用原受控实验和 16K 部署复跑，非空 52 字节和真实空 stderr 仍通过。[A06 回归原始记录](verification/context-history-a07/a06-regression.json)

```sh
go vet ./...
go test -race -count=1 ./...
sh integration/verify_v041.sh
go test -count=1 -v -run 'TestCompact|TestReadHistory|TestHistory' ./internal/contextmanager ./internal/coreb
python3 -u integration/context_history_a07.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" \
  --out /tmp/a07-e2e.json --context-window 4096
python3 integration/counter_research_b04.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" \
  --out /tmp/a07-a06-regression.json --a06 --compact-context --context-window 16384
```

全部通过。A05 复验保留了封存的 8K 计算路径和精简工作视图。[竞态与静态检查](verification/context-history-a07/go-race.log) · [定向回归](verification/context-history-a07/a05-focused.log) · [历版短回归](verification/context-history-a07/short.log) · [证据校验清单](verification/context-history-a07/SHA256SUMS)

## B05.3 与验收范围

以 B05.3 实际分支提交 `bbf75afb49641b9d03e4ffe015a8120c66d2b3c7` 做本地联合树预检。三个共享文件自动合成，保留 B 线提示词版本、Manifest 固定绑定和人工复核记录，也保留 A06 查询与 A07 选择接口。隔离联合树 `cee2abfebd0f59fcd38f4916048f3327a66f5ff3` 的 Go 服务编译通过。[联合编译日志](verification/context-history-a07/b053-compile.log)

A07 的端到端证据使用 `archive-draft` 合成文档。其他受支持 Profile、生产供应商与联合实库交互尚待专项验收。范围限于同一授权前缀、一次显式选择和只读来源，此次交付为 API。现有 C.2 仍按整个授予前缀做有界重验，按需行为体现在发送正文。含 A07 数据的会话暂不支持混用旧写服务。原始 `unknown`、历史成绩及生产默认继续沿用原记录。
