本轮记录：首次离线回放在 source stamp 阶段失败，尚未启动 AEGIS 服务、任务或 Provider 派发。

实际异常为 subprocess.TimeoutExpired：限定路径的 git diff --binary HEAD 在 WSL 挂载盘超过 30 秒。随后只改为显式标注范围的文件哈希，另建 002 批次；001 未覆盖或重跑。
