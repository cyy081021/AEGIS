"""Ordinary private history consent, tested through authenticated HTTP.

Invoked by core_c2_joint with a real native tokenizer and a controlled, schema-valid
provider reply. Only the disposable second project's membership generation changes.
"""
import json
import time

from agent_v040 import permission
from core_c1_joint import completion
from core_c1_sources import excerpt
from http_fixture import Client, must
from research_acceptance import BODY, prepare


def exercise_reuse(api, p, tokens, manifest, snap, source_id, summary, sql, gate=None, calls=None):
    typed = Client(api.base.replace("/v1/projects", "/v2/projects"), tokens)
    checks = {}

    def convo(project, man, pin, key):
        turn = must(api, "editor", "POST", project + "/conversations",
                    dict(request_key=key, manifest={"id": man["id"], "version": man["version"]},
                         message="Read the supplied manual.", context_snapshot_id=pin["id"]), 201)
        completion(api, project, turn, {"succeeded"})
        return turn["id"]

    def root(cid, project=p):
        return project + f"/conversations/{cid}"

    def append_body(cid, pin, key, project=p, grant=None):
        revision = must(api, "editor", "GET", root(cid, project))["revision"]
        body = dict(request_key=key, revision=revision, content="Record the supplied material.",
                    context_snapshot_id=pin["id"])
        if grant is not None:
            body["history_grant_id"] = grant
        return body

    def grant_body(source, record, key):
        return dict(source_conversation_id=source, summary_version=record["version"],
                    summary_sha256=record["sha256"], request_key=key)

    def denied(name, actor, method, route, body=None):
        code, result = api.request(actor, method, route, body)
        assert code in (403, 404), (name, code, result)
        checks[name] = code

    other, other_mat, _ = prepare(api)
    dest = convo(p, manifest, snap, "reuse-private-target")
    dest2 = convo(p, manifest, snap, "reuse-private-target2")
    path = root(dest) + "/history-grants"
    args = grant_body(source_id, summary, "explicit-consent")
    bad = dict(args, summary_sha256="0"*64)
    must(api, "editor", "POST", path, bad, 409)
    denied("other_actor_cannot_issue", "owner", "POST", path, args)
    first = must(api, "editor", "POST", path, args, 201)
    assert must(api, "editor", "POST", path, args, 201) == first
    grant = first["id"]
    item = f"{path}/{grant}"
    assert must(api, "editor", "GET", item)["summary"] == summary
    denied("foreign_destination_rejected", "editor", "GET", root(dest2)+f"/history-grants/{grant}")
    denied("cross_project_rejected", "editor", "GET", root(dest,other)+f"/history-grants/{grant}")
    denied("other_actor_cannot_read", "owner", "GET", item)
    denied("other_actor_cannot_revoke", "owner", "DELETE", item)
    denied("destination_cannot_use_other_grant", "editor", "POST", root(dest2)+"/messages",
           append_body(dest2,snap,"wrong-destination",grant=grant))
    before = must(api, "editor", "GET", root(dest))
    first_inv = before["invocations"][0]["id"]
    assert "history_grants" not in must(api, "editor", "GET", p+f"/invocations/{first_inv}")
    body = append_body(dest,snap,"use-summary",grant=grant)
    use = must(api, "editor", "POST", root(dest)+"/messages", body, 202)
    ledger = completion(api,p,use,{"succeeded"})
    record = [json.loads(m["content"]) for m in ledger["effective_messages"]
              if m["role"]=="user" and '"history_summary"' in m["content"]]
    assert len(record)==1 and record[0]["summary_sha256"]==summary["sha256"] and record[0]["content"]==summary["content"]
    assert [(x["grant_id"],x["direct_use"]) for x in ledger["history_grants"]]==[(grant,True)]
    if calls is not None:
        # Real transport records the exact serialized request, even with a controlled reply.
        wire=json.loads(calls[-1]["request_utf8"])
        assert wire["messages"] == ledger["effective_messages"]
    output_route=p+f"/invocations/{use['invocation_id']}/output?limit=8"
    assert must(api,"editor","GET",output_route)["sha256"]==ledger["output_receipt"]["sha256"]
    checks["actual_import"]={"grant":first,"invocation":use["invocation_id"],"input_sha256":ledger["input_sha256"]}
    transitive_summary = must(api, "editor", "POST", root(dest)+"/history-summaries",
                              {"request_key":"derived-prefix","through_seq":4},201)
    provenance=transitive_summary["parents"][-1]["prior_import"]
    assert provenance==json.loads(transitive_summary["content"])["turns"][-1]["prior_import"]
    assert provenance["grant_id"]==grant and provenance["source_conversation_id"]==source_id
    assert provenance["summary_sha256"]==summary["sha256"] and provenance["representation"]=="metadata"
    checks["derived_summary_provenance"]=provenance
    child = must(api, "editor", "POST", root(dest2)+"/history-grants",
                 grant_body(dest, transitive_summary, "downstream-consent"), 201)
    child_item = root(dest2)+f"/history-grants/{child['id']}"
    child_use = must(api, "editor", "POST", root(dest2)+"/messages",
                     append_body(dest2,snap,"downstream",grant=child["id"]),202)
    child_ledger = completion(api,p,child_use,{"succeeded"})
    assert set((x["grant_id"],x["direct_use"]) for x in child_ledger["history_grants"]) == {(child["id"],True),(grant,False)}
    # After consent has already been used, another turn inherits it via the assistant's answer.
    replay_body = append_body(dest,snap,"follow-up")
    follow = must(api, "editor", "POST", root(dest)+"/messages",replay_body,202)
    follow_ledger = completion(api,p,follow,{"succeeded"})
    assert [(x["grant_id"],x["direct_use"]) for x in follow_ledger["history_grants"]]==[(grant,False)]
    checks["inherited_invocations"]=[child_use["invocation_id"],follow["invocation_id"]]
    if gate is not None:
        gate["entered"].clear()
        gate["release"].clear()
        gate["mode"]="pause_fixture"
        late = must(api, "editor", "POST", root(dest)+"/messages", append_body(dest,snap,"late-result"),202)
        try:
            assert gate["entered"].wait(20), "provider did not reach controlled pause"
            assert must(api,"editor","DELETE",item)["revoked"]
        finally:
            gate["release"].set()
            gate["mode"]="fixture"
        deadline=time.monotonic()+15
        while sql(f"SELECT state FROM coreb_invocations WHERE id={late['invocation_id']}")!="revoked":
            assert time.monotonic()<deadline, "late result was not discarded"
            time.sleep(.04)
        checks["late_result"]="revoked"
    assert must(api,"editor","DELETE",item)["revoked"]
    denied("cached_grant", "editor", "GET", item)
    denied("cached_child_grant", "editor", "GET", child_item)
    denied("cached_derived_summary","editor","GET",root(dest)+f"/history-summaries/{transitive_summary['version']}")
    denied("derived_message_page","editor","GET",root(dest)+"/messages")
    original_page=must(api,"editor","GET",root(dest)+"/messages?limit=2")
    assert [m["seq"] for m in original_page["items"]]==[1,2]
    checks["unaffected_message_prefix"]=[m["seq"] for m in original_page["items"]]
    denied("target_detail","editor","GET",root(dest))
    denied("cross_session_derived_ledger","editor","GET",p+f"/invocations/{child_use['invocation_id']}")
    denied("direct_ledger","editor","GET",p+f"/invocations/{use['invocation_id']}")
    denied("cached_model_output_range","editor","GET",output_route)
    denied("successor_ledger","editor","GET",p+f"/invocations/{follow['invocation_id']}")
    denied("replay_after_revoke","editor","POST",root(dest)+"/messages",body)
    assert must(api,"editor","GET",p+f"/invocations/{first_inv}")["state"]=="succeeded"
    assert must(api,"editor","GET",root(source_id)+f"/history-summaries/{summary['version']}")==summary
    replacement=must(api,"editor","POST",path,dict(args,request_key="new-consent"),201)
    assert replacement["id"]!=grant
    assert must(api,"editor","GET",f"{path}/{replacement['id']}")["summary"]==summary
    denied("regrant_does_not_resurrect_derived_ledger","editor","GET",p+f"/invocations/{use['invocation_id']}")
    checks["replacement_grant"]=replacement["id"]

    # Change membership only in a different ordinary-document project. After rejoining
    # an actor cannot recover its old private original, cached summary, or derived data.
    cfg = must(api,"owner","GET",p+"/agent-configs/"+manifest["profile"])["config"]
    must(api,"owner","POST",other+"/agent-configs",dict(profile="private-epoch",config=cfg),201)
    for capability in ("model.invoke@1",cfg["capability"]):
        permission(api,other,capability)
    om = must(api,"owner","POST",other+"/agent-manifests",dict(request_key="private-epoch",profile="private-epoch",
              version=1,contract_version=2,result_profile="archive-draft"),201)
    op = must(typed,"editor","POST",other+"/fixed-context-snapshots",
              dict(contract_version=2,sources=[excerpt("material",other_mat,BODY,"manual")]),201)
    osrc=convo(other,om,op,"epoch-source")
    odst=convo(other,om,op,"epoch-target")
    rec=must(api,"editor","POST",root(osrc,other)+"/history-summaries",dict(request_key="epoch-prefix",through_seq=2),201)
    ogr=must(api,"editor","POST",root(odst,other)+"/history-grants",grant_body(osrc,rec,"epoch-grant"),201)
    oitem=root(odst,other)+f"/history-grants/{ogr['id']}"
    oturn=must(api,"editor","POST",root(odst,other)+"/messages",append_body(odst,op,"epoch-use",other,ogr["id"]),202)
    completion(api,other,oturn,{"succeeded"})
    for role in ("viewer","removed","editor"):
        if role=="removed":
            # v1 exposes role changes and re-addition, not membership deletion.
            # Change the real disposable DB row to exercise its existing DELETE epoch trigger.
            sql(f"DELETE FROM members WHERE project_id={int(other[1:])} AND actor='editor'")
        else:
            must(api,"owner","PUT",other+"/members",dict(member="editor",role=role),204)
        for name,route in (("source",root(osrc,other)),("summary",root(osrc,other)+f"/history-summaries/{rec['version']}"),
                           ("grant",oitem),("derived",other+f"/invocations/{oturn['invocation_id']}")):
            denied("membership_"+role+"_"+name,"editor","GET",route)
    return checks
