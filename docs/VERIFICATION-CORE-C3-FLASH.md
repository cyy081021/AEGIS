# Core-C.3 · DeepSeek Flash 同题配对复测

**将生成端换为 `deepseek-flash` 后，完整资料组 T0 的原始回答由答对 14/27 项必要事实提高至 27/27。AEGIS 原档案契约实际能接纳并完整答对的题数由 6/12 提高至 9/12。** 四道资料不足题的 T0 原始回答均正确说明无法确定，四份答复也均未通过档案校验。自动检索组仍只送达 18/27 项必要事实，两组的原始回答恰好各答对这 18 项。生成能力、输入缺失与结果格式均可独立定位。

## 模型与可比性

从本地提交 `554e26fbc530ac9c97f68f1fb73420048add8f87` 的原始接收记录逐条复用同一有序消息数组。使用原 16 道合成文档问题和 T0–T4 五组条件，未重新取材。消息比对 80/80 一致，保留原 `max_tokens=384`、`temperature=0`、非流式，显式关闭 Flash 思考。DeepSeek 官方模型目录列出 `deepseek-flash`，80 次回执均返回该标识。官方文档将该别名对应到 DeepSeek-V4.1-Flash-1017；可复核的服务端回执只证明本次实际返回的别名。未调用其他模型。基线语料已披露，此次是同题复测。[运行协议](core/CORE_C3_FLASH_REPLAY.md) · [服务端目录](verification/core-c3-flash/inventory.json) · [DeepSeek 官方说明](https://api-docs.deepseek.com/)

原 llama.cpp 请求带 `response_format=json_schema` 和严格解码约束。DeepSeek 用一个独立校准请求返回 HTTP 400，随后接受其文档支持的 `json_object`。计分问题的提示文本未变。Flash 实际模板、Tokenizer、采样实现和解码约束与本地 Qwen 部署均可有差异，因此实验支持“更换部署后回答改善”，无法单独量化模型参数规模的作用。测试费由本次指定的账户承担，未获得实际账单金额。[校准失败](verification/core-c3-flash/calibration-json_schema.json) · [校准成功](verification/core-c3-flash/calibration-json_object.json) · [JSON 模式文档](https://api-docs.deepseek.com/guides/json_mode/)

## 原始答案与平台接纳

每组 12 道可回答题、4 道无答案题、27 项必要事实。整题答对要求既答全所问，也没有无依据的实质断言。两个独立代理分别评阅隐藏组别的原生文本与按原契约接纳的草稿。在原生文本评阅中还混入了本地基线唯一被拒收的回复。它将新版数据归给旧版，得 0 项，因此 T0 的 Qwen 原生事实得分也为 14/27。评阅属于代理判断，独立自然人签收待办。[匿名草稿及评阅](verification/core-c3-flash/blind) · [匿名原生文本及评阅](verification/core-c3-flash/raw-blind)

| 条件 | 进入模型的事实 | Flash 原始回答正确事实 | Flash 原始整题答对 | 原生明确拒答且无无据陈述 | 符合档案契约 | Qwen → Flash 可交付且整题答对 |
| --- | --- | --- | --- | --- | --- | --- |
| T0 完整资料、无历史 | 27/27 | 27/27 | 11/12 | 4/4 | 9/16 | 6 → 9 /12 |
| T1 完整资料、原始历史 | 27/27 | 27/27 | 12/12 | 4/4 | 12/16 | 3 → 8 /12 |
| T2 完整资料、压缩历史 | 27/27 | 27/27 | 12/12 | 2/4 | 13/16 | 4 → 10 /12 |
| T3 自动选材、原始历史 | 18/27 | 18/27 | 7/12 | 4/4 | 9/16 | 2 → 4 /12 |
| T4 自动选材、压缩历史 | 18/27 | 18/27 | 7/12 | 4/4 | 9/16 | 3 → 4 /12 |

T0 的 q07 给出的两版日期、标签数量四项都正确，但额外声称两份资料都明确注明数值“仅适用于本版”，只有 1.8 版原文这样说。因此逐事实得分全满，整题仍扣一题。T2 的 q12 原文只有空格及“[1].”，没有说明资料不足。T2 的 q04 拒绝猜测功率，却把会话历史里的归档提醒归给本轮编号文档。[原生逐题判读](verification/core-c3-flash/raw-blind/metrics.json) · [交付层逐题判读](verification/core-c3-flash/scored/per-question.json)

所有 80 个计分请求均为 HTTP 200、`finish_reason=stop`。现有 AEGIS Go 结果校验器接纳 52/80 份，原 Qwen 为 79/80。28 份拒收中，有 17 份含额外 JSON 字段（其中 6 份同时空引用），另有 2 份只有空引用、8 份引用序号越界、1 份无法完整解析为单一 JSON 对象。例如旧版手册的存储 ID 是 2，在只有一个来源的实际输入中应引用序号 1。对所有 80 份逐条运行当前生产校验器，结果与回放分类完全一致。未在客户端修补引用、删除额外字段或重试选取较好答案。[实际请求及响应](verification/core-c3-flash/arms) · [整组质量与用量](verification/core-c3-flash/scored/metrics.json)

## 历史数值问题与成本

在 80 题次以外，另复用已披露的两份 `paper.count=7` 合成实验输入。Qwen 对两份均漏答，Flash 均正确指出 7 并引用来源 1。三来源回复额外给出 `type=experiment_record`，单来源回复额外给出 `type=json_object`。原实验记录契约均拒收，两份也经生产 Go 校验器复核。这两条结果只计入本历史对照。[两份原始回执](verification/core-c3-flash/historical-count)

80 次计分请求的供应商用量为输入 **62,409**、输出 **4,403** Token，缓存命中 27,771 个输入 Token。每次 HTTP 往返 P50/P95/P99 分别为 875/1250/1531 ms。校准和两条历史样本单列。Flash 计数取自供应商回执，本地 Qwen 的原生分词器、GPU/CPU 条件和前缀缓存不同，不能据此换算两者相同的计算成本。

## 复核及准入

```sh
python integration/core_c3_flash_score.py packets
python integration/core_c3_flash_score.py score
python integration/core_c3_flash_native.py packets
python integration/core_c3_flash_native.py score
python3 integration/core_c3_flash_contract.py
```

前四条只需已落盘的回执和独立评阅。最后一条在项目 Linux/WSL Go 环境下用临时测试文件调用原生产校验函数。重新进行线上试验可用 `python integration/core_c3_flash.py --out <新的空目录>`，密钥从隐藏输入或进程环境取得。已归档的结果不含鉴权头。

此次切换作用于 Core-C.3 评测生成端。常驻服务保留既有本地 Provider 和派发前精确计数边界。原检索最终遗漏仍为 5/15。最高的可交付整题得分为 10/12（83.33%），仍低于 85% 门槛。Core-C 综合质量及 Core-D 正式准入结论维持原状态。
