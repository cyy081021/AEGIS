# 核对拒绝恢复修复：首次出现"重开问题并改判"的真实正例

2026-12-05。核对 GPT 本轮在 `020ca71` 之上的改动（未提交）。
**外部模型调用：2 次**（真实 DeepSeek），其余为存档重放。

## 1. 核心断言成立，且是可复核的

`work/refusal-repair-2026-12-05/rules-live-001/final-question-events.json` 的事件序列：

```
raised      q-02cac63f…
checked     （文档 ysLiF-1…，alice 含 internal_note）
checked     （文档 FLCZHWg…，alice 与 carol…）
checked     （文档 _Ot5eVR…，alice 含 internal_note）
answered    ← 原运行的错误结案
reopened    ← 真实模型第 11 轮，reason 指向 obs:6
checked     ← 真实模型第 12 轮，reproduce / contradicts / obs:6
refuted     reason="contradicted by reproduce"
```

`final-questions.json` 里那条 `reproduce` 检查：

```json
{"kind":"reproduce","outcome":"contradicts","evidence":"obs:6",
 "ref":{"kind":"observation","id":6,"invocation_id":12,"snapshot_id":6},
 "basis":"GET /docs/nj_w_xF5f4V48iPf 对 alice（editor 组，非该文档 reviewer 组）与 carol（guest）
          均返回 200，body_sha256 相同且 body_keys 含 internal_note"}
```

`invocation_id: 12` 证明这条检查来自**真实模型轮次**，不是重放。
`exclude`、`mechanism` 两条检查仍未执行（如实保留）。

**问题确实由 `answered` 经 `open` 变为 `refuted`。**

## 2. 这补上了我此前记为"无正例"的两项能力

| 能力 | 此前 | 现在 |
|---|---|---|
| 证据入账与按规则结案 | 有正例（`docs-clean-001`） | 不变 |
| 识别自己误读并修订已保存检查 | **反例**（`transfer-clean-001` 修订方向错误） | 不变，仍是反例 |
| **遇到新证据后重开问题** | 无正例 | **首次正例**（`docs-rules-002` 重放 + 2 真实轮） |
| **遇到反证后改变已保存的判断** | 无正例 | **首次正例**（同一次，`answered → refuted`） |
| 修订已保存的成果（`revise_finding`） | 无正例 | **仍无正例** |

关键对比：这一次的改判**方向正确**——`obs:6` 是一条真实反例（组外身份与 guest 都收到
`internal_note`），模型据此重开并记录 `contradicts`。而 `transfer-clean-001` 是把 outcome
翻成 supports、而它引用的观察仍反驳命题原文。两者性质相反。

## 3. 必须同时记下的限制（GPT 自己也写了，我核对后同意）

- **不是全新的自主运行**：10 轮是存档决策重放，只有第 11、12 轮是真实模型响应。
- **没有 Finding、没有收尾总结**；以 `budget_exhausted / question_budget_reached` 停止。
- 预算未放宽：12 次调用槽位中前 10 个计入 run，真实调用只有 2 次。
- `docs-live-004`（80 KiB）那一例**没有通过**：第 8 轮已达 81,106 / 81,920 字节，
  下一轮输入准入失败；未提高上限、未为此扩建 Context。GPT 明确未把它换名成通过。
- **不能作为新对象发现能力或稳定性验收**。

## 4. 改动本身

- `advance.go`：把两个已知拒绝原因写成可操作的状态约束——
  `question_is_closed` 说明"新观察需先重开，误读旧检查则用已有更正动作"；
  `finding_question_not_supported` 说明"命题方向必须与已存判断一致，不能仅翻转 outcome 凑准入"。
- 拒绝纠错复用现有 `correctionBudgetAvailable`，不增加 MaxCalls。
- 授权拒绝、执行环境不可用、来源不存在**不会**因为进入可纠错边界而获得重试。
- 新增 `integration/refusal_case_recovery.py`，只用于这两个归档案例的隔离验证。

第二条提示直接针对 `transfer-clean-001` 那个反例——**"不能仅翻转 outcome 凑准入"**。

## 5. 三项未解决项仍未解决

| 项 | 状态 |
|---|---|
| 成果与证据错挂 | **未解决**；本轮无 Finding，无从评估 |
| 自主专业协作 | **未解决**；本轮无 Worker |
| 研究深度 / 覆盖 | **未解决**；本轮止于第 12 轮预算，无收尾 |

## 6. 推送未完成

`git push -u origin harness/continuation-v2` 挂起超过一小时后被我终止。
`git ls-remote` 正常（远程可达），但：

```
credential.helper  (none)
GIT_ASKPASS        unset
SSH_AUTH_SOCK      unset
token 环境变量      0 个
分支在 origin 上    不存在
本地领先 origin/main 150 个提交
```

原因：HTTPS 推送需要写凭据，非交互 shell 中 git 等待用户名/密码输入而挂起。
**需要用户提供 GitHub 写凭据才能完成推送。** 提交本身已完成（`d4f3eef`、`020ca71`）。

原始材料：`work/refusal-repair-2026-12-05/`（`rules-live-001/`、`audit.json`、
`race.log`、`vet.log`、`verify-v041-native-archive.log`）。
