# 更正：专业方法文本早已进入真实请求

2026-12-08。**外部模型调用 0**。只读核实。

本文件更正我在上一轮口头给出的一个错误判断，并记录它带来的更强结论。

## 1. 我上一轮说错了什么

我读 `PROFESSIONAL-CONFIG-IMPORT-2026-12-08.md` 时看到「本轮没有修改既有 HTTP 研究驱动」，
据此推断「我当前的运行用的仍是旧 Config 文本，专业方法文本**尚未进入真实请求**」。

**这是错的。** 我把「这一轮没有改」当成了「整个项目没有接入」——
与该文档作者自己后来纠正的表述错误**是同一个**。

## 2. 核实结果

特征串在真实请求的 `effective_messages` 里：

| 运行 | 轮 | 命中的原文 |
|---|---|---|
| `docs-live-v8-004` | 1、7 | `common_system`、竞争解释、check 相对原命题、**主研究 Agent 角色**、多领域 domain |
| `docs-live-v6-002` / `v7-003` / `v8-001` | 1 | 同上 |
| `transfer-divided-006` | 1 | 同上 |
| **`transfer-divided-006`** | **8（Worker 轮）** | `common_system`、**专业 Worker 角色**、**web_api domain**、**identity_access domain** |
| `transfer-divided-class-002` | 1 | 统筹角色与公共原则 |

请求长度：统筹轮 26,066 字符（4 条消息），Worker 轮 42,918 字符（13 条消息）。

其余三条证据同样核实通过：

- `integration/http_identity_deepseek.py:100`：`selected = ["research-coordinator-professional", "research-api-state-identity"]`，
  从 `PROMPTS` 读取原包并按 `profile_key_suggestion` 取 `configuration_patch`。
- `work/transfer-divided-006/` 的执行收据存在（`execution-01…04.json` 及 stdout/stderr/parsed）。
- `internal/execution/protocols/material-read.json` 存在（441 字节，2026-12-01）。

## 3. 更强的结论：方法文本在场，模型仍然违反

`common_system` 里**明确写着**我此前诊断出的那些失败模式所违反的要求：

| 原文要求 | 我记录过的违反 |
|---|---|
| 「先考虑合理的竞争解释，再选择能区分它们的最小观察」 | — |
| 「关注遗漏的关键边界，但不机械枚举全部组合」 | **第二个缺陷 4/4 未被发现** |
| 「不能用反复换载荷代替机制分析」 | `docs-live-v8-001` 把 3 次连续 check 用在同一观察上 |
| 「check 的 supports/contradicts/inconclusive 相对于原命题」 | `docs-live-v6-001` 用 `exclude/supports` 试图结案 → 死局 |
| 「若当前控制不支持所需修订或输入，说明能力缺口，不能另造同义问题绕过状态约束」 | `docs-live-v8-004` 跳过 `reopen_question` 直接 `revise_finding` |

**所以我在 `SECOND-DEFECT-UNFOUND.md` 里的结论要升级**：

原文写的是「两个运行看到的**模板信息**完全相同，能力差异不在工具、在判断」。

现在可以说的是：在这两个运行里，**模板信息与公共方法文本都相同，而行为不同**。
这只能排除「完全没有收到方法指导」这一种解释。

**不能**据此推出「再增加方法文本不会改变结果」。方法文本在场，与它是否被
有效利用是两件事；提示的组织方式、方法段落在请求中的位置与顺序、
上下文长度与截断、与其他指令的相互作用，都可能影响结果。
本轮没有做任何一项区分实验，所以**这一段不构成因果结论**。

## 4. 这对验收表的影响

`ACCEPTANCE-TABLE-CURRENT.md` 需要补一条：

- **专业方法文本已进入真实请求**（统筹角色与公共原则自 v6 批次起即可核实；
  API/身份 Worker 领域文本在 `transfer-divided-006` 的 Worker 轮可核实）。
- 因此「查得充分」未解决**不是**因为缺少方法指导。

## 5. 边界（与该自查一致，我核对后同意）

- **接入过 ≠ 每次运行都用了。** `docs-live-v8-001…004` 四次运行都没有委派 Worker，
  用的是主 Agent 的统筹提示与 HTTP 工具；API/身份领域的完整指导**在 Worker 上**，
  未委派时不能计为该轮已使用。
- **四个详细方法**（`methods`）尚没有独立选配、发布与实际使用的完整证据。
- **源码机制档案**内容与导入界面已有；现有驱动选用的仍是统筹与 API/身份两个档案，
  **未找到源码档案进入真实研究请求的证据**。
- **Semgrep、Schemathesis、REA/Ghidra、GDB/AFL++、TShark、Trivy、AWS Access Analyzer**
  未找到在当前 AEGIS 完成接入的证据——有设计参考，无执行适配器、运行计划或调用收据。
- **常驻部署实例**当前注册了什么、是否在线启用，**本次未连接其数据库或管理接口核验**；
  不能把历史实验成功说成当前部署开箱即用。

原始材料：`work/docs-live-v8-004/rounds/round-01.json, round-07.json`、
`work/transfer-divided-006/rounds/round-08.json`、`work/transfer-divided-006/execution-04.json`、
`integration/http_identity_deepseek.py:96-104`、
`internal/execution/protocols/material-read.json`。
