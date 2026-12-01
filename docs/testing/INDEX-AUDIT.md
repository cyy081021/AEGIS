# 集成索引与验收记录的独立核对

**日期：** 2026-11-30
**对象：** `docs/testing/INTEGRATION-INDEX.md`（71 KB）与 `docs/testing/VERIFICATION-TEST-INFRA.md`
**核对者：** 主线维护者（与产出方无共享检出）

本文只记**我在本工作区实际执行过的命令与结果**。凡未执行的，明确标为未核。

---

## 1. 可独立确认的部分

| 声称 | 我的核对方式 | 结果 |
|---|---|---|
| 索引内全部链接指向真实文件 | 抽取全文 460 个 Markdown 链接（去重 316），逐个判断存在性 | **0 个失效** |
| 所列 Go 测试确实带 build tag | 读取每个文件首行 | `//go:build integration` ×5；`linux && amd64` ×1；`linux` ×1，**全部一致** |
| 默认短回归含 16 个历史子套件 | 计数 `verify_v030.sh`=10、`verify_v040.sh`=3、`verify_v041.sh`=3 | **16，准确** |
| 开关自测 4 条通过 | `python3 integration/verify_research_wiring.py` | `Ran 4 tests … OK` |
| 默认短回归退出 0，且跳过研究套件 | `AEGIS_VERIFY_RESEARCH=0 sh integration/verify_v041.sh` | 16 个套件全 PASS，末行 `SKIP research suites`，`exit=0` |
| 全量 Go 检查 | `go vet ./...`、`go test ./...` | vet 无输出；各包 `ok`，含新增的 `bootstrap`/`catalog`/`execution` 用例 |

---

## 2. 无法在本工作区复算的部分

| 未核项 | 原因 |
|---|---|
| 5 个被引用的提交（`12d8e1db`、`d3e15e6`、`97e4eef`、`c8a6d6e`、`007ea8a`） | 本仓 `git cat-file -t` 全部返回不存在；它们是产出方隔离检出中的身份 |
| `test-infra-evidence.zip` 内的日志、原始 JSON、`SHA256SUMS` | 该包**未交付到本工作区** |
| 研究套件 3/3（复核草稿、计数器、导出故障） | 需要本机 `llama-server` 与固定 GGUF，本工作区没有 |
| 前端 23/23 + 6/6 + 新增 6/6 | 未重跑 `npm test` |
| “22 个项目包” | 统计命令未返回，未核 |

**结论：这份验收记录在文档层面自洽，在证据层面尚未落地到可复核的位置。** 按本仓约定（标明 SHA、命令、原始输出），格式已满足，但原始输出仍需随仓交付。

---

## 3. 核对过程中发现并修复的真实缺陷

### 3.1 现象

`internal/coreb/contract.go` 的 `document-review` 无来源提示词中，本应是中文句子的位置是乱码：

```
… exactly one summary: The supplied sources do not establish an answer. 闁?闁绘粎澧楀﹢…埀? Cite only citation_index …
```

### 3.2 为什么严重

校验器（`internal/agentruntime/document.go:18`）只接受两个精确字符串：

- `The supplied sources do not establish an answer.`
- `现有资料不足以回答。`

模型若照抄提示词里的中文，会被判非法输出。**失败表现是“模型不听话”，根因却是提示词坏了**——这类缺陷很难从运行日志里看出来。

### 3.3 修复

- 提示词改为 `The supplied sources do not establish an answer. 现有资料不足以回答。`
- 新增 `TestDocumentReviewPromptNamesAcceptedSummaries`：断言两个被接受的句子都出现，且不含 `U+FFFD`、`闁`、`锛` 等损坏字符。

### 3.4 同类问题全仓扫描

按 GBK 误读 UTF-8 的特征字符扫描 `.go/.md/.py/.sh/.json/.sql/.ts/.tsx/.txt`：

- 命中 1 处：`frontend/node_modules/typescript/lib/zh-tw/diagnosticMessages.generated.json`（第三方文件，非本项目代码）
- 本项目源码：**0 处**

---

## 4. 建议

1. 让产出方把 `test-infra-evidence.zip` 或关键日志直接提交进 `docs/testing/evidence/`，否则“证据可核”只到文档层面。
2. 提交验收结论时，SHA 必须指向本仓可达对象，或附上可校验的补丁文件与摘要。
3. 提示词类断言应覆盖“提示词里出现的每个固定句子都必须是被接受的形式”——本次新增的测试即按此写法。
