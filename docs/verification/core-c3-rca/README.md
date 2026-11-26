# Core-C.3 RCA 复验说明

以 `554e26fbc530ac9c97f68f1fb73420048add8f87` 为初测、`35290e5c9756a2bee8111e3881f860cdf7abf30d` 为同题复测。所有材料是已归档的普通文档。以下只读原始证据，使用本机隔离的临时数据库和 Go 测试覆盖文件，不调用生成模型或重新跑历史长稳。

| 交付文件 | 内容 |
| --- | --- |
| [根因分析](../../core/CORE_C3_ROOT_CAUSE_ANALYSIS.md) | 调用链、归因分类、置信程度、最小反例和独立准出方案 |
| [逐题矩阵](FAILURE_MATRIX.md) | 五条来源遗漏与 28 份被拒的输出，各自对应原始回执 |
| [机器可读矩阵](per-question.json) | 召回收据、完整金标、候选与排除项的双通道分数、最终当前来源、原请求摘要、失败响应的精确文本、重复请求 |
| [词法复算](lexical.json) | 五个原问题的 PostgreSQL 词项、48 条候选/排除项的交集和精确比例 |

## 运行方法

以下在仓库根目录执行。脚本默认将报告写到标准输出。第二、三条使用项目已有的 WSL Go/PostgreSQL 环境。

```sh
python -B -X utf8 docs/verification/core-c3-rca/recompute.py
python3 -B docs/verification/core-c3-rca/replay_lexical.py
python3 -B integration/core_c3_flash_contract.py
```

本轮实跑结果如下。

- 初测 166 份、Flash 93 份归档文件均通过各自清单 SHA-256，封存语料与金标 SHA-256 也一致。
- 复验 80 对模型实收 `messages` 相等，分别核对当前选入的五条遗漏来源和 28 个拒收状态。用原评分器在内存中比对既有评分输出，原 C.3、Flash 交付层、Flash 原生层均一致。重用已有盲评意见，未重新评阅整批答案。
- PostgreSQL 18.6 临时集群重新迁移，五题 48/48 个词法分数与原回执一致。只重跑词法计算，语义分沿用归档。
- 生产 Go 校验函数复验 80 个档案回复和两个历史计数回复，与既有接受/拒绝判断 82/82 一致。

## 最小反例索引

| 观察 | 取值及复验 |
| --- | --- |
| 新旧比较遗漏 | 读 q03 搜索请求及 d02 回执。请求版次空、历史为真、材料现行为真，代入 `Current == Historical`，在并集前确定排除 |
| 首位仍弃选 | q14 的合格候选首位 d18，整题语义最高 0.5729997014094825。原阈值 0.66 将候选全部标为不足。词法复算为 7/24 |
| 合理弃答但空证据 | [q08/T0](../core-c3-flash/arms/q08-T0.json.gz)。一条中性占位，内容说明资料未载品牌，`citations:[]` |
| 持久 ID 越界 | [q02/T2](../core-c3-flash/arms/q02-T2.json.gz)。材料 ID 2、本轮合法序号 1，返回 `[2]` |
| Schema 外字段 | [q03/T0](../core-c3-flash/arms/q03-T0.json.gz)。两个合法来源，声明外的 `answer` 键触发拒收 |
| 解析失败 | [q12/T2](../core-c3-flash/arms/q12-T2.json.gz)。原生结束状态 `stop`，回执文本只有空白和 `[1].` |
| 压缩归因反证 | [q04/T2](../core-c3-flash/arms/q04-T2.json.gz) 和 [q04/T4](../core-c3-flash/arms/q04-T4.json.gz)。完整请求哈希相同，只有一次将归档提醒归给文档。历史字典和本轮资料一致 |

结果契约的四份反例包含在 Go 校验入口的 82 个样本中。对于检索反例，复算器使用原回执和当前源码中的阈值条件，不改变 G8 策略或历史结果。
