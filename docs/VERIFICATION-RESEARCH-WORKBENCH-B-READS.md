# 研究工作台 · B 线私有运行与复核读取

## 接线范围

B 线工作树在 d2ac6ae796c1e580144a3c123b76ae9818959934 上推进。服务端配对使用三线候选 897c235d35c399e7666418595394df3e687d5116 构建的 Go 可执行文件。其 SHA-256 为 2e86f3b52664de268ed1b22f0c057221b6c2329f05578030eae779447f8d1b0d。适用接口来自 Track-C 的 3eeb4801a670c2fdd1d235030b0f3835f1fdeb40。共同候选分支没有被改动。

- 我的研究运行按项目服务端游标列出当前发起者和成员代次可见的既有运行。选择另一运行时清除前一运行界面的执行、制品和 Finding 选择。
- 已选运行请求权威复核摘要。显示被接纳结果的契约、来源 Invocation、快照、模型判断、陈述、条件、未决事项和停止依据。仅服务端草稿存在时展示可复核内容。空草稿、权限错误和修订冲突分别显示。
- 引用显示固定对象和版本、实际区间、摘要及执行出处。预览从固定引用区间起点读取，在 16 KiB 页面上限内保持原区间，较大引用只显示有界前缀。制品读取和执行收据沿用各自的项目权限。
- Gateway 对运行列表、详情及复核草稿的 GET/HEAD 响应使用 private, no-store，并在返回缓冲数据前重验原 Web 会话，延续既有固定输入路径的保护。

## 工程验证

| 验证项 | 实际结果 |
| --- | --- |
| 前端构建、Lint | 通过 |
| Vitest、Gateway | 22/22、6/6。Gateway 覆盖固定输入及三个研究读取路径的在途会话更替。 |
| 已接纳草稿 | Chrome 使用真实 Go 和独立 PostgreSQL 读取最终模型陈述、Invocation 和绑定来源。实际 19 字节 stdout 引用的预览范围与摘要相符。 |
| 没有草稿与失效草稿 | needs_evidence 返回 draft:null。试验库会话 revision 改变后返回 409，旧草稿不再显示。 |
| 角色隔离 | 另一编辑者的列表为空，直读草稿为 404。viewer 访问列表为 403。浏览器同时核对项目运行列表的下一页和 private, no-store 响应头。 |
| 派发与审查 | 隔离准备使用 4 个确定性 stub 回复及 2 次既有固定计数夹具执行。浏览器阶段新增 Invocation 和执行均为 0。真实模型生成及付费为 0。Finding 保持 candidate。 |

实测用例通过 integration/workbench_review_b.py 启动。传入上面的候选后端、冻结的本地 tokenizer 部署及输出目录。请求本机生成路由由确定性 fixture 响应，模型文件仅用于复用真实模板和 token 计数。浏览器阶段没有写入，测试的 409 由外围脚本调整隔离数据库内的修订来触发。

[前端日志](../../../work/research-workbench-b/review-reads/frontend-final.log) · [最终浏览器日志](../../../work/research-workbench-b/review-reads/run-02.log) · [隔离草稿与验证证据](../../../work/research-workbench-b/review-reads/run-02/browser-read-evidence.json) · [实际浏览器截图](../../../work/research-workbench-b/review-reads/run-02/review-brief.png)

本次接线仅交付普通固定研究的读取。草稿进入人工复核仍由用户选择既有 Finding。通用任务创建、组合启动、跨轮编排、自动 Finding 确认、专业签收和实际模型质量各自维持原验收状态。数据库、工具能力、授权含义和生产部署未改变。
