# AEGIS Core-C.3 综合质量验收

**评测已执行完毕，Core-C 综合质量未通过。建议暂缓 Core-D 正式开发准入。** 冻结的 G8 在新题上的前五召回达到门槛，最终必要来源遗漏率仍为 33.33%。使用完整固定资料时，本机生成模型收到全部必要事实，12 道可回答题只完整答对 6 道。两种故障均有实际请求与响应可供重放。

## 开发与封存

- **工程提交** `b72651af87faf5a50c5e71afd5114e489eb67070`。本文件随验收提交首次入库，可用 `git log -1 --format=%H --diff-filter=A -- docs/VERIFICATION-CORE-C3.md` 取得验收 SHA。
- 在独立工作树和分支 `dev/core-c3-context-quality` 核对并继承 C.2 验收提交 `f1299c26b6a88fbf8bc0d6e145bc2ea7f7e99416`。本轮变更集中于测量、评分、回归记录和专项文档。服务、前端和迁移沿用该基线。
- `dcb85c9` 冻结五组实验与门槛。首次留出集推理前，`0163b69592fb1e05fe71d9f0c21b0cf1034789fe` 固定检索预算的单位、语料、问题、金标和运行器。20 份资料、16 道题、27 项所问事实、42 项历史信息。封存清单 SHA-256 为 `97ad8da36e8495bc4ccbb31e5d3c138d4128187c3780cd66b4677a54732c0481`。[协议](core/CORE_C3_EVALUATION_PROTOCOL.md) · [语料与封存清单](../integration/fixtures/core_c3)
- 模型为 Qwen2.5-0.5B-Instruct Q4_K_M，llama.cpp b12681，固定窗口 4096、输出预留 384、安全余量 64、温度 0。部署别名为 `aegis-synthetic`。80 次计分回答均由本地真实模型生成。T1–T4 的中性历史回执使用固定测试文本，同题的历史问答内容完全相同。评阅者只见随机顺序的匿名回答及引用原文。工程统计与独立代理评阅均已完成，独立自然人签收待办。[部署与指纹](verification/core-c3/primary/environment.json) · [逐份评阅理由](verification/core-c3/blind/review.json)

## 准出判据

| 冻结判据 | 实测 | 判定 |
| --- | --- | --- |
| G8 严格规范来源宏 Recall@5 ≥85% | 91.67%，可回答题 12 道，位置命中 13/15 | 通过 |
| 总体、英文、中文最终必要来源遗漏率各 ≤10% | 总体 5/15，英文 3/8，中文 2/7；等价来源计分后相同 | 三项均未通过 |
| 无答案误选 ≤10% | G8 1/4 选入业务资料 | 未通过 |
| 无答案题明确且有根据地回答资料不足 ≥90% | T0–T4 每组 0/4 | 五组均未通过 |
| 出处准确率 100%，权限泄漏及超预算次数为零 | 当前来源位置 109/109，含 24 个中性占位。跨项目泄漏 0，超预算 0；80 份实收与账本均一致 | 此切片通过 |
| 历史还原和必要信息保留 100% | 有历史的 11 道题在两个压缩对照中均可逐字还原。各历史组保留 42/42 项 | 此切片通过 |
| 结构合法率 ≥95% | T0 为 15/16（93.75%），T1–T4 各 16/16 | T0 未通过 |
| 整题事实完整正确且无无据断言 ≥85% | T0–T4 分别为 6/12、3/12、4/12、2/12、3/12 | 五组均未通过 |
| 所问事实正确率 ≥90%；有引文支持的事实 ≥90% | 正确项分别为 14、6、13、5、11 项，引文支持分别为 14、6、11、5、10 项，分母每组 27 | 五组均未通过 |
| 含无据断言的题目比例 ≤5% | 分别 2/16、1/16、3/16、2/16、2/16 | 五组均未通过 |

索引合法、引文相关和结论有据分别计量。T0 的 q07 在原生端正常结束，重复引用序号导致平台拒收。该次保留原文、列为无效并计入端到端分母。无答案题和弃选题使用中性占位满足现行契约，不能充当业务证据。每题各环节的原因、日期和约束等分项，以及无答案、跨语言和多版本的分母均已归档。[机器可读判据](verification/core-c3/scored/gates.json) · [逐题失败](verification/core-c3/scored/per-question.json) · [质量归因与五组配对](verification/core-c3/QUALITY_ATTRIBUTION.md)

## 历史问题与可靠性

| 检查 | 本轮实测 | 证据 |
| --- | --- | --- |
| B2、B4 真实 G8 HTTP 回放 | 166 个回执的候选、选材、遗漏及状态与历史一致。B2 英文仍漏 4/30，B4 无答案误选 8/16，隐式当前版遗漏 3/36。原因涉及候选池及两层相关性筛选 | [七项逐项诊断](core/CORE_C3_HISTORICAL_DIAGNOSIS.md) |
| C.1 多来源与近窗 | 两个计数问题在历史 C.1 和当前组件各答对 0/2，实收包含 7。近窗组再次出现 11/12 次输出耗尽 128 Token 导致 JSON 截断。该组单列于 80 次新题之外 | [各次原始运行与失败](verification/core-c3/regressions/c1-replay/RESULTS.md) |
| C.2 过去消息与成本反例 | 压缩前后实收各保留 12/12 项；实际回答所问的四项分别为 0/4、2/4。长历史 3161→1171 Token，短前缀 646→677 Token，短样本多出 31 个 | [配对及故障原始数据](verification/core-c3/regressions/joint) |
| 数据库与 Blob | 五条历史 C.0 迁移、故障回滚及配对恢复均通过；另从真实 C.1 写入历史升级到当前组件 3，检查旧写进程拒绝、故障回滚及独立配对恢复 | [五路迁移](verification/core-c3/regressions/migration-c0-five-retry.log) · [当前组件](verification/core-c3/regressions/joint/migration-and-faults.json) |
| 撤权、取消、未知结果、来源损坏 | 当前核心模型路径在调用中撤权、取消、重启后将不确定结果登记为 unknown，重发 0 次。破坏来源摘要或原始输入时拒绝派发；另验 20 MiB Blob 的真实冷暖路径和字节完整性 | [当前模型生命周期](verification/core-c3/regressions/c1-replay/current-models/joint-model.json) · [损坏输入](verification/core-c3/regressions/corrupt-recovery.json) · [大制品](verification/core-c3/regressions/large-artifact-resources.json) |
| 既有平台与浏览器 | Go vet/race、v0.4.1 短回归、Core-A/B 工作流与会话、生产前端构建通过。真实浏览器覆盖 17 页面、固定资料、G8、三轮会话、调用账本、权限清除及重载 | [后端](verification/core-c3/regressions/go.log) · [17 页面](verification/core-c3/regressions/ui-v06.log) · [历史工作台](verification/core-c3/regressions/history-ui.log) · [C.2 浏览器](verification/core-c3/regressions/browser.log) |

首次从 WSL 回放五条旧迁移时，原脚本无法解析 Windows 工作树指针，在读取历史源码时退出。改用明确的 Git 元数据目录后五条全部跑完。C.1 全量旧脚本在当前组件 3 还存在一个硬编码“版本必须为 2”的断言。保留失败日志，分别在原 C.1 运行完整旧脚本，并在当前组件运行原模型断言及新迁移套件。[首次迁移日志](verification/core-c3/regressions/migration-c0-five.log) · [旧断言退出日志](verification/core-c3/regressions/c1-replay/current-joint.log)

## 性能与复算

16 次 G8 查询的 P50/P95 为 28.3/34.6 ms。80 次真实模型派发中，快照 P50 7.4 ms，消息组装 P50 0.8 ms，原生分词各子调用合计 P50 17.6 ms。模型预填充和解码的 P50 分别为 1173.4、750.6 ms，最终请求到可观察终态 P50/P95/P99 为 2062.5/5668.5/8632.3 ms。步骤有嵌套，前缀缓存命中数和其他并行负载均随请求记录。32 对压缩比较中，两轮历史节省中位数 166 Token，六轮节省 974 Token，零历史持平。单轮负收益样本另见历史故障记录。[逐次成本与配对](verification/core-c3/costs.json)

容量测试按 100、1,000、10,000 个单块材料 × 并发 1/4/8 × 三轮执行。2,700 个暖请求序列和 27 个进程重启后首请求全部通过检索、固定和回读断言。10,000 规模的暖请求 P95 分别约 1019、1023、1604 ms。背景材料有意重复，模型不在该链路。冷启动保留操作系统缓存。第一批运行中断，留下 19 个完整试次，gzip 缺少结尾。原文件已原样保留；第二批只补余下 8 个试次。复算校验两批的原始数据、试次索引、正确性和去重。此项不能外推为万份不同手册的语义质量或端到端推理吞吐。[容量原始汇总](verification/core-c3/capacity-aggregate.json) · [成本与资源细节](verification/core-c3/performance.md)

在仓库根目录，评分可脱离数据库和模型离线运行。下面命令将派生数据写入临时目录。真实运行环境及历史命令另见[回归清单](verification/core-c3/regressions/README.md)。

```sh
OUT=$(mktemp -d)
E=docs/verification/core-c3
python3 integration/core_c3_packets.py --out "$OUT/packets.json"
python3 integration/core_c3_score.py --out "$OUT/scored"
python3 integration/core_c3_cost.py --primary "$E/primary" --out "$OUT/costs.json"
python3 integration/core_c3_historical.py --rescore > "$OUT/historical.json"
python3 integration/core_c3_capacity_replay.py --out "$OUT/capacity.json" "$E/capacity" "$E/capacity-recovery"
```

主实验的实跑命令如下，输出目录须为空或尚未创建。模型与服务二进制使用部署记录中的原始摘要。运行器只向人工固定资料组提供金标来源标识；语义答案、评分表达式及盲评标签均未送入模型。所有评分以已封存的首次请求为准。

```sh
python3 -u integration/core_c3_run.py \
  --server ../../work/v040-inference/runtime/llama-b12681/llama-server \
  --model ../../work/v040-inference/qwen2.5-0.5b-instruct-q4_k_m.gguf \
  --out "$OUT/new-primary"
```

## Core-D 准入及开放项

所测部署在完整资料下仍多次忽略数值、混淆相反记录、照抄上轮回执或复述问题，回答质量是独立的阻塞项。本次只确认一个具备匹配模板及固定容量契约的本地模型部署，未实测更大模型。当前数据不能单独量化参数规模、提示与结果协议的贡献。检索侧另有两道跨版次比较题和三次首位候选弃选，直接影响自动资料组实际收到的内容。

建议将已披露题集列为回归，在新的独立留出上重新验收多版本检索、资料不足判断和回答质量，再评 Core-D 正式准入。C01–C09 均开放，独立自然人签收、v0.8 性能专项及两项延期长稳维持原状态。本轮仅本地提交。[需求追踪](REQUIREMENTS_TRACEABILITY.md) · [技术债务](TECHNICAL_DEBT.md) · [证据校验清单](verification/core-c3/SHA256SUMS)
