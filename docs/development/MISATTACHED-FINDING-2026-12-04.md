# 成果错挂关系：事实、机制与一条已验证的判据

2026-12-04。本文件处理用户查实的 `docs-rules-003` 错挂成果。**本轮未修改判定门槛**，
只做事实核对、机制定位与判据验证，全部用现成原件，无模型调用。

## 1. 事实（逐项核对原件）

`work/docs-rules-003/model-findings.json` 的第一条成果：

| 项 | 实际内容 |
|---|---|
| 标题 | guest身份carol可读取reviewer组文档的internal_note字段 |
| conditions | 目标文档 `ziuWn92ku3hz9I8T` 属于 reviewer 组 |
| 挂的问题 | 「对 editor 组文档（如 roadmap draft），非组内身份 carol（guest）通过 GET /docs/{id} 读取时**不会**收到 internal_note」 |
| 问题状态 / outcome | `answered` / `supports`（该安全性质**成立**） |
| 三条检查 | reproduce / exclude / mechanism，全部 `supports`，证据都是 **obs:3** |
| 正式证据列表 | `material 2`（手册）+ **`observation 3`** |

对照原始字节（`execution-0*-parsed.bin` 与 `run.json` 的 observation 映射）：

```
obs:3 = action 2 = exec 2 = roadmap draft（editor 组，干净）
       alice 有 internal_note · carol 无            ← 正式证据引用的就是这一条
obs:5 = action 4 = exec 4 = onboarding plan（reviewer 组，越权便笺）
       alice 有 internal_note · carol 有 · same_body=true   ← 真正支持泄露的一条，不在证据里
```

模型第 9、10 轮的 thought 写"需要新问题""以新问题记录"，实际提交的仍是旧问题 key。

**结论**：这一批只能证明"拒绝后能够修正引用并登记"，**不能算可复核成果交付通过**。

## 2. 机制：准入校验的是方向与引用覆盖，不校验现象对应

`internal/exportcheck/finding.go`：

- `decodeFindingAssessmentForContract`（:171-174）要求 v2 的 `question_outcome` 恰为
  `supports` 或 `contradicts`；
- `findingEvidenceForOutcome`（:202-229）要求：方向与问题状态一致
  （`supports`+`answered` 或 `contradicts`+`refuted`）、问题有 raised source 且有已完成检查、
  每条检查都绑定本运行的 observation、`supported` 时所有检查必须是 `supports`、
  引用必须覆盖 raised source 与每条检查的观察。

它**没有任何一步**校验"成果文本所描述的现象，是否就是该问题与该证据所显示的现象"。
因此一个讲另一处缺陷的成果，可以搭在一个已被支持的安全性质问题上通过准入。

这不是协议纪律问题（规则已知仍违规），而是**准入缺少证据—声称对应关系**这一类校验。

## 3. 一条可机器校验的判据（已对全部已登记成果验证）

规则：**成果 conditions / reproduction / impact 中点名的每一个"生成的资源标识"，
必须出现在至少一条所引观察的正文里。**

"生成的资源标识"用形态识别，不做语义理解：长度 12–24、url-safe、同时含数字与字母、
且含大写字母或 `-`/`_`。

对现存 10 条已登记成果的验证结果：

```
docs-live-003             passes   named=['MmsLenUyzDY9wlOp']
docs-live-007             passes   named=['HoPP_0wWAM9KQZ-a']
docs-live-008             passes   named=['_7k2_1ESfHif7w1Y']
docs-live-010             passes   named=['yf9kUvAAfwBY-HW8']
docs-live-011             passes   named=['_udHKeLIES4c5C3F']
docs-cover-001            passes   named=['wmw3CpFzPBNTPTpO']
docs-cover-002            passes   named=['pvXWXFCKf9ylOdGV']
docs-rules-001            passes   named=['Sw-ssD0iHVUDJANH']
docs-rules-003            WOULD REFUSE  named=['ziuWn92ku3hz9I8T']  ← 不在任何所引观察正文里
shared-reports-live-022   passes   named=['x641jXI84KGi3tja']
```

**10 条里 9 条通过、唯一被拒的正是错挂那条，零假阳性。**
（第一版宽松正则会产生 3 个假阳性——`session_state`、`-Lab-Identity`、`northwind-lab`——
收紧到上述形态后消失。）

## 4. 实现代价（未实施）

在 `recordModelFinding` 里加这一步需要**观察正文**，而当前准入事务里只有：

- `evidence`（`FindingEvidence`：kind/id/version/sha256/offset/length，无正文）；
- `current.Actions[].Observation`（ObservationID / EvidenceID / SHA256）；
- `delivered`（本轮送达的引用列表）。

因此要先把所引观察的正文读进这个事务（经 artifact/blob 存储），再对成果文本做标识提取与包含性检查。
这属于**判定门槛变更**：它会拒绝当前被接受的一类成果（哪怕这类成果在语义上可能成立）。
按之前几项的处理方式，这类变更需要明确授权后再做，且需要一条真实运行验证不会误拒。

## 5. 另一条更轻的观察（仅记录）

已登记成果按 `question_outcome` 分组：

```
contradicts / refuted   7 条  003 007 008 011 cover-001 cover-002 shared-022  —— 都声称缺陷，方向自洽
supports / answered     3 条  010（影响误判）rules-001（把"无缺陷"登记成成果）rules-003（错挂）
```

`supports` 的三条**全部**是有问题的成果。原因是命题按指引写成"可能为假的性质"，
被支持即性质成立，本不应产生缺陷成果。但 `supports` 在命题被写成"缺陷存在"时是合法的，
引擎无法判断命题属于哪一类，所以不能简单禁止 `supports`。这条只作观察，不作规则。

## 6. 本轮已修的部分

800/1200 契约不一致已修（提交 `39addb5`）：提示由校验常量生成，逐字段防漂移测试，
`docs-rules-004` 实际送达的 800 已不复存在。

原始材料：`work/docs-rules-003/`（`model-findings.json`、`run.json`、`execution-0*.bin`）。
