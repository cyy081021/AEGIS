"""Exercise C.2 requests on both sides of the dispatch checkpoint."""
import time

from core_c1_joint import completion
from core_c2_quality import append, create
from http_fixture import Client, must


def crash_and_cancel(app, api, p, man, snap, gate, calls):
    outcomes = {}
    for action in ("cancel", "crash"):
        gate["mode"] = "fixture"
        fresh = create(api, p, man, snap, "lifecycle-"+action, "Record the private receipt.")
        completion(api, p, fresh, {"succeeded"})
        cid = fresh["id"]
        conv = f"{p}/conversations/{cid}"
        summary = must(api, "editor", "POST", conv+"/history-summaries", dict(request_key="one",through_seq=2), 201)
        gate["mode"] = "pause_fixture"
        gate["release"].clear()
        gate["entered"].clear()
        count = len(calls)
        try:
            turn = append(api,p,cid,snap,"gated","Use the private receipt.",history_summary_version=summary["version"])
            assert gate["entered"].wait(20)
            if action == "cancel":
                rev=must(api,"editor","GET",conv)["revision"]
                must(api,"editor","POST",conv+"/actions",dict(request_key="cancel",action="stop",expected_revision=rev))
            else:
                app.kill()
        finally:
            gate["mode"] = "fixture"
            gate["release"].set()
        if action == "crash":
            api=Client(app.start(),api.tokens)
        ledger=completion(api,p,turn,{"unknown"})
        assert ledger["history_compression"]["summary_sha256"]==summary["sha256"]
        assert len(calls)==count+1 and not ledger.get("provider_outcome",{}).get("draft")
        seen=must(api,"editor","GET",conv)
        assert sum(m["role"]=="assistant" for m in seen["messages"])==1
        assert must(api,"editor","GET",conv+"/history-summaries/1")==summary
        outcomes[action]=dict(final=ledger["state"],chat_requests=len(calls)-count,
            summary_sha256=summary["sha256"],input=ledger["input_sha256"],wire=ledger["wire_request_sha256"],
            before_tokens=ledger["history_compression"]["before"]["native"]["input_tokens"],
            after_tokens=ledger["history_compression"]["after"]["native"]["input_tokens"],
            committed_assistant_messages=1)
    return api,outcomes
