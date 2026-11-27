"""Verify R.1 exporter feedback products survive a service restart after provider unknown."""
import json
import os
from pathlib import Path
import tempfile

import export_field_feedback as base
from acceptance import database
from agent_local_model import local_server
from context_selection_openai_transport import worker_result
from core_c1_joint import recording_relay
from core_c1_tokenizer import write_contract
from core_c3_flash import encode, persist
from core_c3_run import sha
from core_r1_faults import Service
from http_fixture import Client, must
from research_acceptance import environment


def run_recovery(out, model_server, model_file):
    out.mkdir(parents=True, exist_ok=False)
    with tempfile.TemporaryDirectory(dir="/tmp", prefix="export-feedback-recovery-") as folder:
        tmp = Path(folder)
        with database(tmp) as (dsn, sql, _):
            with local_server(model_server, model_file, context_window=base.LOCAL_WINDOW) as native:
                relay = base.Relay(type("Args", (), {"out": out, "python": "python3"})(), "")
                with recording_relay(native, relay) as (endpoint, frames, gate, _):
                    gate["mode"] = "fixture"
                    binary, env, tokens, program = base.deployment(tmp, dsn)
                    contract = write_contract(tmp / "capacity.json", endpoint, model_server, model_file,
                                              reserve=base.LOCAL_OUTPUT, context_window=base.LOCAL_WINDOW)
                    env.update(AEGIS_MODEL_ENDPOINT=endpoint, AEGIS_MODEL_ID="aegis-synthetic",
                               AEGIS_MODEL_CAPACITY_FILE=str(contract))
                    app = Service(binary, env)
                    try:
                        url = app.start()
                        api = Client(url, tokens)
                        typed = Client(url.replace("/v1/projects", "/v2/projects"), tokens)
                        reg = base.register(api, program)
                        p = reg["project"]
                        pins = [reg["objective"]]
                        prior = None
                        turns = []
                        executions = []

                        for idx, action in enumerate(("normal_input", "missing_public_id_input"), 1):
                            snap = base.freeze(typed, p, pins)
                            q = ("Evaluate the fixed exporter protocol and choose the next action. Controls completed: "
                                 + (", ".join(x["action"] for x in executions) if executions else "none")
                                 + ". Available experimental choices are normal_input (nonempty public_id) and "
                                 "missing_public_id_input (same count, public_id absent). " + base.REVIEW_SCOPE)
                            if executions:
                                q += " The fixed stdout and execution observation are separate sources. Cite the execution observation when reporting an input or exit status. Keep each note concise."
                            row, draft = base.turn(api, p, reg["manifest"], snap, f"recovery-feedback-{idx}",
                                                   q, relay, frames, native, prior)
                            base.validation(draft is not None and draft["recommendation"]["action"] == action,
                                            f"Unexpected deterministic action at turn {idx}")
                            turns.append(row)
                            event, sources = base.execute(api, reg, action, row["invocation"]["id"], not executions)
                            executions.append(event)
                            pins = sources
                            prior = row["invocation"]

                        # Third model request deterministically returns transport_unknown; it is not an R.1 execute.
                        snap = base.freeze(typed, p, pins)
                        relay.sample_faults["recovery-unknown"] = (
                            502, encode({"error": {"type": "transport_unknown"}}),
                            {"X-AEGIS-Provider-Outcome": "transport_unknown"})
                        q = ("Controls completed: normal_input, missing_public_id_input. State the final judgment using "
                             "the current pinned evidence. " + base.REVIEW_SCOPE)
                        pending, draft = base.turn(api, p, reg["manifest"], snap, "recovery-unknown", q,
                                                   relay, frames, native, prior)
                        base.validation(draft is None and pending["invocation"]["state"] == "unknown",
                                        "Expected persisted provider unknown invocation")

                        before = {}
                        for event in executions:
                            eid = event["receipt"]["execution_id"]
                            rec = must(api, "viewer", "GET", f"{p}/research-executions/{eid}")
                            base.validation(rec == event["receipt"], "Execution receipt changed before restart")
                            before[str(eid)] = rec
                        app.kill()
                        recovered_url = app.start()
                        recovered = Client(recovered_url, tokens)
                        recovered_typed = Client(recovered_url.replace("/v1/projects", "/v2/projects"), tokens)

                        same = []
                        for event in executions:
                            eid = event["receipt"]["execution_id"]
                            receipt = must(recovered, "viewer", "GET", f"{p}/research-executions/{eid}")
                            base.validation(receipt == before[str(eid)], "Execution ID or receipt changed after restart")
                            base.validation(receipt["state"] == "succeeded", "Completed export no longer succeeded")
                            verified_outputs = {}
                            for member in receipt["output_members"]:
                                body = base.read_output(recovered, p, member)
                                verified_outputs[member["role"]] = {"sha256": sha(body), "byte_length": len(body),
                                                                     "utf8": body.decode()}
                            base.validation({k: v["utf8"] for k, v in verified_outputs.items()} == event["outputs"],
                                            "Output bytes changed after restart")
                            links = must(recovered, "viewer", "GET", f"{p}/research-executions/{eid}/output-evidence")
                            base.validation(bool(links["items"]), "Precise output evidence link missing after restart")
                            same.append({"execution_id": eid, "state": receipt["state"],
                                         "output_members": verified_outputs, "evidence_id": receipt["evidence_id"],
                                         "output_evidence": links})

                        pending_after = must(recovered, "editor", "GET",
                                             f"{p}/invocations/{pending['invocation']['id']}")
                        base.validation(pending_after["id"] == pending["invocation"]["id"] and
                                        pending_after["state"] == "unknown", "Unknown invocation changed or replayed")
                        finding = must(recovered, "viewer", "GET", f"{p}/findings/{reg['finding']}")
                        base.validation(finding["status"] == "candidate", "Candidate Finding changed after restart")
                        review_items = must(recovered, "viewer", "GET", f"{p}/findings/{reg['finding']}/reviews")["items"]
                        acceptance_items = must(recovered, "viewer", "GET", f"{p}/findings/{reg['finding']}/acceptances")["items"]
                        base.validation(not review_items and not acceptance_items,
                                        "Formal review or acceptance was unexpectedly created")
                        result = {"status": "PASS", "restart": "service_restart_same_postgresql",
                                  "completed_executions": same,
                                  "provider_invocation": {"id": pending_after["id"], "state": pending_after["state"],
                                                          "replay_count": 0},
                                  "finding": finding["status"], "reviews": len(review_items),
                                  "acceptances": len(acceptance_items), "external_tool_executes": 2,
                                  "provider_dispatches": relay.sent, "postgres": sql("SHOW server_version"),
                                  "cloud_calls": 0, "paid_calls": 0}
                        persist(out / "recovery.json", result)
                        print(json.dumps(result, ensure_ascii=False), flush=True)
                    finally:
                        app.kill()


if __name__ == "__main__":
    import argparse
    parser = argparse.ArgumentParser()
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--server", type=Path, required=True)
    parser.add_argument("--model", type=Path, required=True)
    args = parser.parse_args()
    run_recovery(args.out.resolve(), args.server.resolve(), args.model.resolve())
