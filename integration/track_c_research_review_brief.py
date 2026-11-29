"""Private workbench reads over the existing synthetic counter research flow."""
import argparse
import json
from pathlib import Path
from tempfile import TemporaryDirectory
import time

from acceptance import database, service
from core_c1_tokenizer import write_contract
from core_c3_flash import encode
from counter_research_b04 import fixture_reply, install, prepare_check, validate_trace
from export_check_b03 import loopback_model
from export_check_faults_b03 import ACTIVE
from http_fixture import Client, must


def exercise(tmp, dsn, sql, args):
    binary, env, identities, program = install(tmp, dsn, False)

    mode = {"insufficient": False}

    def decide(payload):
        if not mode["insufficient"]:
            return fixture_reply(payload)
        draft = dict(schema_version=1, judgment="insufficient", hypothesis="More data is needed.",
                     observations=[], conditions=[], unresolved=["No suitable observation."],
                     recommendation=dict(action="request_evidence",
                                         rationale="Keep this open for review.", source_indices=[]))
        return encode({"model": payload["model"], "choices": [{"finish_reason": "stop",
                        "message": {"content": encode(draft).decode()}}]})

    with loopback_model(args.server, args.model, decide, False, 12288) as (endpoint, frames, _):
        local = write_contract(tmp / "capacity.json", endpoint, args.server, args.model,
                               reserve=700, context_window=12288)
        env.update(AEGIS_MODEL_ENDPOINT=endpoint, AEGIS_MODEL_ID="aegis-synthetic",
                   AEGIS_MODEL_CAPACITY_FILE=str(local))
        with service(binary, env) as url:
            api = Client(url, identities)
            project, plan, finding = prepare_check(api, program)
            plan.update(context_evidence="experiment-evidence@1", context_stderr=True)
            route = project + "/research-checks"
            assert must(api, "editor", "GET", route) == {
                "contract_version": 1, "items": [], "next_after": None}
            must(api, "viewer", "GET", route, expected=403)

            def run_existing(key):
                case = dict(plan, request_key=key)
                accepted = must(api, "editor", "POST", route, case, expected=202)
                path = f"{route}/{accepted['id']}"
                deadline = time.monotonic() + 90
                while time.monotonic() < deadline:
                    check = must(api, "editor", "GET", path)
                    if check["state"] not in ACTIVE:
                        return path, check
                    time.sleep(.1)
                raise AssertionError("counter research run did not reach a terminal state")

            path, finished = run_existing("workbench-counter")
            preliminary = [must(api, "editor", "GET", project + "/invocations/" + str(round_["id"]))
                           for round_ in finished["invocations"]]
            args.out.write_text(json.dumps({"first_terminal": finished, "provider_frames": frames,
                                           "invocation_ledgers": preliminary}, ensure_ascii=False, indent=2) + "\n",
                                encoding="utf-8")
            ledger, execution = validate_trace(api, project, finished, frames)
            assert finished["state"] == "finished" and len(execution) == 2
            assert [item["action"]["control"] for item in execution] == [
                "compare_reference", "inspect_structure"]
            used = len(frames)
            brief = must(api, "editor", "GET", path + "/review-brief")
            assert brief["contract_version"] == 1 and brief["run"]["state"] == "finished"
            draft = brief["draft"]
            expected = ledger[-1]["provider_outcome"]["draft"]
            assert draft["model_judgment"] == expected["judgment"]
            assert draft["model_statements"] == expected["observations"]
            assert draft["invocation_id"] == ledger[-1]["id"]
            assert draft["snapshot_id"] == ledger[-1]["context_snapshot_id"]
            assert draft["result_schema_ref"] == ledger[-1]["result_schema_ref"]
            assert draft["conditions"] == expected["conditions"]
            assert draft["unresolved"] == expected["unresolved"]
            cited = set(draft["stop_source_indices"])
            for statement in draft["model_statements"]:
                cited.update(statement["source_indices"])
            assert {source["citation_index"] for source in draft["sources"]} == cited
            for ref in draft["sources"]:
                assert all(ref[k] == ledger[-1]["source_refs"][ref["citation_index"] - 1][k] for k in ref)
                assert "content" not in ref

            assert must(api, "editor", "GET", path + "/review-brief") == brief
            must(api, "viewer", "GET", path + "/review-brief", expected=403)
            must(api, "owner", "PUT", project + "/members", {"member":"outside","role":"editor"}, expected=204)
            assert must(api, "outside", "GET", route)["items"] == []
            must(api, "outside", "GET", path + "/review-brief", expected=404)
            assert len(frames) == used
            assert must(api, "viewer", "GET", f"{project}/findings/{finding}")["status"] == "candidate"

            mode["insufficient"] = True
            blocked_path, incomplete = run_existing("workbench-counter-missing-evidence")
            assert incomplete["state"] == "needs_evidence"
            assert must(api, "editor", "GET", blocked_path + "/review-brief")["draft"] is None
            first = must(api, "editor", "GET", route + "?limit=1")
            assert [r["id"] for r in first["items"]] == [finished["id"]]
            second = must(api, "editor", "GET", route + "?limit=1&after=" + str(first["next_after"]))
            assert [r["id"] for r in second["items"]] == [incomplete["id"]]
            assert second["next_after"] is None

            recorded = len(frames)
            sql("UPDATE coreb_conversations SET revision=revision+1 WHERE id=" +
                str(int(finished["conversation_id"])))
            must(api, "editor", "GET", path + "/review-brief", expected=409)
            must(api, "owner", "PUT", project + "/members", {"member":"editor","role":"viewer"}, expected=204)
            must(api, "editor", "GET", route, expected=403)
            must(api, "owner", "PUT", project + "/members", {"member":"editor","role":"editor"}, expected=204)
            assert must(api, "editor", "GET", route)["items"] == []
            must(api, "editor", "GET", path + "/review-brief", expected=404)
            assert len(frames) == recorded

            assert sql("SELECT count(*) FROM executions") == "2"
            report = {
                "provider": "deterministic_local_fixture", "paid_calls": 0,
                "fixed_executions": 2, "provider_responses": recorded,
                "finished_review_brief": brief, "needs_evidence_run": incomplete["id"],
                "actual_execution_evidence": execution,
                "invocation_ledgers": ledger, "provider_frames": frames,
                "finding_status": "candidate",
                "negative_results": {
                    "viewer_rejected": True, "other_editor_cannot_read": True,
                    "stale_conversation_conflict": True, "revoked_and_new_generation_rejected": True,
                    "insufficient_has_no_draft": True, "reads_created_no_dispatches": True,
                },
            }
            args.out.write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
            print("PASS private research workbench, final result and citations, one needs-evidence run, authorization and no read dispatch")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for option in ("server", "model", "out"):
        parser.add_argument("--" + option, type=lambda path: Path(path).resolve(), required=True)
    args = parser.parse_args()
    if args.out.exists():
        raise SystemExit("Choose a new output file")
    with TemporaryDirectory(prefix="tc-review-pg-", dir="/tmp") as pg:
        with TemporaryDirectory(prefix="tc-review-app-", dir="/tmp") as app:
            with database(Path(pg)) as (dsn, sql, _):
                exercise(Path(app), dsn, sql, args)
