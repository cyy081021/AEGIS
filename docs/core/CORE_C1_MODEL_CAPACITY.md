# 本地生成模型容量契约

Core-C.1 的 `llama.cpp-text-chat@1` 适配器在同一台机器上为文本 Conversation 计算实际输入容量。部署者指定 `AEGIS_MODEL_CAPACITY_FILE`、`AEGIS_MODEL_ENDPOINT` 和 `AEGIS_MODEL_ID`。项目请求只能选择已发布的 Manifest。该适配器的入口、报告及部署校验可在 [modelcapacity](../../internal/modelcapacity/capacity.go) 中核对。

### 部署文件

部署文件为 UTF-8 JSON。下面使用本轮已验证部署的数值，`model_path` 由部署人员改为本机 GGUF 的绝对路径。测试端创建文件前分别流式校验历史 GGUF 和 llama-server 程序的 SHA-256。

```json
{
  "version": "llama.cpp-text-chat@1",
  "model": "aegis-synthetic",
  "model_path": "/absolute/deployment/path/qwen2.5-0.5b-instruct-q4_k_m.gguf",
  "model_sha256": "74a4da8c9fdbcd15bd1f6d01d621410d31c6fc00986f5eb687824e7b93d7a9db",
  "template_sha256": "4e9918361c284a93880606d182d64da6a9fe97cdc1f5c5a78c1c8840444246fc",
  "build_info": "b12681-d141011c2",
  "context_window": 4096,
  "output_reserve": 768,
  "safety_margin": 64
}
```

启动时读取整个 GGUF 并核对摘要。模型词表、合并规则和特殊 Token 设置均位于该文件内，账本的 `tokenizer_ref` 因而固定到完整 GGUF。每次计量读取同一数字回环地址的 `/props`，核对文件路径、文件身份/大小/修改时间、别名、服务构建号、模板正文摘要及每个 slot 的实际窗口。部署文件以外的用户数据不能改变 URL、模板和生成设置。部署契约摘要覆盖配置版本、模型别名、GGUF、模板、构建号、窗口、输出预留和余量。端口和本地路径不进入摘要，便于按相同配置独立恢复。

部署者负责保护二进制、动态库、GGUF、文件权限及回环服务进程。运行时属性由该受信服务报告，未实施进程的密码学远程证明。运维应在服务停止后替换模型文件再重新校验。该版本的计数协议仅支持无工具的 `system/user/assistant` 文本消息和由本地 grammar 限制的结构化输出，新增服务构建、聊天模板或改变序列化方式的适配器须重复实收对照。

### 账本字段

- `messages_sha256` 使用传入的最终 UTF-8 消息数组原字节。服务端原生 `/apply-template` 生成包含生成前缀的提示词，`rendered_sha256` 对应其原字节。
- 原生 `/tokenize` 对完整提示词执行 `add_special=true, parse_special=true`。按顺序将非负 token ID 编为大端四字节整数，再求 `token_ids_sha256`。每段正文另以 `add_special=false, parse_special=true` 计量。整串计数减去各段正文独立计数所得到的 `template_boundary_tokens` 同时含模板开销和分段边界影响。
- 实际输入上限为部署窗口减输出预留再减安全余量。检查保留超限输入的精确计数及负的剩余容量，调用方据此决定是否省略可选项并重新计算最终消息。必要来源必须全部覆盖。计数器不执行文本截断。
- `count_mode=exact` 仅来自上述本机分词和模板。历史字节预算继续展示原单位。供应商 `usage.prompt_tokens` 是响应端的独立观测，拒绝派发、连接失败或未返回 usage 时保留缺失值。

### 可复算的验证记录

```sh
go test -race -count=1 ./internal/modelcapacity
python3 integration/core_c1_tokenizer.py \
  --server "$LLAMA_SERVER" --model "$GGUF" \
  --out docs/verification/core-c1/native-tokenizer.json
```

七组消息保存了完整渲染字符串、逐 Token ID、初始 Go 报告及可用的服务端用量。六次实际返回中，本地计数与服务端分别同为 33、49、48、41、41、3264。覆盖中英混排、emoji、组合字符、JSON 转义、字面角色标记、多轮历史和窗口边界。增加一个 Token 后计数为 3265，测试根据拒绝结果跳过生成。单 Token 输出预留用例另有真实生成记录。只验收输入容量及其观测，不将模型输出当作研究判断。

原生计数器另使用同一组四条历史消息顺序执行三轮，每轮 20 次。原始记录包括完整调用耗时、各 HTTP 阶段到响应头耗时、Go 分配字节及返回时的堆使用量。吞吐为样本数除以各调用耗时之和；P50/P95/P99 使用最近秩。结果只描述本机热计数路径。数据库持久化、来源选择、草稿生成及浏览器链路需查对应联合实测。[原始 Token 和性能数据](../verification/core-c1/native-tokenizer.json) · [复算程序](../../integration/core_c1_tokenizer.py)
