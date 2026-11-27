"""Real server, PostgreSQL, and embedded stdio capability management acceptance."""
import argparse
import hashlib
from pathlib import Path
from tempfile import TemporaryDirectory

from acceptance import database
from core_c3_flash import persist
from core_r1_faults import Service
from http_fixture import Client, must
from research_acceptance import environment, prepare


def children(pid):
    tasks = Path(f"/proc/{pid}/task")
    return sorted({child for thread in tasks.iterdir()
                   for child in (thread / "children").read_text().split()})


def grant(api, p, actor, key, enabled, expected=204):
    return must(api, "owner", "PUT", p + "/agent-capability-grants",
                {"actor": actor, "key": key, "enabled": enabled}, expected)


def health(api, p):
    rows = must(api, "viewer", "GET", p + "/agent-capabilities/health")["capabilities"]
    return {row["key"]: row for row in rows}


def history(api, project, actor="owner", query=""):
    return must(api, actor, "GET", project + "/agent-capabilities/grant-history" + query)


def acceptance(tmp, dsn, sql):
    binary, env, tokens = environment(tmp, dsn)
    for name in ("AEGIS_CLOUD_PROVIDER_FILE", "OPENAI_API_KEY", "DEEPSEEK_API_KEY",
                 "AEGIS_MODEL_ENDPOINT", "AEGIS_MODEL_ID", "AEGIS_MODEL_CAPACITY_FILE"):
        env.pop(name, None)
    app = Service(binary, env)
    try:
        api = Client(app.start(), tokens)
        p, _, _ = prepare(api)
        other = "/" + str(must(api, "outside", "POST", "", {"name": "Isolated capability project"}, 201)["id"])
        base = p + "/agent-capabilities"
        cap = {r["key"]: r for r in must(api, "viewer", "GET", base)["capabilities"]}
        assert "mcp_stdio:archive_digest" in cap["digest@1"]["dependencies"]
        assert "skill:archive-digest@1" in cap["digest@1"]["dependencies"]
        assert cap["digest@1"]["version"] == 1 and len(cap["digest@1"]["integrity_sha256"]) == 64
        status = health(api, p)
        for key in ("words@1", "lines@1", "digest@1"):
            row = status[key]
            assert (row["installation_status"], row["configuration_status"], row["connection_status"],
                    row["health_status"], row["probe_stage"], row["verification_scope"]) == (
                "embedded", "enabled", "verified", "ready", "complete", "deterministic_fixture")
        assert status["digest@1"]["resource_status"] == "verified"
        assert status["model.invoke@1"]["connection_status"] == "not_applicable"
        assert status["model.invoke@1"]["local_provider"] == "disabled"
        assert status["model.invoke@1"]["verification_scope"] == "mock_only"

        skill_path = base + "/digest@1/skill"
        skill = must(api, "viewer", "GET", skill_path)
        assert skill["sha256"] == hashlib.sha256(skill["text"].encode()).hexdigest()
        assert skill["sha256"] == cap["digest@1"]["health_probe"]["skill_sha256"]
        assert skill["uri"] == "aegis://skills/archive-digest@1" and skill["protocol"] == "2025-06-18"
        assert skill["mime_type"] == "text/markdown"
        assert children(app.proc.pid) == [], "management probe left a child process"
        assert "path" not in skill and "command" not in skill
        must(api, "viewer", "GET", base + "/lines@1/skill", expected=404)
        must(api, "outside", "GET", skill_path, expected=403)
        must(api, "outside", "GET", base + "/health", expected=403)
        must(api, "viewer", "GET", other + "/agent-capabilities/grant-history", expected=403)
        must(api, "viewer", "GET", base + "/grant-history?limit=0", expected=400)

        grant(api, p, "editor", "digest@1", True)
        grant(api, p, "editor", "lines@1", True)
        grant(api, p, "owner", "words@1", True)
        grant(api, p, "editor", "digest@1", False)
        grant(api, p, "editor", "digest@1", True)
        grant(api, p, "editor", "digest@1", True)
        assert history(api, p, "viewer")["items"] == []
        assert all(row["actor"] == "editor" for row in history(api, p, "editor")["items"])
        assert history(api, other, "outside")["items"] == []
        must(api, "outside", "GET", base + "/grant-history", expected=403)
        all_events = history(api, p)["items"]
        assert len(all_events) == 5
        assert [e["grant_state"] for e in all_events if e["key"] == "digest@1"] == [
            "superseded", "superseded", "active"]
        desc = history(api, p, query="?sort=-id&limit=2")
        records = list(desc["items"])
        while desc["next_after"] is not None:
            desc = history(api, p, query=f"?sort=-id&limit=2&after={desc['next_after']}")
            records.extend(desc["items"])
        assert records == list(reversed(all_events))

        sql("""CREATE FUNCTION b02_deny_audit() RETURNS trigger LANGUAGE plpgsql AS $$
            BEGIN IF NEW.action='agent.capability.revoke' THEN RAISE EXCEPTION 'synthetic audit rejection'; END IF;
            RETURN NEW; END $$;
            CREATE TRIGGER b02_deny_audit BEFORE INSERT ON audit_events
            FOR EACH ROW EXECUTE FUNCTION b02_deny_audit()""")
        grant(api, p, "editor", "digest@1", False, 500)
        assert history(api, p)["items"] == all_events
        sql("DROP TRIGGER b02_deny_audit ON audit_events; DROP FUNCTION b02_deny_audit()")
        actions = sql("SELECT count(*) FROM audit_events WHERE action IN ('agent.capability.grant','agent.capability.revoke')")
        assert actions == "5"
        must(api, "owner", "PUT", p + "/members", {"member": "editor", "role": "viewer"}, 204)
        revoked = history(api, p, "editor")["items"]
        assert [e["key"] for e in revoked if e["grant_state"] == "revoked"] == ["digest@1", "lines@1"]
        must(api, "editor", "PUT", p + "/agent-capability-grants",
             {"actor": "editor", "key": "digest@1", "enabled": True}, 403)

        app.kill()
        api = Client(app.start(), tokens)
        assert history(api, p, "editor")["items"] == revoked
        assert must(api, "viewer", "GET", skill_path) == skill
        sql("UPDATE agent_capabilities SET enabled=false WHERE capability_key='digest@1'")
        disabled = health(api, p)["digest@1"]
        assert (disabled["installation_status"], disabled["configuration_status"],
                disabled["connection_status"], disabled["health_status"]) == (
            "embedded", "disabled", "not_probed", "disabled")
        assert all(e["grant_state"] == "disabled" for e in history(api, p)["items"] if e["key"] == "digest@1")
        denial = must(api, "viewer", "GET", skill_path, expected=409)
        assert denial["reason"] == "capability_disabled"
        assert children(app.proc.pid) == []
        assert sql("SELECT count(*) FROM executions") == "0"
        assert sql("SELECT count(*) FROM coreb_invocations") == "0"
        return {
            "postgres": sql("SHOW server_version"), "ready": status, "disabled": disabled,
            "verified_skill": skill, "catalog_definition": cap["digest@1"],
            "grant_history_strict_pagination": True, "grant_history": all_events,
            "grant_history_after_membership_epoch": revoked, "audit_rolled_back": True,
            "audit_change_records": int(actions), "cross_project_denied": True,
            "restart_readback_equal": True, "residual_child_processes": 0,
            "executions": 0, "invocations": 0, "vendor_calls": 0,
        }
    finally:
        app.kill()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    with TemporaryDirectory(prefix="aegis-b02-", dir="/tmp") as work:
        tmp = Path(work)
        with database(tmp) as (dsn, sql, _):
            result = acceptance(tmp, dsn, sql)
    persist(args.out, result)
    print("PASS B02 project capability status, fixed skill verification, pagination, audit, restart and child cleanup", flush=True)


if __name__ == "__main__":
    main()
