# DeepSeek Flash A 组运行准备

正式批次已完成。实测结果与原始回执见 [Flash A 组验收](FLASH_A_RESULT.md)。

用户已授权 8 道 A 组完整资料题及 2 条合成校准，合计最多 10 次生成请求。在 `250109e8cf927c1602761fd230d4fb48d6810a0d` 的冻结资料基础上，逐字节核对本地实收消息、实际请求摘要及必要文档。请求保持相同消息，仅采用官方 `deepseek-flash`、非思考模式及 JSON Object。原 Go `document-review@1` 校验函数用于评估原始云响应及引用。B/C 的运行计数独立。

分词使用 DeepSeek 官方 V4.1-Flash-1017 发布物，仓库修订为 `08c8657f02291e11b6f6b63e0e16014f8e748518`，两项文件摘要随清单登记。主请求本地计数 288–364，两个探针 224、255。计量为每条保留 512 个额外输入 Token，最长额度 876。两条探针均在计分题前完成。任何计量、身份、传输或接口错误使本轮停止，原始回执和派发意图继续留档。全批上限按 10 × 4,096 输入及 10 × 384 输出计算，使用高峰无缓存价时为 US$0.016896。仅调取公开分词资源，凭据阻塞期间的生成调用和生成账单均为 0。实际供应商计数及答案质量等待新回执。两次离线预检生成的清单 SHA-256 一致。模拟回执测试覆盖 10 条调用上限、校准失败停止、拒绝重复派发以及 Go 生产校验器拒绝越界引用。[预检清单](flash-a-preflight.json) · [供应商分词发布物](https://huggingface.co/deepseek-ai/DeepSeek-V4.1-Flash-1017/tree/08c8657f02291e11b6f6b63e0e16014f8e748518) · [价格](https://api-docs.deepseek.com/quick_start/pricing/)

运行器在进程或 Windows 用户环境中读取 `DEEPSEEK_API_KEY`，也接受位于仓库之外的用户管理凭据文件。批准范围在每次发送前由固定清单重建。凭据只进入官方端点的认证请求头，保存的账本无认证头。样本回复原文经过生产结果验证，统计中的答案表达匹配仍需结合原文语义复核。

在已配置凭据的 Windows 本机执行下列运行命令，然后由 WSL Go 环境验证生成的原始响应。本次批准只覆盖一个批次，正式证据目录为 flash-a-live。目录已存在时拒绝再次派发。存在已登记但缺回复的派发意图时，先核对实际用量和回执。

```powershell
& ../../work/a2-semantic-env/Scripts/python.exe -X utf8 integration/document_feedback_flash_a.py run --tokenizer-dir ../../work/flash-1017-tokenizer --out docs/verification/document-feedback/flash-a-live
```

```sh
python3 integration/document_feedback_flash_a.py validate --out docs/verification/document-feedback/flash-a-live
```
