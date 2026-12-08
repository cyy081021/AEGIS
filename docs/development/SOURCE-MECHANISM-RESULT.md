# 源码机制对象的接入与四次真实运行

2026-12-08。受测基线 `ae43939` 起，含本轮的修正。**真实模型调用 4 次批次，合计约 ¥0.97。**

## 1. 做了什么

新增 `AEGIS_TARGET=source` 对象：五份 Go 文件的固定源码快照。

| 文件 | 内容 |
|---|---|
| `main.go` | 路由：`GET /records/{id}` → `recordByID`；`GET /invoices/{id}` → `invoiceByID` |
| `auth.go` | `callerOf`、`roleOf`、`mustOwn`（声明的规则）、`writeJSON` |
| `store.go` | 两个记录与一个发票 |
| `records.go` | `recordByID`：读取后直接写出，**没有调用 `mustOwn`** |
| `invoices.go` | `invoiceByID`：同一形状，写出前调用 `mustOwn` |

快照 `gofmt` 干净、`go build` 与 `go vet` 均通过（模块 `go 1.22`）。

接入方式：
- 五份文件各发表一次为 **material**，一次为 **artifact**；
- 一个 `material-read` 工具承载 program 与 protocol，`Plan.Corpus` 列出五份材料，
  `controls()` 据此派生 `read_auth`、`read_invoices`、`read_main`、`read_records`、`read_store`；
- 初始快照只 pin 手册（上限 4 个 material pin，见 §4）；
- 专业档案：`research-source-mechanism`。

## 2. 三次失败与修正（都保留原始错误）

| 失败 | 原因 | 修正 |
|---|---|---|
| `specialist_control_invalid` | 我把每份文件声明成独立的 `material-read` 工具，而 `controls()` 会跳过裸 reader，改从 `Plan.Corpus` 派生 | 改用既有 corpus 机制（`ae43939`） |
| `fixed_snapshot_not_admissible` | `loadInitial` 要求初始快照 **≤4 个 material pin**（`store.go:590-592`），我 pin 了 6 个 | 快照只留手册，文件走 corpus 按需读取 |
| 旧任务入口回归 | 加 `source` 分支后，`docs`/`clean`/`archive`/`cover`/`rules` 与 transfer 系列**只设变量不执行**，随后 `result.get` 会未绑定 | 五个目标统一走一次 `execute`（`3965d6e`），已用 `--prepare` 逐个核实 |

回归核实结果（同一次调用内检查计划）：

```
docs      tools=[catalog, session_state, inspect_item]   specialists=[api_identity]
transfer  tools=[catalog, session_state, inspect_item, inspect_audit]  specialists=[api_identity]
source    tools=[read_corpus]  corpus=[auth, invoices, main, records, store]
          specialists=[source_mechanism: read_auth … read_store]
clean / cover  与 docs 同形
```

## 3. 四次真实运行

| 运行 | 结束 | 调用 | 执行 | 档案进请求 | 成果 |
|---|---|---|---|---|---|
| `005` | finished | 10 | 5 | **统筹档案**（无 `domain_source`） | `recordByID` 缺所有权检查 [high] |
| `006` | finished | 11 | 5 | **统筹档案**（无 `domain_source`） | `recordByID` 缺 `mustOwn` [high] |
| `007` | finished | 11 | 5 | **`domain_source` + `worker_role`** | `GET /records/{id}` 缺所有权检查 [high] |
| `008` | finished | 10 | 5 | **`domain_source` + `worker_role`** | `recordByID` 缺所有权校验 [high] |

**四次都读了全部五份文件**（5/5），都定位到 `records.go` / `recordByID`，
都引用 `mustOwn` 作为被违反的规则，都**没有把 `invoices.go` 误报为缺陷**
（它是调用 `mustOwn` 的合法对照）。

## 4. 一个必须分开的事实：005/006 里源码档案**没有**进请求

005/006 的 `selected = [research-coordinator-professional, research-source-mechanism]`，
但源码档案在 **specialist 的 manifest** 里，而两次运行**都没有委派**。
逐条核对请求：只有 `coord_role`、`domain_multi`、`common`，**没有 `domain_source`**。

所以 005/006 证明了「源码对象 + corpus 按需读取 + 统筹档案能正确定位缺陷」，
**不能**计为「源码档案进入真实请求」。

007/008 把源码档案放到**统筹自己**的 manifest 上（源码对象没有 HTTP 面，
统筹就是做源码分析的那一方），请求里才出现 `domain_source`。

**遗留问题**：`research-source-mechanism` 补丁的 `role` 字段原文是
「专业 Worker：…」，统筹用它时角色描述不准确。领域文本正确，角色文本需在
后续版本里为统筹单独提供，本轮未改（改内容包会与已验证的原包摘要不一致）。

## 5. 源码对象暴露的一件事

HTTP 对象（docs）跨 v6–v8 共 12 次运行覆盖始终 2–3/4；源码对象 4 次运行都是 **5/5**。

差别不在意愿：源码对象的控制名是 `read_auth`…`read_store`，**可枚举**；
HTTP 对象的面对应 `catalog`/`session_state`/`inspect_item`，
每份文档要通过同一控制的派生输入去够，模型不容易确认"还有谁没查"。
这条只是**观察到的对照**，本轮没有做区分实验。

## 6. 结论边界

- **源码档案进入真实请求**：007/008 可核实（`domain_source` 在 `round-01` 与 `round-05` 的
  `effective_messages` 里）。
- **缺陷定位正确**：四次都对，且都没误报合法对照。
- **不是运行时验证**：快照不启动，缺失检查是源码机制判断；未授权主体能否真正到达路由
  取决于部署与身份头是否被信任。四次运行的成果都落在源码层。
- **没有接专业工具**：Semgrep、Schemathesis、Ghidra、GDB/AFL++ 仍未接入，
  当前源码分析靠模型直接读文件，不是静态分析引擎。

原始材料：`work/source-mechanism-005…008/`、`work/source-mechanism-001…004/`（失败保留）、
`integration/fixtures/source_lab.py`、`docs/development/SOURCE-MECHANISM-PLAN.md`。
