"""Read endurance checkpoints in the same Linux environment that started them."""
import argparse
import json
from pathlib import Path
import time


def status(path, require_complete):
    report = json.loads(path.read_text())
    state = report["state"]
    elapsed = report.get("elapsed_s", 0)
    requested = report["requested_seconds"]
    if state == "failed":
        raise ValueError(report.get("error", "run failed"))
    if state == "passed":
        if elapsed < requested or not report["samples"] or not report.get("completed_utc"):
            raise ValueError("incomplete terminal checkpoint")
    elif state in ("running", "starting"):
        process = Path("/proc") / str(int(report["controller_pid"]))
        start = (process / "stat").read_text().rsplit(")", 1)[1].split()[19]
        boot = Path("/proc/sys/kernel/random/boot_id").read_text().strip()
        if (boot != report["boot_id"] or start != report["controller_start_ticks"]
                or time.time() - path.stat().st_mtime > 120):
            raise ValueError("controller or recent heartbeat missing")
        if require_complete:
            raise ValueError(f"run in progress ({elapsed}/{requested}s)")
    else:
        raise ValueError(f"unknown state {state!r}")
    return f"{state} {elapsed}/{requested}s, {sum(report.get('counters', {}).values())} executions"


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("files", nargs="+", type=Path)
    parser.add_argument("--require-complete", action="store_true")
    args = parser.parse_args()
    failed = False
    for path in args.files:
        try:
            print(path, status(path, args.require_complete))
        except (OSError, ValueError, IndexError, KeyError, TypeError) as exc:
            print(path, "CHECK FAILED", exc)
            failed = True
    raise SystemExit(int(failed))
