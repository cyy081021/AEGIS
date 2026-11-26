# Core-C.2 工程验收

2026-11-26 · 分支 `dev/core-c2-context-lifecycle`。C.1 基线 `83c5429eaed4762842ad6cf5e0adea4855166ec3`，设计冻结 `33b9b8f12092dd22eee6199f84846ee5a3a56cac`，工程提交 `6b4408267874f57466ad74f4c68e47db5f89b543`。

**普通文档会话、资料生命周期与固定输入账本的工程切片通过，可以进入 Core-C.3 综合评测。** 两个配对回答都漏答。C01–C09、跨语言自动选材门槛和独立人员签收继续开放。原延期的 2 小时、4 小时长稳未运行。

## 信息保留和真实回答

先冻结门槛，再由与压缩实现分工独立的评测方编写合成留出材料。C.1 原程序经 HTTP 创建十轮会话；前五轮和后五轮分别使用同一制品的两个不可变版本。铺设历史时使用固定草稿和真实 Tokenizer。对同一份历史做成对备份，恢复至独立数据库运行未压缩对照。在另一库完成 C.2 升级后选择已准备的摘要。两组最终问题、当前必要来源、模型权重、模板、采样和输出预留相同，均由本地 Qwen2.5-0.5B-Instruct Q4_K_M 实际生成。捕获的模型请求与各自输入账本逐字节相符，C.2 重建的未压缩输入 SHA 与 C.1 实际派发内容相符。[冻结设计](core/CORE_C2_DESIGN.md) · [语料及独立金标](../integration/fixtures/core_c2_holdout.json) · [十轮原始账本](verification/core-c2/c1-synthetic-parents.json)

| 指标 | 未压缩 | 选择抽取式摘要后 |
| --- | ---: | ---: |
| 最终 messages UTF-8 字节 | 9944 | 4203 |
| 完整聊天模板的原生输入 Token | 3161 | 1171 |
| 模型输出通过结果 Schema | 是 | 是 |
| 本题答案中列出的日期及数量 | 0/4 | 2/4 |
| 本次追加至观察到终态 | 15.59 秒 | 6.04 秒 |

固定题共 **12 项**，覆盖两个版次、日期、带单位的数量、未决信息、用户否定约束和相反意见。摘要覆盖 **12/12**，全部 44 个命中位置可回溯。检查器从 8 个唯一条目展开 10 轮的角色与顺序，逐字节对照原用户消息、模型草稿和当次实际选取的资料；无额外无出处条目。当前必要来源亦实际进入最终请求。该固定题节省 **62.95%** 原生输入 Token，达到预登记的 20% 门槛。短前缀的相反结果也保留，单轮故障夹具从 646 升至 677 Token。[金标逐项结果和父引用](verification/core-c2/summary-and-gold.json) · [原文请求与回答](verification/core-c2/native-original.json) · [压缩请求与回答](verification/core-c2/native-packed.json)

未压缩回答称已列出日期和数量，正文未给出这四项。压缩回答给出新版的 2032-04-16 和 11 卷，漏掉旧版的 2032-04-09 和 17 卷。两者均未完整回答该题。这是一个固定题的实际输出，尚无总体回答正确率或独立自然人盲评。C.1 的多来源漏答、相互矛盾及输出截断样本继续进入 C.3。[C.1 既有原始记录](verification/core-c1/joint-model.json)

环境为 WSL2、i9-14900HX、Go 1.26.8、PostgreSQL 18.6。单次准备摘要 20.6 ms。五轮交替顺序独立重算原生模板及词元，中位数分别为 5.66 和 3.86 ms。摘要数据库字段实占 3414 字节。服务进程 RSS 在本组操作前后为 14224 和 19016 KiB；采样窗口包含校验、数据库往返与派发。原始数据附进程 I/O 计数，未单独归因机器级 CPU、模型或数据库内存。每组只有一个实际生成样本，响应时间仅供复算。[环境](verification/core-c2/environment.log) · [资源记录](verification/core-c2/paired-measurements.json) · [五轮原始时延](verification/core-c2/native-recount.json)

## 联合验收

| 验收项 | 结果及证据 |
| --- | --- |
| 摘要版本、失败与原始记录 | 同键同前缀可重放，更改前缀拒绝。拒绝不完整前缀。审计故障返回 500，新摘要回滚，原始对话保持一致。原输入身份、方法、父版本、摘录区间、草稿身份及历史导入省略原因均可检查。[联合故障记录](verification/core-c2/migration-and-faults.json) |
| 跨会话授权 | 核对项目、两个私有会话所有者、当前成员代次、固定摘要版本及所有传递依赖。其他身份或项目不可读；派发期间撤权后丢弃迟到结果，旧授权派生的记录持续拒绝。重加成员或重新签发授权均不能复活旧权限。导入前的独立消息可分页读取。[逐项 HTTP 结果](verification/core-c2/reuse.json) |
| 来源分类和复核 | 普通制品、登记事实、观察、具名复核按不同类型固定。历史复核取其修订时的证据集合，保留支持、反驳和旧单证据关联。第二个获授权的私有会话实际收到四类出处，所得结果保留草稿身份。该用例使用确定性回复与真实 Tokenizer；复核账号是工程夹具。[两次调用及五项拒绝](verification/core-c2/typed-projections.json) |
| 预算、取消、重启 | 必要资料超窗时保存拒绝原因，外发 0 次。带摘要的调用在派发后被取消或经历主服务崩溃，各仅发送 1 次，状态为 unknown，无迟到草稿。重启和恢复均未补发。派发前损坏本地或导入摘要的父制品，各以 input_changed 终结，外发 0 次。[联合故障记录](verification/core-c2/migration-and-faults.json) · [文件损坏用例](verification/core-c2/output-lifecycle.json) |
| 输出归档、失败及范围读 | 90,196 字节的合成私有 HTTP 响应分三段复原，整件及片段摘要一致。95,700 字节的项目文档和既有 R.1 实验产物按原版本、执行出处读取。验证模型截断、传输中断、配额、写盘失败、审计回滚及 GC 回收。完整接收后无法落盘时仍记录长度、摘要和失败原因；未登记的新响应正文可能无法恢复。已登记原始资料可继续读回。[原始结果](verification/core-c2/output-lifecycle.json) · [R.1 产物及派生关系](verification/core-c2/migration-and-faults.json) |
| 数据库与 Blob | 基础 9，固定上下文组件 2→3。使用从历史提交构建的程序产生 R.1、C.1 数据。验证有活动客户端时拒绝切换、DDL 失败回滚、重复迁移、旧 C.1 的 serve/migrate 拒绝。升级前后分别恢复至独立目标。升级后比对 9 张表的全行摘要、4 个文件对象和实际 HTTP 读回，含授权派生调用。缺少私有对象的备份在恢复时整事务回滚；损坏的清单组件无法通过备份或 GC 检查。[迁移及恢复](verification/core-c2/migration-and-faults.json) · [运维契约](core/CORE_C2_API.md) |
| 真实浏览器 | Chrome 在实际服务上登录、刷新账本、用键盘展开父消息及固定出处。断线后隐藏私有资料；收到撤权事件后，即使独立读取仍在等待，也先移除原内容。客户端仍有轮询发现事件的时间窗。[测试输出](verification/core-c2/browser.log) · [父消息截图](verification/core-c2/browser/history-provenance.png) · [撤权等待截图](verification/core-c2/browser/history-revoked-pending.png) |

## 源码与复算

- 来源验证与摘要实现见 [Context Manager](../internal/contextmanager/history.go)、[原消息及父来源](../internal/coreb/history.go)、[原生计数与输入账本](../internal/coreb/history_ledger.go)、[跨会话授权](../internal/coreb/history_reuse.go)及[依赖检查](../internal/coreb/history_dependencies.go)。
- 模型原始回执、归档事务、读取和清单见 [Provider](../internal/agentruntime/contract.go)、[输出提交](../internal/coreb/output.go)、[范围 API](../internal/server/lifecycle_outputs.go)、[备份恢复](../ops/blob_backup.py)及[组件迁移入口](../internal/coreb/c2_schema.go)。
- 命令从仓库根目录运行，使用非 root 的 Linux/WSL 环境和受限环回服务。下列 LLAMA_SERVER 与 GGUF 分别指向 C.1 已固定摘要的 llama.cpp 程序及 GGUF；设置 PGBIN 为 PostgreSQL 的 bin 目录。Windows 创建的 worktree 在 WSL 中运行旧提交回放时，须将 GIT_DIR 映射到该工作树的实际 Git 目录，GIT_WORK_TREE 指向当前仓库。

```sh
out=docs/verification/core-c2
go vet ./...
go test -race -count=1 ./...
python3 integration/core_c2_joint.py --server "$LLAMA_SERVER" --model "$GGUF" --out "$out"
python3 integration/core_c2_outputs.py --out "$out/output-lifecycle.json"
sh integration/verify_v041.sh
python3 integration/core_a_acceptance.py
python3 integration/core_b_acceptance.py --out "$out/regressions/core-b-after-projections.json"
python3 integration/core_b_revocation.py
python3 integration/core_c1_corrupt_recovery.py
python3 integration/core_c1_sources.py --out "$out/regressions/c1-after-projection.json"
python3 integration/core_c1_tokenizer.py --server "$LLAMA_SERVER" --model "$GGUF" --out "$out/regressions/c1-native.json"
npm --prefix frontend run build
npm --prefix frontend run lint
npm --prefix frontend test
python3 integration/browser_core_c2.py --windows-browser --server "$LLAMA_SERVER" --model "$GGUF" --out "$out/browser"
python3 integration/browser_core_c1.py --windows-browser --server "$LLAMA_SERVER" --model "$GGUF" --out "$out/regressions/browser-history"
```

上述检查均通过。[Go race](verification/core-c2/go-race.log) · [版本短回归](verification/core-c2/regressions/verify-v041-projections.log) · [工作流](verification/core-c2/regressions/core-a-projections.log) · [会话](verification/core-c2/regressions/core-b-projections.log) · [C.1 原生计数](verification/core-c2/regressions/c1-tokenizer.log) · [前端与网关测试](verification/core-c2/frontend-tests.log) · [C.1 浏览器](verification/core-c2/regressions/browser-history.log)。首次旧版回放因 WSL 无法解析 Windows worktree 路径失败，开发中的一次并行复跑遇到未写完的错误类型；两份原始失败日志及修正后的完整回归均已保留。[首次回放](verification/core-c2/regressions/verify-v041.log) · [中途复跑](verification/core-c2/regressions/verify-v041-rerun.log)

C.3 应分别评价输入保留、选择正确性、模型对证据的解释及回答完整性。当前限于固定来源、明确授权的同所有者私有会话和本地部署。真实问题分布、C.3 大规模容量矩阵、更多模型及独立人工评审尚待验证。全部 G0–G8 策略与既有原始验收沿用原记录。
