"""Isolated PostgreSQL fault tests for specialist authorization and cancellation recovery.

All provider replies come from the local deterministic HTTPS fixture. No external
provider or real model is contacted. The first case holds an accepted child
invocation across restart while only the saved parent capability grant changes.
The second injects the persisted cancelling checkpoint while child conversation
creation is held at Core-B's idempotency lock, exercising the no-child stop path.
"""

import argparse
import hashlib
import json
import os
from pathlib import Path
import select
import subprocess
import tempfile
import threading
import time

from acceptance import ROOT, database, run
from agent_v040 import permission
from core_r1_faults import Service
from http_fixture import Client, must
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, cloud_fixture
from question_context_evidence import deployment, require, state_from_wire, step_response
from specialist_delegation import prepare_case


ACTIVE = {"pending_model", "awaiting_model", "pending_work", "awaiting_work",
          "awaiting_workflow", "awaiting_execution", "cancelling"}


class AdvisoryGate:
    """Hold one PostgreSQL advisory key in an independent psql session."""

    def __init__(self, dsn, key):
        self.key = key
        pg = Path(os.getenv("PGBIN") or run(["pg_config", "--bindir"]).stdout.strip())
        self.proc = subprocess.Popen(
            [pg / "psql", "-XAtq", "-v", "ON_ERROR_STOP=1", dsn],
            stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
            text=True, bufsize=1,
        )
        self.proc.stdin.write(
            f"SELECT pg_advisory_lock(hashtextextended('{key}',0));\n"
            "SELECT 'SPECIALIST_GATE_READY';\n"
        )
        self.proc.stdin.flush()
        deadline = time.monotonic() + 10
        while time.monotonic() < deadline:
            ready, _, _ = select.select([self.proc.stdout], [], [], 0.1)
            if ready:
                line = self.proc.stdout.readline().strip()
                if line == "SPECIALIST_GATE_READY":
                    return
            if self.proc.poll() is not None:
                raise RuntimeError("advisory gate exited: " + self.proc.stderr.read())
        self.close()
        raise TimeoutError("could not acquire PostgreSQL advisory gate: " + key)

    def close(self):
        if self.proc is None:
            return
        if self.proc.poll() is None:
            try:
                self.proc.stdin.write("\\q\n")
                self.proc.stdin.flush()
                self.proc.wait(timeout=5)
            except (BrokenPipeError, OSError, subprocess.TimeoutExpired):
                self.proc.kill()
                self.proc.wait(timeout=5)
        self.proc = None

    def __enter__(self):
        return self

    def __exit__(self, *_exc):
        self.close()


def wait_until(read, predicate, label, timeout=30):
    deadline = time.monotonic() + timeout
    latest = None
    while time.monotonic() < deadline:
        latest = read()
        if predicate(latest):
            return latest
        time.sleep(0.05)
    raise TimeoutError((label, latest))


def api_run(api, project, run_id):
    return must(api, "editor", "GET", project + "/research-checks/" + str(run_id))


def run_checkpoint(sql, project_id, run_id):
    raw = sql(
        "SELECT json_build_object('state',state,'revision',revision,'checkpoint',checkpoint)::text "
        f"FROM export_check_runs WHERE project_id={project_id} AND id={run_id}"
    )
    return json.loads(raw)


def invocation_rows(sql):
    raw = sql("""SELECT coalesce(json_agg(json_build_object(
      'id',i.id,'conversation_id',i.conversation_id,'request_key',i.request_key,'state',i.state,
      'capability',m.snapshot->'config'->>'capability','grant_generation',i.grant_generation,
      'wire_request_sha256',i.wire_request_sha256,
      'assistant_messages',(SELECT count(*) FROM coreb_messages a
        WHERE a.project_id=i.project_id AND a.conversation_id=i.conversation_id
          AND a.seq=i.user_seq+1 AND a.role='assistant'),
      'provider_dispatches',(SELECT count(*) FROM coreb_provider_dispatches d
        WHERE d.project_id=i.project_id AND d.invocation_id=i.id)
    ) ORDER BY i.id),'[]'::json)::text
    FROM coreb_invocations i JOIN coreb_conversations c
      ON (c.project_id,c.id)=(i.project_id,i.conversation_id)
    JOIN coreb_manifests m ON (m.project_id,m.id)=(c.project_id,c.manifest_id)""")
    return json.loads(raw)


def provider_dispatch_rows(sql, project_id):
    raw = sql("""SELECT coalesce(json_agg(json_build_object(
      'invocation_id',invocation_id,'request_sha256',request_sha256,'receipt',receipt
    ) ORDER BY invocation_id),'[]'::json)::text
    FROM coreb_provider_dispatches WHERE project_id=""" + str(project_id))
    return json.loads(raw)


def build_identity(app):
    paths = (
        "internal/coreb/invoke.go",
        "internal/coreb/working_history_parents.go",
        "internal/coreb/research_state_binding.go",
        "internal/exportcheck/context_a03.go",
        "internal/exportcheck/delegation.go",
    )
    return {
        "binary_sha256": hashlib.sha256(app.binary.read_bytes()).hexdigest(),
        "source_sha256": {path: hashlib.sha256((ROOT / path).read_bytes()).hexdigest() for path in paths},
        "builder": "integration.question_context_evidence.deployment; go build from integration.acceptance.ROOT",
    }


def grant_generation(sql, project_id, capability):
    raw = sql(
        "SELECT generation FROM agent_capability_grants "
        f"WHERE project_id={project_id} AND actor='editor' AND capability_key='{capability}'"
    )
    return int(raw)


def make_environment(tmp, dsn):
    binary, env, tokens, program = deployment(tmp, dsn)
    cfg = dict(DEPLOYMENTS["openai"], max_input_bytes=32768,
               provider_max_generation_tokens=1024, timeout_seconds=60)
    provider_file = tmp / "providers.json"
    provider_file.write_text(json.dumps({"version": 1, "providers": [cfg]}), encoding="utf-8")
    env.update(AEGIS_CLOUD_PROVIDER_FILE=str(provider_file), OPENAI_API_KEY=FIXTURE_KEY,
               DEEPSEEK_API_KEY="", AEGIS_WORKERS="1")
    return binary, env, tokens, program, cfg


def stage_accepted_child(api, project, plan, dsn, sql, app, frames, out):
    project_id = int(project.rsplit("/", 1)[1])
    with AdvisoryGate(dsn, "coreb:invocation:4") as invocation_gate:
        created = must(api, "editor", "POST", project + "/research-checks", plan, 202)
        run_id = int(created["id"])
        path = project + "/research-checks/" + str(run_id)
        view = wait_until(
            lambda: api_run(api, project, run_id),
            lambda value: value["state"] == "awaiting_model"
            and len(value["invocations"]) == 4
            and value["delegations"][-1]["state"] == "active",
            "run did not reach active accepted child",
        )
        cp = run_checkpoint(sql, project_id, run_id)
        delegation = cp["checkpoint"]["delegations"][-1]
        require(delegation["conversation_id"] > 0, "child conversation was not committed")
        require(delegation["parent_capability"] == "words@1", "unexpected parent capability")
        require(delegation["manifest"]["capability"] == "lines@1", "child does not use the distinct capability")
        parent_before = grant_generation(sql, project_id, "words@1")
        child_before = grant_generation(sql, project_id, "lines@1")
        require(parent_before == delegation["parent_capability_epoch"], "saved parent grant epoch differs before revoke")

        rows = invocation_rows(sql)
        child = next(row for row in rows if row["id"] == 4)
        require(child["state"] == "accepted", f"child invocation is {child['state']}, not accepted")
        require(child["capability"] == "lines@1" and child["grant_generation"] == child_before,
                "accepted child invocation is not pinned to the distinct child capability")
        require(len(frames) == 3, f"expected three parent setup calls before restart, got {len(frames)}")

        # Hold the B03 scheduler too, so it cannot cancel before restart. Core-B
        # Resume remains responsible for the accepted child after the old service dies.
        run_gate = AdvisoryGate(dsn, f"aegis:export-check/{run_id}")
        permission(api, project, "words@1", False)
        permission(api, project, "words@1", True)
        parent_after = grant_generation(sql, project_id, "words@1")
        require(parent_after > parent_before, "parent grant generation did not change on revoke/regrant")
        app.kill()
        invocation_gate.close()
        run_gate.close()

        api = Client(app.start(), api.tokens)
        typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
        state = wait_until(
            lambda: next(row for row in invocation_rows(sql) if row["id"] == 4),
            lambda row: row["state"] != "accepted",
            "Core-B Resume did not settle the accepted invocation",
            timeout=20,
        )
        time.sleep(0.5)
        after = {
            "run_id": run_id,
            "project_id": project_id,
            "parent_grant_before": parent_before,
            "parent_grant_after": parent_after,
            "child_grant": child_before,
            "child_invocation": state,
            "invocations": invocation_rows(sql),
            "provider_dispatches": provider_dispatch_rows(sql, project_id),
            "fixture_frames": frames,
            "build_identity": build_identity(app),
        }
        (out / "parent-regrant-restart-failure.json").write_text(
            json.dumps(after, indent=2), encoding="utf-8",
        )
        require(len(frames) == 3, f"restart sent a provider request after parent grant changed: {len(frames)} frames")
        require(state["provider_dispatches"] == 0, f"child left a dispatch record: {state}")
        require(state["assistant_messages"] == 0, f"child wrote an assistant result: {state}")
        final_view = api_run(api, project, run_id)
        bundle = {
            "run_before_restart": view,
            "checkpoint_before_restart": cp,
            "grant_generations": {"parent_before": parent_before, "parent_after": parent_after,
                                  "child": child_before},
            "invocations_after_resume": invocation_rows(sql),
            "provider_dispatches_after_resume": provider_dispatch_rows(sql, project_id),
            "run_after_resume": final_view,
            "fixture_frames": frames,
            "build_identity": build_identity(app),
        }
        (out / "parent-regrant-restart.json").write_text(json.dumps(bundle, indent=2), encoding="utf-8")
        return api, typed, project, run_id, bundle


def run_case(tmp, dsn, sql, out):
    binary, env, tokens, program, cfg = make_environment(tmp, dsn)
    app = Service(binary, env)
    block_delegate = threading.Event()
    allow_delegate = threading.Event()
    delegate_waiting = threading.Event()
    unexpected = []

    def respond(_payload, wire, _mode):
        state = state_from_wire(wire)
        assignment = state.get("assignment")
        base = {"schema_version": 1, "thought": "Deterministic restart fixture."}
        if assignment:
            unexpected.append("specialist provider request observed")
            step = dict(base, kind="finish", summary="Unexpected specialist dispatch.")
        elif not (state.get("observations") or []):
            step = dict(base, kind="act", action={"tool": "first_sample", "arguments": {}})
        elif not (state.get("questions") or []):
            observation = state["observations"][0]
            step = dict(base, kind="propose", proposal={
                "statement": "All authorized samples export count 7.",
                "raised_by": observation["id"], "checks": ["exclude"],
            })
        elif not (state.get("delegations") or []):
            if block_delegate.is_set():
                delegate_waiting.set()
                if not allow_delegate.wait(20):
                    unexpected.append("test did not release delegated response")
                    step = dict(base, kind="finish", summary="Fixture timeout.")
                    return step_response(wire["model"], step)
            step = dict(base, kind="act", action={
                "tool": "delegate_output_reader",
                "arguments": {"question_key": state["questions"][0]["key"]},
            })
        else:
            unexpected.append("unexpected parent request after fault boundary")
            step = dict(base, kind="finish", summary="Unexpected parent dispatch.")
        return step_response(wire["model"], step)

    with cloud_fixture(tmp, respond=respond, request_mode=lambda _question: "recovery-fault") as (proxy, cert, frames, _release):
        env.update(HTTPS_PROXY=proxy, NO_PROXY="127.0.0.1,localhost", SSL_CERT_FILE=str(cert))
        api = Client(app.start(), tokens)
        typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)

        # Each test uses a fresh project. The first invocation sequence is
        # deterministic: parent turns 1-3, then the accepted child is invocation 4.
        project, plan = prepare_case(api, typed, program, cfg, specialist_capability="lines@1")
        api, typed, project, run_id, restart_bundle = stage_accepted_child(
            api, project, plan, dsn, sql, app, frames, out,
        )
        require(not unexpected, f"unexpected dispatches during parent grant recovery: {unexpected}")

        # A second isolated project stages cancellation after assignment is
        # committed but before Core-B can create the child conversation. The
        # direct SQL update emulates the durable cancelling checkpoint because
        # the scheduler's per-run advisory lock is deliberately held in Create.
        project2, plan2 = prepare_case(api, typed, program, cfg, specialist_capability="lines@1")
        plan2["request_key"] = "specialist-cancel-before-child-create"
        project2_id = int(project2.rsplit("/", 1)[1])
        created2 = must(api, "editor", "POST", project2 + "/research-checks", plan2, 202)
        run2 = int(created2["id"])
        block_delegate.set()
        try:
            require(delegate_waiting.wait(30), "second run never reached the delegation decision")
            key = f"coreb-conversation:{project2_id}:editor:@b03/{run2}/round/4"
            with AdvisoryGate(dsn, key) as create_gate:
                allow_delegate.set()
                active = wait_until(
                    lambda: run_checkpoint(sql, project2_id, run2),
                    lambda value: value["state"] == "pending_model"
                    and value["checkpoint"]["delegations"][-1]["state"] == "active"
                    and value["checkpoint"].get("conversation_id", 0) == 0,
                    "assignment was not persisted before child conversation creation",
                )
                delegation = active["checkpoint"]["delegations"][-1]
                parent_conversation = int(delegation["parent_conversation_id"])
                before = sql(
                    "SELECT state FROM coreb_conversations "
                    f"WHERE project_id={project2_id} AND id={parent_conversation}"
                )
                require(before == "open", "saved parent conversation was not open before cancellation")
                sql(
                    "UPDATE export_check_runs SET state='cancelling', "
                    "checkpoint=jsonb_set(checkpoint,'{reason}',to_jsonb('actor_requested_stop'::text),true), "
                    f"revision=revision+1,updated_at=clock_timestamp() WHERE project_id={project2_id} AND id={run2}"
                )
                create_gate.close()

            stopped = wait_until(
                lambda: api_run(api, project2, run2),
                lambda value: value["state"] == "cancelled",
                "active assignment cancellation did not settle",
                timeout=20,
            )
            parent_state = sql(
                "SELECT state FROM coreb_conversations "
                f"WHERE project_id={project2_id} AND id={parent_conversation}"
            )
            child_conversations = sql(
                "SELECT count(*) FROM coreb_conversations "
                f"WHERE project_id={project2_id} AND actor='editor' "
                f"AND request_key='@b03/{run2}/round/4'"
            )
            require(parent_state == "closed", "stop left the saved parent conversation open")
            require(child_conversations == "0", "cancel-before-create left a child conversation behind")
            require(stopped["delegations"][-1]["state"] == "stopped", "terminal assignment was not marked stopped")
            require(not unexpected, f"unexpected dispatches during cancellation recovery: {unexpected}")
            require(len(frames) == 6, f"expected six parent calls and no child send, got {len(frames)}")
            cancel_bundle = {
                "checkpoint_before_cancel": active,
                "run_after_cancel": stopped,
                "parent_conversation_state": parent_state,
                "child_conversation_count": int(child_conversations),
                "fixture_frames": frames,
            }
            (out / "cancel-before-child-create.json").write_text(
                json.dumps(cancel_bundle, indent=2), encoding="utf-8",
            )
        finally:
            allow_delegate.set()

        summary = {
            "status": "PASS", "provider": "local deterministic HTTPS fixture",
            "real_model_calls": 0, "external_provider_calls": 0,
            "accepted_child_restart": "parent grant revoke/regrant rejected before dispatch",
            "cancel_before_child_create": "saved parent closed; no child conversation created",
            "restart_additional_child_sends": 0,
            "fixture_requests": len(frames), "unexpected_fixture_responses": unexpected,
            "limitations": [
                "This validates runtime authorization and cancellation recovery only; it does not measure model quality.",
                "The cancel-before-create case stages the durable cancelling checkpoint directly because the held per-run lock prevents the public cancellation endpoint from acquiring its run lock.",
            ],
        }
        (out / "result.json").write_text(json.dumps(summary, indent=2), encoding="utf-8")
        (out / "provider-frames.json").write_text(json.dumps(frames, indent=2), encoding="utf-8")
        return summary


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path,
                        default=ROOT / "docs/verification/codex-specialist/recovery-001")
    args = parser.parse_args()
    out = args.out.resolve()
    out.mkdir(parents=True, exist_ok=False)
    with tempfile.TemporaryDirectory(prefix="codex-specialist-recovery-pg-", dir="/tmp") as pg, \
         tempfile.TemporaryDirectory(prefix="codex-specialist-recovery-app-", dir="/tmp") as tmp:
        with database(Path(pg)) as (dsn, sql, _restart):
            result = run_case(Path(tmp), dsn, sql, out)
    print(json.dumps(result, indent=2))


if __name__ == "__main__":
    main()
