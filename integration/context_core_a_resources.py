#!/usr/bin/env python3
"""Large-Artifact HTTP/resource probe on an isolated v6 PostgreSQL cluster.

Measures application and PostgreSQL process I/O around 3 dual-process restarts;
does not flush OS caches and does not call a model/provider.
"""
from contextlib import contextmanager
import hashlib
import json
import os
from pathlib import Path
import platform
import re
import secrets
import subprocess
import sys
import tempfile
import threading
import time
from datetime import datetime, timezone
import urllib.error
import urllib.request

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent
sys.path.insert(0, str(HERE))
from acceptance import run
from core_a_fixtures import context_request
from http_fixture import Client, must

SIZE = 20 * 1024 * 1024
ROUNDS = 3


@contextmanager
def private_database(tmp):
    pg = Path(os.getenv("PGBIN") or run(["pg_config", "--bindir"]).stdout.strip())
    data = tmp / "pgdata"
    run([pg / "initdb", "-D", data, "-A", "trust", "-U", "fixture", "--no-locale", "-E", "UTF8"])
    with (data / "postgresql.conf").open("a", encoding="utf-8") as f:
        f.write("\nshared_preload_libraries = 'pg_stat_statements'\n")
        f.write("pg_stat_statements.track = 'all'\ntrack_io_timing = on\n")
        f.write("pg_stat_statements.max = 10000\n")
    env = dict(os.environ, PGHOST=str(tmp), PGUSER="fixture", PGDATABASE="postgres", PGPORT="5432")
    dsn = f"host={tmp} port=5432 dbname=postgres user=fixture sslmode=disable application_name=aegis-context-resource"

    def start():
        run([pg / "pg_ctl", "-w", "-D", data, "-l", tmp / "pg.log", "-o",
             f"-k {tmp} -c listen_addresses='' -p 5432", "start"])

    def stop(mode="fast"):
        run([pg / "pg_ctl", "-w", "-D", data, "-m", mode, "stop"])

    def sql(statement):
        return run([pg / "psql", "-XAt", "-v", "ON_ERROR_STOP=1", "-c", statement], env=env).stdout.strip()

    start()
    try:
        yield dsn, sql, start, stop, data / "postmaster.pid"
    finally:
        stop()


def build_environment(tmp, dsn):
    binary = tmp / "aegis"
    run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=ROOT)
    tokens = {actor: secrets.token_urlsafe(32) for actor in ("owner", "editor")}
    identities = tmp / "identities.json"
    identities.write_text(json.dumps({k: hashlib.sha256(v.encode()).hexdigest() for k, v in tokens.items()}), encoding="utf-8")
    blob_dir = tmp / "blobs"
    env = dict(os.environ, AEGIS_DSN=dsn, AEGIS_IDENTITIES=str(identities), AEGIS_BLOB_DIR=str(blob_dir),
               AEGIS_ADDR="127.0.0.1:0", AEGIS_WORKERS="0")
    run([binary, "migrate"], env=env)
    return binary, env, tokens


@contextmanager
def tracked_service(binary, env):
    proc = subprocess.Popen([binary, "serve"], env=env, stderr=subprocess.PIPE, text=True)
    line = proc.stderr.readline()
    match = re.search(r"listening on (127\.0\.0\.1:\d+)", line)
    if not match:
        proc.kill()
        raise RuntimeError(f"service did not start: {line}")
    try:
        yield "http://" + match[1] + "/v1/projects", proc.pid
    finally:
        proc.kill()
        proc.wait(timeout=10)
        proc.stderr.close()


def read_proc(pid):
    try:
        status = Path(f"/proc/{pid}/status").read_text()
        io_text = Path(f"/proc/{pid}/io").read_text()
        rss_kb = int(re.search(r"^VmRSS:\s+(\d+) kB", status, re.M).group(1))
        io = {k: int(v) for k, v in re.findall(r"^(rchar|wchar|syscr|syscw|read_bytes|write_bytes):\s+(\d+)", io_text, re.M)}
        children = Path(f"/proc/{pid}/task/{pid}/children").read_text().split()
        return rss_kb * 1024, io, [int(x) for x in children]
    except (FileNotFoundError, ProcessLookupError, AttributeError, PermissionError):
        return None


def process_tree(root_pid):
    todo, found = [root_pid], []
    while todo:
        pid = todo.pop()
        if pid in found:
            continue
        row = read_proc(pid)
        if row is None:
            continue
        found.append(pid)
        todo.extend(row[2])
    return found


class Sampler:
    def __init__(self, roots):
        self.roots = roots
        self.stop_event = threading.Event()
        self.peak = {name: 0 for name in roots}
        self.io_totals = {name: {} for name in roots}
        self.previous = {}
        self.thread = threading.Thread(target=self._run, daemon=True)

    def start(self):
        self._run_once()
        self.thread.start()

    def finish(self):
        self.stop_event.set()
        self.thread.join(timeout=2)
        self._run_once()
        return {name: {"peak_rss_bytes_sum": self.peak[name],
                       "proc_io_delta": self.io_totals[name],
                       "rss_sum_note": "sum of visible process-tree VmRSS values; RSS may double-count shared pages"}
                for name in self.roots}

    def _run(self):
        while not self.stop_event.wait(0.002):
            self._run_once()

    def _run_once(self):
        for name, root in self.roots.items():
            pids = process_tree(root)
            rss_sum = 0
            for pid in pids:
                row = read_proc(pid)
                if row is None:
                    continue
                rss_sum += row[0]
                key = (name, pid)
                previous = self.previous.get(key, {})
                for metric, value in row[1].items():
                    delta = max(0, value - previous.get(metric, value))
                    self.io_totals[name][metric] = self.io_totals[name].get(metric, 0) + delta
                self.previous[key] = row[1]
            self.peak[name] = max(self.peak[name], rss_sum)


def stats_snapshot(sql):
    columns = set(sql("SELECT column_name FROM information_schema.columns WHERE table_name='pg_stat_statements'" ).splitlines())
    read_time = "shared_blk_read_time" if "shared_blk_read_time" in columns else "blk_read_time" if "blk_read_time" in columns else "0::double precision"
    query = """SELECT coalesce(json_agg(row_to_json(s)),'[]'::json)::text FROM (
      SELECT queryid,calls,rows,total_exec_time,shared_blks_hit,shared_blks_read,{read_time} AS blk_read_time
      FROM pg_stat_statements WHERE dbid=(SELECT oid FROM pg_database WHERE datname=current_database())
       AND query NOT ILIKE '%pg_stat_statements%'
    ) s""".format(read_time=read_time)
    return {str(row["queryid"]): row for row in json.loads(sql(query))}


def diff_stats(before, after):
    fields = ("calls", "rows", "total_exec_time", "shared_blks_hit", "shared_blks_read", "blk_read_time")
    totals = {field: 0 for field in fields}
    for queryid, row in after.items():
        prev = before.get(queryid, {})
        for field in fields:
            totals[field] += row[field] - prev.get(field, 0)
    return {"sql_calls": int(totals["calls"]), "rows": int(totals["rows"]),
            "total_exec_time_ms": totals["total_exec_time"], "shared_blks_hit": int(totals["shared_blks_hit"]),
            "shared_blks_read": int(totals["shared_blks_read"]), "blk_read_time_ms": totals["blk_read_time"],
            "method": "pg_stat_statements delta, isolated cluster; introspection query excluded by query text"}


def raw_post(url, token, payload):
    req = urllib.request.Request(url, data=payload, method="POST", headers={"Authorization": "Bearer " + token})
    with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req, timeout=180) as response:
        return json.loads(response.read())


def resource_probe(out_path):
    out_path.parent.mkdir(parents=True, exist_ok=True)
    report = {
        "case": "context-core-a-large-artifact-resources", "artifact_bytes": SIZE, "rounds": ROUNDS,
        "created_at_utc": datetime.now(timezone.utc).isoformat(),
        "reproduction_command": "wsl -d Ubuntu -- bash work/core-a-env.sh python3 -u integration/context_core_a_resources.py --out docs/verification/core-a/release/context-resources.json",
        "measurement_scope": {
            "process_cold": "Go service and PostgreSQL processes were stopped and restarted before every round",
            "device_cold": False, "cache_policy": "No OS/global cache was cleared; PostgreSQL shared buffers and filesystem cache are uncontrolled",
            "process_io": "/proc/<pid>/io deltas; Go process and PostgreSQL postmaster plus visible child process tree; rchar is total logical reads, read_bytes is cache-dependent storage I/O",
            "rss": "sampled every 2 ms; PostgreSQL is postmaster plus visible children; RSS sum can double-count shared pages",
            "postgres_sql": "isolated pg_stat_statements delta; calls and shared block counters from real service SQL; inspection statements excluded",
            "blob_read_semantics": "DiskBlobStore hashes the full file, seeks to byte zero, then copies the full file; expected blob logical reads are 2 * artifact bytes per prepare. Go rchar is total process logical reads and also includes sockets/other files, so it is not attributed exclusively to the blob.",
            "model_calls": "agent_model_invocations must remain zero; mock profile is estimate-only",
        },
        "environment": {"os": platform.platform(), "python": platform.python_version(), "postgres": None},
        "samples": [],
    }
    with tempfile.TemporaryDirectory(prefix="aegis-context-resources-", dir="/tmp") as td:
        tmp = Path(td)
        with private_database(tmp) as (dsn, sql, start_pg, stop_pg, pidfile):
            report["environment"]["postgres"] = sql("SHOW server_version")
            binary, env, tokens = build_environment(tmp, dsn)
            sql("CREATE EXTENSION pg_stat_statements")
            with tracked_service(binary, env) as (base, _pid):
                api = Client(base, tokens)
                project_id = must(api, "owner", "POST", "", {"name": "Large resource probe"}, 201)["id"]
                project = "/" + str(project_id)
                must(api, "owner", "PUT", project + "/members", {"member": "editor", "role": "editor"}, 204)
                material = must(api, "editor", "POST", project + "/materials", {"name": "large-source", "body": "Resource probe fixture"}, 201)["id"]
                record = b"Resource probe text line 0123456789. A fixed version is read through the bounded extractor.\n"
                body = (record * ((SIZE + len(record) - 1) // len(record)))[:SIZE]
                source_sha = hashlib.sha256(body).hexdigest()
                artifact = raw_post(base + project + f"/artifact-streams?material_id={material}&name=large-source&filename=resource.txt",
                                    tokens["editor"], body)
                if artifact["version"] != 1 or artifact["byte_length"] != SIZE or artifact["sha256"] != source_sha:
                    raise AssertionError((artifact, SIZE, source_sha))
                storage_key = artifact["storage_key"]
                blob_path = Path(env["AEGIS_BLOB_DIR"]) / storage_key[:2] / (storage_key + ".blob")
                if blob_path.stat().st_size != SIZE:
                    raise AssertionError((blob_path.stat().st_size, SIZE))
                project_id_int = int(project_id)
                artifact_id = int(artifact["id"])
            # Make the first recorded preparation follow an actual Go+PG restart
            # after ingest. Each subsequent round repeats both process restarts.
            stop_pg("fast")
            samples = []
            for round_no in range(1, ROUNDS + 1):
                start_pg()
                postmaster_pid = int(pidfile.read_text().splitlines()[0])
                with tracked_service(binary, env) as (base, app_pid):
                    api = Client(base, tokens)
                    for temperature in ("first_after_restart", "hot_process_repeat"):
                        request_key = f"resources-r{round_no}-{temperature}"
                        req = context_request([{"kind": "artifact", "id": str(artifact_id), "version": 1}], request_key,
                                              "resource probe fixed-version excerpt")
                        sql("SELECT pg_stat_statements_reset()")
                        before_stats = stats_snapshot(sql)
                        sampler = Sampler({"go_service": app_pid, "postgres_tree": postmaster_pid})
                        sampler.start()
                        start = time.perf_counter()
                        receipt = must(api, "editor", "POST", project + "/context-snapshots", req, 201)
                        elapsed_ms = (time.perf_counter() - start) * 1000
                        process_metrics = sampler.finish()
                        after_stats = stats_snapshot(sql)
                        sql_metrics = diff_stats(before_stats, after_stats)
                        items = must(api, "editor", "GET", project + f"/context-snapshots/{receipt['id']}/items?limit=10")["items"]
                        if sql("SELECT count(*) FROM agent_model_invocations") != "0":
                            raise AssertionError("a provider invocation was recorded")
                        row = next(item for item in items if item["source_ref"] == {"kind": "artifact", "id": str(artifact_id), "version": 1})
                        if row["original_sha256"] != source_sha or row["representation"] != "transformed_text":
                            raise AssertionError((row, source_sha))
                        excerpt = row["content"]
                        start_byte, end_byte = row["range_start"], row["range_end"]
                        if body[start_byte:end_byte].decode("utf-8") != excerpt:
                            raise AssertionError("snapshot excerpt does not match original byte range")
                        if hashlib.sha256(excerpt.encode()).hexdigest() != row["derived_sha256"]:
                            raise AssertionError("derived digest mismatch")
                        expected_tokens = len("AEGIS benign archive context v1\n" + req["query"]) + len(excerpt) + 1
                        if receipt["tokenizer_ref"] != "fixture-codepoint@1" or receipt["budget"]["input_tokens"] != expected_tokens:
                            raise AssertionError((receipt["budget"], expected_tokens))
                        if sql_metrics["sql_calls"] <= 0:
                            raise AssertionError(sql_metrics)
                        go_rchar = process_metrics["go_service"]["proc_io_delta"].get("rchar", 0)
                        if go_rchar < 2 * SIZE:
                            raise AssertionError(("Go logical read count below two verified blob passes", go_rchar, 2 * SIZE))
                        samples.append({"round": round_no, "temperature": temperature, "request_key": request_key,
                                        "receipt_id": receipt["id"], "artifact_id": artifact_id, "artifact_version": 1,
                                        "artifact_file_bytes": blob_path.stat().st_size, "source_sha256": source_sha,
                                        "excerpt_bytes": len(excerpt.encode()), "excerpt_range": [start_byte, end_byte],
                                        "excerpt_sha256": row["derived_sha256"], "input_tokens": receipt["budget"]["input_tokens"],
                                        "elapsed_ms": elapsed_ms, "process_metrics": process_metrics,
                                        "go_rchar_at_least_two_blob_passes": True,
                                        "postgres_stats": sql_metrics, "model_invocations": 0})
                stop_pg("fast")
            # Verify the same immutable artifact version over the HTTP content route.
            start_pg()
            with tracked_service(binary, env) as (base, _pid):
                url = base + project + f"/artifacts/{artifact_id}/versions/1/content"
                request = urllib.request.Request(url, headers={"Authorization": "Bearer " + tokens["editor"]})
                digest, length = hashlib.sha256(), 0
                with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(request, timeout=180) as response:
                    while chunk := response.read(1024 * 1024):
                        digest.update(chunk)
                        length += len(chunk)
                if length != SIZE or digest.hexdigest() != source_sha:
                    raise AssertionError((length, digest.hexdigest(), SIZE, source_sha))
            report["samples"] = samples
            report["artifact"] = {"id": artifact_id, "version": 1, "bytes": SIZE, "sha256": source_sha,
                                  "storage_key": storage_key, "blob_path_basename": blob_path.name,
                                  "verified_via_http_after_measurement": True}
    out_path.write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    log_path = out_path.with_suffix(".log")
    lines = [f"case={report['case']}", f"postgres={report['environment']['postgres']}",
             f"artifact_bytes={SIZE}", f"artifact_sha256={report['artifact']['sha256']}",
             "cache_policy=no global or OS cache clearing; device cold not measured",
             f"reproduction={report['reproduction_command']}",
             "blob_logical_reads=DiskBlobStore full-file SHA pass plus full-file copy pass; proc rchar is total per-process logical read count"]
    for row in report["samples"]:
        lines.append(f"round={row['round']} phase={row['temperature']} elapsed_ms={row['elapsed_ms']:.3f} "
                     f"excerpt_bytes={row['excerpt_bytes']} tokens={row['input_tokens']} "
                     f"sql_calls={row['postgres_stats']['sql_calls']} shared_hit={row['postgres_stats']['shared_blks_hit']} "
                     f"shared_read={row['postgres_stats']['shared_blks_read']} sql_exec_ms={row['postgres_stats']['total_exec_time_ms']:.3f} "
                     f"blk_read_ms={row['postgres_stats']['blk_read_time_ms']:.3f} "
                     f"go_rchar={row['process_metrics']['go_service']['proc_io_delta'].get('rchar',0)} "
                     f"go_read_bytes={row['process_metrics']['go_service']['proc_io_delta'].get('read_bytes',0)} "
                     f"go_peak_rss_bytes={row['process_metrics']['go_service']['peak_rss_bytes_sum']} "
                     f"go_rchar_at_least_two_blob_passes={str(row['go_rchar_at_least_two_blob_passes']).lower()} "
                     f"pg_tree_rchar={row['process_metrics']['postgres_tree']['proc_io_delta'].get('rchar',0)} "
                     f"pg_tree_read_bytes={row['process_metrics']['postgres_tree']['proc_io_delta'].get('read_bytes',0)} "
                     f"pg_tree_peak_rss_bytes={row['process_metrics']['postgres_tree']['peak_rss_bytes_sum']} model_calls=0")
    log_path.write_text("\n".join(lines) + "\n", encoding="utf-8")
    print("\n".join(lines))


if __name__ == "__main__":
    import argparse
    parser = argparse.ArgumentParser()
    parser.add_argument("--out", default=str(ROOT / "docs/verification/core-a/release/context-resources.json"))
    args = parser.parse_args()
    resource_probe(Path(args.out))
