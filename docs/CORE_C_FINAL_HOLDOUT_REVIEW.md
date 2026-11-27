# AEGIS Core-C 独立评测与最终质量核查

**Core-C 综合质量未通过，Core-D 正式准入暂缓。** 新留出集上，三种冻结策略的前五宏 Recall 均为 100%，总体及中英文必要来源最终遗漏均超过 10%，无答案题误选也均超过 10%。本轮结束当前局部修复周期，维持生产实现冻结。C01–C09、独立人工签收及延期长稳继续开放。

实测源自 `dev/core-c3-document-feedback`。开始时工作区干净，HEAD 为 `8006e6a290a7047fc52f38e22f9d585bdcfedb4c`。题目、金标、评分规则及录制脚本在 `9fd24d7645ea47c49041bd72e2e168abc4e8c097` 封存后再测量。清单 SHA-256 为 `7793099112212f988123f849a61af5bd25d22c334e011a4d4606f1bd9225aaae`。 [评测协议](core/CORE_C_FINAL_HOLDOUT_PROTOCOL.md) · [封存清单](../integration/fixtures/core_c_final_holdout/SEALED.json)

## 样本与独立性

- 120 个独立文档族各一题，分入 12 个临时项目。中文及英文各 60 题，各有 40 道可答题、20 道资料不足题。共 364 份合成资料，34 道可答题含必要跨语资料，7 道要求报告同一适用范围内的证据冲突，18 道有同版本等价来源。共封存 110 个规范必要来源位置及 125 项所问事实。
- 公开查询范围包括 89 道现行、11 道历史、8 道指定版本及 12 道多版比较。语料含自然改写、时间和适用条件、多来源联答、同范围冲突及相关但缺失所问属性的干扰材料。无答案题与版本比较可重叠。
- 中文与英文题分别编写，作者未执行检索或模型请求。封存核对了 140 个历史族标识、356 条历史问题及 613 个历史正文候选的规范化精确重合，新旧无命中。检索进程只读取公开题目、资料和公开哈希。全文、金标和结果现已归档，后续可用于同题对照与回归。难度、现实资料分布和标注一致性仍待人工复核。 [公开题目](../integration/fixtures/core_c_final_holdout/questions.json) · [资料正文](../integration/fixtures/core_c_final_holdout/documents.json) · [封存金标](../integration/fixtures/core_c_final_holdout/gold.json)

## 自动选材结果

同一批题以 G8、G8 去整题硬门槛和字面资料支持策略各执行一次。在 WSL2、Go 1.26.8、PostgreSQL 18.6 下走真实 v2 HTTP 搜索与固定快照接口，使用本机 MiniLM。360 次搜索和 360 次快照均获得成功回执并通过评分器核验。所观察的来源标识、版本范围、项目隔离、预算和快照字节异常均为 0。范围检查与「选到的资料能否回答问题」分开计量。 [运行环境](verification/core-c-final-holdout/raw/environment.json) · [采集日志](verification/core-c-final-holdout/collection.log)

各组规范候选覆盖都是 110/110，宏 Recall@5 都是 100%，固定五槽口径 Precision@5 都是 110/400（27.50%）。候选覆盖和前五名计量排除了无排名的版本拒绝诊断。以下以来源位置计算遗漏，以问题计算充分性和误选。 [完整指标和区间](verification/core-c-final-holdout/scored/metrics.json)

| 策略 | 规范遗漏总体，95% 项目簇区间 | 英文规范遗漏 | 中文规范遗漏 | 计入等价来源后遗漏 | 全文充分，规范 / 等价 | 无答案误选，95% 项目簇区间 |
| --- | --- | --- | --- | --- | --- | --- |
| G8 | 59/110（53.64%），43.93%–63.06% | 28/57（49.12%） | 31/53（58.49%） | 58/110（52.73%） | 37/80 / 38/80 | 16/40（40.00%），21.62%–58.14% |
| G8 去整题硬门槛 | 24/110（21.82%），15.93%–27.27% | 11/57（19.30%） | 13/53（24.53%） | 21/110（19.09%） | 59/80 / 62/80 | 35/40（87.50%），74.36%–97.62% |
| 字面资料支持 | 65/110（59.09%），51.40%–66.37% | 31/57（54.39%） | 34/53（64.15%） | 64/110（58.18%） | 29/80 / 30/80 | 28/40（70.00%），51.28%–86.67% |

| 策略 | 现行范围遗漏 | 历史范围遗漏 | 指定版遗漏 | 多版比较遗漏 | 跨语言必要来源遗漏 | 搜索 P50 / P95 / P99 |
| --- | --- | --- | --- | --- | --- | --- |
| G8 | 38/77 | 1/7 | 3/6 | 17/20 | 28/41 | 21.74 / 24.17 / 31.04 ms |
| G8 去整题硬门槛 | 18/77 | 0/7 | 2/6 | 4/20 | 11/41 | 21.94 / 23.86 / 25.57 ms |
| 字面资料支持 | 45/77 | 4/7 | 4/6 | 12/20 | 41/41 | 26.32 / 28.91 / 29.98 ms |

耗时来自每组 120 次顺序回环搜索，以最近秩取分位，不含快照写入、索引构建和模型成本。原始回执另保存快照耗时。冻结方案以问题为判案单位，按项目有放回重抽 20,000 次，对比保持同题配对。每种查询语言仅六个项目簇，细分区间有明显不确定性。三组总体遗漏及无答案误选的 95% 项目簇区间下界都超过 10%。 [逐题评定](verification/core-c-final-holdout/scored/per-question.json) · [项目原始回执示例](verification/core-c-final-holdout/raw/pe01.jsonl.gz)

### 失败位置

- G8 的 59 个规范漏选已全部在候选前五。57 个回执为 `insufficient_relevance`，2 个为 `weak_support`。例如英文 `en04` 比较两个版次，所需资料排名 1、2，均在整题门槛阶段被拒选。
- 去掉整题门槛后，遗漏下降 31.82 个百分点（配对 95% 区间 −38.94 至 −25.00），无答案误选上升 47.50 个百分点（31.71 至 63.41）。余下 24 个遗漏均为 `weak_support`。三组没有更改候选策略。
- 字面资料支持组有 65 个 `unsupported_facets` 漏选，覆盖跨语言题的 41 个必要位置。无答案题仍有 28 道选到正文。例如 `en08` 的选集含同项目另一文档族的相关词资料。项目授权一致，业务资料不足。这类误选须与事实断言及正确弃答分开评价。

## 固定完整资料模型协议

T0 已完成 120 份输入的本机编码核对。按封存题面和公开版本范围选取同族全部正文，保留干扰资料，不使用金标或检索输出，不发送工具清单。沿用 `document-judgment@2` 离线语义与 `document-review@1` 生产 Go 验证。对照候选 DeepSeek Flash 采用非思考、temperature 0、JSON Object。Qwen 0.5B 仍用于工程回归。

本地固定 Tokenizer 计得 47,274 输入 Token。计入每题 512 模板预留后合计 108,714，单题最高 1,012，低于冻结的 3,648。输出仍以每题 384、总 46,080 为限，另有 64 安全余量。按上次峰值且无缓存费率，按本地计量加预留及全额输出估算 US$0.0879102，按 437,760 输入的冻结总上限估算 US$0.186624，拟批额度 US$0.22。费率、部署计量和当次调用批准在实际计划执行前重新确认。本轮生成请求 0 次，费用 US$0。新题的合法结构、可交付完整正确、事实及引用支持、合格弃答、无据断言和历史组合质量均尚未获新结果。 [输入预检和逐题摘要](verification/core-c-final-holdout/t0-preflight.json) · [冻结预算及判定](core/CORE_C_FINAL_HOLDOUT_PROTOCOL.md)

## 能力与需求当前状态

| 条目 | 证据及判定 | 待验条件 |
| --- | --- | --- |
| C01 · 工作流 | 普通文档 DAG、Job、具名门禁及恢复已有历史限定工程验收 | 通用步骤及跨工作流恢复 |
| C02 · Runtime | 固定来源多轮、账本、撤权及未知结果已有历史限定工程验收 | 更广持续会话与组合质量 |
| C03 · Factory | 三角色和不可变清单已有历史限定工程验收 | 更广 Profile、部署和依赖组合 |
| C04 · Context | 本轮三组真实检索及快照工程链复验、候选门槛通过，最终必要来源和无答案门槛未通过。固定来源、容量、压缩及明示跨会话授权保留各自历史工程证据 | 最终自动选材及其输入和回答组合质量、跨部署预算和资料治理 |
| C05 · Capability | 登记、校验和独立授权已有历史局部实现 | 依赖冲突、资源、升级及撤销生命周期 |
| C06 · Skills | 受信资料 Skill 有历史版本和完整性证据 | 信任分发、撤销、多版本和运行隔离 |
| C07 · MCP | 本机只读适配接线已有历史工程证据 | 互操作、断线健康及资源回收 |
| C08 · Provider | 保留本机真实部署和旧 Flash 同题证据。本轮 120 份输入完成离线计数 | 新留出实收、供应商实际计量、答题质量和组合验收 |
| C09 · 工作台 | 保留 17 页真实浏览器历史验收和来源、快照、实收检查器证据 | 多浏览器、生产身份、容量、自然人签收及长稳 |

九项均开放。本轮新增自动选材质量结论与 T0 准备证据。历史固定来源、压缩、授权、恢复及契约判断沿用各自验收记录。 [历史能力矩阵及依赖](CORE_C_CLOSURE_REVIEW.md) · [最新需求追踪](REQUIREMENTS_TRACEABILITY.md)

## 复算与准入

```bash
fixtures=integration/fixtures/core_c_final_holdout
report=docs/verification/core-c-final-holdout
public=$(mktemp -d)
cp "$fixtures/documents.json" "$fixtures/questions.json" "$fixtures/PUBLIC_SEAL.json" "$public/"
python3 -u integration/core_c_final_holdout_collect.py --public "$public" --out /tmp/aegis-holdout-run
python3 integration/core_c_final_holdout_score.py --fixtures "$fixtures" --raw "$report/raw" --out /tmp/aegis-holdout-replay
cmp "$report/scored/metrics.json" /tmp/aegis-holdout-replay/metrics.json
cmp "$report/scored/per-question.json" /tmp/aegis-holdout-replay/per-question.json
go vet ./...
go test -count=1 ./...
```

实际启用的工具包括 Go 1.26.8、PostgreSQL 18、本机 MiniLM 权重和执行环境、Python 3。复算直接使用已封存回执，两个结果文件逐字节一致。Go vet 和全包 Go 单元测试通过。浏览器和实库历史迁移故障仍采用原验收证据。 [评分入口](../integration/core_c_final_holdout_score.py) · [离线复算](verification/core-c-final-holdout/replay.log) · [Go 短测](verification/core-c-final-holdout/go-unit.log) · [SHA-256 清单](verification/core-c-final-holdout/SHA256SUMS)

**维持现有实现和研究助手的阶段边界。** 在现有自动选材结果上不能建立 Core-D 正式准入。经另行批准可开展固定完整资料 T0，用它独立估计生成质量。自动选材本身需达到原门槛；历史组合需要同部署配对实测。留出实测后保留本批失败与原分母，当前不立新的局部修补专项。
