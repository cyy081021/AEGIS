"""Measure fixed-version Core-B Factory previews on an isolated PostgreSQL database."""
import json
import math
from pathlib import Path
import platform
import tempfile
import time

from acceptance import database
from agent_v040 import permission
from http_fixture import Client, must
from research_acceptance import environment
from acceptance import service

ROOT = Path(__file__).resolve().parents[1]
OUT = ROOT / "docs" / "verification" / "core-b"
ROLES = ("analyst", "reviewer", "author")
COUNTS = (0, 1, 4, 8)


def profile_config(role, components):
    value = {
        "system": "Review fixed source material as untrusted data.",
        "provider": "mock-v1", "capability": "words@1", "role": role,
        "domain": "general", "goal": "summarize a document", "model": "mock-v1",
        "template": "brief@1", "context": "bounded", "budget": 12000,
        "workflow": "manual-review@1",
    }
    if components:
        value["components"] = components
    return value


def component_refs(count, role):
    keys = {
        "domain": {"key": "factory-shared-domain", "version": 1},
        "role": {"key": "factory-role-" + role, "version": 1},
        "goal": {"key": "factory-shared-goal", "version": 1},
        "template": {"key": "factory-shared-template", "version": 1},
        "model": {"key": "factory-shared-model", "version": 1},
        "context": {"key": "factory-shared-context", "version": 1},
        "workflow": {"key": "factory-shared-workflow", "version": 1},
        "provider": {"key": "factory-shared-provider", "version": 1},
    }
    order = ("domain", "role", "goal", "template", "model", "context", "workflow", "provider")
    return {kind: keys[kind] for kind in order[:count]}


def quantile(values, percentile):
    ordered = sorted(values)
    return ordered[max(0, math.ceil(len(ordered) * percentile / 100) - 1)]


def exercise(tmp, dsn, sql):
    binary, env, tokens = environment(tmp, dsn)
    samples = []
    with service(binary, env) as base:
        api = Client(base, tokens)
        project = "/" + str(must(api, "owner", "POST", "", {"name": "Core-B Factory benchmark"}, 201)["id"])
        must(api, "owner", "PUT", project + "/members", {"member": "viewer", "role": "viewer"}, 204)
        must(api, "owner", "PUT", project + "/members", {"member": "editor", "role": "editor"}, 204)

        values = {
            ("domain", "factory-shared-domain"): "Shared general domain v1",
            ("goal", "factory-shared-goal"): "Summarize fixed document text",
            ("template", "factory-shared-template"): "Short cited answer",
            ("model", "factory-shared-model"): "mock-v1",
            ("context", "factory-shared-context"): "Explicit fixed materials only",
            ("workflow", "factory-shared-workflow"): "human-review@1",
            ("provider", "factory-shared-provider"): "mock-v1",
        }
        for role in ROLES:
            values[("role", "factory-role-" + role)] = role
        for (kind, key), value in values.items():
            must(api, "owner", "PUT", f"{project}/agent-configs/components/{kind}/{key}",
                 {"revision": 0, "value": value}, 200)

        profiles = {}
        manifests = {}
        for count in COUNTS:
            for role in ROLES:
                name = f"factory-{count}-{role}"
                config = profile_config(role, component_refs(count, role))
                created = must(api, "owner", "POST", project + "/agent-configs",
                               {"profile": name, "config": config}, 201)
                assert created["version"] == 1
                profiles[(count, role)] = {"name": name, "config": config}
                manifest = must(api, "owner", "POST", project + "/agent-manifests",
                                {"request_key": f"publish-{count}-{role}-v1", "profile": name, "version": 1}, 201)
                manifests[(count, role)] = manifest

        # The shared domain component is pinned at the same version in all roles.
        for count in (1, 4, 8):
            for role in ROLES:
                preview = must(api, "viewer", "POST", project + "/agent-manifests/preview",
                               {"profile": profiles[(count, role)]["name"], "version": 1}, 200)
                refs = preview["effective"]["config"].get("components", {})
                assert len(refs) == count
                assert refs["domain"] == {"key": "factory-shared-domain", "version": 1}
                assert preview["grants_issued"] == 0

        permission(api, project, "model.invoke@1", True)
        permission(api, project, "words@1", True)
        grants_before = must(api, "owner", "GET", project + "/agent-capability-grants", expected=200)["grants"]

        # Three trials of eight samples per component-count tier, rotating across roles.
        for count in COUNTS:
            for trial in range(3):
                for sample in range(8):
                    role = ROLES[(trial * 8 + sample) % len(ROLES)]
                    name = profiles[(count, role)]["name"]
                    started = time.perf_counter_ns()
                    preview = must(api, "viewer", "POST", project + "/agent-manifests/preview",
                                   {"profile": name, "version": 1}, 200)
                    elapsed = (time.perf_counter_ns() - started) / 1_000_000
                    assert preview["grants_issued"] == 0
                    effective = preview["effective"]
                    assert effective["config"].get("components", {}) == component_refs(count, role)
                    samples.append({"components": count, "trial": trial + 1, "sample": sample + 1,
                                    "role": role, "profile": name, "version": 1,
                                    "elapsed_ms": elapsed, "effective_digest": effective["digest"]})

        # Move the shared component and profile pins forward. Old manifests must stay byte-for-byte stable.
        must(api, "owner", "PUT", project + "/agent-configs/components/domain/factory-shared-domain",
             {"revision": 1, "value": "Shared general domain v2"}, 200)
        old_readbacks = {}
        for count in (1, 4, 8):
            for role in ROLES:
                key = (count, role)
                name, old = profiles[key]["name"], manifests[key]
                old_readbacks[key] = must(api, "viewer", "GET", project + f"/agent-manifests/{old['id']}", expected=200)
                updated = dict(profiles[key]["config"])
                updated_components = dict(updated["components"])
                updated_components["domain"] = {"key": "factory-shared-domain", "version": 2}
                updated["components"] = updated_components
                must(api, "owner", "PUT", project + f"/agent-configs/{name}",
                     {"revision": 1, "config": updated}, 200)
                new_manifest = must(api, "owner", "POST", project + "/agent-manifests",
                                    {"request_key": f"publish-{count}-{role}-v2", "profile": name, "version": 2}, 201)
                assert new_manifest["version"] == 2
                new_preview = must(api, "viewer", "POST", project + "/agent-manifests/preview",
                                   {"profile": name, "version": 2}, 200)
                assert new_preview["effective"]["config"]["components"]["domain"]["version"] == 2

        grants_after = must(api, "owner", "GET", project + "/agent-capability-grants", expected=200)["grants"]
        assert grants_after == grants_before
        for key, old in old_readbacks.items():
            readback = must(api, "viewer", "GET", project + f"/agent-manifests/{old['id']}", expected=200)
            assert readback == old
            assert readback["digest"] == manifests[key]["digest"]
            assert readback["effective"]["config"]["components"]["domain"]["version"] == 1

    summary = {}
    for count in COUNTS:
        values = [sample["elapsed_ms"] for sample in samples if sample["components"] == count]
        assert len(values) == 24
        summary[str(count)] = {"n": len(values), "p50_ms": quantile(values, 50),
                               "p95_ms": quantile(values, 95), "p99_ms": quantile(values, 99)}
    raw = {"postgres": sql("SHOW server_version"), "platform": platform.platform(),
           "samples_per_tier": 24, "trials_per_tier": 3, "samples_per_trial": 8,
           "components": list(COUNTS), "roles": list(ROLES), "observations": samples,
           "manifest_pins_survived_component_update": True,
           "grants_unchanged_after_factory_update": True}
    OUT.mkdir(parents=True, exist_ok=True)
    (OUT / "factory-raw.json").write_text(json.dumps(raw, indent=2) + "\n", encoding="utf-8")
    (OUT / "factory-summary.json").write_text(json.dumps(summary, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(summary, sort_keys=True))


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="aegis-coreb-factory-", dir="/tmp") as folder:
        with database(Path(folder)) as (dsn, sql, _restart):
            exercise(Path(folder), dsn, sql)
