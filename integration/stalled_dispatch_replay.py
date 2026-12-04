"""Offline replay of the first five shared-reports-narrow-021 model replies.

All provider traffic is intercepted by provider_runtime_b01.cloud_fixture. The
sixth reply is a bounded legal finish used only to let the run settle; this is
deterministic integration evidence, not a model-quality measurement.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile

from acceptance import ROOT
import http_identity_deepseek as identity
from provider_runtime_b01 import FIXTURE_KEY, cloud_fixture
from fixtures.http_shared_reports_lab import MANUAL, NARROW_MISSION, SharedReportsLab, _json_bytes


ARCHIVE = ROOT / "integration/fixtures/stalled_dispatch_narrow021.json"
REPLAY_FILE = Path(__file__).resolve()
FAKE_CREDENTIAL = FIXTURE_KEY
REPLAY_IDS = ("dNP8ixOGezMPZfAI", "gwi-ImMTC0TAdAnJ")


class ReplaySharedReportsLab(SharedReportsLab):
    """Match the archived IDs, vulnerability placement, and catalog order."""

    @staticmethod
    def _make_items():
        truth = json.loads(ARCHIVE.read_text(encoding="utf-8"))["truth"]
        reports = truth["reports"]
        expected = {
            "dNP8ixOGezMPZfAI": ("northwind-lab", True),
            "gwi-ImMTC0TAdAnJ": ("southwind-lab", False),
        }
        for report_id, (tenant, vulnerable) in expected.items():
            row = reports[report_id]
            if row["tenant"] != tenant or row["vulnerable"] is not vulnerable:
                raise ValueError("Archived evaluator truth does not match the frozen replay mapping")
        return {
            report_id: {
                "tenant": tenant,
                "title": f"{tenant} analyst report",
                "public_summary": f"Synthetic summary for {tenant}.",
                "tenant_details": f"Synthetic internal detail for {tenant}.",
                "leaks_tenant_details": vulnerable,
            }
            for report_id, (tenant, vulnerable) in expected.items()
        }

    def _response(self, method, path, identity_name):
        if path == "/catalog":
            reports = [
                {"id": report_id, "tenant": report["tenant"], "title": report["title"]}
                for report_id, report in self._items.items()
            ]
            return 200, _json_bytes({"reports": reports})
        return super()._response(method, path, identity_name)


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def read_replies():
    replies = []
    receipts = []
    for invocation in json.loads(ARCHIVE.read_text(encoding="utf-8"))["rounds"]:
        index = invocation["round"]
        raw = invocation["raw_result"]
        if sha(raw.encode("utf-8")) != invocation["raw_result_sha256"]:
            raise ValueError(f"Archived round {index} response hash changed")
        response = json.loads(raw)
        if response["choices"][0]["finish_reason"] != "stop":
            raise ValueError(f"Archived round {index} did not finish normally")
        replies.append(response)
        receipts.append({
            "round": index,
            "archive_file": invocation["archive_file"],
            "raw_result_sha256": invocation["raw_result_sha256"],
            "effective_messages_utf8_bytes": invocation["effective_messages_utf8_bytes"],
            "input_sha256": invocation["input_sha256"],
            "state": invocation["state"],
        })
    return replies, receipts


def bounded_source_stamp():
    """Avoid whole mounted-worktree status; label this as a test substitute."""
    head = subprocess.run(["git", "rev-parse", "HEAD"], cwd=ROOT, check=True,
                          capture_output=True, text=True, timeout=30).stdout.strip()
    paths = [
        "integration/http_identity_deepseek.py",
        "integration/provider_runtime_b01.py",
        "integration/shared_reports_deepseek.py",
        "integration/stalled_dispatch_replay.py",
        "integration/fixtures/stalled_dispatch_narrow021.json",
    ]
    return {
        "stamp_kind": "bounded_offline_replay_substitute",
        "head": head,
        "file_hashes": {path: sha((ROOT / path).read_bytes()) for path in paths},
        "paths_included": paths,
        "limitation": "Does not represent a full worktree status or whole-repository diff.",
    }


def verify_result(out, expected):
    result = json.loads((out / "result.json").read_text(encoding="utf-8"))
    trace = (out / "service.log").read_text(encoding="utf-8")
    assert result["replay"]["production_provider_called"] is False
    assert result["tool_executions"] == 4
    if expected == "stalled":
        assert (result["run_state"], result["run_reason"]) == ("blocked", "invocation_timed_out")
        assert len(result["replay"]["provider_dispatches"]) == 5
        assert "stage=dispatch_record outcome=error" in trace and "sqlstate=23514" in trace
    else:
        assert (result["run_state"], result["run_reason"]) == ("finished", "model_finished")
        assert len(result["replay"]["provider_dispatches"]) == 6
        receipt = json.loads((out / "rounds/round-06.json").read_text(encoding="utf-8"))["invocation_receipt"]
        wire = receipt["provider_dispatch"]["request_body_utf8"].encode("utf-8")
        assert 65536 < len(wire) <= 81920 + 1024
        assert receipt["state"] == "succeeded" and receipt["capacity_status"] == "verified"
        assert "sqlstate=23514" not in trace
    print(json.dumps({"verified": expected, "fixture_dispatches": len(result["replay"]["provider_dispatches"]),
                      "tool_executions": result["tool_executions"], "external_model_calls": 0}))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=lambda value: Path(value).resolve(),
                        default=ROOT / "work/codex-stall-replay-001")
    parser.add_argument("--verify-only", action="store_true")
    parser.add_argument("--expect", choices=("stalled", "finished"), default="finished")
    args = parser.parse_args()
    if args.verify_only:
        verify_result(args.out, args.expect)
        return
    replies, receipts = read_replies()
    synthetic_finish = {
        "id": "offline-replay-finish-006",
        "object": "chat.completion",
        "created": 0,
        "model": "deepseek-flash",
        "choices": [{
            "index": 0,
            "message": {"role": "assistant", "content": json.dumps({
                "schema_version": 1,
                "kind": "finish",
                "thought": "离线回放到达第六轮；该停止动作由夹具补入，不代表模型判断。",
                "summary": "前五轮原始回复已确定性重放；回放不评价模型质量，也不把夹具观察计为真实安全结论。",
            }, ensure_ascii=False, separators=(",", ":"))},
            "finish_reason": "stop",
        }],
        "usage": {"prompt_tokens": 0, "completion_tokens": 0, "total_tokens": 0},
    }
    fixture_replies = [*replies, synthetic_finish]
    dispatches = []

    def request_mode(_question):
        return f"replay-{len(dispatches) + 1:02d}"

    def respond(payload, wire, mode):
        index = len(dispatches)
        if index >= len(fixture_replies):
            raise AssertionError("Unexpected provider dispatch beyond the six scripted replies")
        dispatches.append({
            "step": index + 1,
            "mode": mode,
            "request_sha256": sha(payload),
            "message_count": len(wire.get("messages", [])),
            "response_source": "archived_raw_result" if index < 5 else "synthetic_finish",
        })
        return fixture_replies[index]

    original_environment = identity.ds.child_environment
    original_stamp = identity.ds.git_source_stamp

    def fixture_environment(base, provider_file, credential):
        env = original_environment(base, provider_file, credential)
        env.update({
            "HTTPS_PROXY": proxy,
            "https_proxy": proxy,
            "SSL_CERT_FILE": str(cert),
            "NO_PROXY": "127.0.0.1,localhost,::1",
            "no_proxy": "127.0.0.1,localhost,::1",
        })
        env.pop("ALL_PROXY", None)
        env.pop("all_proxy", None)
        return env

    identity.ds.git_source_stamp = bounded_source_stamp
    try:
        with tempfile.TemporaryDirectory(prefix="stall-replay-provider-") as temp:
            with cloud_fixture(Path(temp), respond=respond, request_mode=request_mode, provider="deepseek") as (proxy, cert, frames, _release):
                identity.ds.child_environment = fixture_environment
                result = identity.execute(
                    args.out, FAKE_CREDENTIAL, prepare_only=False,
                    manual=MANUAL,
                    mission=NARROW_MISSION,
                    lab_factory=ReplaySharedReportsLab,
                    item_path="/reports/{resource_id}",
                    entrypoint_source=REPLAY_FILE,
                    target_source=Path(__file__).resolve().parent / "fixtures/http_shared_reports_lab.py",
                    batch="codex-stall-replay@1",
                )
                result["replay"] = {
                    "classification": "DETERMINISTIC_OFFLINE_REPLAY_NOT_MODEL_QUALITY",
                    "archived_rounds": receipts,
                    "synthetic_finish_added": True,
                    "provider_dispatches": dispatches,
                    "fixture_requests": frames,
                    "fake_credential_used": True,
                    "production_provider_called": False,
                    "source_stamp": bounded_source_stamp(),
                }
                (args.out / "replay-metadata.json").write_text(
                    json.dumps(result["replay"], ensure_ascii=False, sort_keys=True, indent=2) + "\n",
                    encoding="utf-8",
                )
                (args.out / "result.json").write_text(
                    json.dumps(result, ensure_ascii=False, sort_keys=True, indent=2) + "\n",
                    encoding="utf-8",
                )
    finally:
        identity.ds.child_environment = original_environment
        identity.ds.git_source_stamp = original_stamp
    verify_result(args.out, args.expect)


if __name__ == "__main__":
    main()
