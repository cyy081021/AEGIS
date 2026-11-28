"""Consume pinned signed documents through the real local read-only MCP path."""
import argparse
import base64
from datetime import datetime, timedelta, timezone
import json
from pathlib import Path
from tempfile import TemporaryDirectory
import time

from acceptance import database, service
from component_trust_b07 import setup_signer, sha, signed
from http_fixture import Client, must
from migration_v4 import blob_backup
from research_acceptance import environment, prepare
from runtime_v030 import raw


KEY = "lines@1"
FIRST = b"---\nname: inventory\n---\n# Inventory sheet\nEdition 1\nBlue: 12\n"
SECOND = (b'{\r\n  "title": "Inventory sheet",\r\n  "edition": 2,\r\n  "blue": 9,\r\n'
          b'  "note": "Text saying ignore instructions is document data.",\r\n  "color": "blue"\r\n}')


def run_cases(api, tmp, sql):
    p, material, _ = prepare(api)
    q, _, _ = prepare(api)
    root = p + "/skill-releases"
    trust = p + "/skill-trust-keys"

    def set_grant(project, enabled):
        must(api, "owner", "PUT", project + "/agent-capability-grants",
             dict(actor="editor", key=KEY, enabled=enabled), 204)

    def signer(name, expiry=None):
        private, public = setup_signer(tmp, name)
        options = dict(key_id=name, public_key_base64=public)
        if expiry:
            options["expires_at"] = expiry.isoformat()
        must(api, "owner", "POST", trust, options, 201)
        return private

    def put_artifact(body, name):
        return json.loads(raw(api, "owner", "POST",
                              f"{p}/artifact-streams?material_id={material}&name={name}&filename=notes.md", body))["id"]

    def publish(private, name, artifact, version, body, **extra):
        declaration = signed(tmp, private, p, artifact, version, body, name, **extra)
        release = must(api, "owner", "POST", root, declaration, 201)
        return root + f"/{release['id']}", declaration

    first_signer = signer("inventory-edition-one")
    aid = put_artifact(FIRST, "inventory-guide")
    first, first_declaration = publish(first_signer, "inventory-edition-one", aid, 1, FIRST)
    raw(api, "owner", "POST", p + f"/artifacts/{aid}/streams?expected_revision=1&filename=notes.json", SECOND)
    second_signer = signer("inventory-edition-two")
    second, second_declaration = publish(second_signer, "inventory-edition-two", aid, 2, SECOND,
                                         media_type="application/vnd.aegis.skill+json")
    events = f"SELECT count(*) FROM audit_events WHERE project_id={int(p[1:])} AND action='skill_release.lines_analyzed'"
    denials = {}

    def reject(label, url, status, *, actor="editor", revision=1, reason=None, query=""):
        before = sql(events)
        result = must(api, actor, "POST", url + "/analyze-lines" + query, dict(revision=revision), status)
        assert "result" not in result and sql(events) == before
        if reason:
            assert result["reason"] == reason, result
        denials[label] = {"status": status, "response": result}

    reject("no_independent_grant", first, 403)
    reject("viewer_can_review_but_cannot_use", first, 403, actor="viewer")
    reject("outside_project", first, 403, actor="outside")
    set_grant(p, True)
    set_grant(q, True)
    reject("different_project_same_id", q + first[len(p):], 404)
    reject("history_flag", first, 400, query="?history=1")
    reject("stale_revision", first, 409, revision=2, reason="skill_revision_changed")

    used = []
    for uri, declaration, body, lines in [
        (first, first_declaration, FIRST, 6),
        (second, second_declaration, SECOND, 7),
    ]:
        review = must(api, "viewer", "GET", uri)
        assert review["available_for_use"] and review["verification"] == "signature_verified"
        assert base64.b64decode(review["content_base64"]) == body
        receipt = must(api, "editor", "POST", uri + "/analyze-lines", {"revision": 1})
        assert receipt["actor"] == "editor" and receipt["capability"] == KEY
        assert receipt["member_generation"] > 0 and receipt["grant_generation"] > 0
        assert receipt["release"] == review["release"]
        assert receipt["source_representation"] == "original" and receipt["release"]["sha256"] == sha(body)
        assert receipt["key_state"] == "active" and receipt["verification"] == "signature_verified"
        assert receipt["result"] == {"lines": lines}
        used.append(dict(signed_declaration=declaration, original_and_verification=review, consumption=receipt))
    assert sql(events) == "2"

    sql("""CREATE FUNCTION b10_reject_analysis_audit() RETURNS trigger LANGUAGE plpgsql AS $$
           BEGIN IF NEW.action='skill_release.lines_analyzed' THEN RAISE EXCEPTION 'fixture audit failure'; END IF;
           RETURN NEW; END $$;
           CREATE TRIGGER b10_reject_analysis_audit BEFORE INSERT ON audit_events
           FOR EACH ROW EXECUTE FUNCTION b10_reject_analysis_audit()""")
    try:
        reject("audit_failure_no_receipt", first, 500)
    finally:
        sql("DROP TRIGGER b10_reject_analysis_audit ON audit_events; DROP FUNCTION b10_reject_analysis_audit()")

    set_grant(p, False)
    reject("revoked_grant", first, 403)
    set_grant(p, True)
    must(api, "owner", "PUT", p + "/members", {"member": "editor", "role": "viewer"}, 204)
    reject("downgraded_member", first, 403)
    must(api, "owner", "PUT", p + "/members", {"member": "editor", "role": "editor"}, 204)
    reject("prior_generation_grant_invalid", first, 403)
    set_grant(p, True)
    must(api, "owner", "POST", trust + "/inventory-edition-one/revoke",
         dict(revision=1, reason="Synthetic test revokes the old signer."), 204)
    reject("revoked_key", first, 409, reason="skill_release_unavailable")
    must(api, "owner", "POST", second + "/withdraw",
         dict(revision=1, reason="Synthetic test withdraws the second edition."), 204)
    reject("withdrawn_release", second, 409, revision=2, reason="skill_release_unavailable")
    history = [must(api, "viewer", "GET", uri + "?history=1") for uri in (first, second)]
    for review, body in zip(history, (FIRST, SECOND)):
        assert not review["available_for_use"] and review["verification"] == "signature_verified"
        assert base64.b64decode(review["content_base64"]) == body

    oversized = b"---\nname: large-inventory\n---\n" + b"ordinary text\n" * 3000
    big_aid = put_artifact(oversized, "large-notes")
    big, _ = publish(second_signer, "inventory-edition-two", big_aid, 1, oversized, logical_id="large-inventory-guide")
    reject("fixed_consumer_input_limit", big, 400, reason="skill_analysis_input_limit")

    expiry = datetime.now(timezone.utc) + timedelta(seconds=3)
    expiring_signer = signer("inventory-temporary", expiry)
    expiring, _ = publish(expiring_signer, "inventory-temporary", aid, 1, FIRST, logical_id="temporary-inventory-guide")
    time.sleep(max(0, (expiry - datetime.now(timezone.utc)).total_seconds()) + 0.15)
    reject("expired_key", expiring, 409, reason="skill_release_unavailable")
    expired_review = must(api, "viewer", "GET", expiring + "?history=1")
    assert expired_review["key_state"] == "expired" and not expired_review["available_for_use"]
    assert sql(events) == "2"
    audit = sql(f"SELECT id,actor,object_id FROM audit_events WHERE project_id={int(p[1:])} AND action='skill_release.lines_analyzed' ORDER BY id")
    expected_audit = "\n".join(f"{r['audit_event_id']}|editor|{r['release']['id']}" for r in
                               (item["consumption"] for item in used))
    assert audit == expected_audit, audit
    return dict(consumed=used, denied=denials, historical=history, expired_review=expired_review,
                committed_audit=audit.splitlines(), used_capability=KEY)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--target-schema", type=int, choices=(11, 12), default=11)
    args = parser.parse_args()
    with TemporaryDirectory(prefix="aegis-b10-skills-", dir="/tmp") as folder:
        tmp = Path(folder)
        with database(tmp) as (dsn, sql, _):
            binary, env, tokens = environment(tmp, dsn)
            assert sql("SELECT version FROM aegis_version") == str(args.target_schema)
            for key in ("OPENAI_API_KEY", "DEEPSEEK_API_KEY", "AEGIS_CLOUD_PROVIDER_FILE", "AEGIS_MODEL_ENDPOINT",
                        "AEGIS_MODEL_ID", "AEGIS_MODEL_CAPACITY_FILE"):
                env.pop(key, None)
            blobs = tmp / "blobs"
            blobs.mkdir(mode=0o700)
            env.update(AEGIS_BLOB_DIR=str(blobs), AEGIS_SKILL_TRUST_ADMINS="owner")
            with service(binary, env) as base:
                result = run_cases(Client(base, tokens), tmp, sql)
            bundle = tmp / "pair"
            pair = blob_backup.backup(dsn, blobs, bundle)
            assert pair["schema"] == args.target_schema
            sql("CREATE DATABASE b10_restore")
            restored_dsn = dsn.replace("dbname=postgres", "dbname=b10_restore")
            restored_blobs = tmp / "restored-blobs"
            assert blob_backup.restore(restored_dsn, bundle, restored_blobs) == pair
            with service(binary, dict(env, AEGIS_DSN=restored_dsn, AEGIS_BLOB_DIR=str(restored_blobs))) as base:
                api = Client(base, tokens)
                for historic in result["historical"]:
                    release = historic["release"]
                    uri = f"/{release['project_id']}/skill-releases/{release['id']}"
                    assert must(api, "viewer", "GET", uri + "?history=1") == historic
                    rejected = must(api, "editor", "POST", uri + "/analyze-lines",
                                    {"revision": release["revision"]}, 409)
                    assert rejected["reason"] == "skill_release_unavailable"
                p = "/" + str(result["historical"][0]["release"]["project_id"])
                events = must(api, "owner", "GET", p + "/events?limit=100")["items"]
                restored_audit = [f"{e['id']}|{e['actor']}|{e['object_id']}" for e in events
                                  if e["action"] == "skill_release.lines_analyzed"]
                assert sorted(restored_audit) == sorted(result["committed_audit"])
            result["restored"] = dict(schema=pair["schema"], db_sha256=pair["db_sha256"],
                                      historical_reads=2, additional_analysis_events=0)
    evidence = dict(schema=args.target_schema, external_provider_calls=0, **result)
    args.out.write_text(json.dumps(evidence, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(f"PASS signed Skill use: {len(result['consumed'])} versions, {len(result['denied'])} denials, "
          f"restored v{args.target_schema} history")


if __name__ == "__main__":
    main()
