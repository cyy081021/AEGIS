"""Reproducible local end-to-end benchmark for the AEGIS v0.1.1 platform.

Runs against the same isolated PostgreSQL and loopback service fixtures as
acceptance.py. No remote worker or attack workload is involved.
"""
from concurrent.futures import ThreadPoolExecutor, as_completed
import argparse
import hashlib
import json
import os
from pathlib import Path
import secrets
import statistics
import sys
import tempfile
import time
import threading


ROOT = Path(__file__).resolve().parents[1]

import acceptance
from http_fixture import Client, must

BODY = "AEGIS v0.1.1 reproducible platform benchmark fixture"
EXPECTED_RESULT = "sha256:" + hashlib.sha256(BODY.encode()).hexdigest()


def percentile(values, p):
    if not values:
        return None
    ordered = sorted(values)
    # Nearest-rank percentile, defined for any sample size.
    return ordered[max(0, min(len(ordered) - 1, (len(ordered) * p + 99) // 100 - 1))]


def summary_ms(seconds):
    return {"count": len(seconds), "p50": round(percentile(seconds, 50) * 1000, 3),
            "p95": round(percentile(seconds, 95) * 1000, 3),
            "p99": round(percentile(seconds, 99) * 1000, 3),
            "mean": round(statistics.fmean(seconds) * 1000, 3)}


def create_fixture(client, name, grant_scheduler=False):
    project_id = must(client, "owner", "POST", "", {"name": name}, 201)["id"]
    project = f"/{project_id}"
    material_id = must(client, "owner", "POST", project + "/materials",
                       {"name": "fixed benchmark input", "body": BODY}, 201)["id"]
    if grant_scheduler:
        must(client, "owner", "PUT", project + "/members", {"member": "@aegis.scheduler", "role": "editor"}, 204)
    return project_id, project, material_id


def enqueue_one(client, project, material_id, start_out=None):
    started = time.perf_counter()
    status, response = client.request("owner", "POST", project + "/jobs", {"material_id": material_id})
    ended = time.perf_counter()
    if status != 201:
        raise RuntimeError(f"enqueue returned HTTP {status}: {response}")
    if start_out is not None:
        return response["id"], started, ended
    return ended - started


def run_benchmark(args):
    result = {"benchmark": "AEGIS platform", "version": "0.1.1", "workload": {"jobs": args.jobs,
               "enqueue_concurrency": args.concurrency, "claim_rounds": args.claim_rounds,
               "claim_contenders_per_round": args.claim_contenders,
               "fixed_task_body_bytes": len(BODY.encode()), "worker_count": 4},
              "boundaries": {"enqueue_latency": "client monotonic time immediately before POST /jobs through complete 201 response; includes loopback HTTP, auth, DB transaction and audit commit",
                 "claim_contention": "simultaneous by-ID POST /jobs/{id}/claim calls in each round against one queued job per round with automatic workers stopped; records request latencies, HTTP statuses and one winner per round",
                 "processing_latency": "client monotonic time immediately before each processing-phase enqueue POST through first GET /jobs response observing succeeded; includes enqueue response, queue wait, worker claim/execute/complete and polling detection delay",
                 "throughput": "processing-phase job count divided by wall time from first enqueue request start through last observed successful completion"}}
    with tempfile.TemporaryDirectory(prefix="aegis-benchmark-", dir="/tmp") as folder:
        tmp = Path(folder)
        with acceptance.database(tmp) as (dsn, sql, restart):
            binary = tmp / "aegis"
            acceptance.run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=ROOT)
            result["version"]=acceptance.run([binary,"version"]).stdout.strip()
            # The scheduler identity is internal-only (and is granted project
            # editor role below); external benchmark calls use the owner token.
            tokens = {"owner": secrets.token_urlsafe(32)}
            identities = tmp / "identities.json"
            identities.write_text(json.dumps({k: hashlib.sha256(v.encode()).hexdigest() for k, v in tokens.items()}))
            common = dict(os.environ, AEGIS_DSN=dsn, AEGIS_ADDR="127.0.0.1:0", AEGIS_IDENTITIES=str(identities))
            acceptance.run([binary, "init"], env=common)
            # Preparation and isolated endpoint measurements run with no queue workers.
            with acceptance.service(binary, dict(common, AEGIS_WORKERS="0")) as base:
                client = Client(base, tokens)
                contention_project_id, contention_project, contention_material = create_fixture(
                    client, "API and by-ID contention benchmark")
                project_id, project, material_id = create_fixture(
                    client, "automatic processing benchmark", grant_scheduler=True)

                enqueue_times = []
                enqueue_wall_start = time.perf_counter()
                with ThreadPoolExecutor(max_workers=args.concurrency) as pool:
                    futures = [pool.submit(enqueue_one, client, contention_project, contention_material) for _ in range(args.jobs)]
                    for future in as_completed(futures):
                        enqueue_times.append(future.result())
                enqueue_wall_end = time.perf_counter()

                barrier_count = args.claim_contenders

                contention_latencies, contention_statuses, contention_winners = [], [], []
                contention_start = time.perf_counter()
                for round_no in range(args.claim_rounds):
                    contention_job = must(client, "owner", "POST", contention_project + "/jobs",
                                          {"material_id": contention_material}, 201)["id"]
                    barrier = threading.Barrier(barrier_count)
                    def contend(_):
                        barrier.wait(timeout=30)
                        started = time.perf_counter()
                        status, _ = client.request("owner", "POST", contention_project + f"/jobs/{contention_job}/claim")
                        return status, time.perf_counter() - started
                    with ThreadPoolExecutor(max_workers=barrier_count) as pool:
                        responses = [future.result() for future in
                                     [pool.submit(contend, i) for i in range(barrier_count)]]
                    statuses = [status for status, _ in responses]
                    contention_statuses.extend(statuses)
                    contention_latencies.extend(latency for _, latency in responses)
                    if statuses.count(200) != 1 or any(s not in (200, 409) for s in statuses):
                        raise RuntimeError(f"claim contention invariant failed in round {round_no}: {statuses}")
                    claim = must(client, "owner", "GET", contention_project + f"/jobs/{contention_job}")
                    if claim["state"] != "running" or claim["attempt"] != 1:
                        raise RuntimeError(f"unexpected contention winner state: {claim}")
                    contention_winners.append(contention_job)
                contention_end = time.perf_counter()

            # Restart same fixture with exactly four automatic workers.
            process_records = []
            with acceptance.service(binary, dict(common, AEGIS_WORKERS="4")) as base:
                client = Client(base, tokens)
                overall_start = time.perf_counter()
                with ThreadPoolExecutor(max_workers=args.concurrency) as pool:
                    futures = [pool.submit(enqueue_one, client, project, material_id, True) for _ in range(args.jobs)]
                    process_records = [future.result() for future in as_completed(futures)]
                enqueue_done = time.perf_counter()
                remaining = {jid: started for jid, started, _ in process_records}
                completions = {}
                poll_workers = min(32, args.concurrency * 2)
                deadline = time.monotonic() + args.timeout
                def observe(jid):
                    status, job = client.request("owner", "GET", project + f"/jobs/{jid}")
                    if status != 200:
                        raise RuntimeError(f"GET job {jid}: HTTP {status}")
                    return job, time.perf_counter()
                with ThreadPoolExecutor(max_workers=poll_workers) as pool:
                    while remaining:
                        if time.monotonic() >= deadline:
                            raise TimeoutError(f"timed out waiting for {len(remaining)} jobs")
                        futures = {pool.submit(observe, jid): jid for jid in list(remaining)}
                        for future in as_completed(futures):
                            jid = futures[future]
                            job, observed_at = future.result()
                            if job["state"] == "succeeded":
                                if job["result"] != EXPECTED_RESULT or job["attempt"] != 1:
                                    raise RuntimeError(f"incorrect completed job {jid}: {job}")
                                completions[jid] = observed_at
                                remaining.pop(jid)
                        if remaining:
                            time.sleep(0.02)
                overall_end = time.perf_counter()

            end_to_end = [completions[jid] - started for jid, started, _ in process_records]
            db_times = [float(v) for v in sql(f"SELECT extract(epoch FROM updated_at-created_at) FROM jobs WHERE project_id={project_id}").splitlines()]
            event_counts = {action: int(sql(f"SELECT count(*) FROM audit_events WHERE project_id={project_id} AND action='{action}'"))
                            for action in ("workflow.enqueue", "workflow.claim", "workflow.complete")}
            scheduler_claims = int(sql(f"SELECT count(*) FROM audit_events WHERE project_id={project_id} AND action='workflow.claim' AND actor='@aegis.scheduler'"))
            scheduler_completions = int(sql(f"SELECT count(*) FROM audit_events WHERE project_id={project_id} AND action='workflow.complete' AND actor='@aegis.scheduler'"))
            unique_claim_jobs = int(sql(f"SELECT count(DISTINCT object_id) FROM audit_events WHERE project_id={project_id} AND action='workflow.claim'"))
            unique_completed_jobs = int(sql(f"SELECT count(DISTINCT object_id) FROM audit_events WHERE project_id={project_id} AND action='workflow.complete'"))
            db_counts = {"queued_or_running_or_succeeded_jobs": int(sql(f"SELECT count(*) FROM jobs WHERE project_id={project_id}")),
                         "succeeded": int(sql(f"SELECT count(*) FROM jobs WHERE project_id={project_id} AND state='succeeded'")),
                         "wrong_result": int(sql(f"SELECT count(*) FROM jobs WHERE project_id={project_id} AND (state<>'succeeded' OR result<>'{EXPECTED_RESULT}')"))}
            expected_jobs = args.jobs
            if db_counts["queued_or_running_or_succeeded_jobs"] != expected_jobs:
                raise RuntimeError(f"job count mismatch: {db_counts}")
            if db_counts["succeeded"] != args.jobs or db_counts["wrong_result"] != 0:
                raise RuntimeError(f"state/result counts mismatch: {db_counts}")
            expected_claims = args.jobs
            if event_counts != {"workflow.enqueue": expected_jobs, "workflow.claim": expected_claims,
                                "workflow.complete": args.jobs}:
                raise RuntimeError(f"audit counts mismatch: {event_counts}")
            if (scheduler_claims, scheduler_completions, unique_claim_jobs, unique_completed_jobs) != (
                    args.jobs, args.jobs, expected_claims, args.jobs):
                raise RuntimeError("audit actors or per-job claim/completion coverage mismatch")
            if len(set(jid for jid, _, _ in process_records)) != args.jobs:
                raise RuntimeError("duplicate processing job IDs")
            api_project_jobs = int(sql(f"SELECT count(*) FROM jobs WHERE project_id={contention_project_id}"))
            api_project_enqueues = int(sql(f"SELECT count(*) FROM audit_events WHERE project_id={contention_project_id} AND action='workflow.enqueue'"))
            api_project_claims = int(sql(f"SELECT count(*) FROM audit_events WHERE project_id={contention_project_id} AND action='workflow.claim'"))
            api_project_unique_claims = int(sql(f"SELECT count(DISTINCT object_id) FROM audit_events WHERE project_id={contention_project_id} AND action='workflow.claim'"))
            expected_api_jobs = args.jobs + args.claim_rounds
            if (api_project_jobs, api_project_enqueues, api_project_claims, api_project_unique_claims) != (
                    expected_api_jobs, expected_api_jobs, args.claim_rounds, args.claim_rounds):
                raise RuntimeError("isolated API or contention audit counts mismatch")

            result.update({"environment": {"os": os.name, "platform": sys.platform,
                               "python": sys.version.split()[0], "go": acceptance.run(["go", "version"], cwd=ROOT).stdout.strip(),
                               "postgresql": sql("SELECT version()"), "cpu_count": os.cpu_count(),
                               "database": "temporary PostgreSQL cluster; private Unix socket only",
                               "service_bind": "127.0.0.1 ephemeral port"},
                "measurements": {"persisted_enqueue_api_latency_ms": summary_ms(enqueue_times),
                                 "persisted_enqueue_throughput_jobs_per_second": round(args.jobs / (enqueue_wall_end - enqueue_wall_start), 3),
                                 "contention": {"rounds": args.claim_rounds, "attempts": len(contention_statuses),
                                                "status_counts": {str(code): contention_statuses.count(code) for code in sorted(set(contention_statuses))},
                                                "one_winner_in_every_round": len(contention_winners) == args.claim_rounds,
                                                "winner_count": len(contention_winners),
                                                "request_latency_ms": summary_ms(contention_latencies),
                                                "attempts_per_second": round(len(contention_statuses) / (contention_end - contention_start), 3),
                                                "successful_claims_per_second": round(args.claim_rounds / (contention_end - contention_start), 3)},
                                 "automatic_processing_end_to_end_ms": summary_ms(end_to_end),
                                 "db_enqueue_to_terminal_update_ms": summary_ms(db_times),
                                 "processing_throughput_jobs_per_second": round(args.jobs / (overall_end - overall_start), 3),
                                 "processing_window_seconds": round(overall_end - overall_start, 6),
                                 "enqueue_requests_finished_seconds_from_first_start": round(enqueue_done - overall_start, 6)},
                "correctness": {"expected_result": EXPECTED_RESULT, "unique_processing_job_ids": len(set(jid for jid, _, _ in process_records)),
                                "processing_jobs": args.jobs, "exactly_once_successes": db_counts["succeeded"] == args.jobs,
                                "duplicate_successes": max(0, event_counts["workflow.complete"] - args.jobs),
                                "audit_event_counts": event_counts, "database_counts": db_counts,
                                "scheduler_audit_counts": {"claims": scheduler_claims, "completions": scheduler_completions,
                                                           "distinct_claimed_jobs": unique_claim_jobs,
                                                           "distinct_completed_jobs": unique_completed_jobs},
                                "all_processing_results_match": db_counts["wrong_result"] == 0,
                                "isolated_api_project_counts": {"jobs": api_project_jobs, "enqueue_events": api_project_enqueues,
                                                                 "claim_events": api_project_claims,
                                                                 "distinct_claimed_jobs": api_project_unique_claims}}})
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--jobs", type=int, default=120, help="tasks in each enqueue and automatic-processing phase (minimum 100)")
    parser.add_argument("--concurrency", type=int, default=8, help="parallel enqueue and poll request workers")
    parser.add_argument("--claim-rounds", type=int, default=12)
    parser.add_argument("--claim-contenders", type=int, default=16)
    parser.add_argument("--timeout", type=int, default=120, help="seconds allowed for automatic completion")
    args = parser.parse_args()
    if args.jobs < 100 or args.concurrency < 1 or args.claim_contenders < 2 or args.claim_rounds < 1:
        parser.error("require --jobs >= 100, --concurrency >= 1, --claim-rounds >= 1 and --claim-contenders >= 2")
    print(json.dumps(run_benchmark(args), indent=2, sort_keys=True))


if __name__ == "__main__":
    main()
