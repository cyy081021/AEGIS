# 复合命题与未完成检查：验证结果是两条都不构成缺陷

2026-12-04。用 20 条已登记成果的原件做定向验证，无模型调用。
本文件**修正** `ACCEPTANCE-TABLE-CURRENT.md` §6 第 3 条（"复合命题"）——它此前被列为问题。

## 1. 复合命题：4/20，引擎语义正确，模型也正确收窄了声称

| 运行 | 命题连接 | 成果标题只覆盖 | outcome |
|---|---|---|---|
| `docs-cover-002` | 且 | 归档文档部分 | contradicts |
| `docs-live-010` | 或 | 归档文档部分 | contradicts→supports |
| `docs-live-011` | 且 | 归档文档部分 | contradicts |
| `transfer-split-002` | 且 | `cost_centre` 部分 | contradicts |

引擎语义：对「A 且 B」命题，A 不成立即整条为假，`contradicts` 正确；
对「A 或 B」命题，任一成立即整条为真，`supports` 正确。

模型行为：四条成果的标题与条件都**只声称它有证据的那一支**，没有把整条命题说成已验证。

所以这不是"结论超出证据"，而是**声称范围小于命题范围**——方向安全。

## 2. 未完成检查：17/20，但这是设计允许且可见的

17 条成果在登记时问题仍有 pending 检查（多数只做了 1 条，声明了 3–4 条）。
`finding.go:211-216` 明确允许：

> A real counterexample may settle a universal claim before every planned check is
> performed. Keep all completed evidence, without turning the still-pending checks
> into fictitious observations.

而且未完成的检查在状态里以 `unperformed_checks` 保留可见
（例如 `docs-rules-003` 的状态里写着 `["reproduce","attribute","mechanism"]`）。

所以读者需要看 `unperformed_checks` 与成果标题才能知道"哪一部分被解决了"，
这是**报告清晰度**问题，不是证据关系错误。

## 3. 因此，真正属于"证据关系不正确"的仍然只有一类

| 类别 | 条数 | 状态 |
|---|---|---|
| 成果点名的标识不在所引证据里（错挂） | 1（`docs-rules-003`） | 判据已验证（10 条中 9 通过、零假阳性），**未实施** |
| 身份归属写错 | 2（`docs-live-003`、`docs-live-008`） | 文本事实错误，模型侧 |
| 影响范围写窄 | 1（`docs-live-010`） | 文本判断错误，模型侧 |
| 把"无缺陷"登记成成果 | 1（`docs-rules-001`） | 类别错误 |
| 复合命题 | 4 | **不是缺陷**（本文件 §1） |
| 登记时仍有未完成检查 | 17 | **不是缺陷**（本文件 §2） |

## 4. 对验收表的修正

`ACCEPTANCE-TABLE-CURRENT.md` §6 第 3 条"复合命题"应改为：

> 复合命题 4/20：引擎语义正确，模型只声称有证据的那一支；未完成检查 17/20：
> 设计允许且以 `unperformed_checks` 保留可见。两者都不是证据关系错误，
> 只是要求读者查看未完成检查才能判断覆盖边界。

## 5. 仍然成立的结论

- 错挂是唯一一类"成果与证据的对应关系不成立"，且已有零假阳性的可机器校验判据。
- 该判据的实施仍需授权（需在准入事务里读观察正文）。
- 覆盖 1–2/4 与自主分工 0 次这两条否定结论不受本文件影响。

原始材料：`work/*/model-findings.json`（20 条成果的命题、检查与证据）。
