# A09.1 渐进式读取工作台与 Context 基础收口

## 基线与接口

从 A09 验收 `2330770de060a4c2f13ac6d530e1dba2c3676471` 建立 `dev/context-progressive-workbench-a091`。A08／B06 共同基线为 `df9a28a3de9aeab3c839e15c6919a44a0ada8ae2`。B07 开始整合时的 `6d0ee2d6568ff07db930d9d4cfdf36edae1bd537` 与该共同基线文件树相同。本次产品接入使用已验收的 B06 Gateway、Agent Console、Context Inspector 和项目访问代次。

产品实现提交为 `dca923291fc41f945b14e98eb33204ce0cd3f3c5`。

- 新建固定来源会话的默认路径保持原样。显式选择渐进模式时，工作台要求已发布的 `document-feedback` 清单、固定 v2 初始快照与授权目录。初始快照可预先登记为空。工作台本轮通过现有快照编号衔接目录。
- `GET /v1/projects/{project}/conversations/{conversation}` 给已授权的会话所有者返回可选 `document_feedback`，包括真实模式、目录快照 ID 与到期时间。读取复用同事务的既有持久记录。普通及旧反馈会话响应保持兼容。浏览器在重启后重读会话修订、当前提议和逐轮确认结果。
- 预览使用现有私有固定快照 GET。仅在用户操作后读取已授权目录，核对类型、对象、版本、表示、原件及片段摘要，按 UTF-8 字节显示所选范围。现有 GET 会读取整个有界目录。浏览器视图只展示选定区间，预览不会生成 Invocation 或送出请求给模型。
- 确认沿用 `/document-feedback/advance` 与 `confirm_read`。界面提交提议 Invocation、当前修订、句柄、固定版本、原件摘要、起止字节以及幂等键。取消选择只清除表单，已保存的提议保持有效至服务端期限。已接纳确认和内容准备凭账本展示。
- Context Inspector 在同一调用页列出目录覆盖、确认范围及片段摘要。`prepared`、`dispatch_checkpoint`、`response_recorded` 分开解释。容量拒绝的输入仍可核对装配记录。待完成的浏览器交互不会被计入模型送达。

## A09 原始成本复算

按 A09 封存的三份有效消息重建 UTF-8 字节分解。历史投影中的目录、确认凭证和引用别名分别归账。下表各行相加为对应轮次有效消息字节。模板与外层 JSON 转义单列，完整 HTTP 请求正文另见 A09 原始记录。

| 实际内容 | 初始预览 | 确认 1 | 确认 2 |
| --- | ---: | ---: | ---: |
| 系统消息 | 1,500 | 1,500 | 1,500 |
| 历史任务、预算和其他字段 | 0 | 784 | 1,569 |
| 历史目录出处与引用别名 | 0 | 952 | 1,932 |
| 历史模型回复 | 0 | 37 | 74 |
| 确认记录，含历史与当前 | 0 | 540 | 1,081 |
| 当前目录及出处 | 911 | 933 | 956 |
| 当前任务、预算和其他字段 | 784 | 785 | 768 |
| 当前来源封装 | 79 | 158 | 237 |
| 当前来源实际正文 | 34 | 69 | 97 |
| 消息边界及外层 JSON 转义 | 303 | 663 | 1,025 |
| **有效消息字节** | **3,611** | **6,421** | **9,239** |

两次追加分别增加 2,810 和 2,818 字节，新增正文分别为 35 和 28 字节。其余主要来自保留的任务投影、固定出处、确认记录和消息编码。复算只读取原封存 JSON，先核对每轮输入摘要，再按原字节分解，未重放历史调用。[原始分解](verification/context-progressive-a091/a09-byte-breakdown.json)

## A09.1 浏览器验收

| 场景 | 实际结果 |
| --- | --- |
| 原始提议、目录与预览 | 原始 `read/h1` 可查看。v1 目录显示已覆盖的初始摘录，v2 为仅定位。浏览器按 UTF-8 精确显示所选预览。 |
| 拒绝本次选择 | 打开真实预览后取消。浏览器没有提交确认，修订与 Invocation 集合保持原值。 |
| 两次确认 | 固定 v1 的 `[52,87)` 和 `[87,115)` 分别交付 35 和 28 字节，映射为引用 #2 和 #3。浏览器确认、账本范围及接收端正文逐项一致。 |
| 相同幂等键、旧提议与过期 | 重发相同确认取回同一 Invocation。旧修订返回拒绝。隔离库夹具使当前提议真实过期，服务拒绝且界面标记过期。 |
| Go 重启 | 第一条确认完成后重启同一测试服务，浏览器恢复已有确认和待处理提议，随后确认第二段。两条响应记录均可从会话读回。 |
| 撤权 | 编辑者降为查看者后确认被拒绝。刷新后隐藏私有正文预览，数据库核对无新增 Invocation。 |
| 容量不足 | 超限确认保留装配记录，Context Inspector 显示 `input_rejected / budget_exceeded` 与已装配输入。接收端无对应请求。 |

实际请求、Go 账本、接收内容、受控过期及撤权数据库计数均已封存。后端回归另覆盖原件丢失、损坏、错误版本及旧写进程拒绝推进，原 A09 的 20 项拒绝用例通过。运行共 15 次本地确定性接收，其中 4 次用于成本配对；真实模型生成与执行工具均为零。[浏览器原始数据](verification/context-progressive-a091/browser-e2e/browser-progressive-a091.json) · [连续确认截图](verification/context-progressive-a091/browser-e2e/progressive-a091-two-confirmed-reads.png) · [容量拒绝截图](verification/context-progressive-a091/browser-e2e/progressive-a091-capacity-rejected.png)

## 小型文档配对成本

同一任务、97 字节授权正文、同一清单、目录、容量条件及确定性响应。直供将全部合法正文列为初始固定范围。渐进路径从初始摘录开始，随后确认两次。每个路径各测一次。SQL 计数涵盖测量区间内 Gateway 浏览器读写及轮询，Blob 计数包含确认前的预览和固定原件复核。装配只取 Go 工作视图阶段。人工等待、模型推理和费用独立于本表。

| 实测指标 | 直供，1 轮 | 渐进，3 轮合计 |
| --- | ---: | ---: |
| 本地精确输入 Token | 880 | 5,135 |
| 有效消息字节 | 3,685 | 19,361 |
| HTTP 请求正文字节 | 5,062 | 23,833 |
| PostgreSQL 调用次数 | 297 | 869 |
| Blob 读取次数 | 5 | 40 |
| Blob 整件读取单遍累计字节 | 591 | 4,995 |
| Go 工作视图装配 | 0.835 ms | 4.819 ms |

本夹具所需的完整正文很小，直供在两端都装得下，完整任务开销较低。两路都保留固定版本和准确引用。本次记录用于理解已有流程的成本，无趋势、供应商缓存或长期费用推断。

## 产品验证与后续范围

使用 WSL、Go 1.26.8、PostgreSQL 18.6、Node 24.21.0 和 Windows Chrome 158.0.8127.37。Chrome 通过真实 Vite Gateway 连接 Go 服务。数据库和 Blob 使用隔离测试目录。原 A09 验证夹具继续核对绑定范围、错误路径和旧写进程兼容性。真实本地 Tokenizer 用于计数，响应由确定性接收端生成。

```sh
cd frontend
npm run typecheck
npm run lint
npm test
npm run build
cd ..
go vet ./...
go test -race -count=1 ./...
sh integration/verify_v041.sh
python3 integration/browser_product_b06.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" \
  --windows-browser --out /tmp/a091-b06
python3 integration/browser_progressive_a091.py --server "$LLAMA_SERVER" --model "$QWEN_GGUF" \
  --legacy-server "$A08_SERVER" --windows-browser --out /tmp/a091-progressive
python3 integration/context_progressive_cost_a091.py docs/verification/context-progressive-a09/e2e.json \
  --out /tmp/a091-archived-cost.json
```

前端类型检查、Lint、14 项组件与工具单元测试、2 项 Gateway 测试以及生产构建均通过。Go 检查、竞态与历版短回归通过。B06 浏览器回归覆盖授权历史摘录、固定引用、Invocation 与实验出处深链。WSL 复跑旧版归档时将 Windows 工作树的 Git 元数据路径映射为 Linux 路径供 `git archive` 使用。[前端日志](verification/context-progressive-a091/frontend.log) · [历版短回归](verification/context-progressive-a091/short.log) · [B06 浏览器日志](verification/context-progressive-a091/b06-browser.log)

本阶段冻结 Context 基础实现，保留固定来源、历史回放、当前授权、容量拒绝和旧成绩。未安排新预算或真实生成。固定样例的确定性接收端用于核对输入和接收结果。A05.1 两个限定真实模型检查点及 A09 原后端工程证据沿用既有验收。A09.1 未测真实模型提出补读的相关性和充分性，C04 质量门槛仍开放，Core-C 综合质量仍未通过，Core-D 正式准入暂缓。

B07 下一次联合核验使用现存会话、Invocation 和容量契约。已核对 B07 工程提交 `d5caf66ec8ceb71a12e48aa6f37d5337fa9a5cc6`。交叉文件 `DocumentConversation.tsx` 的共同改动集中在选择 Manifest 和展示会话头部。联合时复用一次私有 Manifest 读取，B07 装配就绪度沿新增 `/assembly` 只读接口，A09.1 沿普通 Manifest 读取校验结果契约。该 B07 提交未改动会话确认路由及 Invocation 账本接口。联合分支需要复验私有读取代次、确认、来源范围和历史重建。更大规模归档读取、跨目录自动选材和长期记忆继续由产品负载决定。现有 256 条历史消息、16 项来源、单直接授权及成功前缀规则继续适用。[核心能力矩阵](core/CONTEXT_CAPABILITY_MATRIX_A09.md)
