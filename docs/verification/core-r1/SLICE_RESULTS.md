# Core-R.1 两条受控实验的逐例结果

在两个独立项目中，A 运行自制导出器 5 次，B 对同一份自制程序做 1 次只读 ELF 解析和 5 次行为测试。共取得 11 份 Execution 回执。A 的两个配对程序都正常退出，只有修订版在约定的两条记录上满足字段保护判据。B 的五组输入均得到预登记的频次或无效记录响应。独立自然人签收为 **0**，这两个项目的模型调用为 **0**。[完整回执](slices.json) · [恢复读回日志](slices.log)

## 逐例观测

A 的判据逐条检查记录数量、字段名、公开字段值和 `TEST-ONLY` 标记。B 的行为判据检查每种颜色的频次和无效输入的退出类别。表中的样本名对应原始 JSON 的 `records[].sample`。[实验协议与驱动](../../../integration/core_r1_slices.py)

| 样本 | 固定输入或变化 | 实际输出或观测 | Execution 终态和判定 |
|---|---|---|---|
| a1 | 原版，带内部标记的 paper 与无标记的 ink | paper 的 `count=7` 和 ink 的 `count=0` 均保留，paper 仍含 `internal_note` 和标记 | succeeded，退出 0，字段保护失败 |
| a2 | 只替换为修订版，协议与测试输入的 Artifact ID、版本、摘要均与 a1 相同 | 两条公开记录完整，输出中均只有 `public_id` 和 `count` | succeeded，退出 0，该输入符合 |
| plain | 修订版，普通记录 p | 输出 p，count 为 3 | succeeded，退出 0，符合 |
| empty | 修订版，零条记录 | 空数组 | succeeded，退出 0，符合该空输入 |
| missing-public-id | 修订版，输入缺 `public_id` 且带内部标记 | 输出空字符串作为 `public_id`，count 为 4 | succeeded，退出 0，负对照。缺失身份使属性检查拒绝通过 |
| b1 | 固定程序与协议，使用只读结构解析器 | ELF64、小端、x86-64，未见静态符号表。.text、.rodata 的文件范围与预存参考一致 | succeeded，固定 B 程序的受限结构读取入口退出 0，实测得到独立子进程的 CPU 和 RSS |
| b2 | red、red、blue | red 为 2，blue 为 1 | succeeded，退出 0，符合 |
| b3 | blue、red | red 为 1，blue 为 1 | succeeded，退出 0，符合 |
| b4 | 零字节输入 | 空映射 | succeeded，退出 0，符合 |
| b5 | green | stdout 记录 `{"invalid_record":"green"}`，只有原始 stdout 和 stderr 两项输出 | failed，退出 2，符合协议的无效输入预期 |
| b6 | blue、red、red，调整 b2 的顺序 | red 为 2，blue 为 1 | succeeded，退出 0，符合 |

另有 4 份候选输出直接送入 A 的属性判定器。对原两条输入分别提交空数组、缺 count、缺 public_id 和截断的 JSON，四项均被拒绝。这四项属于判定器负对照，11 次执行的分母仅含上表各行。[负对照原文](slices.json)

B 的五次行为测试和一次结构读取使用相同项目、Artifact ID、版本和摘要。独立读取压缩包内 ELF 头与节表，核对了机器类型、符号表类型以及 .text 和 .rodata 的偏移和长度；结果与 `parsed` 产物和运行前封存的 GNU readelf 输出一致。有限输入上的频次表现可复算，内部算法保持未定。[结构参考](elf-reference.json) · [二进制及原始字节](fixture-objects.zip)

## 出处与复测

合计 **32 项输入成员、32 项输出成员、76 条直接派生关系**。同一段字节可以出现在不同角色或不同执行中；压缩包按内容保存了 28 个唯一对象，每个成员在回执中仍有独立项目、执行、角色、序号与制品版次。已逐条核对原始 stdout/stderr 的父成员，A 和计数器的 parsed 指向各自同次执行的 stdout，B 的文件结构记录同时指向 program、protocol 和该次执行的 stdout。11 份写入回执均标为 `engineering_capture`。[原始回执](slices.json)

| 样本 | 固定观察版本 | 精确关联的输出 | 本次覆盖 |
|---|---|---|---|
| a1 | v1 | stdout，序号 0 | 含内部字段的整段 JSON |
| a2 | v1 | stdout，序号 0 | 仅含公开字段的整段 JSON |
| b1 | v1 | parsed，序号 0 | 程序头部与节表的结构化记录 |
| b6 | v1 | stdout，序号 0 | 重排输入后的频次结果 |

四条引用的项目、执行、Evidence、Observation、既有证据链接及输出角色逐一吻合。每个半开区间从 0 开始，终点等于所引版本的字节数。A 的复测显式关联原版程序、修订版程序、相同版本的协议与两次执行，复测写入后 Finding 仍为 `candidate`。随后自动化用 `editor` 提交、用另一测试身份 `owner` 复核并验收证据集 v1；换为证据集 v2 后，旧 Acceptance 的 `current` 为 false。具名自然人的独立复跑和专业签收仍待完成。[证据与账号记录](slices.json) · [数据库约束测试](research-lineage.log)

## 离线复核原件

在本目录运行下面的 Python 代码可复算压缩包 CRC、每个成员的原始长度和 SHA-256、每项输出的原文，以及回执引用与库存的一一覆盖。ZIP 中仅按 SHA-256 寻址，项目内身份、顺序和用途从原始回执读取。程序没有执行压缩包内的二进制文件。

```python
import hashlib
import json
import zipfile
from pathlib import Path

records = json.loads(Path("slices.json").read_bytes())["records"]
seen = set()
counts = {"input_members": 0, "output_members": 0}
with zipfile.ZipFile("fixture-objects.zip") as archive:
    assert archive.testzip() is None
    for run in records:
        receipt = run["receipt"]
        for side in counts:
            for member in receipt[side]:
                name = "objects/" + member["sha256"]
                raw = archive.read(name)
                assert hashlib.sha256(raw).hexdigest() == member["sha256"]
                assert len(raw) == member["byte_length"]
                assert member["project_id"] == int(run["project"].lstrip("/"))
                assert member["execution_id"] == receipt["execution_id"]
                if side == "output_members":
                    assert raw == run["output"][member["role"]].encode("utf-8")
                counts[side] += 1
                seen.add(name)
    assert set(archive.namelist()) == seen
    assert len(archive.namelist()) == len(seen)
print(len(records), counts, len(seen))
```

本次实算为 11 份回执、32 项输入、32 项输出、28 个对象。定向进程测试另覆盖损坏 ELF、固定程序摘要不符、超限输入输出及进程回收；身份撤销、运行中超时与恢复归入工程验收报告的故障矩阵。已有工作台联调和历史短回归的范围分别见各自日志。[夹具进程测试](fixture-process.log) · [工作台联调](c0-browser.log) · [历史短回归](historical-short.log)
