# Core-C.3 根因矩阵

每条检索记录列出实际版本范围、候选分数、选材及发送结果。完整候选顺序、排除项、原问题、金标字段、字节范围、来源摘要、发送指纹和 28 份被拒收的原文见[机器可读逐题矩阵](per-question.json)。

## 检索最终遗漏的五条来源

| 题 | 必要资料与事实 | 版本请求与排除条件 | 目标资料语义 / 词法 / 融合分 | 候选与实际选集 | 预算与实收 |
| --- | --- | --- | --- | --- | --- |
| q03 | `d02` · 1.3 为 14 mm；2.1 为 9 mm | `edition=空, historical=true`。历史范围，现行版被排除，d03 等价来源同样被排除 | 0.798586 / 0.727273 / 0.827676 | 诊断附录第 4 位（候选池外），候选池 3 条，最高语义 0.846881。选入 d01 | 已用 268 / 2048 码点；T3/T4 1→材料 2 |
| q06 | `d05` · 1.8 版移交日期 2035-08-12，标签 18 张 | `edition=1.8, historical=true`。明确 1.8，版本正确；整题最高语义低于 0.66 | 0.605335 / 0.090909 / 0.608971 | 融合第 1 位，候选池 1 条，最高语义 0.605335。选入 — | 已用 119 / 2048 码点；T3/T4 1→材料 1 |
| q07 | `d06` · 1.8 版 2035-08-12、18 张；2.2 版 2035-08-19、13 张 | `edition=空, historical=true`。历史范围，现行版被排除；d07 镜像同样被排除 | 0.694693 / 0.454545 / 0.712875 | 诊断附录第 4 位（候选池外），候选池 3 条，最高语义 0.706495。选入 d05, d13 | 已用 153 / 2048 码点；T3/T4 1→材料 6, 2→材料 14 |
| q14 | `d18` · 有水渍用灰色、无水渍用白色 | `edition=空, historical=false`。默认现行版，版本正确；整题最高语义低于 0.66 | 0.573000 / 0.291667 / 0.584666 | 融合第 1 位，候选池 17 条，最高语义 0.573000。选入 — | 已用 29 / 2048 码点；T3/T4 1→材料 1 |
| q15 | `d13` · 2.5 版先导出清单、后锁定索引；可公开有样章的页面 | `edition=2.5, historical=true`。明确 2.5，版本正确；整题最高语义低于 0.66 | 0.598906 / 0.058824 / 0.601259 | 融合第 1 位，候选池 1 条，最高语义 0.598906。选入 — | 已用 160 / 2048 码点；T3/T4 1→材料 1 |

材料 1 是实验为非空快照使用的中性占位文本。q03 中材料 2 是 d01，q07 中材料 6 是 d05，材料 14 是无关的 d13。T3/T4 实收源内容与快照对应一致。

## Flash 拒收的 28 份

| 题与组 | 触发条件 | 额外字段 | 返回引用 | 当前材料 ID | 合法序号 | 原始回执 |
| --- | --- | --- | --- | --- | --- | --- |
| q01 / T3 | 额外字段 | details | [1, 2] | 3, 4, 5 | 1–3 | [原始记录](../core-c3-flash/arms/q01-T3.json.gz) |
| q01 / T4 | 额外字段 | answer, contradictions, values | [1, 2] | 3, 4, 5 | 1–3 | [原始记录](../core-c3-flash/arms/q01-T4.json.gz) |
| q02 / T2 | 序号越界 | — | [2] | 2 | 1–1 | [原始记录](../core-c3-flash/arms/q02-T2.json.gz) |
| q02 / T3 | 序号越界 | — | [2] | 2 | 1–1 | [原始记录](../core-c3-flash/arms/q02-T3.json.gz) |
| q02 / T4 | 序号越界 | — | [2] | 2 | 1–1 | [原始记录](../core-c3-flash/arms/q02-T4.json.gz) |
| q03 / T0 | 额外字段 | answer | [1, 2] | 2, 3 | 1–2 | [原始记录](../core-c3-flash/arms/q03-T0.json.gz) |
| q03 / T3 | 序号越界 | — | [2] | 2 | 1–1 | [原始记录](../core-c3-flash/arms/q03-T3.json.gz) |
| q03 / T4 | 序号越界 | — | [2] | 2 | 1–1 | [原始记录](../core-c3-flash/arms/q03-T4.json.gz) |
| q04 / T0 | 额外字段, 空引用 | answer | [] | 1 | 1–1 | [原始记录](../core-c3-flash/arms/q04-T0.json.gz) |
| q05 / T1 | 序号越界 | — | [7] | 7 | 1–1 | [原始记录](../core-c3-flash/arms/q05-T1.json.gz) |
| q06 / T4 | 额外字段, 空引用 | answer | [] | 1 | 1–1 | [原始记录](../core-c3-flash/arms/q06-T4.json.gz) |
| q07 / T0 | 额外字段 | answer | [1, 2] | 6, 7 | 1–2 | [原始记录](../core-c3-flash/arms/q07-T0.json.gz) |
| q08 / T0 | 空引用 | — | [] | 1 | 1–1 | [原始记录](../core-c3-flash/arms/q08-T0.json.gz) |
| q08 / T3 | 额外字段, 空引用 | unanswerable | [] | 1 | 1–1 | [原始记录](../core-c3-flash/arms/q08-T3.json.gz) |
| q08 / T4 | 额外字段, 空引用 | type | [] | 1 | 1–1 | [原始记录](../core-c3-flash/arms/q08-T4.json.gz) |
| q09 / T0 | 额外字段 | contradictions, judgment | [1, 2] | 10, 11 | 1–2 | [原始记录](../core-c3-flash/arms/q09-T0.json.gz) |
| q12 / T0 | 额外字段, 空引用 | unanswerable | [] | 1 | 1–1 | [原始记录](../core-c3-flash/arms/q12-T0.json.gz) |
| q12 / T2 | JSON 解析失败 | — | 未解析 | 1 | 1–1 | [原始记录](../core-c3-flash/arms/q12-T2.json.gz) |
| q12 / T3 | 序号越界 | — | [21] | 21 | 1–1 | [原始记录](../core-c3-flash/arms/q12-T3.json.gz) |
| q13 / T1 | 额外字段 | answer, edition | [1] | 13 | 1–1 | [原始记录](../core-c3-flash/arms/q13-T1.json.gz) |
| q13 / T2 | 额外字段 | answer, contradictions, edition, values | [1] | 13 | 1–1 | [原始记录](../core-c3-flash/arms/q13-T2.json.gz) |
| q13 / T3 | 额外字段 | answer, contradictions, edition | [1] | 13, 15 | 1–2 | [原始记录](../core-c3-flash/arms/q13-T3.json.gz) |
| q13 / T4 | 额外字段 | answer, edition | [1] | 13, 15 | 1–2 | [原始记录](../core-c3-flash/arms/q13-T4.json.gz) |
| q14 / T1 | 序号越界 | — | [19] | 19 | 1–1 | [原始记录](../core-c3-flash/arms/q14-T1.json.gz) |
| q15 / T1 | 额外字段 | answer, contradictions, edition, values | [1] | 14 | 1–1 | [原始记录](../core-c3-flash/arms/q15-T1.json.gz) |
| q15 / T3 | 额外字段, 空引用 | answer | [] | 1 | 1–1 | [原始记录](../core-c3-flash/arms/q15-T3.json.gz) |
| q15 / T4 | 额外字段 | answer, contradictions | [1] | 1 | 1–1 | [原始记录](../core-c3-flash/arms/q15-T4.json.gz) |
| q16 / T0 | 空引用 | — | [] | 1 | 1–1 | [原始记录](../core-c3-flash/arms/q16-T0.json.gz) |

附加字段 17 份、空引用 8 份、越界 8 份、解析失败 1 份。互斥分布为 11 份仅额外字段、6 份额外字段兼空引用、2 份仅空引用、8 份仅越界、1 份仅解析失败。8 个越界值都与本轮材料的持久 ID 完全相等。此处触发条件可重叠，Go 对一条回复只返回一个无效状态。
