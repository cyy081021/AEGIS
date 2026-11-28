# A05 研究工作视图精简与信息守恒

**同检查点容量与信息守恒通过工程验收。** 封存导出第三轮从 7,994 降至 7,219 Token，原 7,428 Token 上限还剩 209。导出器与计数器在原 8,192 窗口上均完成了实际产品链路验证。精简视图的 Sol 使用质量与实际非空 stderr 仍待验收。

## 基线与呈现契约

基线为 A04 验收 `8b2373497a5dc392833a6336cbc7e0b91325d148`。祖先检查通过，包含 B04 工程 `a9d44e6`、联合运行 `3647f86`、检查器与真实续轮测试 `2087ee8` 和 B04 验收 `79b163d`。B05 的补充审计及三条真实 Sol 回执分别在独立提交 `b0ebb40`、`5ea53f0`。A05 从 A04 开出独立分支 `dev/context-compact-a05`。

A05 工程提交为 `25153faf3206eb7b5c967e551446ab9cc1f48c74`。

现有研究计划需明确给出 `context_evidence: experiment-evidence@1` 和 `context_presentation: research-view-compact@1`。缺省用原呈现。工作状态契约仍为 `research-working-state@1`。新消息带呈现标记，派发前 Fence 校验该标记、既有项目／权限／研究修订和状态摘要。原始账本按自己的确切消息和摘要核验。旧呈现可逐字节重建原 A04 JSON。权威研究对象、执行许可、证据模型及原始产物保持既有格式，数据库无需迁移。

精简只动一次应用生成的状态消息。观察的 `source` 与 `input` 已由程序解析和逐项校验，改用同一请求中的 `current_citation` 与 `input_citation`。验收正文仅在同对象、同版本、原文全范围、非可选、正文及摘要一致且匹配唯一时引用当前来源，否则保留完整文字。每条当前来源仍带真实正文、身份及定位。精简规则保留观察关系、实验成员、环境、状态、预算与缺口，不新增 LLM 摘要步骤。

## 封存导出第三轮字段清点

字节数取外层请求中的转义形式，表格按一个字段名加完整值计算。子项已含在父项，不能再叠加。A04 顶层字段共 10,099 字节，外层消息、括号和分隔共 46 字节。A05 顶层字段共 8,133 字节，其余 47 字节。原始状态正文与外层序列化消息分开记账。

| 字段或字段组 | A04 出现次数或记录数 | A04 → A05 字节 | 用途和取舍 |
| --- | --- | ---: | --- |
| `contract`、`state_sha256`、`project_id`、`revision` | 每项 1 | 219 → 219 | 标定解释版本、权威状态和项目范围，保留。 |
| `interpretation` | 1 | 361 → 229 | 保留未知、当前范围、草稿、退出状态和引用的解释，缩短说明并标明验收引用的用途。 |
| `goal`、`user_amendments` | 目标 1，修订为 null | 145 → 145 | 当前目标及修订原文和缺省状态，保留。 |
| `acceptance_conditions` | 1 条 | 475 → 115 | 验收原文在本轮固定来源完整存在，改用唯一、可核对的当前引用。 |
| `applicable_versions` | 6 条 | 1,148 → 1,148 | 构建、输入及执行环境版本。保留操作者可读的版本说明。 |
| `hypotheses` | 2 条 | 566 → 566 | 草稿、适用条件及状态，保留。 |
| `experiments` | 2 条 | 410 → 410 | 已做实验、状态和过程摘要，保留。 |
| `unresolved`、`budget`、`stop_conditions`、`available_capabilities` | null、1、2、1 | 778 → 778 | 缺口、剩余额度、时限、停止规则和现有行动，逐项保留。 |
| `observations` | 2 条 | 1,954 → 436 | 2 个输出 pin 共 767 字节，2 个输入 pin 共 747 字节，均可从同一请求精确重建。观察记录、关系、执行和引用保留。 |
| `experiment_evidence` | 2 条运行、12 个成员 | 4,043 → 4,043 | 动作／调用／工作流、执行、环境、退出码、观察角色和成员覆盖保持原样。成员表共 2,502 字节；原件 SHA、成员方向和顺序继续帮助区分相同正文。后续若做进一步精简，应先证明等价映射。 |
| `presentation` | 0 → 1 | 0 → 44 | 新呈现标记，旧消息不添此项。 |
| **完整研究状态消息** | | **10,145 → 8,180** | 只此消息变化，当前来源和历史消息的原字节无变化。 |

验收正文重复值与观察身份元数据可以精简。封存中没有因 A04 新增重复的完整输入输出正文。递归清单记录每个 JSON 路径的出现次数和原始序列化字段字节，包括成员角色、定位摘要、环境及各项上下文属性。[完整字段清点](verification/context-compact-a05/field-census.json)

## 同检查点配对与原 8K 派发

所有封存配对保留历史、问题、固定来源的内容和顺序，只改变展示消息。用同一原生 Qwen2.5 0.5B GGUF、llama.cpp 模板及计数器复算整个有效请求。原版 Token 数、渲染摘要和 Token ID 摘要与 A04 账本逐项一致。12 个运行轮次覆盖导出器、计数器及两种计数观察。回放没有生成调用。新检查点使用相同 8,192 窗口、700 输出预留和 64 安全余量。

| 配对检查点 | A04 → A05 有效消息 | A04 → A05 Token | 7,428 门槛 |
| --- | ---: | ---: | --- |
| 封存导出第三轮 | 26,285 → 24,320 字节 | 7,994 → 7,219 | A05 余 209。A03 旧视图历史值 6,652 继续单列。 |
| 封存计数第三轮 | 27,263 → 25,570 字节 | 7,909 → 7,313 | A05 余 115。 |
| A05 新导出轮次 | 真实产品账本 | 1,917／4,521／7,215 | 3 轮实际派发，2 次真实受控实验。 |
| A05 新正常计数轮次 | 真实产品账本 | 2,077／4,628／7,301 | 3 轮实际派发，2 次真实受控实验。 |
| A05 新进程使用 A04 完整视图 | 实库负例 | 第三轮 7,995 | `budget_exceeded / input_rejected`，第三轮未派发。 |

测试中的产品派发使用正式会话、Invocation、实库及原生计数器，Provider 回应为本地确定性夹具。每轮核对实际出站请求 SHA、所选引用、版本、范围、真实字节、输出成员和 Observation。真实模型质量以独立的 B05 记录为准。[封存精确配对](verification/context-compact-a05/sealed-capacity-pairs.json) · [导出真实请求](verification/context-compact-a05/export-runtime-delivery.json) · [计数真实请求](verification/context-compact-a05/counter-runtime-delivery.json)

反例构建另做两轮实际派发和一次真实执行。输入含两行 blue，实际 stdout 为 `{"blue":1,"red":1}`，退出 0。反例正文与来源身份进入续轮。确定性夹具随后给出反例结论。[反例交付](verification/context-compact-a05/counter-variant-runtime-delivery.json)

## 信息守恒及回归

- 12 轮封存消息以生产精简函数转换，再从实际序列化结果及同一轮当前来源恢复完整 A04 数据。断言覆盖目标、数值、来源引用、观察及全部成员交付状态。
- Go 定向用例覆盖目标修订、未解决条件、反证、失败和 unknown；相同正文的不同版本、执行及环境仍各有独立引用。错误执行身份、损坏来源、歧义和无授权不通过。保留 `full_text`、`exact_range`、`preview`、`reference_only`、`empty_verified` 和 `unavailable`，引用定位不计为正文。
- 精简分支的真实 stderr 空输出已有产品记录。合成状态用例分别验证非空、已核实为空和未采集的 stderr，B 线尚未交付实际非空产物。未改变任何执行授权。
- 历史来源撤权及损坏实库用例通过。历史 #1 仍可合法重绑到当前 #3，跨代次重授权不会恢复旧访问。新版 Fence 的定向丢权、无效呈现和原版本测试通过。正常计数运行的配对恢复核对 3 次 Invocation、2 次执行和 4 个 Blob，恢复期间新增模型请求及执行为 0。
- 显式精简计划的实库故障套件通过预算、重复动作、模型 unknown、拒绝与无效结果、重启、执行 unknown、撤权、取消和新运行固定更新目标。[原始故障账本](verification/context-compact-a05/faults.json)
- `go vet ./...`、`go test -race -count=1 ./...`、`sh integration/verify_v041.sh` 通过。[历版短回归](verification/context-compact-a05/short.log) · [历史恢复与权限](verification/context-compact-a05/history.json) · [定向检查](verification/context-compact-a05/focused.log)

## B05 同检查点交接

B05 已在 A04 完整视图取得三条 GPT-6.2 Sol High 真实生成。B05 的人工逐题复核为三条原文理解正确，冻结结果契约接纳 1/3。A05 已按其三个检查点准备新版请求，验证原请求与归档完整字节匹配，而且除相同位置的研究状态消息外，消息、来源、Prompt、模型、推理及生成配置全部一致。B05 完整视图请求保留原账本，不重复发送。优先交接计数反例的成对输入，因能直接核对期望 2、实际 1 以及已知退出码。配对请求均仅预检。原三次诊断上限已用完，未新发外部调用，因此尚无成对 Sol 回复，也没有长期成本、缓存或模型能力的归因。B05 的封存诊断未触发工具或行动接纳，不能作为正式产品闭环。

同活跃运行改目标、跨会话 unknown 续接、长期记忆和自动选材继续独立追踪。Core-C 综合质量、Core-D 准入及专业签收沿用原判定。[B05 请求配对预检](verification/context-compact-a05/b05-pair-request-preflight.json) · [证据校验](verification/context-compact-a05/SHA256SUMS)

## 复验入口

```bash
go test -run 'TestCompact|TestResearchState' ./internal/contextmanager ./internal/coreb
sh integration/verify_v041.sh
python3 integration/context_compact_a05.py "$llama_bin" "$gguf" --out /tmp/a05-sealed
python3 integration/export_check_b03.py --server "$llama_bin" --model "$gguf" --out /tmp/a05-export --compact-context --context-window 8192
python3 integration/counter_research_b04.py --server "$llama_bin" --model "$gguf" --out /tmp/a05-counter.json --compact-context --context-window 8192
python3 integration/export_check_faults_b03.py --server "$llama_bin" --model "$gguf" --out /tmp/a05-faults.json --compact-context
python3 integration/context_delivery_a04.py /tmp/a05-export/export-check.json /tmp/a05-delivery.json
```
