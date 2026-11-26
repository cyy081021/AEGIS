"""Black-box Core-C0 fixed context snapshot and conversation integration acceptance.

Runs against a disposable real PostgreSQL cluster, the pinned local HTTP encoder,
and a controllable loopback chat-completions endpoint. No external model service
or user data is used.
"""
from contextlib import contextmanager, nullcontext
from concurrent.futures import ThreadPoolExecutor
from http.server import BaseHTTPRequestHandler, HTTPServer
import hashlib
import json
from pathlib import Path
import tempfile
import threading
import time

from acceptance import ROOT, database
from agent_v040 import permission
from core_b_acceptance import wait
from core_a3_encoder_fixture import encoder
from http_fixture import Client, must
import runtime_v030 as local
from research_acceptance import environment


DOC_A = ("Northstar controller manual. Supported export format is plain text. "
         "The operator must keep the local recovery checklist with the device. " * 8)
DOC_B = ("Orchid garden ledger. The seed catalog tracks watering cycles and "
         "soil rotation for the greenhouse. " * 8)
QUESTION = "Which export format does the Northstar controller manual support?"


def sha(data):
    return hashlib.sha256(data if isinstance(data, bytes) else data.encode("utf-8")).hexdigest()


@contextmanager
def controllable_model():
    calls = []
    control = {"pause_next": False, "entered": threading.Event(), "release": threading.Event()}

    def pause_next():
        control["entered"].clear()
        control["release"].clear()
        control["pause_next"] = True

    class Handler(BaseHTTPRequestHandler):
        def do_POST(self):
            raw = self.rfile.read(int(self.headers["Content-Length"]))
            calls.append({"http_request_utf8": raw.decode("utf-8"), "payload": json.loads(raw)})
            if control["pause_next"]:
                control["pause_next"] = False
                control["entered"].set()
                control["release"].wait(20)
            payload = json.dumps({"model": "c0-controlled", "choices": [{
                "finish_reason": "stop", "message": {"content": json.dumps({
                    "summary": "The manual supports plain text.", "citations": [1]})}}]}).encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(payload)))
            self.end_headers()
            try:
                self.wfile.write(payload)
            except BrokenPipeError:
                pass

        def log_message(self, *_):
            pass

    with HTTPServer(("127.0.0.1", 0), Handler) as server:
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            yield f"http://127.0.0.1:{server.server_port}/v1/chat/completions", calls, control, pause_next
        finally:
            server.shutdown()
            thread.join(timeout=3)


def exercise(tmp, dsn, sql, embed_url, model_url, captured_calls, model_control, pause_next):
    binary, env, tokens = environment(tmp, dsn)
    env.update(AEGIS_EMBEDDING_URL=embed_url, AEGIS_MODEL_ENDPOINT=model_url,
               AEGIS_MODEL_ID="c0-controlled", AEGIS_AGENT_FIXTURES="1")
    evidence = {"checks": [], "model": "controllable loopback HTTP", "encoder": "pinned local HTTP encoder"}
    evidence["input_evidence"] = {}
    wire_records = []
    with local.running_service(binary, env) as (origin, app_proc):
        api = Client(origin, tokens)
        p = "/" + str(must(api, "owner", "POST", "", {"name": "Core-C0 fixed context"}, 201)["id"])
        foreign = "/" + str(must(api, "owner", "POST", "", {"name": "Foreign project"}, 201)["id"])
        for actor in ("editor", "viewer"):
            must(api, "owner", "PUT", p + "/members", {"member": actor, "role": actor}, 204)
        mat_a = must(api, "editor", "POST", p + "/materials", {"name": "Northstar v1", "body": DOC_A}, 201)
        mat_b = must(api, "editor", "POST", p + "/materials", {"name": "Orchid v1", "body": DOC_B}, 201)
        mat_x = must(api, "owner", "POST", foreign + "/materials", {"name": "Foreign Northstar", "body": DOC_A}, 201)["id"]
        for row, family, edition in ((mat_a, "Northstar manual", "1"), (mat_b, "Orchid ledger", "1")):
            must(api, "owner", "POST", p + "/semantic-index", {
                "material_id": int(row["id"]), "family": family, "edition": edition,
                "language": "en", "current": True}, 200)
        must(api, "owner", "POST", foreign + "/semantic-index", {
            "material_id": int(mat_x), "family": "Northstar manual", "edition": "1",
            "language": "en", "current": True}, 200)
        search = must(api, "editor", "POST", p + "/semantic-searches",
                      {"query": QUESTION, "strategy": "g8"}, 201)
        eligible = [r for r in search["items"] if r["selected"]]
        assert eligible and int(eligible[0]["material_id"]) == int(mat_a["id"]), search
        chosen = eligible[0]
        # The user fixes a smaller legal source span from the selected result.
        full_a = DOC_A.encode("utf-8")
        start = full_a.index(b"Supported export format")
        end = start + len(b"Supported export format is plain text.")
        assert chosen["range_start"] <= start < end <= chosen["range_end"]
        selection = {"material_id": int(chosen["material_id"]), "sha256": chosen["sha256"],
                     "range_start": start, "range_end": end}
        project_id = int(p[1:])
        def fixed_counts():
            return sql(f"""SELECT
              (SELECT count(*) FROM fixed_context_snapshots WHERE project_id={project_id}) || ',' ||
              (SELECT count(*) FROM fixed_context_invocations WHERE project_id={project_id}) || ',' ||
              (SELECT count(*) FROM audit_events WHERE project_id={project_id} AND action='context.freeze')""")
        def business_counts():
            return sql(f"""SELECT
              (SELECT count(*) FROM fixed_context_snapshots WHERE project_id={project_id}) || ',' ||
              (SELECT count(*) FROM fixed_context_invocations WHERE project_id={project_id}) || ',' ||
              (SELECT count(*) FROM coreb_conversations WHERE project_id={project_id}) || ',' ||
              (SELECT count(*) FROM coreb_messages WHERE project_id={project_id}) || ',' ||
              (SELECT count(*) FROM coreb_invocations WHERE project_id={project_id}) || ',' ||
              (SELECT count(*) FROM audit_events WHERE project_id={project_id} AND action='context.freeze') || ',' ||
              (SELECT count(*) FROM audit_events WHERE project_id={project_id} AND action='coreb.conversation.create') || ',' ||
              (SELECT count(*) FROM audit_events WHERE project_id={project_id} AND action='coreb.conversation.append')""")
        freeze_request = {"search_id": int(search["id"]), "sources": [selection]}
        before_failed_freeze, out_before_failed_freeze = business_counts(), len(captured_calls)
        sql("ALTER TABLE audit_events ADD CONSTRAINT fail_c0_context_freeze CHECK(action<>'context.freeze') NOT VALID")
        try:
            failed_freeze_status = api.request("editor", "POST", p + "/fixed-context-snapshots", freeze_request)[0]
        finally:
            sql("ALTER TABLE audit_events DROP CONSTRAINT fail_c0_context_freeze")
        assert failed_freeze_status >= 400
        assert business_counts() == before_failed_freeze, "failed context.freeze audit left snapshot/association/conversation/message/invocation/audit rows"
        assert len(captured_calls) == out_before_failed_freeze, "failed context.freeze audit reached provider"
        evidence["checks"].append("context.freeze audit failure rolls back snapshot, binding, conversation, message, invocation and audit counts; no provider request")

        before_concurrent_freeze, outbound_before_concurrent_freeze = business_counts(), len(captured_calls)
        with ThreadPoolExecutor(max_workers=5) as pool:
            frozen = list(pool.map(lambda _: must(api, "editor", "POST", p + "/fixed-context-snapshots", freeze_request, 201), range(5)))
        assert len({int(x["id"]) for x in frozen}) == 1
        after_concurrent_freeze = business_counts().split(",")
        before_concurrent = before_concurrent_freeze.split(",")
        assert [int(a) - int(b) for a, b in zip(after_concurrent_freeze, before_concurrent)] == [1, 0, 0, 0, 0, 1, 0, 0]
        assert len(captured_calls) == outbound_before_concurrent_freeze
        fixed_delta = fixed_counts().split(",")
        assert int(after_concurrent_freeze[0]) == int(before_concurrent[0]) + 1
        assert int(fixed_delta[2]) == int(before_concurrent[5]) + 1
        evidence["concurrent_freeze"] = {"requests": len(frozen), "snapshot_ids": [int(x["id"]) for x in frozen],
                                         "snapshot_rows_added": 1, "freeze_audit_rows_added": 1,
                                         "conversation_message_invocation_rows_added": 0,
                                         "provider_requests_added": len(captured_calls) - outbound_before_concurrent_freeze}
        evidence["checks"].append("same fixed selection concurrently freezes to one snapshot ID and one context.freeze audit")
        snap = frozen[0]
        sid = int(snap["id"])
        saved = must(api, "editor", "GET", p + f"/fixed-context-snapshots/{sid}")
        assert saved == snap
        assert len(saved["sources"]) == 1
        source = saved["sources"][0]
        assert (source["material_id"], source["range_start"], source["range_end"]) == (
            int(mat_a["id"]), start, end)
        assert source["content"] == DOC_A.encode()[start:end].decode()
        assert source["excerpt_sha256"] == sha(source["content"])
        assert all(int(r["material_id"]) != int(mat_b["id"]) for r in saved["sources"])
        evidence["snapshot"] = {"id": sid, "digest": snap["digest"], "search_id": int(search["id"]),
                                 "selected_material_id": int(mat_a["id"]), "range": [start, end],
                                 "excerpt_sha256": source["excerpt_sha256"]}
        evidence["checks"].append("G8 over real PostgreSQL with pinned local HTTP encoder; explicit subrange frozen")

        invalid_sha = dict(selection, sha256="0" * 64)
        assert api.request("editor", "POST", p + "/fixed-context-snapshots",
                           {"search_id": int(search["id"]), "sources": [invalid_sha]})[0] >= 400
        out_of_bounds = dict(selection, range_end=len(DOC_A.encode()) + 1)
        assert api.request("editor", "POST", p + "/fixed-context-snapshots",
                           {"search_id": int(search["id"]), "sources": [out_of_bounds]})[0] >= 400
        cross_project = dict(selection, material_id=int(mat_x))
        assert api.request("editor", "POST", p + "/fixed-context-snapshots",
                           {"search_id": int(search["id"]), "sources": [cross_project]})[0] in (400, 403, 404)
        assert api.request("owner", "GET", p + f"/fixed-context-snapshots/{sid}")[0] in (403, 404)
        assert api.request("editor", "GET", foreign + f"/fixed-context-snapshots/{sid}")[0] in (403, 404)
        assert all(int(x["material_id"]) != int(mat_b["id"]) for x in saved["sources"])
        evidence["checks"].append("wrong SHA, out-of-bounds range, cross-project source, cross-identity read and unselected candidate rejection")

        for cap in ("model.invoke@1", "words@1"):
            permission(api, p, cap, True)
        base = must(api, "owner", "GET", p + "/agent-configs/document-review")["config"]
        config = dict(base, provider="local", model="c0-controlled",
                      system="Use only fixed sources in the user context. Return a short factual answer.")
        must(api, "owner", "POST", p + "/agent-configs", {"profile": "c0-joint", "config": config}, 201)
        manifest = must(api, "owner", "POST", p + "/agent-manifests",
                        {"profile": "c0-joint", "version": 1, "request_key": "c0-joint-manifest"}, 201)

        def conversation_counts():
            return sql(f"""SELECT
              (SELECT count(*) FROM fixed_context_snapshots WHERE project_id={project_id}) || ',' ||
              (SELECT count(*) FROM coreb_conversations WHERE project_id={project_id}) || ',' ||
              (SELECT count(*) FROM coreb_messages WHERE project_id={project_id}) || ',' ||
              (SELECT count(*) FROM coreb_invocations WHERE project_id={project_id}) || ',' ||
              (SELECT count(*) FROM fixed_context_invocations WHERE project_id={project_id}) || ',' ||
              (SELECT count(*) FROM audit_events WHERE project_id={project_id} AND action='coreb.conversation.create') || ',' ||
              (SELECT count(*) FROM audit_events WHERE project_id={project_id} AND action='coreb.conversation.append')""")

        create_request = {"request_key": "c0-joint-audit-fail", "manifest": {"id": manifest["id"], "version": 1},
                          "message": QUESTION, "context_snapshot_id": sid}
        before_failed_create, out_before_failed_create = conversation_counts(), len(captured_calls)
        sql("ALTER TABLE audit_events ADD CONSTRAINT fail_c0_conversation_create CHECK(action<>'coreb.conversation.create') NOT VALID")
        try:
            failed_create_status = api.request("editor", "POST", p + "/conversations", create_request)[0]
        finally:
            sql("ALTER TABLE audit_events DROP CONSTRAINT fail_c0_conversation_create")
        assert failed_create_status >= 400
        assert conversation_counts() == before_failed_create, "failed create audit left conversation/message/invocation/binding rows"
        assert len(captured_calls) == out_before_failed_create, "failed create audit reached provider"
        evidence["checks"].append("conversation create audit failure rolls back conversation, message, invocation, binding and provider dispatch")

        mixed_create = dict(create_request, request_key="c0-joint-mixed-create",
                            refs=[{"kind": "material", "id": int(mat_a["id"])}])
        before_mixed_create, out_before_mixed_create = conversation_counts(), len(captured_calls)
        assert api.request("editor", "POST", p + "/conversations", mixed_create)[0] >= 400
        assert conversation_counts() == before_mixed_create and len(captured_calls) == out_before_mixed_create
        evidence["checks"].append("conversation creation rejects refs mixed with context_snapshot_id without writes or dispatch")
        with nullcontext(captured_calls) as calls:
            first = must(api, "editor", "POST", p + "/conversations", {
                "request_key": "c0-joint-first", "manifest": {"id": manifest["id"], "version": 1},
                "message": QUESTION, "context_snapshot_id": sid}, 201)
            detail = wait(api, p, first["id"], 1, {"succeeded"})
            inv = detail["invocations"][0]
            ledger1 = must(api, "editor", "GET", p + f"/invocations/{inv['id']}")
            assert ledger1["input_evidence"] == "response_recorded"
            evidence["input_evidence"]["first_turn_after_reply"] = ledger1["input_evidence"]
            assert len(calls) == 1, {"provider_calls": len(calls), "invocation_state": inv["state"]}
            assert calls[0]["payload"]["messages"] == ledger1["effective_messages"], {
                "provider_messages": calls[0]["payload"]["messages"], "ledger_messages": ledger1["effective_messages"]}
            assert sha(ledger1["effective_messages_utf8"]) == ledger1["input_sha256"]
            assert ledger1["context_snapshot_id"] == sid
            assert ledger1["context_snapshot_digest"] == snap["digest"]
            assert ledger1["source_refs"] == [{"kind": "material", "id": str(mat_a["id"])}] or \
                   ledger1["source_refs"] == [{"kind": "material", "id": int(mat_a["id"])}]
            user_data = next(m["content"] for m in calls[0]["payload"]["messages"] if m["role"] == "user" and '"sources"' in m["content"])
            layer = json.loads(user_data)
            item = layer["sources"][0]
            assert item["ref"] == {"kind": "material", "id": int(mat_a["id"])}
            assert item["label"] == chosen["name"]
            assert item["content"] == source["content"]
            assert item["sha256"] == source["excerpt_sha256"]
            assert item["byte_length"] == len(source["content"].encode())
            provenance = item["provenance"]
            assert provenance["material_sha256"] == chosen["sha256"]
            assert (provenance["range_start"], provenance["range_end"]) == (start, end)
            assert provenance["excerpt_sha256"] == source["excerpt_sha256"]
            assert provenance["edition"] == chosen["edition"]
            assert provenance["search_id"] == int(search["id"])
            assert provenance["context_snapshot_digest"] == snap["digest"]
            assert DOC_B not in user_data and len(layer["sources"]) == 1
            evidence["checks"].append("controlled local model received byte-for-byte ledger messages; fixed JSON carries excerpt and provenance; unselected candidate absent")
            wire_records.append({"invocation_id": int(inv["id"]),
                "http_request_utf8": calls[0]["http_request_utf8"],
                "http_messages": calls[0]["payload"]["messages"],
                "effective_messages_utf8": ledger1["effective_messages_utf8"],
                "input_sha256": ledger1["input_sha256"], "input_evidence": ledger1["input_evidence"]})

            # Re-label/re-index the source after the first turn. Reusing the frozen
            # snapshot must keep the original source text, edition, and input bytes.
            mixed_append = {"request_key": "c0-joint-mixed-append", "revision": detail["revision"],
                            "content": "Do not dispatch mixed source inputs.", "context_snapshot_id": sid,
                            "refs": [{"kind": "material", "id": int(mat_a["id"])}]}
            before_mixed_append, out_before_mixed_append = conversation_counts(), len(calls)
            assert api.request("editor", "POST", p + f"/conversations/{first['id']}/messages", mixed_append)[0] >= 400
            assert conversation_counts() == before_mixed_append and len(calls) == out_before_mixed_append
            evidence["checks"].append("conversation append rejects refs mixed with context_snapshot_id without writes or dispatch")

            must(api, "owner", "POST", p + "/semantic-index", {
                "material_id": int(mat_a["id"]), "family": "Northstar manual", "edition": "2",
                "language": "en", "current": True}, 200)
            second = must(api, "editor", "POST", p + f"/conversations/{first['id']}/messages", {
                "request_key": "c0-joint-second", "revision": detail["revision"],
                "content": "Please restate the supported format.", "context_snapshot_id": sid}, 202)
            detail2 = wait(api, p, first["id"], 2, {"succeeded"})
            inv2 = detail2["invocations"][1]
            ledger2 = must(api, "editor", "GET", p + f"/invocations/{inv2['id']}")
            assert len(calls) == 2 and calls[1]["payload"]["messages"] == ledger2["effective_messages"]
            assert ledger2["context_snapshot_id"] == sid and ledger2["context_snapshot_digest"] == snap["digest"]
            assert ledger2["effective_messages"][:len(ledger1["effective_messages"])] == ledger1["effective_messages"]
            second_data = [json.loads(m["content"]) for m in calls[1]["payload"]["messages"]
                           if m["role"] == "user" and '"sources"' in m["content"]]
            assert len(second_data) == 2
            assert all(x["sources"][0]["provenance"]["edition"] == chosen["edition"] for x in second_data)
            assert all(x["sources"][0]["content"] == source["content"] for x in second_data)
            wire_records.append({"invocation_id": int(inv2["id"]),
                "http_request_utf8": calls[1]["http_request_utf8"],
                "http_messages": calls[1]["payload"]["messages"],
                "effective_messages_utf8": ledger2["effective_messages_utf8"],
                "input_sha256": ledger2["input_sha256"], "input_evidence": ledger2["input_evidence"]})
            evidence["checks"].append("source re-index/relabel does not change frozen snapshot or the first turn's historical input")

            # Cancellation after dispatch must keep the conversation closed and
            # reject a late provider reply.
            pause_next()
            cancelling = must(api, "editor", "POST", p + "/conversations", {
                "request_key": "c0-joint-cancel", "manifest": {"id": manifest["id"], "version": 1},
                "message": QUESTION, "context_snapshot_id": sid}, 201)
            assert model_control["entered"].wait(8), "provider did not receive cancel fixture"
            active = must(api, "editor", "GET", p + f"/conversations/{cancelling['id']}")
            cancel_evidence = must(api, "editor", "GET", p + f"/invocations/{active['invocations'][0]['id']}")
            assert cancel_evidence["input_evidence"] == "dispatch_checkpoint"
            evidence["input_evidence"]["cancelled_call_while_provider_blocked"] = cancel_evidence["input_evidence"]
            must(api, "editor", "POST", p + f"/conversations/{cancelling['id']}/actions", {
                "action": "stop", "request_key": "c0-joint-stop", "expected_revision": active["revision"]}, 200)
            model_control["release"].set()
            cancelled = wait(api, p, cancelling["id"], 1, {"unknown", "cancelled"})
            assert cancelled["state"] == "closed" and len(cancelled["messages"]) == 1
            evidence["checks"].append("cancel after provider dispatch preserves a closed conversation and rejects the late result")

            # A grant revoked and restored while the HTTP provider is in flight
            # still fences completion by grant generation.
            pause_next()
            revoking = must(api, "editor", "POST", p + "/conversations", {
                "request_key": "c0-joint-revoke", "manifest": {"id": manifest["id"], "version": 1},
                "message": QUESTION, "context_snapshot_id": sid}, 201)
            assert model_control["entered"].wait(8), "provider did not receive revoke fixture"
            revoke_active = must(api, "editor", "GET", p + f"/conversations/{revoking['id']}")
            revoke_evidence = must(api, "editor", "GET", p + f"/invocations/{revoke_active['invocations'][0]['id']}")
            assert revoke_evidence["input_evidence"] == "dispatch_checkpoint"
            evidence["input_evidence"]["revoked_call_while_provider_blocked"] = revoke_evidence["input_evidence"]
            permission(api, p, "model.invoke@1", False)
            permission(api, p, "model.invoke@1", True)
            model_control["release"].set()
            revoked = wait(api, p, revoking["id"], 1, {"revoked"})
            assert len(revoked["messages"]) == 1
            evidence["checks"].append("runtime grant revoked and restored in flight cannot write a late assistant message")

            # Kill the main server while a request is known to be in flight.
            # Restart uses the same PostgreSQL database; recovery must classify
            # the request unknown and the previously fixed snapshot must persist.
            pause_next()
            interrupted = must(api, "editor", "POST", p + "/conversations", {
                "request_key": "c0-joint-restart", "manifest": {"id": manifest["id"], "version": 1},
                "message": QUESTION, "context_snapshot_id": sid}, 201)
            assert model_control["entered"].wait(8), "provider did not receive restart fixture"
            out_before_restart = len(captured_calls)
            app_proc.kill()
            app_proc.wait(timeout=8)
            with local.running_service(binary, env) as (restarted_origin, _):
                recovered_api = Client(restarted_origin, tokens)
                model_control["release"].set()
                recovered = wait(recovered_api, p, interrupted["id"], 1, {"unknown"})
                assert len(recovered["messages"]) == 1
                assert len(captured_calls) == out_before_restart, "recovery dispatched an additional provider request"
                restart_ledger = must(recovered_api, "editor", "GET", p + f"/invocations/{interrupted['invocation_id']}")
                assert restart_ledger["input_evidence"] == "dispatch_checkpoint"
                evidence["input_evidence"]["recovered_unknown_after_restart"] = restart_ledger["input_evidence"]
                assert must(recovered_api, "editor", "GET", p + f"/fixed-context-snapshots/{sid}") == snap
                evidence["restart_outbound"] = {"before_restart": out_before_restart,
                                                 "after_recovery": len(captured_calls), "additional": 0}
                evidence["checks"].append("main service restart recovers dispatched call as unknown and reads the same persisted fixed snapshot")
                api = recovered_api
                # Member-generation ABA invalidates the old search and snapshot.
                sql(f"DELETE FROM members WHERE project_id={int(p[1:])} AND actor='editor'")
                assert api.request("editor", "GET", p + f"/fixed-context-snapshots/{sid}")[0] in (403, 404)
                must(api, "owner", "PUT", p + "/members", {"member": "editor", "role": "editor"}, 204)
                assert api.request("editor", "GET", p + f"/fixed-context-snapshots/{sid}")[0] in (403, 404)
                assert api.request("editor", "POST", p + "/fixed-context-snapshots",
                                   {"search_id": int(search["id"]), "sources": [selection]})[0] in (403, 404)
                evidence["checks"].append("member revoke/regrant ABA invalidates old search and snapshot access")
    remaining_faults = int(sql("SELECT count(*) FROM pg_constraint WHERE conname IN ('fail_c0_context_freeze','fail_c0_conversation_create')"))
    assert remaining_faults == 0, "fault injection constraint was not removed"
    evidence["fault_injection_constraints_remaining"] = remaining_faults
    evidence["postgres"] = sql("SHOW server_version")
    evidence["wire_records"] = wire_records
    return evidence


if __name__ == "__main__":
    import argparse
    parser = argparse.ArgumentParser()
    parser.add_argument("--out", type=Path, default=ROOT / "docs/verification/core-c0/joint.json")
    out = parser.parse_args().out
    with tempfile.TemporaryDirectory(prefix="aegis-c0-joint-", dir="/tmp") as folder:
        with database(Path(folder)) as (dsn, sql, _), encoder() as embed_url, controllable_model() as (model_url, calls, control, pause_next):
            result = exercise(Path(folder), dsn, sql, embed_url, model_url, calls, control, pause_next)
    result["command"] = "python3 integration/core_c0_joint.py"
    result["postgres"] = result.get("postgres", "disposable PostgreSQL cluster")
    out.parent.mkdir(parents=True, exist_ok=True)
    wire = result.pop("wire_records", [])
    out.write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    out.with_name("joint-wire.json").write_text(json.dumps(wire, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(result, ensure_ascii=False, indent=2))
