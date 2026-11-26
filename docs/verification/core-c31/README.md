# Core-C.3.1 复验资料

所有 HTTP 用例使用临时 PostgreSQL 和合成普通文档。本地 MiniLM 和 Qwen 使用原基线已安装的 encoder、模型权重、Tokenizer 与模板。生产服务仅绑定数值回环，模型调用转发器不落鉴权头。

在项目根目录的 WSL Go、PostgreSQL 和本地 encoder 环境中运行。Windows 工作树由 WSL 解析时，下面两个 Git 环境变量用于归档已知历史提交。服务器和模型文件沿用既有本地路径。每个新试次使用单独输出目录。

```sh
export GIT_DIR="$PWD/../AEGIS/.git/worktrees/AEGIS-Core-C3"
export GIT_WORK_TREE="$PWD"
S=../../work/v040-inference/runtime/llama-b12681/llama-server
M=../../work/v040-inference/qwen2.5-0.5b-instruct-q4_k_m.gguf
E=docs/verification/core-c31
O=$(mktemp -d)
go vet ./...
go test -race -count=1 ./...
sh integration/verify_v041.sh
python3 -u integration/core_c31_migration.py --out "$O/migration.json"
python3 -u integration/core_c2_outputs.py --out "$O/c2-output-lifecycle.json"
python3 -u integration/core_c3_historical.py --out "$O/legacy-retrieval"
python3 -u integration/core_c31_public_regression.py --out "$O/public"
python3 -u integration/core_c31.py --server "$S" --model "$M" --holdout integration/fixtures/core_c31 --out "$O/primary"
python3 -u integration/core_c31_variants.py --server "$S" --model "$M" --out "$O/variants"
```

复算现有盲评不需启动服务。重新生成模型输出时应重新评阅对应匿名材料。

```sh
python3 integration/core_c31_score.py --sealed integration/fixtures/core_c31 \
  --raw "$E/primary/holdout" --review "$E/scored/review.json" --out "$O/recomputed"
(cd "$E" && sha256sum -c SHA256SUMS)
```

| 文件 | 实测覆盖 |
| --- | --- |
| [Go race](go-final.log) · [短历史回归](short-retry.log) | 实际当前源代码、旧平台验收及旧接口。早期短回归运行中，组件 4 未列入原配对恢复识别范围，留底 [short.log](short.log) |
| [迁移证据](migration.json) · [配对恢复](migration-retry.log) | 旧二进制数据、DDL 失败回滚、旧写进程隔离、前后配对恢复的独立库 |
| [C.2 私有输出](c2-output-lifecycle.json) | 完整性、范围、成员代次、故障防护、配对恢复与库存缺失的拒绝 |
| [新版工程](primary/engineering.json.gz) | 真实多版查询、索引缺损与弃选并存、收据绑定、错项目与错身份、撤权及重授、旧 Profile 拒绝零来源、原生空引文资料不足、Provider 拒绝以及含零来源轮次的压缩重放 |
| [新题实收](primary/holdout) · [独立复算指标](scored/metrics.json) | 未揭晓前冻结的 14 道题、42 次生成。三个策略使用同一结构化范围，再检查各自按原生候选/选集/实收/答复的分母 |
| [单变量原始请求](variants) · [历史公开缺口](public-regression) | Qwen 固定模型及重复采样，另有真实 B2/B4 历史回归，附已知失败 |
| [验收报告](../../VERIFICATION-CORE-C3.1.md) | 明确门槛、版本与仍开放事项 |
