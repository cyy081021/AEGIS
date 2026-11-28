"""Run the A09.1 confirmed-range workflow in the real browser and capture cost evidence."""

import argparse
from contextlib import ExitStack
import json
import os
from pathlib import Path
import shutil
import socket
import subprocess
import tempfile
import time
from urllib.parse import urlsplit

from agent_local_model import local_server
from agent_v040 import permission
from context_core_a_resources import private_database
from context_history_a08 import pg_delta, pg_snapshot, trace, trace_file
from context_history_a08_probe import PROFILE_ENV, build_probe
from context_progressive_a09 import (
    BOUNDS, CAPACITY_TASK, FIRST_RANGE, LARGE, MODE, ORIGINAL, PREVIEW,
    SECOND_RANGE, SUFFIX, TASK, exercise, fixture,
)
from core_c1_joint import pin, recording_relay
from core_c1_tokenizer import sha, write_contract
from core_c31 import freeze, manifest
from core_r1_faults import Service
from document_feedback import envelope
from http_fixture import Client, must
from research_acceptance import environment, prepare
from runtime_v030 import raw


ROOT = Path(__file__).resolve().parents[1]
WEB = ROOT / "frontend"
DRIVER = "e2e/progressive-a091.mjs"
DIRECT_GOAL = TASK
PROGRESSIVE_GOAL = TASK


def wait_http(url, process, log_path):
    opener = __import__("urllib.request", fromlist=["build_opener"]).build_opener(
        __import__("urllib.request", fromlist=["ProxyHandler"]).ProxyHandler({}))
    for _ in range(200):
        if process.poll() is not None:
            raise RuntimeError(log_path.read_text(errors="replace"))
        try:
            with opener.open(url, timeout=1) as response:
                if response.status == 200:
                    return
        except OSError:
            time.sleep(.1)
    raise RuntimeError("Vite preview did not become ready")


def browser_fixtures(api):
    p, material, _ = prepare(api)
    for capability in ("model.invoke@1", "words@1"):
        permission(api, p, capability)
    man = manifest(api, p, "a091-browser-progressive", "document-feedback")

    def artifact(name, body):
        path = f"{p}/artifact-streams?material_id={material}&name={name}&filename={name}.txt"
        return json.loads(raw(api, "editor", "POST", path, body))["id"]

    aid = artifact("a091-inventory", ORIGINAL)
    full = pin("artifact", aid, "approved-inventory", ORIGINAL, span=BOUNDS)
    # The superseded version remains a locator only, matching the A09 security case.
    raw(api, "editor", "POST", p + f"/artifacts/{aid}/streams?expected_revision=1&filename=inventory.txt",
        b"New version is not authorized for body reading.")
    locator = dict(kind="artifact", id=str(aid), role="next-version-locator", origin="explicit",
                   version=2, representation="metadata", original_sha256=sha(b"New version is not authorized for body reading."))
    typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
    catalog = freeze(typed, p, [full, locator])
    initial = freeze(typed, p, [pin("artifact", aid, "approved-inventory", ORIGINAL,
                                    span=(BOUNDS[0], FIRST_RANGE[0]))])
    direct = freeze(typed, p, [full])
    result = {
        "project": p[1:], "manifest": {"id": man["id"], "version": man["version"]},
        "catalog_snapshot_id": catalog["id"], "initial_snapshot_id": initial["id"],
        "direct_snapshot_id": direct["id"], "direct_full_snapshot_id": direct["id"], "artifact_id": aid,
        "direct_mode": MODE, "progressive_mode": MODE,
        "task": TASK, "direct_task": DIRECT_GOAL, "progressive_task": PROGRESSIVE_GOAL,
        "bytes": ORIGINAL.decode("utf-8"), "original_sha256": sha(ORIGINAL),
        "preview": PREVIEW.decode("utf-8"), "preview_bytes": len(PREVIEW),
        "first_start": FIRST_RANGE[0], "first_end": FIRST_RANGE[1],
        "second_start": SECOND_RANGE[0], "second_end": SECOND_RANGE[1],
        "first_range": {"start": FIRST_RANGE[0], "end": FIRST_RANGE[1]},
        "second_range": {"start": SECOND_RANGE[0], "end": SECOND_RANGE[1]},
        "first_text": ORIGINAL[FIRST_RANGE[0]:FIRST_RANGE[1]].decode("utf-8"),
        "second_text": ORIGINAL[SECOND_RANGE[0]:SECOND_RANGE[1]].decode("utf-8"),
        "excluded_text": (ORIGINAL[:BOUNDS[0]] + ORIGINAL[BOUNDS[1]:]).decode("utf-8"),
        "approved_start": BOUNDS[0], "approved_end": BOUNDS[1],
        "excluded_prefix_bytes": BOUNDS[0], "excluded_suffix_bytes": len(SUFFIX),
        "keys": {key: api.tokens[key] for key in ("owner", "editor", "viewer")},
    }
    large_id = artifact("a091-capacity", LARGE)
    capacity_catalog = freeze(typed, p, [pin("artifact", large_id, "capacity", LARGE)])
    empty = freeze(typed, p, [])
    result.update(capacity_goal=CAPACITY_TASK, capacity_catalog_snapshot_id=capacity_catalog["id"],
                  capacity_initial_snapshot_id=empty["id"],
                  capacity_range={"start": 0, "end": len(LARGE)})
    result.update(revoke_goal=TASK)
    return result


def _source_messages(messages):
    for message in messages:
        if message.get("role") != "user":
            continue
        try:
            parsed = json.loads(message["content"])
        except (ValueError, TypeError):
            continue
        if isinstance(parsed, dict) and parsed.get("source_scope") == "current":
            yield parsed


def browser_fixture(payload):
    projection = json.loads(payload["messages"][-1]["content"])
    candidates = projection.get("candidates", [])
    if projection.get("goal") != TASK or not candidates or candidates[0].get("delivery") != "complete":
        return fixture(payload)
    citations = [item["citation_index"] for item in _source_messages(payload["messages"])]
    draft = {"status": "complete", "summary": "The approved inventory specifies eleven racks and the north room.",
             "citations": citations[-2:] if len(citations) > 1 else citations}
    return envelope({"action": "finish", "result": draft})


def run_browser(args, temp, app, api, sql, calls, gate, profile, report, data):
    from browser_preview_host import browser_origin, preview_host

    node = os.environ.get("AEGIS_TEST_NODE") or shutil.which("node")
    node_browser = shutil.which("node.exe") if args.windows_browser else node
    if not node or not node_browser:
        raise RuntimeError("Node.js is required; --windows-browser also requires node.exe on PATH")
    host = preview_host()
    with socket.socket() as sock:
        sock.bind((host, 0))
        preview_port = sock.getsockname()[1]
    preview_origin = f"http://{host}:{preview_port}"
    with (temp / "preview.log").open("w", encoding="utf-8") as log, ExitStack() as resources:
        preview = subprocess.Popen([node, "node_modules/vite/bin/vite.js", "preview", "--host", host, "--port",
                                    str(preview_port), "--strictPort"], cwd=WEB,
                                   env=dict(os.environ, AEGIS_API_ORIGIN=api.base.removesuffix("/v1/projects")),
                                   stdout=log, stderr=log)
        try:
            wait_http(preview_origin, preview, temp / "preview.log")
            origin = resources.enter_context(browser_origin(node_browser, host, preview_port))
            if args.windows_browser:
                probe = "fetch(process.argv[1],{signal:AbortSignal.timeout(1000)}).then(r=>process.exit(r.ok?0:1)).catch(()=>process.exit(1))"
                for _ in range(30):
                    if subprocess.run([node_browser, "-e", probe, origin], cwd=WEB).returncode == 0:
                        break
                    time.sleep(.25)
                else:
                    raise RuntimeError("Windows browser process could not reach the WSL preview")
            output = args.out.resolve()
            target = subprocess.check_output(["wslpath", "-w", str(output)], text=True).strip() if args.windows_browser else str(output)
            with subprocess.Popen([node_browser, DRIVER], cwd=WEB, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                  text=True, encoding="utf-8", bufsize=1) as browser:
                seed = dict(data, origin=origin, out=target)
                browser.stdin.write(json.dumps(seed, ensure_ascii=False) + "\n")
                browser.stdin.flush()
                sampling = None
                try:
                    for line in browser.stdout:
                        command = line.rstrip("\r\n")
                        if command == "FIXTURE A091_RESTART":
                            app.kill()
                            restarted = app.start()
                            assert restarted == api.base, (restarted, api.base)
                            browser.stdin.write('{"ok":true}\n')
                            browser.stdin.flush()
                            report["browser_restart"] = {"stopped_and_restarted": True, "same_loopback_origin": True}
                        elif command.startswith("FIXTURE A091_EXPIRE "):
                            conversation_id = command.removeprefix("FIXTURE A091_EXPIRE ")
                            assert conversation_id.isdigit(), conversation_id
                            # This is a disposable private DB fixture; the trigger normally makes the row immutable.
                            sql("ALTER TABLE coreb_document_feedback DISABLE TRIGGER retain_document_feedback")
                            try:
                                updated = sql("UPDATE coreb_document_feedback SET expires_at=clock_timestamp()-interval '1 second' "
                                              f"WHERE conversation_id={int(conversation_id)} RETURNING conversation_id")
                                assert updated.splitlines()[0] == conversation_id, (conversation_id, updated)
                            finally:
                                sql("ALTER TABLE coreb_document_feedback ENABLE TRIGGER retain_document_feedback")
                            browser.stdin.write('{"ok":true}\n')
                            browser.stdin.flush()
                            report.setdefault("expired_proposals", []).append({"conversation_id": int(conversation_id), "expired_in_database": True})
                        elif command.startswith("FIXTURE A091_COUNT "):
                            fields = command.split()
                            assert len(fields) == 4, command
                            _, _, conversation_id, expected = fields
                            assert conversation_id.isdigit() and expected.isdigit(), fields
                            actual = int(sql(f"SELECT count(*) FROM coreb_invocations WHERE conversation_id={int(conversation_id)}"))
                            assert actual == int(expected), (conversation_id, actual, expected)
                            report.setdefault("invocation_count_checks", []).append({
                                "conversation_id": int(conversation_id), "expected": int(expected), "actual": actual})
                            browser.stdin.write('{"ok":true}\n')
                            browser.stdin.flush()
                        elif command.startswith("A091_MEASURE_BEGIN "):
                            payload = json.loads(command.removeprefix("A091_MEASURE_BEGIN "))
                            label = payload["label"]
                            assert sampling is None, ("nested measurement", label, sampling)
                            gate["mode"] = "fixture"
                            sampling = {"label": label, "calls_before": len(calls), "sql_before": pg_snapshot(sql)}
                            sampling["trace_context"] = trace_file(profile)
                            sampling["trace_context"].__enter__()
                            sampling["context"] = {k: v for k, v in payload.items() if k != "label"}
                            browser.stdin.write('{"ok":true}\n')
                            browser.stdin.flush()
                        elif command.startswith("A091_MEASURE_END "):
                            payload = json.loads(command.removeprefix("A091_MEASURE_END "))
                            label = payload["label"]
                            assert sampling is not None and sampling["label"] == label, (label, sampling)
                            phases, events = trace(profile)
                            sampling["trace_context"].__exit__(None, None, None)
                            sampling["trace_context"] = None
                            sampling.update(phases=phases, events=events,
                                            postgres=pg_delta(sampling["sql_before"], pg_snapshot(sql), int(sql("SHOW block_size"))),
                                            receiver_requests=len(calls) - sampling["calls_before"])
                            assert sampling["postgres"]["totals"]["calls"] > 0, sampling
                            assert sampling["receiver_requests"] >= 1, sampling
                            assert sampling["phases"].get("work_view", {}).get("count", 0) >= 1, sampling
                            if label.startswith("progressive-read-"):
                                assert sampling["phases"].get("blob_read", {}).get("bytes", 0) > 0, sampling
                            if "ledger" in payload:
                                ledger = payload["ledger"]
                                frames = [frame for frame in calls[sampling["calls_before"]:]
                                          if frame["request_sha256"] == ledger["wire_request_sha256"]]
                                assert len(frames) == 1, (ledger.get("id"), len(frames), ledger.get("wire_request_sha256"))
                                wire = frames[0]["request_utf8"].encode()
                                assert sha(ledger["effective_messages_utf8"].encode()) == ledger["input_sha256"]
                                assert sha(wire) == ledger["wire_request_sha256"] == frames[0]["request_sha256"]
                                assert json.loads(wire)["messages"] == ledger["effective_messages"]
                                confirmation = payload.get("confirmation")
                                if confirmation is not None:
                                    assert isinstance(confirmation, dict)
                                    if "request" not in confirmation:
                                        confirmation = {"request": confirmation}
                                    assert confirmation["request"].get("confirm_read")
                                sampling["exchange"] = {"ledger": ledger, "receiver_frame": frames[0],
                                                        "confirmation": confirmation}
                                report.setdefault("browser_ledgers", []).append({
                                    "label": label, "ledger": ledger, "receiver_frame": frames[0],
                                    "confirmation": confirmation,
                                })
                                sampling["ledger"] = {
                                    "invocation_id": ledger["id"], "input_tokens": ledger["capacity"]["input_tokens"],
                                    "effective_message_bytes": len(ledger["effective_messages_utf8"].encode()),
                                    "wire_request_bytes": len(wire), "input_sha256": ledger["input_sha256"],
                                    "wire_request_sha256": ledger["wire_request_sha256"],
                                }
                            sampling.update(context=sampling.get("context", {}))
                            report.setdefault("browser_measurements", []).append({k: v for k, v in sampling.items() if k != "trace_context"})
                            sampling = None
                            browser.stdin.write('{"ok":true}\n')
                            browser.stdin.flush()
                        elif command.startswith("FIXTURE A091_LEDGER "):
                            # Driver emits the full persisted record as a JSON suffix for byte-level checks.
                            record = json.loads(command.removeprefix("FIXTURE A091_LEDGER "))
                            wire = record["wire_request_utf8"].encode()
                            ledger = record["ledger"]
                            assert sha(ledger["effective_messages_utf8"].encode()) == ledger["input_sha256"]
                            assert sha(wire) == ledger["wire_request_sha256"] == record["response_hash"]
                            assert json.loads(wire)["messages"] == ledger["effective_messages"]
                            record["wire_request_bytes"] = len(wire)
                            record["effective_message_bytes"] = len(ledger["effective_messages_utf8"].encode())
                            report.setdefault("browser_ledgers", []).append(record)
                        elif command.startswith("FIXTURE A091_RESULT "):
                            report["browser_result"] = json.loads(command.removeprefix("FIXTURE A091_RESULT "))
                        elif command.startswith("FIXTURE "):
                            raise RuntimeError("Unknown browser fixture command: " + command)
                        else:
                            print(command, flush=True)
                    if sampling is not None:
                        raise AssertionError("browser exited during a measurement")
                    if browser.wait(timeout=30) != 0:
                        raise RuntimeError("browser assertions failed")
                finally:
                    if browser.poll() is None:
                        browser.kill()
        finally:
            preview.terminate()
            preview.wait(timeout=12)


def summarize_costs(report):
    measurements = report.get("browser_measurements", [])
    direct = [item for item in measurements if item["label"] == "direct-full"]
    progressive = [item for item in measurements if item["label"].startswith("progressive-")]
    assert len(direct) == 1 and {item["label"] for item in progressive} == {
        "progressive-preview", "progressive-read-1", "progressive-read-2"}, [item.get("label") for item in measurements]

    def totals(items):
        sql_totals = {}
        phase_totals = {}
        ledger_totals = {"input_tokens": 0, "effective_message_bytes": 0, "wire_request_bytes": 0}
        for item in items:
            for key, value in item["postgres"]["totals"].items():
                if isinstance(value, (int, float)):
                    sql_totals[key] = sql_totals.get(key, 0) + value
            for phase, values in item["phases"].items():
                target = phase_totals.setdefault(phase, {"count": 0, "ns": 0, "bytes": 0})
                for key in target:
                    target[key] += values[key]
            if "ledger" in item:
                for key in ledger_totals:
                    ledger_totals[key] += item["ledger"][key]
        return {"postgres_totals": sql_totals, "phases": phase_totals, **ledger_totals,
                "receiver_requests": sum(item["receiver_requests"] for item in items)}

    direct_total, progressive_total = totals(direct), totals(progressive)
    assert direct_total["receiver_requests"] == 1
    assert progressive_total["receiver_requests"] == 3
    report["matched_cost_comparison"] = {
        "same_task": TASK, "same_original_sha256": sha(ORIGINAL), "same_manifest_contract": MODE,
        "direct_full": direct_total, "progressive_all_rounds": progressive_total,
        "rounds": [item["label"] for item in progressive],
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--server", type=Path, required=True)
    parser.add_argument("--model", type=Path, required=True)
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--windows-browser", action="store_true")
    parser.add_argument("--legacy-server", type=Path)
    args = parser.parse_args()
    if args.out.exists() and not args.out.is_dir():
        parser.error(f"--out must be a new or existing directory: {args.out}")
    args.out.mkdir(parents=True, exist_ok=True)
    report = {"status": "unverified", "test": "A09.1 real browser progressive reading",
              "mode": MODE, "window": 4096, "rejections": {},
              "measurement_scope": "isolated PostgreSQL deltas and A09 Go phase probes; blob reads are asserted for confirmed range advances"}
    try:
        with tempfile.TemporaryDirectory(prefix="a091-browser-", dir="/tmp") as folder:
            temp = Path(folder)
            pg = temp / "pg"
            pg.mkdir()
            binary = build_probe(temp)
            with private_database(pg) as (dsn, sql, _, _, _):
                binary, env, tokens = environment(temp, dsn, binary)
                sql("CREATE EXTENSION pg_stat_statements")
                allow = {"AEGIS_DSN", "AEGIS_ADDR", "AEGIS_IDENTITIES", "AEGIS_WORKERS"}
                env = {key: val for key, val in env.items()
                       if (key in allow or not key.startswith("AEGIS_")) and not key.upper().endswith("_API_KEY")}
                blobs = temp / "blobs"
                blobs.mkdir(mode=0o700)
                profile = temp / "phase.jsonl"
                with local_server(args.server.resolve(), args.model.resolve(), 4096) as native:
                    browser_phase = {"active": False}
                    def receiver(payload):
                        return browser_fixture(payload) if browser_phase["active"] else fixture(payload)
                    with recording_relay(native, receiver) as (endpoint, calls, gate, _):
                        gate["mode"] = "fixture"
                        capacity = write_contract(temp / "capacity.json", endpoint, args.server, args.model,
                                                  reserve=700, context_window=4096)
                        env.update(AEGIS_MODEL_ENDPOINT=endpoint, AEGIS_MODEL_ID="aegis-synthetic",
                                   AEGIS_BLOB_DIR=str(blobs), AEGIS_MODEL_CAPACITY_FILE=str(capacity),
                                   **{PROFILE_ENV: str(profile)})
                        app = Service(binary, env)
                        try:
                            api = Client(app.start(), tokens)
                            # Retain the A09 black-box assertions: deterministic receiver, request/ledger bytes,
                            # negative capacity path, revocation, and a service restart with the persisted ledger.
                            exercise(api, app, args.legacy_server, sql, profile, blobs, calls, gate, report)
                            # The A09 compatibility check starts a second service using the same environment,
                            # so keep its dynamic port during that check. Pin the current live service port only
                            # after it completes; the browser restart then returns to the same Vite API origin.
                            current = urlsplit(api.base)
                            assert current.hostname == "127.0.0.1" and current.port
                            app.env["AEGIS_ADDR"] = f"127.0.0.1:{current.port}"
                            fixtures = browser_fixtures(api)
                            browser_phase["active"] = True
                            run_browser(args, temp, app, api, sql, calls, gate, profile, report, fixtures)
                            summarize_costs(report)
                            report.update(receiver_requests=len(calls), real_model_generations=0, tool_executions=0,
                                          profile_events=sum(len(item.get("events", [])) for item in report.get("browser_measurements", [])))
                        finally:
                            app.kill()
        report["status"] = "passed"
        print("PASS A09.1 real browser progressive workflow and cost evidence")
    except Exception as failure:
        report.update(status="failed", failure=repr(failure))
        raise
    finally:
        (args.out / "browser-progressive-a091.json").write_text(
            json.dumps(report, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")


if __name__ == "__main__":
    main()
