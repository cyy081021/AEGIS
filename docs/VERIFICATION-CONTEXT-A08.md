# AEGIS A08 历史资料规模与生命周期验收

正式共同基线为 `ef7640da4115ae537ad2cffeced93314597eae8f`。它同时包含 A07 验收 `9c950fa5cc1e3731f50f626800dffdf3cc43fa37` 和 B05.3 的 `77e96349042cc018664a3e7bb8c1423433071b0d`。A08 工程提交为 `07003efe5131360adbc26c3e661287ffdcbf1fc8`，分支为 `dev/context-history-scale-a08`。

## 资料目录与生命周期

`context-history-catalog@1` 在 C.2 已授权前缀下按原轮和轮内位置分页。固定范围、定位、历史草稿、客观观察和具名复核在目录中保留各自身份。只有可信应用留档中确有未解决条件或 unknown 实验时，目录才提供其历史记录引用。授权之外的 unknown 沿用 A06 显式的状态查询入口。目录保持元数据视图，A06 恢复原件，A07 显式选择后才送入新调用。[契约与限制](core/CONTEXT_HISTORY_LIFECYCLE_A08.md)

真实 Go／PostgreSQL 测试读出 8 项、4 页，目录页未含正文，也未触发模型或工具派发。固定制品 v1 和 v2 保持独立。记录观察归档后改为 `archived`，具名 `confirmed` 复核在 Finding 更新后改为 `superseded`，旧范围、来源、复核人及支持关系仍可追溯。A06 助手草稿恢复映射到底层 `assistant` 角色，实际字节与原摘要相同，公开标签继续使用 `assistant_draft`。两条历史制品范围通过 A07 交付，实际请求摘要和账本一致。[目录与原文原始记录](verification/context-history-a08/catalog.json)

13 项目录负例通过。错误游标和页大小返回 400，跨项目、私有会话所有者不符及旧成员代次返回 404，项目外身份和撤销授权返回 403。原件缺失、同长度内容损坏均返回 500，响应未漏出内容。恢复正确原件后同页读回相同结果。具名复核更新、归档、前缀权限有效性及当前版检查均来自现有权威记录。专门的夹具测试核对未解决条件和 unknown 的元数据边界。

## 对照方法和根因

以 Windows 11 WSL2、Go 1.26、PostgreSQL 18、固定 Qwen GGUF Tokenizer 测试。对同一个 128 KiB 合成原件登记两个版本，两个版本仅用于制造不同固定身份，物理字节相同。两类历史分别重复同一快照及交替引用两个快照。每种覆盖 2、16、48、96、128 轮，均通过真实 Conversation、固定来源、调用和 C.2 摘要 API 建立。每个格保持相同 36 字节选择，先热身一次，再串行量 5 次。未清空系统缓存；P95 为五次样本中的最大值。运行中只用确定性本地接收端，真实模型生成 0 次。

选择时段从 HTTP 追加开始，到接收端记录请求并暂停，含准入和实际派发前 Fence。应答完成轮询在统计窗口之外。A06 单引用和优化后的目录首两条分别计量。临时 Go Overlay 记录授权行、直接及传递依赖、全前缀解析、工作视图、固定原件流式校验、两遍 Blob 扫描和已选轮账本重读，生产构建无探针。阶段记录含子阶段，时间可能重叠。PostgreSQL 使用隔离实库的 `pg_stat_statements` 增量，逻辑页读取量等于读取加命中块乘页大小，单列 PostgreSQL 读取块；SQL 协议传输量没有普遍计量。原始 JSON 保留逐次事件、真实 Token、有效消息字节、HTTP 正文字节和 PostgreSQL 计数。

前缀验证原先只复用最近一个快照。两个快照交替出现时每次切换重开同一原件，每次读取先校验全部原件，再对完整文本流做派生摘要和范围提取。本次保留事务内首批最多八个已通过校验的快照及最近一个。A07 和 A06 直接引用读取改用前缀校验中已经对过摘要、来源与消息尾部的引用，省去同事务内再次拉取所选轮的完整有效账本。每个目录页、准入和派发前的事务都重新验证各自的授权和原件。

## 实测结果

下表均为从追加到接收端的 A07 选择，范围相同。SQL、Blob 次数取对应格的中位数。一次 Blob 调用含校验、交付两遍读取。

| 快照模式 | 历史轮数 | P50 ms，前→后 | P95 ms，前→后 | SQL 调用，前→后 | Blob 调用，前→后 |
| --- | ---: | ---: | ---: | ---: | ---: |
| 重复同一快照 | 2 | 96.4 → 113.3 | 100.6 → 254.2 | 100 → 98 | 2 → 2 |
| 重复同一快照 | 16 | 99.1 → 106.9 | 100.1 → 109.9 | 100 → 98 | 2 → 2 |
| 重复同一快照 | 48 | 105.8 → 110.6 | 107.4 → 111.9 | 100 → 98 | 2 → 2 |
| 重复同一快照 | 96 | 117.1 → 118.9 | 119.9 → 137.1 | 100 → 98 | 2 → 2 |
| 重复同一快照 | 128 | 126.2 → 129.4 | 128.3 → 142.5 | 100 → 98 | 2 → 2 |
| 交替快照 | 2 | 101.8 → 130.4 | 105.7 → 158.6 | 110 → 108 | 4 → 4 |
| 交替快照 | 16 | 164.4 → 115.6 | 166.9 → 161.9 | 250 → 108 | 32 → 4 |
| 交替快照 | 48 | 318.1 → 203.0 | 327.6 → 225.7 | 570 → 108 | 96 → 4 |
| 交替快照 | 96 | 549.3 → 155.2 | 574.5 → 209.3 | 1,050 → 108 | 192 → 4 |
| 交替快照 | 128 | 789.2 → 187.4 | 1,064.0 → 268.0 | 1,370 → 108 | 256 → 4 |

128 轮交替场景中，准入加派发前的授权与全前缀校验合计 **700.58 → 77.05 ms**，其中直接授权行 **1.48 → 2.08 ms**、依赖检查 **4.81 → 5.83 ms**。两遍 Blob 数据量合计 **64 → 1 MiB**，完整性校验遍 **31.44 → 0.62 ms**，交付遍 **29.46 → 0.55 ms**。固定来源解析含 PostgreSQL 查询、流式摘要及片段提取，合计 **410.64 → 11.37 ms**。工作视图生成 **0.98 → 1.62 ms**。以上均为各阶段独立中位数。

同一场景 PostgreSQL 逻辑页访问量 **84.59 → 50.80 MiB**，执行 SQL **46.00 → 31.11 ms**，返回或处理行 **1,359 → 349**。两次运行的热缓存样本中 PostgreSQL 读取页中位数均为 0。单次选择仍校验两遍前缀，前缀累计有效账本大小均为 **1,112,144 字节**。所选轮账本重读从 2 次、4,262 字节降至 0 次。A06 单引用 P50 **365.28 → 44.73 ms**。优化后目录首页两项 **P50 47.12 ms、P95 56.41 ms**。

50 对对应选择的有效输入和完整 HTTP 请求摘要均逐对一致，输入是 **1,028–1,042 Token**、**3,652–3,658 字节**，HTTP 正文 **4,675–4,681 字节**。原件读取减少没有改变交付。短历史、重复同一快照的样本没有显示延迟改善。两批在同一工作站分开运行，存在并行本地负载；延迟数据描述本次实测，SQL 和 Blob 调用阶段事件另存可独立复核。[优化前原始测量](verification/context-history-a08/joint-before.json) · [优化后原始测量](verification/context-history-a08/joint-after.json)

## 回归与范围

验收使用的测试命令：

```sh
go vet ./...
go test -race -count=1 ./...
sh integration/verify_v041.sh
go test -count=1 -v -run 'TestCompact|TestResearchStateDispatch|TestHistory' ./internal/contextmanager ./internal/coreb
python3 integration/context_history_a08.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" \
  --repeats 5 --catalog --out /tmp/a08-after.json
python3 integration/context_history_a08_catalog.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" \
  --out /tmp/a08-catalog.json
python3 integration/context_history_a07.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" \
  --context-window 4096 --out /tmp/a08-a07.json
python3 integration/counter_research_b04.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" \
  --a06 --compact-context --context-window 16384 --out /tmp/a08-a06.json
```

基线在共同提交上用同一采样脚本执行，省略 `--catalog`。A05 精简历史和 8K 封存测试通过。A06 正常计数回归重新验证非空、真实空 stderr 和只读交接。A07 重跑 22 项权限、原件、容量和派发前恢复负例，旧摘要导入通过。只在测量夹具中启动本地 Tokenizer，生产策略与历史成绩沿用原判定。

`go vet ./...`、竞态测试和历版短回归均通过。首次测量夹具因先装统计扩展触发产品的空 schema 检查，改为完成迁移再安装扩展。两次有效测量均用修正后的顺序。[精简与 Fence 回归](verification/context-history-a08/context-tests.log) · [A06](verification/context-history-a08/a06-regression.json) · [A07](verification/context-history-a08/a07-regression.json) · [短回归](verification/context-history-a08/short.log) · [证据校验清单](verification/context-history-a08/SHA256SUMS)

256 条源会话消息是 C.2 连续成功前缀界限，16 项限制当轮固定来源与 Provider 引用契约，单授权约束当前直接授权关系。A08 目录页大小是另一个边界。目录每页继续复验整个前缀，测量未覆盖长稳、生产并发、跨事务缓存或供应商缓存。跨前缀自动资料复用和长期知识自动写入没有进入本次验收。Core-C／Core-D 正式判定及独立人工签收、延期长稳沿用原记录。
