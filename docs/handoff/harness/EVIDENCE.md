# 证据、分支与归档口径

## 如何找到当时真正受测的代码

| 阶段 | 受测或归档身份 | 从何核对 |
| --- | --- | --- |
| Core-0 与 Core-A | `86055b4` 冻结方案，`c9d36ba` Core-A 验收 | `docs/core/CORE_ACCEPTANCE_SPEC.md`、`docs/VERIFICATION-CORE-A*.md`；历史分支精确 SHA 在 `git-branches.json` |
| 固定文档与研究数据 | Core-C.0 `39e492d`，R.1 `09edfa8`，C.1 `83c5429`，C.2 `f1299c2` | `docs/VERIFICATION-CORE-C0.md`、`VERIFICATION-CORE-R1.md`、`VERIFICATION-CORE-C1.md`、`VERIFICATION-CORE-C2.md` |
| Core-C 质量与 Selector | `dev/context-llm-selector`；保留 G0–G8、T0–T4、Flash 与 Qwen 历史 | `docs/CORE_C_CLOSURE_REVIEW.md`、`CORE_C_FINAL_HOLDOUT_REVIEW.md`、`CORE_C_FINAL_AB1_LIVE.md`、`VERIFICATION-CONTEXT-SELECTOR-TRADEOFF-LIVE.md`，逐题原始数据在 `docs/verification/` 对应目录 |
| 双线公共内核 | I01 `33ebc0c`；B07 + A09.1 `3587a12`；v11 联合锚点 `17b2e35`，B09 收口 `01dfe65` | `docs/VERIFICATION-INTEGRATION-A01-B01.md`、`VERIFICATION-CONTEXT-A09.1-B07-JOINT.md`、`VERIFICATION-B09-JOINT.md` 及 B06–B11 矩阵 |
| Workflow v4 与恢复 | B10/Track-C02 共同 `56adcb4`；B11/Track-C02.1 共同 `d7c7727` | `docs/VERIFICATION-B10-JOINT.md`、`VERIFICATION-B11.md`、`VERIFICATION-TRACK-C02.1.md`。联合运行和恢复按对应数据库、二进制与分母理解 |
| 签名资料工程 | v14 最终共同应用 `71da7587310d8f8910c1ea9e9c3f3636ae9615aa`，联合归档 `52bf11dea9960367ff2478ebccc7c07442ba0c46`，Track-C 验收 `0ad1ffd0e178a0f90ecbfd20ad676f41a998016c`，A 最终续签核 `9278a5873ee9bec06569fc57816065df6abe1db2` | 从 B12 专项分支读取 `docs/VERIFICATION-B12-AUD017.md`、`VERIFICATION-TRACK-C-AUD017.md`；对应实体包、索引和停止边界见下表 |
| Quartz 与专项收口 | 预检 `3548b010ccedd2a37924bce7d17f9e2e25c2a2bb`；试验归档 `9b038d28d7b46f801eb7dad8904db21bafcb300b`；AUD-020 决定进入需求驱动维护 | 包内 `EVIDENCE/quartz/`、`EVIDENCE/reports/VERIFICATION-B12-AUD019-QUARTZ.md`，以及专项分支的数据目录 |
| Track-C 固定导出器 | 受测应用 `70b9d54cf5743884e4dbe602d9355a05ac8b4332`；较晚证据 `9a7d0ca2330b077a001878de32108b13f38680af` | `EVIDENCE/reports/AUD021_TRACK_C_CLOSEOUT.md`、`AUD022_TRACK_C_PROVIDER_AUTH_BLOCK.md`、`VERIFICATION-TRACK-C-EXPORT-V1-COMPARISON-02.md`，保留 401 首发与成功的独立后续尝试 |
| 最新联合工作台 | Track-C `3eeb4801a670c2fdd1d235030b0f3835f1fdeb40`、A `7e231dd5695fc527786184e1bdb1e01f031df1f9`、B `7b663bd0ecbe2a1d06e91e78264a7fe7a3e0f1c0`；联合受测 `aa0a0928794095cb81e84e626e862924f58af376`；归档 `21e00901ae4e13f4a0c3782b36cffe76687e5eb3` | `docs/VERIFICATION-COMPOSABLE-RESEARCH-WORKBENCH.md` 与 `docs/verification/composable-research-workbench/final-joint.json`；实物已收在包内 |

代码线与证据线有分叉。联合工作台与 B12 验收分支的共同祖先为 `71da758`。交接包完整保留 70 个原始本地分支引用，7 个原分支尖端不在联合候选的祖先链上；用 `git show archive/<分支>:<文件>` 直接取归档。按日期最大或把所有证据分支合入产品均不能确定正确生产代码。各分支的精确 SHA 和是否为候选祖先见 [Git 分支清单](git-branches.json)。

## 数字各自回答的问题

| 实验 | 可依据的结果 | 证据边界 |
| --- | --- | --- |
| Core-C 120 题静态选材 | 120 个文档族、英中各 60 题；三策略规范候选均覆盖 110/110。G8 最终规范遗漏 59/110、无答案误选 16/40 | 分母含义分别是来源位置、题目。工程追溯有效，自动选材未达冻结门槛 |
| 120 题完整资料 A / 按需读取 B1 | A、B1 可交付完整正确分别 76/80、36/80；所问事实分别实收 125/125、56/125；B1 规范来源遗漏 60/110 | 同题对照。云端经评测桥的历史结果按原路径登记；此处不可外推到新部署 |
| Selector 活体取舍 | 取舍组完整证据覆盖 30/30，同条件 G8 为 20/30；整批充分且完整发布 31/36，低于冻结 90% 门槛 | 模型判断、实际选集、最终答案三个层面分别评价。三道冲突题的原始 partial 继续保留 |
| Quartz A/B/C | 模型、资料条件交付及结构均 3/3；A 达无来源判据。B/C 漏答 48 箱并误报冲突，完整质量 0/2；3 次本机生成，1153 输入 Token、149 生成 Token | C 的签名身份、固定版本、独立 grant 代次、T1 原始回执、T2 唯一发布判定及合法消费取得限定证据。B/C 实际请求正文与助手正文分别相同，完整 HTTP 回执各自独立。单样本无法区分模型能力与提示语的因果贡献 |
| 固定导出器两版 | 两个冻结版本分别有实际模型、实际工具、后续模型读取；各自针对同一缺字段样本的后续判断有据可查。v1 成功尝试是两次真实生成、一次固定执行 | 两个版本属于同一种任务。正常样本 P1、第二种任务的完整真实反馈、通用组合能力与专业签收仍待验证 |
| 最新工作台 | 两条 Chromium 读路径，含真实 PG／Go、真实固定计数原件与人工复核入口。私有草稿夹具准备有 4 条确定性回复及 2 次固定执行，浏览器读阶段附加派发和执行 0，Finding 为 candidate | 另一普通资料浏览器夹具单列为 1 次固定执行、0 个 Invocation。此候选的真实模型生成 0。最终联合测试是前端 23 项、Gateway 6 项；B 单线的 22/6 与初次联合版本的 20/3 各有原记录 |

## 包内实物与校验

| 资料位置（从解压目录起） | 内容及本次实际复核 |
| --- | --- |
| `EVIDENCE/joint/` | 按最终联合 Git 索引逐个校验并复制全部 6 项。原受测 Linux ELF 的 SHA-256 为 `2e86f3b52664de268ed1b22f0c057221b6c2329f05578030eae779447f8d1b0d`。其余为两份原 JSON 和桌面、移动、私有引用三张原截图 |
| `EVIDENCE/track-c/review-brief-04.json` | Track-C 后端的真实隔离库轨迹，255670 字节，SHA-256 `429427adfef469ae5de82470e58ad96b09da729c077c0dc88f07c8757644227f`。其中模型回复属于确定性夹具 |
| `EVIDENCE/quartz/AUD020-B12-Quartz-evidence.zip` | 34 项运行原件与原 SHA256SUMS，ZIP 自身 `a7e70bee0d1ffea83e9187db0e6aa2f7fc1e896fbdef370a9b9f257d165838b3`。本次逐项对比原提交中的 Git 字节，而非只校验压缩包 CRC |
| `EVIDENCE/audit/AUD018-A-line-supplement.zip` | 两份内层清单分别 26 项和 13 项，共 39；外层 43 项另含报告和清单。两层均可复算。协调侧 39/39 与原监察自身复算归属保留 |
| `EVIDENCE/isolated-pairs/` | 5 个自制、停写的实验室数据库与 Blob 实体配对包，由 B12 `pair-index.json` 固定。1 个 v13，4 个 v14，覆盖 inline／Blob 的 T1 和 T2。已对 DB 摘要、大小、存储 ID、清单及 7 次 Blob 对象出现逐件对账 |
| `EVIDENCE/reports/` | A/B/C 联合、B12、Track-C 和后续固定导出器的原报告副本，路径到 Git 提交的映射见 [报告出处](report-sources.json) |
| `EVIDENCE/local-working-copies/` | 原最外层目录并非 Git 仓库。保留可见的 6 份零散源码／资料副本及其路径和摘要，未叠加到产品。参见 [外层文件](outside-repository.json) |
| `EVIDENCE/checks/` | 本次离线构建与测试、首次缺夹具日志、最终完整源码日志、空库服务与 200/401 结果、验包说明。运行原件与交接复核分别归档 |

旧资料边界仍然有效。V08 历史签名恢复实体缺件；后来制作的 5 个核对包各有其运行身份。Track-C02.1 旧 43 项原件的执行侧／协调侧核对和监察方是否独立复算各按原回执记。Quartz 34/34 本次离线核对与构建侧交接也不能替代监察独立复算或自然人签收。参考 `docs/core/AUD005_E01_TRACK_C021_EVIDENCE.md` 及 B12 归档。

## 覆盖范围

快照时原 Git 库有 70 个本地头、273 个由其可达的提交、7,974 个文件对象；43 个已登记工作树均已检查为干净。联合候选跟踪 7,099 个文件。Bundle 还包含本次交接专用的单个文档提交。选取的是已提交项目历史和明确列出的包外实物；旧目录里的临时 build／依赖缓存、模型权重、Git 登录凭据、运行中数据库和账号配置留在原环境。孤立不可达提交、reflog 和临时数据库没有被当成项目史。机器清单记录原路径和已知例外。

源 Git 历史的口令外观检查覆盖提交消息、全部可达 blob 和内嵌 gzip／ZIP 成员。格式化探测仅能识别已检查的模式，不构成对所有隐私内容的保证。此包含完整私有源码、实验记录及合成隔离库，应按项目私有资料保管。

## 本次额外离线复算

按各自 Git 提交的文件字节，已复核 Track-C AUD-017 原件 63/63、A 线两份内层清单 26/26 与 13/13、Track-C 导出器 v1 后续尝试清单 3/3，以及本轮 A 线 Context 清单 6/6。重复出现在不同报告里的试验保持原分母。这是交接执行侧的复算。[分线清单与摘要](line-evidence-checks.json)

GitHub 已由用户指定为公开。经认证的设置回读为 public，未登录项目页显示公开，匿名 Git 返回 B 分支和准确提交，匿名下载 go.mod 的字节也与该分支的 Git blob 一致。匿名元数据 API 当时返回配额用尽的 403。此次只变更仓库可见性，本地离线包仍由用户自行保管。[远端核验记录](public-remote.json)
