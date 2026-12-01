"""Single-correction transaction/restart tests, using only an intercepted Provider.

Every run starts with a complete but overlong finish. No tool is executed and no
real model or research target is contacted. Fault triggers live only in the
temporary PostgreSQL cluster.
"""
import argparse
import hashlib
import json
from pathlib import Path
from tempfile import TemporaryDirectory
import time

from acceptance import database
from agent_v040 import permission
from http_fixture import Client, must
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, cloud_fixture
from question_context_evidence import deployment, step_response
from research_correction import ACTIVE, state_and_correction
from specialist_delegation import LoggedService, prepare_case


def wait_for(check, label, seconds=45):
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        result = check()
        if result:
            return result
        time.sleep(.05)
    raise TimeoutError(label)


def install_fault(sql, case):
    if case in {"reserved-restart", "revoke-before-send"}:
        table, condition = "coreb_invocations", "NEW.request_key LIKE '%/round/2'"
    elif case in {"append-restart", "cancel-orphan"}:
        table = "audit_events"
        condition = """NEW.action='export_check.awaiting_model' AND EXISTS
            (SELECT 1 FROM export_check_runs WHERE project_id=NEW.project_id
             AND (checkpoint->'correction'->>'new_invocation')::bigint>0)"""
    elif case == "reservation-rollback":
        table, condition = "audit_events", "NEW.action='export_check.correction_reserved'"
    elif case == "corrupt-receipt":
        sql("""CREATE FUNCTION correction_corrupt_receipt() RETURNS trigger LANGUAGE plpgsql AS $$
            BEGIN NEW.sha256=decode(repeat('00',32),'hex'); RETURN NEW; END $$;
            CREATE TRIGGER correction_fault BEFORE INSERT ON corec2_invocation_outputs
            FOR EACH ROW EXECUTE FUNCTION correction_corrupt_receipt()""")
        return "corec2_invocation_outputs", "correction_corrupt_receipt"
    else:
        return None
    sql(f"""CREATE FUNCTION correction_injected_fault() RETURNS trigger LANGUAGE plpgsql AS $$
        BEGIN IF {condition} THEN RAISE EXCEPTION 'correction fixture injected fault'; END IF; RETURN NEW; END $$;
        CREATE TRIGGER correction_fault BEFORE INSERT ON {table}
        FOR EACH ROW EXECUTE FUNCTION correction_injected_fault()""")
    return table, "correction_injected_fault"


def remove_fault(sql, fault):
    if fault:
        table, function = fault
        sql(f"DROP TRIGGER correction_fault ON {table}; DROP FUNCTION {function}()")


def exercise(tmp, dsn, sql, out, selected=None):
    binary, env, tokens, program = deployment(tmp, dsn)
    cfg = dict(DEPLOYMENTS["openai"], max_input_bytes=32768, provider_max_generation_tokens=1024)
    config = tmp / "providers.json"
    config.write_text(json.dumps({"version": 1, "providers": [cfg]}))
    env.update(AEGIS_CLOUD_PROVIDER_FILE=str(config), OPENAI_API_KEY=FIXTURE_KEY,
               DEEPSEEK_API_KEY="", AEGIS_WORKERS="1")
    results = []
    cases = ("reserved-restart", "append-restart", "reservation-rollback", "concurrent",
             "revoke-before-send", "cancel-orphan", "application-reject", "unknown-correction",
             "corrupt-receipt")
    if selected:
        assert set(selected) <= set(cases)
        cases = selected
    for case in cases:
        case_out = out / case
        case_out.mkdir(parents=True, exist_ok=False)
        trace, before = [], None

        def classify(content):
            _state, notice = state_and_correction({"messages": [{"content": content}]})
            if notice.strip() and case == "unknown-correction":
                return "unknown"
            return "corrected" if notice.strip() else "original"

        def reply(_payload, wire, mode):
            _state, notice = state_and_correction(wire)
            step = {"schema_version": 1, "thought": "Bounded deterministic recovery fixture.", "kind": "finish",
                    "summary": "x" * 829 if mode == "original" else "No research conclusion is asserted by this fixture."}
            if mode == "corrected" and case == "application-reject":
                step = {"schema_version": 1, "thought": "Application rejection control.", "kind": "act",
                        "action": {"tool": "unregistered_fixture_control", "arguments": {}}}
            trace.append({"mode": mode, "notice": bool(notice.strip())})
            return step_response(wire["model"], step)

        fault = None
        app = LoggedService(binary, env, case_out / "service.log")
        peer = LoggedService(binary, env, case_out / "peer.log")
        with cloud_fixture(tmp, respond=reply, request_mode=classify) as (proxy, cert, frames, _release):
            env.update(HTTPS_PROXY=proxy, NO_PROXY="127.0.0.1,localhost", SSL_CERT_FILE=str(cert))
            try:
                api = Client(app.start(), tokens)
                typed = Client(api.base.replace("/v1/projects", "/v2/projects"), tokens)
                project, plan = prepare_case(api, typed, program, cfg)
                plan["correction_contract"] = "research-step-correction@1"
                fault = install_fault(sql, case)
                if case == "concurrent":
                    peer.start()
                created = must(api, "editor", "POST", project + "/research-checks", plan, 202)
                run_id = created["id"]
                path = project + "/research-checks/" + str(run_id)

                def checkpoint():
                    return json.loads(sql(f"SELECT json_build_object('state',state,'revision',revision,'checkpoint',checkpoint)"
                                          f" FROM export_check_runs WHERE id={int(run_id)}"))

                if fault and case != "corrupt-receipt":
                    wait_for(lambda: "correction fixture injected fault" in
                             (case_out / "service.log").read_text(errors="replace"), "fault was not reached")
                    before = checkpoint()
                    (case_out / "before-restart.json").write_text(json.dumps(before, indent=2))
                    count_before = int(sql(f"SELECT count(*) FROM coreb_invocations WHERE project_id={int(project[1:])}"))
                    if case == "reservation-rollback":
                        assert before["state"] == "awaiting_model" and not before["checkpoint"].get("correction"), before
                        assert count_before == len(frames) == 1
                    else:
                        correction = before["checkpoint"]["correction"]
                        assert before["state"] == "pending_model" and correction["outcome"] == "reserved", before
                        assert not correction.get("new_invocation") and correction.get("request"), before
                        expected = 2 if case in {"append-restart", "cancel-orphan"} else 1
                        assert count_before == expected, (count_before, expected)
                        if expected == 2:
                            wait_for(lambda: len(frames) == 2, "orphan append did not reach fixture")
                            wait_for(lambda: sql(f"SELECT state FROM coreb_invocations WHERE project_id={int(project[1:])}"
                                                 " ORDER BY id DESC LIMIT 1") == "succeeded", "orphan receipt incomplete")
                    if case == "revoke-before-send":
                        permission(api, project, "model.invoke@1", False)
                    elif case == "cancel-orphan":
                        # The real scheduler can briefly own the run lock. A
                        # conflict is not a cancellation receipt.
                        def cancel():
                            revision = must(api, "editor", "GET", path)["revision"]
                            status, body = api.request("editor", "POST", path + "/cancel", {"revision": revision})
                            assert status in (204, 409), (status, body)
                            return status == 204
                        wait_for(cancel, "cancellation could not acquire run lock", seconds=10)
                    app.kill()
                    remove_fault(sql, fault)
                    fault = None
                    api = Client(app.start(), tokens)

                def terminal():
                    result = must(api, "editor", "GET", path)
                    return result if result["state"] not in ACTIVE else None

                result = wait_for(terminal, case + " did not finish", seconds=90)
                expected_state = {"revoke-before-send": "blocked", "cancel-orphan": "cancelled",
                                  "application-reject": "blocked", "unknown-correction": "unknown",
                                  "corrupt-receipt": "blocked"}.get(case, "finished")
                assert result["state"] == expected_state, result
                saved = checkpoint()
                correction = saved["checkpoint"].get("correction")
                (case_out / "checkpoint.json").write_text(json.dumps(saved, indent=2))
                if case == "corrupt-receipt":
                    assert not correction and len(frames) == 1, result
                else:
                    expected_outcome = {"revoke-before-send": "not_sent", "cancel-orphan": "cancelled",
                                        "application-reject": "rejected", "unknown-correction": "unknown"}.get(case, "accepted")
                    assert correction["outcome"] == expected_outcome, correction
                    expected_calls = 1 if case == "revoke-before-send" else 2
                    assert len(frames) == len(result["invocations"]) == expected_calls, (frames, result)
                    assert result["invocations"][0]["state"] == "invalid_output", result
                    if before and before["checkpoint"].get("correction"):
                        assert correction["request"] == before["checkpoint"]["correction"]["request"]
                        assert correction["request_sha256"] == hashlib.sha256(correction["request"]["content"].encode()).hexdigest()
                    if case == "application-reject":
                        assert correction["invocation_state"] == "succeeded", correction
                assert not result.get("actions"), result
                count = len(frames)
                peer.kill()
                app.kill()
                api = Client(app.start(), tokens)
                time.sleep(.8)
                again = must(api, "editor", "GET", path)
                assert again["state"] == result["state"] and len(frames) == count, "terminal restart sent another request"
                summary = {"case": case, "state": result["state"], "correction_outcome": (correction or {}).get("outcome"),
                           "provider_requests": len(frames), "executions": 0, "restart_extra_requests": 0}
                (case_out / "run.json").write_text(json.dumps(result, indent=2))
                (case_out / "provider-frames.json").write_text(json.dumps(frames, indent=2))
                (case_out / "trace.json").write_text(json.dumps(trace, indent=2))
                results.append(summary)
                print(json.dumps(summary), flush=True)
            finally:
                peer.kill()
                app.kill()
                remove_fault(sql, fault)
    (out / "result.json").write_text(json.dumps(results, indent=2))
    return results


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--cases", nargs="+")
    args = parser.parse_args()
    out = args.out.resolve()
    out.mkdir(parents=True, exist_ok=False)
    with TemporaryDirectory(prefix="correction-recovery-pg-", dir="/tmp") as pg, TemporaryDirectory(prefix="correction-recovery-app-", dir="/tmp") as tmp:
        with database(Path(pg)) as (dsn, sql, _restart):
            exercise(Path(tmp), dsn, sql, out, args.cases)


if __name__ == "__main__":
    main()
