# B05.1 · Sol High 定向配对结果

现有两道封存计数题完成四次真实生成。**v2 的两份回复均使用合法判断枚举。v3 的反例题通过校验，正常题耗尽生成预算。** 每个新版本对两题的正式接纳均为 1/2。历史 v1 保留 0/2。

## 配对条件

基线 `450479fc3bbd577cfddf57e630abe4a49063d414`。生产 Provider 调用路径使用 GPT-6.2 Sol High、JSON Object、700 Token 生成上限及原结构验证器。比对每次出站请求的 SHA-256 与预检预存值。除 v1→v2 的枚举文字及 v2→v3 的观察对象文字外，消息、来源、相对顺序和 Provider 参数相同。四次是封存输入诊断，工具派发数为 0。原结果与认证失败留档；本次凭据通过调用进程的环境读取。

## 逐题结果

| 封存题 | 历史 v1 | v2，仅列出合法枚举 | v3，再明确观察对象 |
| --- | --- | --- | --- |
| 正常计数 | 判断枚举越界、两条字符串观察。理解频数，正式动作是 `request_evidence`。 | **接纳**。判断 `observed_conformance`，以原始输入和输出正确核对 blue=2、red=1。选择尚未执行的 `compare_boundary`。 | **拒收**。HTTP 200 后 `finish_reason=length`，全部 700 生成 Token 都为推理，正文为空。语义、枚举及观察形状均未评分。 |
| 计数反例 | 判断 `counterexample_observed` 不在枚举。观察对象有效，正确识别 blue 应为 2、实为 1。 | **拒收**。合法 `observed_nonconformance`，推断及 `finish` 合理，三条观察写成字符串。 | **接纳**。合法 `observed_nonconformance`，三条观察使用对象及正确引文，保留退出码与计数正确性的区别，并因已找到反例选择 `finish`。 |

- 判断枚举合法数，历史 v1 **0/2**，v2 **2/2**，v3 **1/1 有正文**。
- 观察对象合规数，历史 v1 **1/2**，v2 **1/2**，v3 **1/1 有正文**。同一道反例题在增加对象说明后由字符串变成对象，正式接纳由拒收变为通过。
- 三份可评分的新回复均正确理解观察，并输出与原任务相符的结构化动作标签。三个 `rationale` 均未超 360 码点。历史 B04 两次首轮长度拒收保持原判。
- v3 正常题的拒收归因为没有得到可解析正文，无法据此判断其结构表现，也不能从单次样本确定是哪段提示引发了预算耗尽。

## 用量

四次均有供应商 HTTP 200 和使用量。累计输入 **17,586 Token**，输出 **2,488 Token**，其中推理 **1,386 Token**。缓存写入 17,574，未缓存输入 12，缓存命中 0。按历史 A03 同口径估算 **US$0.0688390**，账单未核对。v3 正常题即使没有正文仍有已报告用量。

[逐回执复算](verification/b051-sol-pairs/recomputed.json) · [正常 v2](verification/b051-sol-pairs/counter-known-observation-v2.json) · [反例 v2](verification/b051-sol-pairs/counter-variant-observation-v2.json) · [正常 v3](verification/b051-sol-pairs/counter-known-observation-v3.json) · [反例 v3](verification/b051-sol-pairs/counter-variant-observation-v3.json) · [B05.1 离线验收](VERIFICATION-B05.1-RESULT-VISIBILITY.md)

两条提示修改在这批样本上各有具体收益，完整 v3 在固定 700 Token 下仍有一题无可交付结果。若进一步核验，优先对该正常题单独改变生成额度，保持 v3、模型及材料固定。真实研究反馈闭环及正式准入留待后续验收。当前代码和生产默认沿用原记录。
