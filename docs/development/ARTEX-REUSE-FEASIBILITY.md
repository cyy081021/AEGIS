# ARTEX 复用可行性核实

2026-12-08。**外部模型调用 0**。只读核实，未修改 ARTEX 工作树。

## 1. 可达性与版本

| 项 | 实际 |
|---|---|
| 路径 | `/mnt/e/codex thing/artex协同/ARTEX`（WSL 视角） |
| HEAD | `cf1a0d59b43a554d898b71595ceb30d88743e4cc` — **与原包固定的提交一致** |
| 分支 | `main` |
| 工作树 | **有未提交修改，且正好在 native 链路**：`scripts/native_runner/main.py`、`gdb_mi.py`、`native_runtime.py`、`deploy/native-lab/*.json`、`testdata/reverse/native/*.c` |

**注意**：HEAD 是固定的，但当前工作树不等于该提交。复用前必须确认用哪一份。

## 2. native 工具链：已在本机且可运行

镜像 `artex-native-lab:bookworm-patched-review` → ID `3d6f2e5ae0ab`，
与 `deploy/native-lab/toolchain.lock.json` 的 `local_image_id`
（`sha256:3d6f2e5ae0ab60a4c4cfcd8d49f5d65976327471222f696b259c05eca04c1963`）**完全一致**。

实跑验证（`--network=none --read-only`）：

```
gdb --version      → GNU gdb (Debian 13.1-3) 13.1   exit 0
readelf --version  → GNU readelf (GNU Binutils) 2.40 exit 0
artex-ptrace-probe → exit 0
```

镜像本身也是按硬约束做的：

```dockerfile
FROM public.ecr.aws/docker/library/debian@sha256:734a72b3…
RUN apt-get install gdb=13.1-3 binutils=2.40-2 gcc=4:12.2.0-3 libc6=2.36-9+deb12u14 …
USER 65534
RUN chmod 0555 /work /work/deps /work/loader
ENTRYPOINT ["/bin/false"]
```

基础镜像按 digest 固定、包按版本固定、以 nobody 运行、工作目录只读、
默认 entrypoint 必须显式覆盖。**复用这个镜像比自己搭一套更可靠。**

本机 Docker 可用：`29.1.3`，守护进程可达。

## 3. 复用的真实形态：不是单个二进制

包引用的那几处：

| 文件 | 规模 | 作用 |
|---|---|---|
| `scripts/native_runtime.py` | 6 行 | 只是 `from native_runner.main import serve` 的入口垫片 |
| `scripts/native_runner/main.py` | **1909 行** | 真正的 runner，stdio 协议，内部 `subprocess` 调 Docker |
| `scripts/native_runner/gdb_mi.py` | — | GDB/MI 驱动 |
| `server/reverse_runtime.go` | 539 行 | ARTEX 侧装配与工具发现 |
| `server/reverse_native*.go` | 651 + 395 行 | ARTEX 侧会话与工具面 |
| `deploy/native-lab/` | 5 个文件 | Dockerfile、seccomp、ptrace probe、toolchain lock |

profile 形状（`scripts/native-runtime-profiles.example.json`）：

```json
{"engine":"docker-native","command":"python3","args":["…/native_runtime.py"],
 "settings":{"image":"…@sha256:…","network":"none","read_only_root":true,
             "max_duration_ms":900000,"max_stream_bytes":16777216,
             "max_io_bytes":65536,"enabled":false,"fuzz_enabled":false}}
```

**所以它是「宿主子进程 + Docker 容器」，不是 AEGIS 现在那种「fd 固定的单个可执行文件」。**

## 4. 三处预算与隔离错配

| 维度 | ARTEX native | AEGIS `r1fixture` |
|---|---|---|
| 启动方式 | `python3` + 参数（需 fork/exec） | `/proc/self/fd/3` 固定二进制 |
| 时长上限 | **900,000 ms（15 分钟）** | **10,000 ms**（默认 3,000） |
| 输出上限 | **16 MiB** | **1 MiB** |
| 写文件 | 容器内可写层 | `RLIMIT_FSIZE 0`（完全禁写） |
| 网络 | 容器 `network: none` | 子进程禁 socket |
| 额外依赖 | Docker daemon | 无 |

**这解释了为什么这四个领域接不进来**：不是缺设计，是 AEGIS 的执行层托不住这种工具形态。

## 5. 包里的路径有一处过时

包引用 `integrations/tools/semgrep_mcp.py:14`，实际在
**`profiles/runtime-handoff-v0.4.0/integrations/tools/semgrep_mcp.py`**。
版本化 profile 目录里，不在仓根。

## 6. 复用建议（未实施）

最小可行路径是给 AEGIS 的 Execution 增加**一类新的执行声明**，而不是改 `r1fixture`：

1. 声明 `command` + `args` + `image` + `seccomp` + 时长/输出上限，**全部由部署拥有**，
   并纳入现有 `ToolDeclaration.Digest()`（改任一项就不能复用旧授权）。
2. 保留现有 `r1fixture` 行为不变——内置 fixture 继续走 fd 固定二进制。
3. 第一条接入对象就用 ARTEX 的 `native_runtime.py` + 已存在的
   `artex-native-lab:bookworm-patched-review`，不做新镜像。

这样得到的是**二进制领域的真实工具**（gdb、readelf、ptrace、后续 AFL++），
而不是又一层文本。

## 7. 尚未核实

- ARTEX runner 的 stdio 协议细节（`serve()` 的请求/响应形状）能否直接对上
  AEGIS 的 `protocols/*.json` 表示。
- `fuzz_enabled: false` 默认关闭；AFL++ 那套（`artex-afl:bookworm-4.04c-review`）
  未测。
- ARTEX 工作树的未提交修改是否影响 native 行为。
- ARTEX 的 `server/` 侧 Go 代码是否必须一并复用，还是只用 `scripts/` 下的 runner 即可。

原始材料：`/mnt/e/codex thing/artex协同/ARTEX`（`scripts/native_runner/main.py`、
`deploy/native-lab/`、`scripts/native-runtime-profiles.example.json`）、
本机 `docker images`、`docker run --pull=never --rm --network=none --read-only`。
