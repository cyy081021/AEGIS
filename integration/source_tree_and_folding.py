"""Deterministic regression for material-query tree op, >16 execution evidence,
and sliding-window metadata folding of aged material-query input artifacts.

Run with python3 -B integration/source_tree_and_folding.py on non-root Linux/WSL.
"""
import base64
import hashlib
import io
import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory
import time
import zipfile
from unittest.mock import patch

from acceptance import ROOT, database, run, service
from commission_start import prepare_commissions
from http_fixture import Client, must
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, cloud_fixture
from question_context_evidence import MARKER, step_response
from research_acceptance import environment


def wait_terminal(api, project, run_id, timeout=60):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        row = must(api, "editor", "GET", f"{project}/research-checks/{run_id}")
        if row["state"] in ("finished", "blocked", "cancelled"):
            return row
        time.sleep(0.15)
    raise AssertionError(f"source run {run_id} did not reach a terminal state")


def parse_state_from_wire(wire):
    for msg in reversed(wire.get("messages") or []):
        if msg.get("role") != "user":
            continue
        content = str(msg.get("content") or "")
        pos = content.rfind(MARKER)
        if pos >= 0:
            tail = content[pos + len(MARKER):].lstrip()
            obj, _ = json.JSONDecoder().raw_decode(tail)
            return obj
    raise AssertionError("research state marker missing from wire")


def delivered_sources_from_wire(wire):
    messages = wire.get("messages") or []
    last_assistant = -1
    for i, msg in enumerate(messages):
        if msg.get("role") == "assistant":
            last_assistant = i
    sources = []
    for msg in messages[last_assistant + 1:]:
        if msg.get("role") != "user":
            continue
        text = str(msg.get("content") or "")
        if not text.startswith("{"):
            continue
        try:
            obj = json.loads(text)
        except json.JSONDecodeError:
            continue
        if isinstance(obj, dict) and "citation_index" in obj and "role" in obj:
            sources.append(obj)
    return sources


def main():
    env = {name: os.environ[name] for name in
           ("PATH", "HOME", "TMPDIR", "PGBIN", "GOPATH", "GOCACHE", "GOMODCACHE") if name in os.environ}
    env.update(GOPROXY="off", GOSUMDB="off", GOTOOLCHAIN="local", GOENV="off", GOFLAGS="-buildvcs=false")
    with patch.dict(os.environ, env, clear=True), TemporaryDirectory(prefix="aegis-tree-fold-") as directory:
        tmp = Path(directory)
        binary, reader = tmp / "aegis", tmp / "material-read"
        run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=ROOT)
        run(["go", "build", "-trimpath", "-o", reader, "./internal/r1fixture/testdata/material_read.go"], cwd=ROOT)
        registration = tmp / "reader.json"
        registration.write_text(json.dumps({"material-read": {
            "path": str(reader), "sha256": hashlib.sha256(reader.read_bytes()).hexdigest(),
            "protocol": "material-read", "adapter": "r1@1", "mode": "capture",
            "roles": ["program", "protocol", "target"], "format": "raw", "observation": "json",
        }}))
        deployment = dict(DEPLOYMENTS["deepseek"], max_input_bytes=262144, provider_max_generation_tokens=2048)
        cloud = tmp / "cloud.json"
        cloud.write_text(json.dumps({"version": 1, "providers": [deployment]}))

        # 18 queries total: 2 tree ops + 16 file reads (>16 old cap, >6 folding window).
        queries = [
            {"op": "tree", "prefix": ""},
            {"op": "tree", "prefix": "wp-includes"},
        ] + [
            {"op": "read", "path": f"wp-includes/mod-{i:02d}.php", "start_line": 1, "max_lines": 100}
            for i in range(1, 17)
        ]

        turn_metrics = []
        stage = {"proposed": False, "checked": False, "recorded": False}

        def reply(_payload, wire, _mode):
            state = parse_state_from_wire(wire)
            sources = delivered_sources_from_wire(wire)
            by_role = {s["role"]: s for s in sources}
            wire_bytes = len(json.dumps(wire, ensure_ascii=False).encode("utf-8"))
            input_sources = [s for s in sources if s["role"].endswith("-input")]
            input_source_bytes = sum(len(json.dumps(s, ensure_ascii=False).encode("utf-8")) for s in input_sources)
            folded_roles = sorted(s["role"] for s in input_sources if s.get("representation") == "metadata")
            full_roles = sorted(s["role"] for s in input_sources if s.get("representation") == "original_excerpt")
            turn_metrics.append({
                "turn": len(turn_metrics) + 1,
                "wire_bytes": wire_bytes,
                "input_source_bytes": input_source_bytes,
                "input_count": len(input_sources),
                "folded_count": len(folded_roles),
                "full_count": len(full_roles),
                "folded_roles": folded_roles,
                "full_roles": full_roles,
            })

            done_actions = len(input_sources)

            # Verify tree root output on turn 2.
            if done_actions == 1:
                a1 = json.loads(by_role["read_source-a1-input"]["content"])
                assert a1["operation"] == "tree", a1
                assert a1["files_in_scope"] == 18, a1
                dirs = [e["path"] for e in a1["entries"] if e["kind"] == "dir"]
                assert dirs == ["wp-admin/", "wp-includes/"], a1

            # After execution 2 (subtree tree op), raise a question grounded on
            # read_source-a2-input artifact to prove raised_by artifacts are NEVER folded!
            if done_actions == 2 and not stage["proposed"]:
                a2_src = by_role["read_source-a2-input"]
                a2 = json.loads(a2_src["content"])
                assert a2["prefix"] == "wp-includes/", a2
                stage["proposed"] = True
                return step_response(wire["model"], {
                    "schema_version": 1,
                    "kind": "propose",
                    "thought": "Propose a question grounded on the subtree listing artifact.",
                    "proposal": {
                        "statement": "All wp-includes/mod-*.php endpoints enforce capability checks before modifying state.",
                        "lenses": ["security"],
                        "raised_by": str(a2_src["citation_index"]),
                        "checks": ["mechanism"],
                    },
                })

            if done_actions < len(queries):
                q = queries[done_actions]
                return step_response(wire["model"], {
                    "schema_version": 1,
                    "kind": "act",
                    "thought": f"Execute bounded source query #{done_actions + 1}.",
                    "action": {"tool": "read_source", "arguments": q},
                })

            # After all 18 executions (>16 old ceiling, >6 folding window):
            # - a2 MUST remain original_excerpt (pinned by raised_by)
            # - a13..a18 (recent 6) MUST remain original_excerpt
            # - a1, a3..a12 (11 aged reads) MUST be folded to metadata with empty content!
            assert by_role["read_source-a2-input"]["representation"] == "original_excerpt", by_role["read_source-a2-input"]
            for k in [1, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12]:
                role = f"read_source-a{k}-input"
                assert by_role[role]["representation"] == "metadata", (role, by_role[role])
                assert not by_role[role].get("content"), (role, by_role[role])
            for k in range(13, 19):
                role = f"read_source-a{k}-input"
                assert by_role[role]["representation"] == "original_excerpt", (role, by_role[role])
                assert by_role[role].get("content"), role

            obs_18 = by_role["read_source-a18-observation"]
            a2_src = by_role["read_source-a2-input"]
            questions = state.get("questions") or []
            assert questions, state
            q_key = questions[0]["key"]

            if not stage["checked"]:
                stage["checked"] = True
                return step_response(wire["model"], {
                    "schema_version": 1,
                    "kind": "check",
                    "thought": "Record mechanism contradiction using obs from mod-16.php read.",
                    "check": {
                        "question_key": q_key,
                        "check": "mechanism",
                        "evidence": str(obs_18["citation_index"]),
                        "outcome": "contradicts",
                        "basis": "mod-16.php lacks a capability check before state mutation.",
                    },
                })

            if not stage["recorded"]:
                stage["recorded"] = True
                return step_response(wire["model"], {
                    "schema_version": 1,
                    "kind": "act",
                    "thought": "Persist finding citing preserved raised_by artifact and check observation.",
                    "action": {
                        "tool": "record_finding",
                        "arguments": {
                            "question_key": q_key,
                            "question_outcome": "contradicts",
                            "title": "Missing capability check in wp-includes/mod-16.php",
                            "severity": "medium",
                            "severity_basis": "Static source inspection shows state mutation without capability guard.",
                            "impact": "Authenticated user may trigger unintended state change in mod-16.",
                            "conditions": ["Fixture module wp-includes/mod-16.php is reachable."],
                            "reproduction": ["Inspect wp-includes/mod-16.php lines 1-100."],
                            "remediation": "Add current_user_can() check before mutating state.",
                        },
                    },
                    "citations": [a2_src["citation_index"], obs_18["citation_index"]],
                })

            return step_response(wire["model"], {
                "schema_version": 1,
                "kind": "finish",
                "thought": "All 18 queries, folding checks, and finding persistence succeeded.",
                "summary": "Verified tree mapping, 18-execution evidence delivery, metadata folding, and finding persistence.",
                "citations": [obs_18["citation_index"]],
            })

        with database(tmp) as (dsn, _sql, _restart), cloud_fixture(
            tmp, respond=reply, request_mode=lambda _: "tree_fold", provider="deepseek",
        ) as (proxy, cert, calls, _release):
            binary, settings, tokens = environment(tmp, dsn, binary)
            blobs = tmp / "blobs"
            blobs.mkdir(mode=0o700)
            settings.update(AEGIS_EXPORT_CHECK="1", AEGIS_R1_FIXTURES=str(registration),
                            AEGIS_BLOB_DIR=str(blobs), AEGIS_WORKERS="1",
                            AEGIS_CLOUD_PROVIDER_FILE=str(cloud), DEEPSEEK_API_KEY=FIXTURE_KEY,
                            HTTPS_PROXY=proxy, NO_PROXY="127.0.0.1,localhost", SSL_CERT_FILE=str(cert))
            with service(binary, settings) as base:
                api = Client(base, tokens)
                project, _default_manifest = prepare_commissions(api, reader, deployment, prompt_version=5)
                base_cfg = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]
                main_cfg = dict(base_cfg, provider=deployment["provider"], model=deployment["model"],
                                budget=262144, goal="Investigate the pinned source archive thoroughly.",
                                system="Use tree/read on the pinned source archive and cite exact evidence.")
                must(api, "owner", "POST", project + "/agent-configs",
                     {"profile": "source-main-fixture", "config": main_cfg}, 201)
                manifest = int(must(api, "owner", "POST", project + "/agent-manifests", {
                    "profile": "source-main-fixture", "version": 1,
                    "request_key": "source-main-manifest", "contract_version": 2,
                    "result_profile": "research-step", "provider_protocol": deployment["protocol"],
                    "prompt_profile_version": 5,
                }, 201)["id"])
                worker_cfg = dict(base_cfg, provider=deployment["provider"], model=deployment["model"],
                                  budget=64000, goal="Read the assigned source question.",
                                  system="Read only the assigned source archive and cite supplied evidence.")
                must(api, "owner", "POST", project + "/agent-configs",
                     {"profile": "source-worker-fixture", "config": worker_cfg}, 201)
                worker = must(api, "owner", "POST", project + "/agent-manifests", {
                    "profile": "source-worker-fixture", "version": 1,
                    "request_key": "source-worker-manifest", "contract_version": 2,
                    "result_profile": "research-step", "provider_protocol": deployment["protocol"],
                    "prompt_profile_version": 5,
                }, 201)
                material = must(api, "editor", "POST", project + "/materials",
                                {"name": "Synthetic WP archive", "body": "Multi-dir archive for tree + folding test."}, 201)["id"]
                buf = io.BytesIO()
                with zipfile.ZipFile(buf, "w") as archive:
                    archive.writestr("wp-admin/admin.php", "<?php // admin\n")
                    archive.writestr("index.php", "<?php // root\n")
                    pad = "// " + ("x" * 95) + "\n"
                    for i in range(1, 17):
                        body = f"<?php // mod-{i:02d}\n" + (pad * 45)
                        archive.writestr(f"wp-includes/mod-{i:02d}.php", body)
                artifact = must(api, "editor", "POST", project + "/artifacts", {
                    "material_id": int(material), "name": "Synthetic WP ZIP", "filename": "wp-synth.zip",
                    "content_base64": base64.b64encode(buf.getvalue()).decode(),
                }, 201)["id"]
                payload = {
                    "request_key": "source-tree-fold-18",
                    "goal": "Map directories with tree, run 18 source reads, verify folding and record a finding.",
                    "authorization_scope": "Read only the selected source archive.",
                    "materials": [],
                    "source_archive": {"material_id": int(material), "artifact_id": int(artifact), "version": 1},
                    "specialist_manifest_id": int(worker["id"]),
                    "manifest_id": manifest,
                    "budget": {"max_model_calls": 26, "max_executions": 18, "wall_seconds": 180},
                }
                start = must(api, "editor", "POST", project + "/research-commissions", payload, 202)["run"]
                final = wait_terminal(api, project, start["id"])
                assert final["state"] == "finished", final
                assert len(final.get("actions") or []) == 18, len(final.get("actions") or [])
                assert len(final.get("model_findings") or []) == 1, final.get("model_findings")

                peak_input_bytes = max(m["input_source_bytes"] for m in turn_metrics)
                last_turn = turn_metrics[-1]
                # 16 file reads * ~5KB unfolded would be ~80KB+ just for input sources;
                # with 6 full + 1 protected tree (~1KB) + 11 folded metadata, input sources
                # stay flat around ~35KB even at 18 executions.
                assert last_turn["folded_count"] == 11, last_turn
                assert last_turn["full_count"] == 7, last_turn
                assert peak_input_bytes < 45000, {"peak_input_bytes": peak_input_bytes, "last_turn": last_turn}

                print(json.dumps({
                    "status": "PASS",
                    "run_id": start["id"],
                    "run_state": final["state"],
                    "executions": len(final["actions"]),
                    "model_calls": len(calls),
                    "findings": len(final["model_findings"]),
                    "peak_input_source_bytes": peak_input_bytes,
                    "last_turn_input_source_bytes": last_turn["input_source_bytes"],
                    "last_turn_folded_inputs": last_turn["folded_count"],
                    "last_turn_full_inputs": last_turn["full_count"],
                }, ensure_ascii=False))


if __name__ == "__main__":
    main()
