# v0.3.0 fixed checksum execution

`internal/checktool` is a Linux-only, deterministic local process runner for the separately built `cmd/aegis-checksum` helper. Its public API is `checktool.New(path, digest)`, `(*Runner).Run(ctx, input, expected, paceMS)`, `(*Runner).Healthy()` and `(*Runner).Close()`. `Version` is `aegis-checksum/v0.3.0`. Run accepts no executable path or caller-supplied command; it generates only `--expected` and `--pace-ms` arguments. The expected digest is empty or 64 hex characters; pacing is 0–25 ms after each 64 KiB input block.

Operations must configure an absolute executable path and its SHA-256 digest. `New` hashes the opened regular executable, checks executable permission, and checks the Go build identity is exactly `github.com/cyy081021/AEGIS/cmd/aegis-checksum`; group/world-writable files are rejected. The descriptor remains pinned, `Healthy` checks both the path identity and the opened file digest, and launch uses `/proc/self/fd/3` with the pinned descriptor passed as fd 3. This prevents a replacement at the configured path from changing the launched bytes. Keep the runner open only for its intended lifetime and call `Close` at shutdown.

The helper applies hard self-limits before reading input: CPU 2 seconds, additional virtual-address headroom of 64 MiB above the Go process’s initial mappings (with a 32 MiB Go heap target), open descriptors 8, file growth 0 bytes and core dump 0. The host launches a fresh process group with a parent-death `SIGKILL`, environment restricted to `LANG=C` and `GOMAXPROCS=1`, and working directory `/`. Cancellation kills the process group and waits for the direct child. stdout and stderr are drained but retained up to 64 KiB each. `StartupMicros` measures `cmd.Start` latency through successful return; it is zero if start fails. CPU time and peak RSS come from Linux wait accounting; peak RSS is in KiB. A normal checksum mismatch preserves the computed digest on stdout, writes the mismatch to stderr, returns exit code 1, and leaves `Err` nil. These are OS-enforced Linux bounds, while the memory figure is virtual-address-space protection, not a precise resident-memory ceiling. Docker containment has separate, operator-selected settings.

## Independent Docker experiment

`integration/container_v030.sh` builds this exact helper as a static Linux/amd64 binary with local Go, creates a `scratch` image without fetching a base image, then runs it with no network, a 96 MiB memory/swap ceiling, 0.25 CPU, 32 pids, read-only root, dropped capabilities, no-new-privileges and uid/gid 65532. An independent in-container probe verifies the effective UID, capability mask, no-new-privileges, loopback-only network, read-only root and cgroup limits. The experiment checks a known SHA-256, confirms an incorrect expected digest exits nonzero, and checks the named container is gone, and removes the temporary image tag. It requires local Go, Docker, and a working daemon; it is a standalone experiment and is not wired into the AEGIS service or given access to the Docker socket.

Run on Linux/WSL from the repository root:

```sh
sh integration/container_v030.sh
```

The container options describe the enforced experiment boundaries. They are not a recommendation for a multi-tenant production isolation profile; the process runner is intentionally limited to this one deterministic helper.
