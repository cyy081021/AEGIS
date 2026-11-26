"""Projection contract on a real project, native tokenizer and captured deterministic reply."""
import base64
import json

from core_c1_joint import pin, completion
from core_c2_quality import append, create
from http_fixture import Client, must
from migration_core_c1 import sha
from multireview_v030 import edge, node
from research_acceptance import prepare


def exercise_projections(api, p, tokens, manifest, material, sql, calls):
    document = b"Binder 3.4 specifies a 24 kg maximum load."
    artifact = must(api, "editor", "POST", p + "/artifacts",
                    {"material_id":material, "name":"review-manual", "filename":"binder.txt",
                     "content_base64":base64.b64encode(document).decode()}, 201)["id"]
    fact_text = "Registered transcription: limit 24 kg."
    new_fact_text = "Registered transcription: revision two says 26 kg."
    observation = "Observed margin note: cabinet load test remains open."
    fact = node(api,p,artifact,"fact","c2-fact",fact_text)["id"]
    obs = node(api,p,artifact,"observation","c2-observation",observation)["id"]
    goal = node(api,p,artifact,"goal","c2-goal","Review this document.")["id"]
    conclusion = node(api,p,artifact,"conclusion","c2-conclusion","Document appears consistent.")["id"]
    e = must(api,"editor","POST",p+"/evidence",{"material_id":material,"note":"Recorded margin note."},201)["id"]
    link = must(api,"editor","POST",p+"/evidence-links",{"evidence_id":e,"observation_id":obs,"observation_version":1},201)["id"]
    relations = [edge(api,p,{"id":obs},{"id":conclusion},kind)["id"] for kind in ("supports","contradicts")]
    finding = must(api,"editor","POST",p+"/findings",dict(goal_id=goal,goal_version=1,conclusion_id=conclusion,conclusion_version=1),201)["id"]
    fp = f"{p}/findings/{finding}"
    members = [{"link_id":link,"edge_id":r} for r in relations]
    must(api,"editor","POST",fp+"/evidence-sets",dict(revision=1,items=members),201)
    rationale = "Review of binder 3.4: the recorded observations conflict."
    review = must(api,"owner","POST",fp+"/reviews",
                  dict(revision=2,rationale=rationale,status="insufficient",evidence_set_version=1),201)["id"]
    # Later classification and review cannot change the historic source.
    must(api,"editor","PUT",f"{p}/graphs/exploration/nodes/{fact}",
         dict(revision=1,label=new_fact_text,artifact_id=artifact,artifact_version=1))
    must(api,"owner","POST",fp+"/reviews",
         dict(revision=3,rationale="Later interpretation.",status="confirmed",evidence_set_version=1),201)
    originals = must(api,"viewer","GET",fp)
    typed = Client(api.base.replace("/v1/projects","/v2/projects"),tokens)
    path = p+"/fixed-context-snapshots"
    def freeze(sources):
        return must(typed,"editor","POST",path,dict(contract_version=2,sources=sources),201)
    q_fact = pin("fact",fact,"registered",fact_text.encode())
    q_obs = pin("observation",obs,"observation",observation.encode())
    q_review = pin("review",review,"reviewed",rationale.encode(),version=3)
    q_art = pin("artifact",artifact,"manual",document)
    snapshot = freeze([q_art,q_fact,q_obs,q_review])
    sources = snapshot["fixed_sources"]
    assert [s["kind"] for s in sources] == ["artifact","fact","observation","review"]
    assert [s["content"] for s in sources] == [document.decode(),fact_text,observation,rationale]
    assert "review" not in sources[1] and "review" not in sources[2]
    for s in sources[1:3]:
        assert [(x["kind"],int(x["id"]),x["version"],x["sha256"]) for x in s["lineage"]] == [("artifact",int(artifact),1,sha(document))]
    r = sources[3]["review"]
    assert (r["actor"],r["status"],int(r["finding_id"]),r["evidence_set_version"]) == ("owner","insufficient",int(finding),1)
    assert [x["relation"] for x in r["evidence"]] == ["supports","contradicts"]
    assert [int(x["edge_id"]) for x in r["evidence"]] == list(map(int,relations))
    assert all((int(x["evidence_id"]),int(x["link_id"]),int(x["observation_id"]),x["observation_version"],
                int(x["artifact_id"]),x["artifact_version"],x["artifact_sha256"]) == (int(e),int(link),int(obs),1,int(artifact),1,sha(document))
               for x in r["evidence"])
    assert freeze([pin("fact",fact,"registered",new_fact_text.encode(),version=2)])["fixed_sources"][0]["version"]==2
    excerpt=freeze([pin("review",review,"reviewed",rationale.encode(),version=3,span=(0,6))])["fixed_sources"][0]
    assert excerpt["content"]=="Review" and excerpt["original_sha256"]==q_review["original_sha256"]
    metadata={k:v for k,v in q_review.items() if k not in ("range","excerpt_sha256")}
    meta=freeze([dict(metadata,representation="metadata")])["fixed_sources"][0]
    assert "content" not in meta and meta["review"]==r
    # Historical single-link reviews preserve their recorded edge without inventing a set.
    legacy_con=node(api,p,artifact,"conclusion","c2-legacy","Review of a single recorded link.")
    lfp=must(api,"editor","POST",p+"/findings",dict(goal_id=goal,goal_version=1,conclusion_id=legacy_con["id"],conclusion_version=1),201)["id"]
    legacy_edge=edge(api,p,{"id":obs},legacy_con,"supports")["id"]
    legacy_rationale="The recorded single link supports the document note."
    legacy_review=must(api,"owner","POST",f"{p}/findings/{lfp}/reviews",dict(revision=1,status="confirmed",link_id=link,rationale=legacy_rationale),201)["id"]
    recorded_legacy=freeze([pin("review",legacy_review,"legacy",legacy_rationale.encode(),version=2)])["fixed_sources"][0]["review"]
    assert "evidence_set_version" not in recorded_legacy
    assert [(int(x["link_id"]),int(x["edge_id"])) for x in recorded_legacy["evidence"]]==[(int(link),int(legacy_edge))]
    # Exact-FK member rows were committed alongside the frozen source list.
    assert sql(f"SELECT count(*) FROM fixed_context_source_members WHERE snapshot_id={int(snapshot['id'])} AND ((fact_id={int(fact)} AND fact_version=1) OR (review_id={int(review)} AND review_version=3))")=="2"
    foreign,_,_=prepare(api)
    rejected={}
    for label,url,bad,want in [
            ("foreign project",foreign+"/fixed-context-snapshots",q_review,404),
            ("review version",path,dict(q_review,version=4),404),
            ("wrong graph kind",path,dict(q_fact,id=str(obs)),404),
            ("stale content",path,dict(q_fact,version=2),409),
            ("untrusted semantic role",path,dict(q_fact,kind="draft"),400)]:
        code=typed.request("editor","POST",url,dict(contract_version=2,sources=[bad]))[0]
        assert code==want,(label,code,want)
        rejected[label]=code
    index=len(calls)
    turn=create(api,p,manifest,snapshot,"projection-conversation","Describe the recorded fact and the review as an unreviewed draft.")
    ledger=completion(api,p,turn,{"succeeded"})
    wire=json.loads(calls[index]["request_utf8"])["messages"]
    assert wire==ledger["effective_messages"] and len(calls)==index+1
    actual=[json.loads(m["content"]) for m in wire[-5:-1]]
    for sent,source in zip(actual,sources,strict=True):
        assert sent["content"]==source["content"] and sent["original_sha256"]==sha(source["content"].encode())
        assert all(sent[k]==v for k,v in source.items())
    assert "citations" in ledger["provider_outcome"]["draft"] and must(api,"viewer","GET",fp)==originals
    assert ledger["capacity"]["count_mode"]=="exact" and ledger["capacity_status"]=="verified"
    source_path=f"{p}/conversations/{turn['id']}"
    summary=must(api,"editor","POST",source_path+"/history-summaries",dict(request_key="typed-prefix",through_seq=2),201)
    skinny=freeze([pin("artifact",artifact,"short",document,span=(0,6))])
    dest=create(api,p,manifest,skinny,"projection-destination","Read the explicit excerpt.")
    completion(api,p,dest,{"succeeded"})
    root=f"{p}/conversations/{dest['id']}"
    grant=must(api,"editor","POST",root+"/history-grants",dict(request_key="typed-consent",source_conversation_id=turn["id"],
              summary_version=summary["version"],summary_sha256=summary["sha256"]),201)
    index=len(calls)
    imported=append(api,p,dest["id"],skinny,"explicit-typed-import","Compare the registered fact with the recorded review.",
                    history_grant_id=grant["id"])
    receipt=completion(api,p,imported,{"succeeded"})
    assert receipt==must(api,"editor","GET",p+f"/invocations/{imported['invocation_id']}")
    sent=json.loads(calls[index]["request_utf8"])["messages"]
    assert len(calls)==index+1 and sent==receipt["effective_messages"]
    origin=json.loads(sent[-3]["content"])
    assert origin["grant_id"]==grant["id"] and origin["summary_sha256"]==summary["sha256"]
    assert origin["source_conversation_id"]==turn["id"] and origin["content"]==summary["content"]
    history=json.loads(origin["content"])
    indices=history["turns"][0]["fixed_citations"]
    imported_sources=[json.loads(history["entries"][n-1]) for n in indices]
    assert imported_sources==actual
    assert [x["kind"] for x in imported_sources]==["artifact","fact","observation","review"]
    assert [x["relation"] for x in imported_sources[-1]["review"]["evidence"]]==["supports","contradicts"]
    assert must(api,"viewer","GET",fp)==originals
    cross=dict(grant_id=grant["id"],source_conversation_id=turn["id"],destination_conversation_id=dest["id"],
               invocation_id=imported["invocation_id"],input_sha256=receipt["input_sha256"],summary_digest=summary["sha256"],
               wire_sha256=receipt["wire_request_sha256"],source_kinds=[x["kind"] for x in imported_sources],
               input_tokens=receipt["capacity"]["input_tokens"],evidence_directions=[x["relation"] for x in r["evidence"]])
    return dict(snapshot_id=snapshot["id"],invocation_id=turn["invocation_id"],conversation_id=turn["id"],
                snapshot=snapshot,input_sha256=ledger["input_sha256"],wire_sha256=ledger["wire_request_sha256"],
                input_tokens=ledger["capacity"]["input_tokens"],draft=ledger["provider_outcome"]["draft"],denials=rejected,
                current_finding=originals,recorded_review=r,legacy_review=recorded_legacy,cross_session=cross,human_signoffs=0)
