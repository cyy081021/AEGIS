# 普通文档反馈复审与扩样验收

2026-11-27。基线 `12f0e98047c3325ce40eb536c9617484eb5da8f1`，评测冻结提交 `9c4f968f56840e493828fb283a68c5ad5c22afe6`，展示及复算提交 `a35dbe942fea17b4f6575f8b73a5dd67154138d1`。在实际 Go 服务、独立 PostgreSQL、已固定的本机 Qwen2.5-0.5B-Instruct Q4_K_M 与 llama.cpp b12681 上完成 6 道开发题、60 道留出题的三组实跑。留出集为 60 个独立文档族，含 15 道资料不足题。云端请求和模型账单为零。历史 Flash 是原始回归证据，本轮新语料的量化结果来自本机模型。[协议](core/DOCUMENT_FEEDBACK_EXPANDED_PROTOCOL.md) · [封存清单](../integration/fixtures/document_feedback_expanded/PROTOCOL_SEAL.json)

**契约和兼容性检查通过，普通文档业务质量未通过。** B1 原版在 45 道可回答题交付正确 13 道，修订组交付正确 8 道，均低于 85% 门槛。修订提示使单次读取和摘要约束对模型可见，但记录到更多派发、更多输入 Token 和更多输出截断。Core-C 综合质量门槛继续开放，Core-D 正式准入待后续决定。自然人独立签收待完成。

## 结果契约

历史 Flash B1 冲突题以 stop 结束并实报 120 个输出 Token。其原始回答正确保留 14 mm、17 mm、未获验收和无法择优，摘要有 508 个 Unicode 码点。Go 的 500 码点业务限制导致 invalid_output。回放仍拒绝原始答复。使用新的合成开发资料，生产校验接纳了保留双读数及审批条件的冲突答复、多版本与适用条件并列答复，以及空引用中文弃答。

新留出 h60 的完整资料组同样出现了 508 码点摘要，结束正常且使用 143 个输出 Token，Go 拒绝结果。该新题的业务内容也有资料不足误分类，分别记录。所请求的模型 Schema 和生成 Token 限额都需要生产结果校验。其余 9 条未接纳的留出响应具有 length 结束原因，其中 A 1 条、B1 原版 2 条、修订组 6 条。[契约复审](core/DOCUMENT_RESULT_CONTRACT_REVIEW.md) · [历史和开发样本生产校验复放](verification/document-feedback/expanded/boundary-replay.json) · [新留出 h60 原始记录](verification/document-feedback/expanded/holdout/h60-a.json.gz)

Schema 和 Go 按 Unicode 码点计量，并通过 500、501 的 ASCII、中文、补充平面字符和组合码点边界测试。输出预留 384 Token 是独立的部署限制。B1 修订通过现有 Profile 的 System 字段追加说明，并由会话 Manifest 固定。前端显示已接纳的完整摘要、业务状态和引用，保留历史纯文本与非终态动作记录。[接口契约](INTERFACE_CONTRACTS.md)

## 留出结果

| 指标 | A 完整资料 | B1 原版 | B1 修订 | 门槛 |
| --- | ---: | ---: | ---: | ---: |
| 有效结构及业务接纳 | 58/60 | 58/60 | 54/60 | ≥95% |
| 原始回答语义正确 | 12/45 | 15/45 | 11/45 | 诊断 |
| 最终可交付完整正确 | 4/45 | 13/45 | 8/45 | ≥85% |
| 正确事实及当前引用支持 | 11/49 | 18/49 | 14/49 | 各 ≥90% |
| 资料不足合格回答 | 4/15 | 0/15 | 0/15 | ≥90% |
| 有无依据实质断言的题 | 12/60 | 6/60 | 9/60 | ≤5% |
| 最终实收覆盖金标事实 | 49/49 | 45/49 | 46/49 | 诊断 |

原始语义正确在核对内容时独立于业务状态。最终正确还要求契约接纳、正确的业务状态和有效证据支持。例如 A 的 h11 读懂了两个版本的差异，却把两份相容的版本资料归为冲突。B1 原版的 h45 保留了金额未确认的事实，返回 complete 会夸大结论，按 gold 中的 partial 判定。事实和当前引用支持按封存的逐事实表达及当前引用映射复算。完整性、改写、限定条件、弃答与无据断言另由三批次分组名屏蔽的助手评阅，评阅理由随数据归档。[原始请求与快照](verification/document-feedback/expanded/holdout/) · [字面评分](verification/document-feedback/expanded/holdout-score.json) · [逐题语义评阅](verification/document-feedback/expanded/holdout-semantic.json) · [汇总与逐族复算](verification/document-feedback/expanded/holdout-semantic-score.json)

| 语言 | 可回答分母 | A 可交付 | B1 原版 | B1 修订 |
| --- | ---: | ---: | ---: | ---: |
| 英文 | 18 | 3 | 6 | 1 |
| 中文 | 17 | 1 | 6 | 5 |
| 跨语言 | 10 | 0 | 1 | 2 |

完整可交付率按文档族抽样的 95% 百分位区间，A 为 2.2%–17.8%，B1 原版为 15.6%–42.2%，B1 修订为 6.7%–28.9%。以相同 45 个可回答文档族配对，7 题从正确变为失败，2 题从失败变为正确，点差为 −11.1 个百分点，配对重采样区间为 −24.4 至 +2.2 个百分点。当前数据支持本批次原版点估计较高。单个文档族各有一道题，只描述该族实测，重复生成计入资源分母。

六道开发题的三个组共 18/18 通过结构校验，4 道可回答题在各组均没有完整可交付结果。两个无答案开发题均未得到合格业务弃答。将模型回复中的恰当保留措辞与其错误业务状态分别评分。[开发集原始数据](verification/document-feedback/expanded/dev/) · [开发集语义评分](verification/document-feedback/expanded/dev-semantic-score.json)

## 成本和工程证据

留出集共 347 次模型调用，223,175 输入及 13,226 输出 Token。A 为 60 次及 19,026 / 3,591 Token，B1 原版为 128 次及 76,995 / 3,876 Token，修订组为 159 次及 127,154 / 5,759 Token。修订组比原版增加 31 次及 50,159 个输入 Token。开发集另外使用 32 次及 19,853 / 1,149 Token。合计 379 次，费用 US$0。冻结的留出上限为 420 次。逐次输出附原始实际计量。评测的 60 组 A 全材料输入及两组 B1 的同条件初始请求已核对，B1 之间的变化为已封存提示及运行时过期时间。运行所用 PostgreSQL 短生命周期数据库和本机模型通过原生产接口接入。

Go vet 与全部 Go race 短测试通过。前端 lint、测试和生产构建通过，最终的三条文档呈现测试另有通过日志。历史 Flash B/C 重算逐字节一致，A 与 B/C 历史原始证据哈希通过核验。已有检索和压缩证据继续沿用。合成文档评测不覆盖检索总体门槛，C01–C09 继续追踪。[Go 日志](verification/document-feedback/expanded-go-test.log) · [前端日志](verification/document-feedback/expanded-web-test.log) · [呈现测试日志](verification/document-feedback/expanded-web-render.log) · [证据 SHA-256](verification/document-feedback/expanded/SHA256SUMS)

## 离线复算

```sh
R=docs/verification/document-feedback/expanded
python3 integration/document_feedback_expanded_score.py --dataset holdout --raw "$R/holdout" --review "$R/holdout-semantic.json" --out /tmp/expanded-semantic-replay.json
cmp /tmp/expanded-semantic-replay.json "$R/holdout-semantic-score.json"
(cd "$R" && sha256sum -c SHA256SUMS)
```
