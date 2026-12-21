# 普通委托的完整源码快照对象：第一切片

2026-12-21。基线 `dev/architecture-refactor` 的 `5695fbf7b4ae5663bd512fe2b5151e4dec2dc4a9` 加上本轮未提交改动。本文描述工程接线和确定性验证，不代表真实模型研究质量或动态测试能力已经通过。

## 范围

普通研究委托现在可以选择一份固定的 ZIP 附件作为完整源码快照。来源仍是项目材料和已上传的制品版本；服务端核对 ZIP 结构后，把现有 `material-read` 工具以 `material-query@1` 的形式绑定到该归档。整包不会自动作为首轮原文发送，模型每次只能提交文件列表、字面搜索或按行读取。没有新存储、迁移、执行权限或读取器实现。

`material-query@1` 在现有公共契约里要求 `control_inputs_contract` 和 `delegation_contract`。因此这次同时把普通委托接入了既有的 `source_review` 专业 Worker：用户为委托选择一项主 research-step 配置和一项不同的 Worker research-step 配置；`commissionSourcePlan` 固定两者，源码查询控制对协调者和 Worker 同时可用。Worker 的调用与执行仍计入本次委托预算。

## 入口与数据

- `internal/exportcheck/commission_source.go`：源码档案引用、归属/大小/ZIP 核对、source plan 和 Worker 固定。
- `internal/exportcheck/commission.go`：请求新增 `source_archive` 与 `specialist_manifest_id`；它们与普通 `materials`、`include_originals`、`local_check_ref` 互斥。相同 request key 的重放比较归档版本和 Worker 配置；源码计划复用 `startTx`、审计、预算、运行与报告。
- `frontend/src/ResearchCommission.tsx`、`CommissionMaterials.tsx`、`CommissionDraft.tsx`、`commissionSelection.ts`：研究对象切换、单个源码附件选择、主配置与 Worker 配置选择、请求与错误文案。
- `frontend/src/useResearchRecord.ts` 与委托详情：显示已固定的源码归档和 Worker 配置。
- 普通材料文档委托的请求形状、计划、预算和读取语义保持原样。

## 前置条件

两项已发布的 research-step 配置都需要使用与 `fixed-source-questions@1` 兼容的提示档案（当前检查接受 2–5 版）。只发布了一项配置、主配置与 Worker 配置相同，或使用旧提示档案时，提交被明确拒绝。首次实库尝试确实以 `question_source_prompt_incompatible` 失败（使用 `integration/commission_start.py` 的默认旧提示配置）；保留该失败后，改用提示版本 5 的两项配置完成本轮验证。UI 已将这个原因翻译成发布兼容配置的提示，但本轮没有在预设列表中预筛选配置。

## 验证

从仓库根目录在普通用户 WSL 环境执行：

- `go vet ./...`：通过。
- `go test ./...`：通过（包含新增 `internal/exportcheck/commission_source_test.go` 的请求窗口、计划契约和重放比较）。
- `frontend`：`tsc --noEmit`、`eslint src` 通过；`vitest run` 20 个文件、147 项测试通过（含新增源码请求与表单测试）。
- `python3 -B integration/source_commission.py`：通过。隔离 PostgreSQL、真实 HTTP 服务、回环供应商夹具。覆盖：
  - 普通委托提交固定一个 ZIP 和一项不同配置的 Worker；
  - 重放相同请求返回同一运行；
  - 模型夹具执行一次真实 `read_source` material-query `list`，观察入账后结束；
  - 第二个运行把任务委派给 `source_review`，Worker 使用独立 conversation、执行源码查询并返回，协调者结束；
  - 非 ZIP 附件以 `source_archive_invalid` 被拒绝，未新增模型调用。
- `python3 -B integration/commission_start.py`：既有普通材料委托集成回归通过。

确定性夹具和单元测试证明接线和计划约束；真实模型决策、专业质量、费用与本轮未发起。自动化没有修改原 WordPress 源码或旧证据。

## 仍未完成

- 没有动态验证 Worker 或隔离运行环境；本次源码模式只做只读源码查询。
- Worker 计划是一个串行源码专家；没有多专业选择、并行或跨任务知识。
- 没有真实模型在该入口上的行为结果，也没有专业签收。
- 预设列表没有显示 `prompt_profile_version`，旧配置要到提交时才得到解释。
- 没有提交或推送本轮改动。
