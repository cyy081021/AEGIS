# 分工回路的四项定位：两处模型判断、一处披露不足、一处我自己的误判

2026-12-06。分析 `transfer-divided-001…007` 的原件，**外部模型调用 0**。
本文回答上一轮留下的问题：Worker 的失败是提示不足还是模型判断。

## 1. 003 的派生源错误 = 披露不足（已修）

| 运行 | 我补的指引是否送达 | 选的派生源 | 结果 |
|---|---|---|---|
| `003` | **否**（跑在 `13d7c53` 之前） | `obs:4`（authz-matrix） | 被拒 |
| `006` | 是 | `obs:2`（catalog, http-probe） | **成功** |
| `007` | **是** | `obs:3`（authz-matrix） | 被拒 |

003 是纯粹的披露不足——它根本没见过那条约束。**这一类已经修掉。**

## 2. 007 的派生源错误 = 模型判断（指引在场仍违反）

007 的 Worker **明确知道** `obs:3` 是双身份对比，它的 thought 写着：

> obs:3 显示 dana 与 fran 对同一请求 HMSmPR9JxPiz3Tf3 的 /requests 响应…
> 可用 obs:3 的完整 stdout 中 /requests 响应体里的 id 派生

然后它选了指针 `/identities/dana/response_body_utf8`——**试图钻进对比内部**取 ID。
那条路径解析出的是一段转义 JSON 字符串，不是标量资源 ID；即使放开 capability 检查，
它也会在 ID 校验上失败。

**所以 007 是判断问题，不是提示不足。** 这与 `ef9fd12` 的教训同类：
**增加措辞不保证被正确理解**——`13d7c53` 的指引已送达，它仍然选错。

## 3. 006 的对象选择 = 选了最无区分力的对象（Worker 特有）

手册原文：

> `GET /audit/{id}` returns the approval trail for one request and is limited to
> approvers and auditors; **a submitter must not receive it.**

要检验这条，**最有区分力的对象是 submitter 不拥有的请求**。四个对象：

| 对象 | owner | stage | 缺陷 |
|---|---|---|---|
| `conference fee` | **eli** | closed | **有**（`audit_trail_served_to_submitter`） |
| `client dinner` | eli | approved | 无 |
| `equipment claim` | **dana** | approved | 无 |
| `travel claim` | dana | submitted | 无 |

006 的 Worker 选了 `equipment claim`——**dana 自己的请求**，恰好是最无区分力的那个。
它的理由是「先对 catalog 中**未检查**的请求做对比」——按"未检查"选，不按"最可能打破规则"选。

**对照：同一个运行里，父 Agent 在第 3 轮选的是 `client dinner`（eli 的）**——
它按归属选对了。**这是 Worker 特有的研究质量问题，不是父 Agent 的。**

依据可从材料推出，所以这不是信息限制，是优先级判断。

## 4. 我自己的误判：两轮 finish 不是浪费

我怀疑 003/006/007 结尾的**两轮 finish** 白占了预算。核对后不成立：

| 运行 | 委派 | finish 轮数 |
|---|---|---|
| `003` / `006` / `007` | 有 | **2** |
| `004` / `005` | 无 | **1** |

两轮 finish 分别是 **Worker 的交回**与**父 Agent 的收尾**，不是重复。
**撤回这个怀疑**——没有预算浪费。

## 5. 这四项对验收的意义

| 问题 | 性质 | 该怎么处理 |
|---|---|---|
| 003 派生源 | 披露不足 | **已修**（`13d7c53`） |
| 007 派生源 | 模型判断 | **记录，不再加措辞**——加措辞无效已有先例 |
| 006 对象选择 | Worker 研究质量 | **记录**，属于"识别关键边界、优先查高价值问题"未达标 |
| 两轮 finish | 我的误判 | **撤回** |

## 6. 分工回路现在的准确状态

用户目标四段：**自主选择专业能力 → Worker 实查 → 回报原始证据 → 主 Agent 补证或改判**

| 段 | 证据 | 稳定性 |
|---|---|---|
| 自主选择专业能力 | 3/7 委派，理由均基于自身控制面限制 | 004 识别了却未委派 → **不稳定** |
| Worker 实查 | 006 成功；003/007 派生源选错 | **1/3** |
| 回报原始证据 | 006 父 Agent 收尾引用了 Worker 的 obs:5 | 唯一正例 |
| 主 Agent 补证或改判 | **0/3** | **无证据** |

**缺陷被发现 0/7**：它要求"委派 + Worker 选对派生源 + Worker 选对对象 + 父 Agent 据此记录成果"
四件事同时成立，而 006 走到第三件时选了无缺陷的对象。

## 7. 下一步的判断

现在三个失败点里有**两个是模型判断**（007 派生源、006 对象选择），一个是披露（已修）。
继续改提示对这两个无效。

更有价值的观察对象是第 4 段——**主 Agent 拿到 Worker 回报后是否会补证或改判**。
它至今 0/3，但 006 里 Worker 报的是"supports"（无缺陷），父 Agent 没有可改判的东西。
要观察第 4 段，需要 Worker 报回**与父 Agent 既有判断冲突**的证据。

原始材料：`work/transfer-divided-001…007/`（各 `rounds/round-*.json` 的
`effective_messages` 与 `provider_outcome.draft`）。
