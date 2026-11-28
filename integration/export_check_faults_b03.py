"""B03 boundary controls with local Provider fixtures and actual fixed exporter execution."""
import argparse
import json
from pathlib import Path
from tempfile import TemporaryDirectory
from threading import Event
import time

from acceptance import database
from core_c1_tokenizer import write_contract
from core_c3_flash import encode, persist
from core_r1_faults import Service
from export_check_b03 import fixture_for, loopback_model, prior, setup, sha
from core_c31 import freeze
from http_fixture import Client, must

ACTIVE = {"pending_model", "awaiting_model", "pending_work", "awaiting_work",
          "awaiting_workflow", "awaiting_execution", "cancelling"}


def until(predicate, limit=25):
    deadline = time.monotonic() + limit
    while time.monotonic() < deadline:
        value = predicate()
        if value:
            return value
        time.sleep(.05)
    raise TimeoutError("B03 control did not reach the expected checkpoint")


def start_plan(api, base, plan, control, **overrides):
    return must(api, "editor", "POST", base, dict(plan, request_key="boundary-" + control,
                purpose="Independent B03 boundary control " + control, **overrides), 202)["id"]


def audit_failure(sql, action):
    sql(f"""CREATE FUNCTION b03_fault() RETURNS trigger LANGUAGE plpgsql AS $$
        BEGIN IF NEW.action='{action}' THEN RAISE EXCEPTION 'B03 injected audit failure';
        END IF; RETURN NEW; END $$;
        CREATE TRIGGER b03_fault BEFORE INSERT ON audit_events
        FOR EACH ROW EXECUTE FUNCTION b03_fault()""")


def restore_audit(sql):
    sql("DROP TRIGGER b03_fault ON audit_events; DROP FUNCTION b03_fault()")


def test(tmp, dsn, sql, args, paired_restore=None, baseline_binary=None):
    tool = "a-export-v2"
    binary, env, tokens, executable = setup(tmp, dsn, tool, baseline_binary)
    regular = fixture_for(sha(executable))
    mode = "regular"
    received, release = Event(), Event()

    def reply(payload):
        good = regular(payload)
        stage = json.loads(payload["messages"][-1]["content"].split("State and constraints: ")[-1])
        observed = stage["completed_controls"]
        if mode == "unknown" and observed:
            return 502, encode({"error": {"type": "transport_unknown"}}), {"X-AEGIS-Provider-Outcome": "transport_unknown"}
        if mode == "refused":
            return encode({"model": payload["model"], "choices": [{
                "finish_reason": "content_filter", "message": {"refusal": "Deterministic refusal fixture"}
            }]})
        if mode == "invalid":
            return encode({"model": payload["model"], "choices": [{
                "finish_reason": "stop", "message": {"content": '{"bad":true}'}
            }]})
        if mode == "duplicate" and observed:
            envelope = json.loads(good)
            obj = json.loads(envelope["choices"][0]["message"]["content"])
            obj["recommendation"]["action"] = observed[0]
            envelope["choices"][0]["message"]["content"] = encode(obj).decode()
            return encode(envelope)
        if mode == "cancel":
            received.set()
            assert release.wait(20)
        if paired_restore is not None and mode == "regular":
            envelope = json.loads(good)
            envelope["synthetic_archive_padding"] = "r" * 70000
            return encode(envelope)
        return good

    with loopback_model(args.server.resolve(), args.model.resolve(), reply, False) as (endpoint, frames, _timings):
        contract = write_contract(tmp / "capacity.json", endpoint, args.server, args.model,
                                  reserve=prior.LOCAL_OUTPUT, context_window=prior.LOCAL_WINDOW)
        env.update(AEGIS_MODEL_ENDPOINT=endpoint, AEGIS_MODEL_ID="aegis-synthetic",
                   AEGIS_MODEL_CAPACITY_FILE=str(contract))
        app = Service(binary, env)
        api = Client(app.start(), tokens)
        try:
            reg = prior.register(api, executable)
            p = reg["project"]
            prior.set_grant(api, p, True)
            typed = Client(app.url.replace("/v1/projects", "/v2/projects"), tokens)
            snap = freeze(typed, p, [reg["objective"]])
            finding = must(api, "viewer", "GET", f"{p}/findings/{reg['finding']}")
            plan = dict(goal_id=int(finding["goal_id"]), goal_version=int(finding["goal_version"]),
                        manifest_id=int(reg["manifest"]["id"]), manifest_version=int(reg["manifest"]["version"]),
                        definition_id=int(reg["definition"]["id"]), definition_version=int(reg["definition"]["version"]),
                        initial_snapshot_id=int(snap["id"]), tool=tool, program=reg["program"], protocol=reg["protocol"],
                        normal_input=reg["inputs"]["normal_input"], missing_input=reg["inputs"]["missing_public_id_input"],
                        max_model_calls=4, max_executions=2, wall_seconds=120)
            if getattr(args, "compact_context", False):
                plan.update(context_evidence="experiment-evidence@1", context_presentation="research-view-compact@1")
            base = p + "/export-checks"

            def read(check):
                return must(api, "editor", "GET", f"{base}/{check}")

            def terminal(check):
                def done():
                    value = read(check)
                    return value if value["state"] not in ACTIVE else None
                return until(done)

            def counts():
                return tuple(int(part) for part in sql(f"""SELECT
                    (SELECT count(*) FROM jobs WHERE project_id={int(p[1:])})::text || '|' ||
                    (SELECT count(*) FROM executions WHERE project_id={int(p[1:])})::text""").split("|"))

            cases = {}
            for name, state, reason, tools in [
                ("budget", "budget_exhausted", "execution_or_followup_budget", 0),
                ("duplicate", "blocked", "duplicate_control", 1),
                ("unknown", "unknown", "invocation_unknown", 1),
                ("refused", "blocked", "invocation_refused", 0),
                ("invalid", "blocked", "invocation_invalid_output", 0),
            ]:
                mode = name
                before = counts()
                endpoint_before = len(frames)
                overrides = {"max_model_calls": 1} if name == "budget" else {}
                check = start_plan(api, base, plan, name, **overrides)
                result = terminal(check)
                assert (result["state"], result["reason"]) == (state, reason), result
                assert counts() == (before[0] + tools, before[1] + tools), (name, before, counts())
                cases[name] = dict(view=result, workflow_job_delta=tools, execution_delta=tools,
                                   provider_wires=frames[endpoint_before:])
                if tools:
                    action = result["actions"][0]
                    receipt = must(api, "editor", "GET", f"{p}/research-executions/{action['execution_id']}")
                    assert receipt["state"] == "succeeded"
                    assert any(row["role"] == "stdout" for row in receipt["output_members"])
                    cases[name]["execution_receipt"] = receipt

            mode = "regular"
            before = counts()
            audit_failure(sql, "export_check.observation")
            check = start_plan(api, base, plan, "restart")
            execution_id = until(lambda: sql(f"""SELECT e.id FROM executions e WHERE e.state='succeeded'
                    AND e.request_key='@b03/{check}/execution/1'"""))
            assert read(check)["state"] == "awaiting_execution"
            prior_receipt = must(api, "editor", "GET", f"{p}/research-executions/{execution_id}")
            app.kill()
            restore_audit(sql)
            api = Client(app.start(), tokens)
            result = terminal(check)
            assert result["state"] == "finished"
            assert counts() == (before[0] + 2, before[1] + 2)
            assert [str(a["execution_id"]) for a in result["actions"]].count(execution_id) == 1
            same = must(api, "editor", "GET", f"{p}/research-executions/{execution_id}")
            assert same == prior_receipt
            cases["restart"] = dict(view=result, restored_receipt=same, first_execution_replayed=False)

            mode = "regular"
            before = counts()
            audit_failure(sql, "execution.succeeded")
            check = start_plan(api, base, plan, "execution-unknown")
            result = terminal(check)
            restore_audit(sql)
            assert (result["state"], result["reason"]) == ("unknown", "execution_interrupted")
            assert counts() == (before[0] + 1, before[1] + 1)
            action = result["actions"][0]
            receipt = must(api, "editor", "GET", f"{p}/research-executions/{action['execution_id']}")
            assert receipt["state"] == "interrupted" and receipt["output_members"] == []
            cases["execution_unknown"] = dict(view=result, execution_receipt=receipt, execution_delta=1,
                                               fault="audit failed after the successful process path")

            mode = "regular"
            before = counts()
            audit_failure(sql, "export_check.pending_work")
            check = start_plan(api, base, plan, "revoke")
            until(lambda: sql(f"""SELECT i.state FROM coreb_invocations i JOIN coreb_conversations c
                  ON (c.project_id,c.id)=(i.project_id,i.conversation_id)
                  WHERE c.request_key='@b03/{check}/round/1'""") == "succeeded")
            prior.set_grant(api, p, False)
            restore_audit(sql)
            result = terminal(check)
            assert (result["state"], result["reason"]) == ("blocked", "authorization_or_goal_changed")
            assert counts() == before
            cases["revoke"] = dict(view=result, execution_delta=0)
            prior.set_grant(api, p, True)

            mode = "cancel"
            before = counts()
            check = start_plan(api, base, plan, "cancel")
            assert received.wait(15)
            until(lambda: read(check)["state"] == "awaiting_model")

            def cancel():
                status, _ = api.request("editor", "POST", f"{base}/{check}/cancel", {"revision": read(check)["revision"]})
                assert status in (204, 409), status
                return status == 204

            until(cancel)
            cancelled = terminal(check)
            release.set()
            assert cancelled["state"] == "cancelled"
            assert cancelled["invocations"][0]["state"] == "unknown" and counts() == before
            cases["cancel"] = dict(view=cancelled, execution_delta=0)

            mode = "regular"
            before = counts()
            audit_failure(sql, "export_check.pending_work")
            check = start_plan(api, base, plan, "superseded-goal")
            until(lambda: sql(f"""SELECT i.state FROM coreb_invocations i JOIN coreb_conversations c
                  ON (c.project_id,c.id)=(i.project_id,i.conversation_id)
                  WHERE c.request_key='@b03/{check}/round/1'""") == "succeeded")
            goal_path = p + f"/graphs/exploration/nodes/{plan['goal_id']}"
            prior_goal = must(api, "viewer", "GET", goal_path)
            amendment = "修订目标：只评估当前构建和执行环境；不扩展到其他输入。"
            updated_goal = must(api, "editor", "PUT", goal_path, {
                "revision": prior_goal["version"], "label": amendment,
                "artifact_id": prior_goal["artifact_id"], "artifact_version": prior_goal["artifact_version"],
            })
            restore_audit(sql)
            stopped = terminal(check)
            assert (stopped["state"], stopped["reason"]) == ("blocked", "authorization_or_goal_changed")
            assert counts() == before
            next_check = start_plan(api, base, plan, "revised-goal", goal_version=updated_goal["version"],
                                    max_model_calls=1)
            next_result = terminal(next_check)
            assert next_result["state"] == "budget_exhausted" and counts() == before
            first = must(api, "editor", "GET", f"{p}/invocations/{next_result['invocations'][0]['id']}")
            state = json.loads(first["effective_messages"][-len(first["source_refs"])-2]["content"])
            assert state["contract"] == "research-working-state@1" and state["goal"]["text"] == amendment
            if getattr(args, "compact_context", False):
                assert state["presentation"] == "research-view-compact@1"
            assert state["goal"]["record"]["revision"] == updated_goal["version"]
            assert must(api, "viewer", "GET", goal_path+"?version=1") == prior_goal
            cases["goal_revision"] = dict(previous=stopped, next=next_result, latest_goal=state["goal"], input_sha256=first["input_sha256"],
                                          execution_delta=0, boundary="new authorised run pins current stored goal")
            if paired_restore is not None:
                return paired_restore(tmp, dsn, sql, binary, env, tokens, api, p, cases, frames)
            return cases
        finally:
            release.set()
            app.kill()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ("server", "model", "out"):
        parser.add_argument("--" + name, type=Path, required=True)
    parser.add_argument("--compact-context", action="store_true")
    args = parser.parse_args()
    with TemporaryDirectory(prefix="b03-fault-pg-", dir="/tmp") as pg, TemporaryDirectory(
            prefix="b03-fault-app-", dir="/tmp") as app:
        with database(Path(pg)) as (dsn, sql, _):
            cases = test(Path(app), dsn, sql, args)
    persist(args.out, dict(mode="local_fixture_with_real_postgresql_and_exporter", vendor_calls=0, cases=cases))
    print("PASS B03 boundaries:", ", ".join(cases), flush=True)


if __name__ == "__main__":
    main()
